package upload

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/gkillclient"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/ledger"
)

// now はテストの固定時刻（合成値）。
var now = time.Date(2026, 1, 10, 12, 0, 0, 0, time.FixedZone("JST", 9*60*60))

// fakeClient は送られたものを覚えるテスト用の gkill。
type fakeClient struct {
	// remote は gkill 側のファイル（rep/名前 → 中身）。
	remote map[string]string
	// registered は記録が登録された名前。同じ名前が2回あれば二重登録。
	registered []string
	behaviors  []string
	// fail は送ったときの失敗。saved が true なら、失敗を返すがファイルは保存されている。
	fail func(name string) (err error, saved bool)
}

func (f *fakeClient) CompareFile(_ context.Context, rep, name, path string) (gkillclient.RemoteFile, error) {
	content, ok := f.remote[rep+"/"+name]
	if !ok {
		return gkillclient.RemoteMissing, nil
	}
	local, err := os.ReadFile(path)
	if err != nil {
		return gkillclient.RemoteMissing, err
	}
	if string(local) != content {
		return gkillclient.RemoteDifferent, nil
	}
	return gkillclient.RemoteSame, nil
}

func (f *fakeClient) store(rep, name string, content []byte, conflict gkillclient.ConflictBehavior) error {
	var err error
	saved := true
	if f.fail != nil {
		err, saved = f.fail(name)
		if err == nil {
			saved = true
		}
	}
	if !saved {
		return err
	}
	if _, exists := f.remote[rep+"/"+name]; exists && conflict == gkillclient.ConflictRename {
		name += " (1)"
	}
	f.remote[rep+"/"+name] = string(content)
	var apiError *gkillclient.APIError
	if !errors.As(err, &apiError) {
		f.registered = append(f.registered, name)
	}
	f.behaviors = append(f.behaviors, string(conflict))
	return err
}

func (f *fakeClient) UploadFile(_ context.Context, rep, name, path string, _ time.Time, conflict gkillclient.ConflictBehavior) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return f.store(rep, name, content, conflict)
}

func (f *fakeClient) UploadGPX(_ context.Context, rep, name string, content []byte, _ time.Time, conflict gkillclient.ConflictBehavior) error {
	return f.store(rep, name, content, conflict)
}

func newUploader(t *testing.T) (*Uploader, *fakeClient) {
	t.Helper()
	ledgerDB, err := ledger.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ledgerDB.Close() })
	client := &fakeClient{remote: map[string]string{}}
	return &Uploader{
		Client: client, Ledger: ledgerDB, Target: "https://gkill.example testuser",
		Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return now },
	}, client
}

func put(t *testing.T, dir, name, content string, modTime time.Time) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var result []string
	for _, entry := range entries {
		result = append(result, entry.Name())
	}
	return result
}

func shot(hour int) string { return fmt.Sprintf("Phone_2026-01-10_%02d-00-00.webp", hour) }

