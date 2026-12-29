package gkillclient

// 編集前に読む: .claude/skills/autolog-gkill-api/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// rep の種類（gkill の設定の type）。
const (
	// RepTypeDirectory はファイル（画像・音声など）の rep。
	RepTypeDirectory = "directory"
	// RepTypeGPSLog は位置情報の rep。
	RepTypeGPSLog = "gpslog"
)

// ConflictBehavior は、送った名前のファイルが既にあるときの gkill の動き。
type ConflictBehavior string

const (
	// ConflictRename は「名前 (1).拡張子」で保存する。既にあるファイルは変わらない。
	ConflictRename ConflictBehavior = "rename"
	// ConflictOverride は上書きする。
	ConflictOverride ConflictBehavior = "override"
)

// sessionHeader はセッション ID を渡すヘッダ。
// gkill は本文が 32MB を超えるとき、本文を全部読む前に利用者を確かめる（gkill の ADR-0722）。
const sessionHeader = "X-Gkill-Session-ID"

// sessionCookie は /files/ の認証に使うクッキー。
const sessionCookie = "gkill_session_id"

// ファイルの送信は大きさで時間が変わるので、http.Client の1分の制限は使わず、大きさから上限を決める。
const (
	uploadBaseTimeout = 2 * time.Minute
	// uploadMinBytesPerSecond は、これより遅ければあきらめる速さ。
	uploadMinBytesPerSecond = 32 * 1024
)

// errUnauthorized は /files/ がセッション切れ（401）を返したこと。
// /files/ は errors 配列を返さないので、ステータスで見分ける。
var errUnauthorized = errors.New("session expired")

// Repository は gkill に登録されている rep。
type Repository struct {
	Type       string `json:"type"`
	RepName    string `json:"rep_name"`
	UseToWrite bool   `json:"use_to_write"`
	IsEnable   bool   `json:"is_enable"`
}

// Repositories は利用者の rep の一覧を返す。
func (c *Client) Repositories(ctx context.Context) ([]Repository, error) {
	const path = "/api/get_repositories"
	var repositories []Repository
	err := c.withSession(ctx, func(sessionID string) error {
		var response struct {
			Errors       []GkillError `json:"errors"`
			Repositories []Repository `json:"repositories"`
		}
		body := map[string]any{"session_id": sessionID, "locale_name": c.locale}
		if err := c.post(ctx, path, body, &response); err != nil {
			return err
		}
		if len(response.Errors) > 0 {
			return &APIError{Path: path, Errors: response.Errors}
		}
		repositories = response.Repositories
		return nil
	})
	return repositories, err
}

// UploadFile は1つのファイルを rep へ送る。
//
// 記録時刻は、写真に撮影日時があればそれ、無ければ modTime になる（gkill が決める）。
// ファイルは読みながら送る。録音は数十 MB になることがあり、メモリに載せるとアプリごと止められるため。
func (c *Client) UploadFile(ctx context.Context, repName, name, path string, modTime time.Time, conflict ConflictBehavior) error {
	const api = "/api/upload_files"
	return c.withSession(ctx, func(sessionID string) error {
		file, err := os.Open(path)
		if err != nil {
			return i18n.Error("UPLOAD_FILE_READ_FAILED", "path", path, "err", err)
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return i18n.Error("UPLOAD_FILE_READ_FAILED", "path", path, "err", err)
		}

		head, tail, err := splitBody(map[string]any{
			"session_id": sessionID,
			"files": []map[string]any{{
				"file_name":     name,
				"data_base64":   bodyPlaceholder,
				"last_modified": modTime.Format(time.RFC3339),
			}},
			"target_rep_name":   repName,
			"conflict_behavior": conflict,
			"create_app":        AppName,
			"create_device":     c.deviceOf(""),
			"locale_name":       c.locale,
		})
		if err != nil {
			return i18n.Error("GKILL_REQUEST_ENCODE_FAILED", "path", api, "err", err)
		}

		size := info.Size()
		reader, writer := io.Pipe()
		// 送信が途中で終わっても、書く側の goroutine が残らないようにする。
		defer reader.Close()
		go func() {
			encoder := base64.NewEncoder(base64.StdEncoding, writer)
			// 宣言した長さとずれないよう、Stat のときの大きさだけを読む。
			_, err := io.CopyN(encoder, file, size)
			if err == nil {
				err = encoder.Close()
			}
			writer.CloseWithError(err)
		}()

		body := io.MultiReader(bytes.NewReader(head), reader, bytes.NewReader(tail))
		length := int64(len(head)) + int64(base64.StdEncoding.EncodedLen(int(size))) + int64(len(tail))
		return c.upload(ctx, api, sessionID, body, length)
	})
}

// UploadGPX は GPX を位置情報の rep へ送る。
//
// gkill は点の時刻を UTC の日付で分けて YYYYMMDD.gpx に保存する。呼び出し側が UTC の1日分ずつ渡すこと
// （端末の1日分をそのまま上書きで送ると、前日の分が一部だけのファイルに置き換わる）。
func (c *Client) UploadGPX(ctx context.Context, repName, name string, content []byte, modTime time.Time, conflict ConflictBehavior) error {
	const api = "/api/upload_gpslog_files"
	return c.withSession(ctx, func(sessionID string) error {
		body, err := json.Marshal(map[string]any{
			"session_id": sessionID,
			"gps_log_files": []map[string]any{{
				"file_name": name,
				// この API だけは末尾の = を受け付けない（RawStdEncoding で読む）。
				"data_base64":   base64.RawStdEncoding.EncodeToString(content),
				"last_modified": modTime.Format(time.RFC3339),
			}},
			"target_rep_name":   repName,
			"conflict_behavior": conflict,
			"locale_name":       c.locale,
		})
		if err != nil {
			return i18n.Error("GKILL_REQUEST_ENCODE_FAILED", "path", api, "err", err)
		}
		return c.upload(ctx, api, sessionID, bytes.NewReader(body), int64(len(body)))
	})
}

