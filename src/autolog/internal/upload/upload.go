// Package upload は収集アプリが作ったファイル（スクリーンショット・音声・写真・位置情報）を gkill へ送る。
//
// Android で使う。PC では同じ PC の gkill のフォルダへ転送して idf で登録する（internal/localgkill）。
//
// 約束:
//   - gkill に届いたと確かめられたファイルだけを端末から消す。送れなかったものは残して次回やり直す
//   - 送る前に、同じ名前・同じ中身のファイルが gkill に無いかを確かめる。応答を受け取れなかったファイルを
//     もう一度送ると、同じ記録が2件になるため
//   - 名前が <端末名>_<日時> の形のファイルだけを扱う。保存先はほかのアプリと共用されていることがある
package upload

// 編集前に読む: .claude/skills/autolog-gkill-api/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/gkillclient"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/ledger"
)

// KindGPS は位置情報の種類の名前。ほかの種類の名前は結果に出すだけで、扱いは同じ。
const KindGPS = "gps"

// settleTime は、更新からこれだけたたないファイルを次回に回す時間。
// 名前を変えた後に更新時刻を撮影時刻へ合わせる収集元があり、その前に送ると記録時刻が正しくならない。
const settleTime = time.Minute

// maxConsecutiveFailures は、続けて失敗したら残りを次回に回す件数。
// 1つのファイルだけの問題なら先へ進み、つながらないときに全ファイルの時間切れを待たないようにする。
const maxConsecutiveFailures = 3

// fileNamePattern は収集アプリが付ける名前。端末名に _ は使えないので、ほかのアプリの名前とは区別できる。
var fileNamePattern = regexp.MustCompile(`^[^_/\\]+_\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}[^/\\]*\.(webp|jpg|jpeg|png|m4a)$`)

// Source は送るファイルの種類1つ。
type Source struct {
	// Kind は種類の名前（screenshot・audio・photo_rear・photo_front・gps）。
	Kind string `json:"kind"`
	// Dir はファイルのあるディレクトリ。
	Dir string `json:"dir"`
	// Rep は送り先の rep。
	Rep string `json:"rep"`
}

// Result は種類1つの結果。
type Result struct {
	Kind string `json:"kind"`
	// Sent は送れた件数（位置情報は日数）。
	Sent int `json:"sent"`
	// Failed は失敗した件数。
	Failed int `json:"failed"`
	// Remaining はまだ端末に残っている件数（失敗したものと、次回に回したもの）。
	Remaining int `json:"remaining"`
	// Error は最後の失敗の理由。
	Error string `json:"error,omitempty"`
}

// Client は送る相手。
type Client interface {
	UploadFile(ctx context.Context, repName, name, path string, modTime time.Time, conflict gkillclient.ConflictBehavior) error
	UploadGPX(ctx context.Context, repName, name string, content []byte, modTime time.Time, conflict gkillclient.ConflictBehavior) error
	CompareFile(ctx context.Context, repName, name, path string) (gkillclient.RemoteFile, error)
}

// Uploader はファイルを送る。
type Uploader struct {
	Client Client
	Ledger *ledger.Ledger
	// Target は接続先と利用者。書き込み履歴のキーに使う。
	Target string
	Logger *slog.Logger
	Now    func() time.Time
	// Deadline を過ぎたら新しいファイルを送り始めない。ゼロ値なら制限しない。
	Deadline time.Time
}

// Run は種類ごとに送る。1つの種類が失敗しても、ほかの種類は続ける。
func (u *Uploader) Run(ctx context.Context, sources []Source) []Result {
	results := make([]Result, 0, len(sources))
	for _, source := range sources {
		var result Result
		if source.Kind == KindGPS {
			result = u.sendGPS(ctx, source)
		} else {
			result = u.sendFiles(ctx, source)
		}
		result.Kind = source.Kind
		results = append(results, result)
	}
	return results
}

// outOfTime は、新しいファイルを送り始めてよい時間を過ぎたかを返す。
func (u *Uploader) outOfTime(ctx context.Context) bool {
	return ctx.Err() != nil || (!u.Deadline.IsZero() && !u.Now().Before(u.Deadline))
}