func TestSendFilesRemovesOnlySentOnes(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	put(t, dir, shot(9), "a", now.Add(-3*time.Hour))
	put(t, dir, shot(8), "b", now.Add(-4*time.Hour))
	put(t, dir, "Phone_2026-01-10_10-00-00_manual.m4a", "c", now.Add(-2*time.Hour))
	// 送らないもの: 書きかけ・更新したばかり・ほかのアプリのファイル
	keep := []string{"IMG_20260110_090000.jpg", "Phone_2026-01-10_11-00-00.webp.tmp", "memo.txt"}
	for _, name := range keep {
		put(t, dir, name, "x", now.Add(-time.Hour))
	}
	put(t, dir, shot(11), "d", now.Add(-10*time.Second))

	result := uploader.Run(context.Background(), []Source{{Kind: "screenshot", Dir: dir, Rep: "R"}})[0]
	if result.Kind != "screenshot" || result.Sent != 3 || result.Failed != 0 || result.Remaining != 1 {
		t.Errorf("result = %+v", result)
	}
	if want := []string{shot(8), shot(9), "Phone_2026-01-10_10-00-00_manual.m4a"}; !slices.Equal(client.registered, want) {
		t.Errorf("送った順 = %v", client.registered)
	}
	if want := append(slices.Clone(keep), shot(11)); !sameSet(names(t, dir), want) {
		t.Errorf("残ったファイル = %v", names(t, dir))
	}
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// gkill には届いたのに応答を受け取れなかったファイルを、次回もう一度登録しない。
func TestLostResponseIsNotSentTwice(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	put(t, dir, shot(9), "a", now.Add(-time.Hour))
	source := []Source{{Kind: "screenshot", Dir: dir, Rep: "R"}}

	client.fail = func(string) (error, bool) { return errors.New("応答が無い"), true }
	if result := uploader.Run(context.Background(), source)[0]; result.Failed != 1 || result.Remaining != 1 {
		t.Fatalf("1回目 = %+v", result)
	}
	if len(names(t, dir)) != 1 {
		t.Fatal("届いたか分からないファイルを消した")
	}

	client.fail = nil
	if result := uploader.Run(context.Background(), source)[0]; result.Sent != 1 || result.Remaining != 0 {
		t.Fatalf("2回目 = %+v", result)
	}
	if len(client.registered) != 1 {
		t.Errorf("登録された記録 = %v, want 1件", client.registered)
	}
	if len(names(t, dir)) != 0 {
		t.Error("届いたファイルが残っている")
	}
}

// ファイルは保存されたのに登録を断られたときは、次回、同じ名前のまま登録し直す。
func TestRejectedFileIsRegisteredAgain(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	put(t, dir, shot(9), "a", now.Add(-time.Hour))
	source := []Source{{Kind: "screenshot", Dir: dir, Rep: "R"}}

	client.fail = func(string) (error, bool) { return &gkillclient.APIError{Path: "/api/upload_files"}, true }
	uploader.Run(context.Background(), source)
	client.fail = nil
	uploader.Run(context.Background(), source)

	if !slices.Equal(client.registered, []string{shot(9)}) || client.behaviors[1] != "override" {
		t.Errorf("registered = %v, behaviors = %v", client.registered, client.behaviors)
	}
	if len(names(t, dir)) != 0 {
		t.Error("届いたファイルが残っている")
	}
}

// 同じ名前で中身の違うファイルは上書きしない。
func TestDifferentRemoteFileIsKept(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	put(t, dir, shot(9), "new", now.Add(-time.Hour))
	client.remote["R/"+shot(9)] = "old"
	uploader.Run(context.Background(), []Source{{Kind: "screenshot", Dir: dir, Rep: "R"}})
	if client.remote["R/"+shot(9)] != "old" || client.remote["R/"+shot(9)+" (1)"] != "new" {
		t.Errorf("remote = %v", client.remote)
	}
}

func TestStopsAfterConsecutiveFailures(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	for hour := range 9 {
		put(t, dir, shot(hour), "a", now.Add(time.Duration(hour-24)*time.Hour))
	}
	attempts := 0
	client.fail = func(string) (error, bool) { attempts++; return errors.New("つながらない"), false }
	result := uploader.Run(context.Background(), []Source{{Kind: "screenshot", Dir: dir, Rep: "R"}})[0]
	if attempts != maxConsecutiveFailures || result.Failed != maxConsecutiveFailures || result.Remaining != 9 {
		t.Errorf("attempts = %d, result = %+v", attempts, result)
	}
}

func TestDeadline(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	put(t, dir, shot(9), "a", now.Add(-time.Hour))
	uploader.Deadline = now
	result := uploader.Run(context.Background(), []Source{{Kind: "screenshot", Dir: dir, Rep: "R"}})[0]
	if len(client.registered) != 0 || result.Remaining != 1 || result.Failed != 0 {
		t.Errorf("result = %+v", result)
	}
}

// gpx は端末の1日分の GPX を書く。times は UTC の時刻。座標は合成値。
func gpx(t *testing.T, dir, localDay string, times ...string) {
	t.Helper()
	var points strings.Builder
	for _, at := range times {
		fmt.Fprintf(&points, `<trkpt lat="35.1234" lon="139.1234"><ele>10.0</ele><time>%s</time></trkpt>`, at)
	}
	content := `<?xml version="1.0" encoding="UTF-8" ?><gpx version="1.0" xmlns="http://www.topografix.com/GPX/1/0">` +
		`<trk><name>x</name><trkseg>` + points.String() + `</trkseg></trk></gpx>`
	put(t, dir, localDay+".gpx", content, now)
}

func countPoints(content string) int { return strings.Count(content, "<trkpt ") }

func TestGPSIsSplitByUTCDay(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	source := []Source{{Kind: KindGPS, Dir: dir, Rep: "G"}}

	// 端末の 1/9 は UTC の 1/8 15:00 から 1/9 15:00 まで。
	gpx(t, dir, "20260109", "2026-01-08T16:00:00.000Z", "2026-01-09T01:00:00.000Z")
	gpx(t, dir, "20260110", "2026-01-09T16:00:00.000Z", "2026-01-10T01:00:00.000Z")
	if result := uploader.Run(context.Background(), source)[0]; result.Sent != 3 || result.Failed != 0 {
		t.Fatalf("1回目 = %+v", result)
	}
	// 1/9 は2つのファイルにまたがる分が1つにそろう。1/8 は途中からしか無いので、上書きしない方法で送る。
	if got := countPoints(client.remote["G/20260109.gpx"]); got != 2 {
		t.Errorf("1/9 の点 = %d, want 2", got)
	}
	if !slices.Equal(client.behaviors, []string{"rename", "override", "override"}) {
		t.Errorf("behaviors = %v", client.behaviors)
	}

	// 変わらなければ送らない。
	if result := uploader.Run(context.Background(), source)[0]; result.Sent != 0 {
		t.Errorf("2回目 = %+v", result)
	}

	// 増えた日だけ送る。
	gpx(t, dir, "20260110", "2026-01-09T16:00:00.000Z", "2026-01-10T01:00:00.000Z", "2026-01-10T02:00:00.000Z")
	if result := uploader.Run(context.Background(), source)[0]; result.Sent != 1 {
		t.Errorf("3回目 = %+v", result)
	}
	if got := countPoints(client.remote["G/20260110.gpx"]); got != 2 {
		t.Errorf("1/10 の点 = %d, want 2", got)
	}
}

// 古い GPX が端末から消えて1日の途中からしか残っていないとき、gkill にある全体を短い内容で置き換えない。
func TestGPSDoesNotShortenUploadedDay(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	source := []Source{{Kind: KindGPS, Dir: dir, Rep: "G"}}
	gpx(t, dir, "20260108", "2026-01-07T16:00:00.000Z", "2026-01-08T01:00:00.000Z")
	gpx(t, dir, "20260109", "2026-01-08T16:00:00.000Z", "2026-01-09T01:00:00.000Z")
	uploader.Run(context.Background(), source)
	full := client.remote["G/20260108.gpx"]
	if countPoints(full) != 2 {
		t.Fatalf("1/8 の点 = %d", countPoints(full))
	}

	if err := os.Remove(filepath.Join(dir, "20260108.gpx")); err != nil {
		t.Fatal(err)
	}
	uploader.Run(context.Background(), source)
	if client.remote["G/20260108.gpx"] != full {
		t.Error("全体のそろった日が短い内容に置き換わった")
	}

	// 送った記録が無くなっても（アプリの入れ直し）、gkill にあるファイルは変えない。
	other, _ := newUploader(t)
	other.Client = client
	other.Run(context.Background(), source)
	if client.remote["G/20260108.gpx"] != full {
		t.Error("入れ直した後に、全体のそろった日が短い内容に置き換わった")
	}
}

// 途中からしか無い日は、点が増えなくなるまで待つ。先に送ると、残りを足せない。
func TestGPSPartialDayWaitsUntilTheDayEnds(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	gpx(t, dir, "20260110", "2026-01-09T16:00:00.000Z")
	uploader.Now = func() time.Time { return time.Date(2026, 1, 9, 23, 0, 0, 0, time.UTC) }
	source := []Source{{Kind: KindGPS, Dir: dir, Rep: "G"}}
	if result := uploader.Run(context.Background(), source)[0]; result.Sent != 0 || result.Failed != 0 {
		t.Errorf("その日のうち = %+v", result)
	}
	gpx(t, dir, "20260110", "2026-01-09T16:00:00.000Z", "2026-01-09T23:30:00.000Z")
	uploader.Now = func() time.Time { return time.Date(2026, 1, 10, 2, 0, 0, 0, time.UTC) }
	uploader.Run(context.Background(), source)
	if got := countPoints(client.remote["G/20260109.gpx"]); got != 2 {
		t.Errorf("点 = %d, want 2", got)
	}
}

// 読めない GPX があるときは何も送らない（その日の点が欠けた内容で上書きしてしまう）。
func TestGPSUnreadableFileStopsUpload(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	gpx(t, dir, "20260109", "2026-01-09T01:00:00.000Z")
	put(t, dir, "20260110.gpx", "<gpx><trk>", now)
	result := uploader.Run(context.Background(), []Source{{Kind: KindGPS, Dir: dir, Rep: "G"}})[0]
	if result.Failed != 1 || len(client.remote) != 0 {
		t.Errorf("result = %+v, remote = %d件", result, len(client.remote))
	}
}

func TestOldGPXIsRemoved(t *testing.T) {
	uploader, client := newUploader(t)
	dir := t.TempDir()
	gpx(t, dir, "20251220", "2025-12-20T01:00:00.000Z")
	gpx(t, dir, "20260109", "2026-01-09T01:00:00.000Z")
	source := []Source{{Kind: KindGPS, Dir: dir, Rep: "G"}}

	client.fail = func(string) (error, bool) { return errors.New("つながらない"), false }
	uploader.Run(context.Background(), source)
	if len(names(t, dir)) != 2 {
		t.Fatal("送れていない GPX を消した")
	}
	client.fail = nil
	uploader.Run(context.Background(), source)
	if !slices.Equal(names(t, dir), []string{"20260109.gpx"}) {
		t.Errorf("残ったファイル = %v", names(t, dir))
	}
}