// upload は組み立て済みの本文を送り、errors を見る。
func (c *Client) upload(ctx context.Context, path, sessionID string, body io.Reader, length int64) error {
	ctx, cancel := context.WithTimeout(ctx, uploadBaseTimeout+time.Duration(length/uploadMinBytesPerSecond)*time.Second)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, body)
	if err != nil {
		return i18n.Error("GKILL_REQUEST_CREATE_FAILED", "path", path, "err", err)
	}
	request.ContentLength = length
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(sessionHeader, sessionID)

	var response struct {
		Errors []GkillError `json:"errors"`
	}
	if err := c.do(c.transferHTTP(), request, path, &response); err != nil {
		return err
	}
	if len(response.Errors) > 0 {
		return &APIError{Path: path, Errors: response.Errors}
	}
	return nil
}

// RemoteFile は rep にあるファイルと手元のファイルを比べた結果。
type RemoteFile int

const (
	// RemoteMissing は rep に同じ名前のファイルが無い。
	RemoteMissing RemoteFile = iota
	// RemoteSame は同じ名前・同じ中身のファイルがある。
	RemoteSame
	// RemoteDifferent は同じ名前で中身の違うファイルがある。
	RemoteDifferent
)

// CompareFile は rep に name という名前のファイルがあるか、あれば手元の path と同じ中身かを調べる。
//
// 送ったのに応答を受け取れなかったファイルを、もう一度送って二重に登録しないために使う。
func (c *Client) CompareFile(ctx context.Context, repName, name, path string) (RemoteFile, error) {
	result := RemoteMissing
	err := c.withSession(ctx, func(sessionID string) error {
		var err error
		result, err = c.compareFile(ctx, sessionID, repName, name, path)
		return err
	})
	return result, err
}

func (c *Client) compareFile(ctx context.Context, sessionID, repName, name, path string) (RemoteFile, error) {
	file, err := os.Open(path)
	if err != nil {
		return RemoteMissing, i18n.Error("UPLOAD_FILE_READ_FAILED", "path", path, "err", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return RemoteMissing, i18n.Error("UPLOAD_FILE_READ_FAILED", "path", path, "err", err)
	}

	ctx, cancel := context.WithTimeout(ctx, uploadBaseTimeout+time.Duration(info.Size()/uploadMinBytesPerSecond)*time.Second)
	defer cancel()

	apiPath := "/files/" + url.PathEscape(repName) + "/" + url.PathEscape(name)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+apiPath, nil)
	if err != nil {
		return RemoteMissing, i18n.Error("GKILL_REQUEST_CREATE_FAILED", "path", apiPath, "err", err)
	}
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: sessionID})

	response, err := c.transferHTTP().Do(request)
	if err != nil {
		return RemoteMissing, i18n.Error("GKILL_CONNECT_FAILED", "url", c.baseURL, "err", err)
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return RemoteMissing, nil
	case http.StatusUnauthorized:
		return RemoteMissing, errUnauthorized
	default:
		return RemoteMissing, i18n.Error("GKILL_HTTP_STATUS", "path", apiPath, "status", response.StatusCode, "body", "")
	}

	if response.ContentLength >= 0 && response.ContentLength != info.Size() {
		return RemoteDifferent, nil
	}
	same, err := sameContent(response.Body, file)
	if err != nil {
		return RemoteMissing, i18n.Error("GKILL_RESPONSE_READ_FAILED", "path", apiPath, "status", response.StatusCode, "err", err)
	}
	if !same {
		return RemoteDifferent, nil
	}
	return RemoteSame, nil
}

// sameContent は2つの読み手の中身が同じかを返す。
func sameContent(a, b io.Reader) (bool, error) {
	bufA := make([]byte, 64*1024)
	bufB := make([]byte, 64*1024)
	for {
		nA, errA := io.ReadFull(a, bufA)
		nB, errB := io.ReadFull(b, bufB)
		for _, err := range []error{errA, errB} {
			if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				return false, err
			}
		}
		if !bytes.Equal(bufA[:nA], bufB[:nB]) {
			return false, nil
		}
		if errA != nil || errB != nil {
			// 長さが同じところで両方が終わっている。
			return true, nil
		}
	}
}

// transferHTTP は、全体の時間制限の無い http.Client を返す。時間は呼び出し側が ctx で決める。
func (c *Client) transferHTTP() *http.Client {
	client := *c.http
	client.Timeout = 0
	return &client
}

// bodyPlaceholder はファイルの中身が入る場所の目印。JSON にしても形が変わらない文字だけで作る。
const bodyPlaceholder = "@@gkill_autolog_file_body@@"

// splitBody は本文を、ファイルの中身の前と後ろに分ける。
func splitBody(body map[string]any) (head []byte, tail []byte, err error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	// 目印と同じ文字がファイル名や rep 名に入っていると位置を取り違えるので、値の引用符ごと、1つだけあることを確かめる。
	marker := []byte(`"data_base64":"` + bodyPlaceholder + `"`)
	if bytes.Count(encoded, marker) != 1 {
		return nil, nil, fmt.Errorf("unexpected request body")
	}
	head, tail, _ = bytes.Cut(encoded, []byte(bodyPlaceholder))
	return head, tail, nil
}