// localFile は端末にあるファイル1つ。
type localFile struct {
	name    string
	path    string
	modTime time.Time
}

func (u *Uploader) sendFiles(ctx context.Context, source Source) Result {
	files, waiting, err := listFiles(source.Dir, u.Now())
	if err != nil {
		return Result{Failed: 1, Error: err.Error()}
	}

	result := Result{Remaining: len(files) + waiting}
	consecutive := 0
	for _, file := range files {
		if u.outOfTime(ctx) || consecutive >= maxConsecutiveFailures {
			break
		}
		if err := u.sendFile(ctx, source, file); err != nil {
			u.Logger.Warn("ファイルを送れなかった。次回やり直す", "kind", source.Kind, "name", file.name, "error", err)
			result.Failed++
			result.Error = err.Error()
			consecutive++
			if gkillclient.IsRepNotFound(err) {
				// 一覧にはある rep なので、gkill が古く、書き込み先に設定した rep しか受け付けない。
				// ほかのファイルを送っても同じ結果になる。
				result.Error = i18n.M("UPLOAD_REP_NEEDS_NEWER_GKILL", "rep", source.Rep)
				break
			}
			continue
		}
		consecutive = 0
		result.Sent++
		result.Remaining--
	}
	return result
}

// sendFile は1つ送り、届いたことを確かめてから端末のファイルを消す。
func (u *Uploader) sendFile(ctx context.Context, source Source, file localFile) error {
	key := ledger.UploadKey{Target: u.Target, RepName: source.Rep, Name: file.name}
	previous, hasPrevious, err := u.Ledger.LoadUpload(ctx, key)
	if err != nil {
		return err
	}

	remote, err := u.Client.CompareFile(ctx, source.Rep, file.name, file.path)
	if err != nil {
		return err
	}
	conflict := gkillclient.ConflictRename
	if remote == gkillclient.RemoteSame {
		if !hasPrevious || previous.State != ledger.UploadRejected {
			// 前回、応答を受け取れなかったか、別の方法で既に入れてある。
			return removeSent(file)
		}
		// ファイルだけが保存されて登録に失敗している。同じ名前のまま登録し直す。
		conflict = gkillclient.ConflictOverride
	}

	if err := u.Client.UploadFile(ctx, source.Rep, file.name, file.path, file.modTime, conflict); err != nil {
		var apiError *gkillclient.APIError
		if errors.As(err, &apiError) {
			// 断られたことを残せなければ、次回この失敗を見分けられない。両方の理由を返す。
			return errors.Join(err, u.Ledger.SaveUpload(ctx, key, ledger.Upload{State: ledger.UploadRejected}))
		}
		return err
	}
	if hasPrevious {
		if err := u.Ledger.SaveUpload(ctx, key, ledger.Upload{State: ledger.UploadDone}); err != nil {
			return err
		}
	}
	return removeSent(file)
}

// removeSent は送り終えたファイルを端末から消す。
// 消せなければ失敗として返す。次回は CompareFile が同じ中身だと答えるので、二重には送らない。
func removeSent(file localFile) error {
	if err := os.Remove(file.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return i18n.Error("UPLOAD_FILE_REMOVE_FAILED", "path", file.path, "err", err)
	}
	return nil
}

// listFiles は送ってよいファイルを古い順に返す。waiting は更新されたばかりで次回に回す件数。
func listFiles(dir string, now time.Time) (files []localFile, waiting int, err error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		// まだ何も記録していないだけ。
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, i18n.Error("UPLOAD_DIR_READ_FAILED", "path", dir, "err", err)
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !fileNamePattern.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			// 一覧を取った後に消えた。
			continue
		}
		if now.Sub(info.ModTime()) < settleTime {
			waiting++
			continue
		}
		files = append(files, localFile{
			name:    entry.Name(),
			path:    filepath.Join(dir, entry.Name()),
			modTime: info.ModTime(),
		})
	}
	slices.SortFunc(files, func(a, b localFile) int {
		return cmp.Or(a.modTime.Compare(b.modTime), cmp.Compare(a.name, b.name))
	})
	return files, waiting, nil
}
