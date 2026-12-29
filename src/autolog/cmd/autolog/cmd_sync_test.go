package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// fakeGkill は sync が使う API だけを持つテスト用の gkill。
type fakeGkill struct {
	*httptest.Server
	mu       sync.Mutex
	logins   int
	paths    map[string]int
	files    map[string]string
	loginErr string
}

func newFakeGkill(t *testing.T) *fakeGkill {
	t.Helper()
	fake := &fakeGkill{paths: map[string]int{}, files: map[string]string{}}
	fake.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		reply := func(body any) { _ = json.NewEncoder(w).Encode(body) }
		if name, ok := strings.CutPrefix(r.URL.Path, "/files/"); ok {
			content, found := fake.files[name]
			if !found {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(content))
			return
		}
		fake.paths[r.URL.Path]++
		switch r.URL.Path {
		case "/api/login":
			fake.logins++
			if fake.loginErr != "" {
				w.WriteHeader(http.StatusUnauthorized)
				reply(map[string]any{"errors": []map[string]any{{"error_code": fake.loginErr, "error_message": "x"}}})
				return
			}
			reply(map[string]any{"session_id": "session-1"})
		case "/api/get_repositories":
			rep := func(kind, name string, enable bool) map[string]any {
				return map[string]any{"type": kind, "rep_name": name, "is_enable": enable}
			}
			reply(map[string]any{"repositories": []any{
				rep("directory", "Shots", true), rep("gpslog", "Track", true), rep("timeis", "TimeIs", true),
				rep("directory", "Old", false), rep("directory", "Many_*", true),
			}})
		case "/api/upload_files":
			var body struct {
				Rep   string `json:"target_rep_name"`
				Files []struct {
					Name string `json:"file_name"`
					Data string `json:"data_base64"`
				} `json:"files"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("本文を読めない: %v", err)
			}
			content, err := base64.StdEncoding.DecodeString(body.Files[0].Data)
			if err != nil {
				t.Errorf("中身を読めない: %v", err)
			}
			fake.files[body.Rep+"/"+body.Files[0].Name] = string(content)
			reply(map[string]any{})
		default:
			reply(map[string]any{})
		}
	}))
	t.Cleanup(fake.Close)
	return fake
}

// runSyncCommand は sync を実行して、標準出力の JSON を返す。
func runSyncCommand(t *testing.T, args ...string) (syncResult, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := newSyncCmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(t.Context())

	if lines := strings.Count(out.String(), "\n"); lines != 1 {
		t.Fatalf("標準出力が1行ではない: %q", out.String())
	}
	if strings.Contains(out.String()+errOut.String(), testPassword) {
		t.Error("出力にパスワードが入っている")
	}
	var result syncResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("結果を読めない: %v", err)
	}
	return result, err
}

// testPassword はテスト用の値（実在のパスワードから作ったものではない）。
var testPassword = strings.Repeat("0123456789abcdef", 4)

// setSyncEnv は収集アプリが渡すのと同じ環境変数を用意し、共有フォルダを返す。
func setSyncEnv(t *testing.T, baseURL string) string {
	t.Helper()
	shared := t.TempDir()
	for key, value := range map[string]string{
		config.EnvHome:                t.TempDir(),
		config.EnvSharedDir:           shared,
		config.EnvDevice:              "Phone",
		config.EnvLanguage:            "ja",
		config.EnvGkillAuth:           "password",
		config.EnvGkillBaseURL:        baseURL,
		config.EnvGkillUser:           "testuser",
		config.EnvGkillPasswordSHA256: testPassword,
		config.EnvGkillInsecure:       "",
		config.EnvGkillCertSHA256:     "",
		config.EnvGkillResolvedAddrs:  "",
		config.EnvAutoUserPrefix:      "",
	} {
		t.Setenv(key, value)
	}
	return shared
}

func TestSyncCheckListsReps(t *testing.T) {
	fake := newFakeGkill(t)
	setSyncEnv(t, fake.URL)
	result, err := runSyncCommand(t, "check")
	if err != nil || !result.OK {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	var names []string
	for _, rep := range result.Reps {
		names = append(names, rep.Name)
	}
	if got := strings.Join(names, ","); got != "Shots,Track" {
		t.Errorf("選べる rep = %s", got)
	}
}

// 操作記録とファイルを、1回のログインで書き込む。もう一度実行しても増えない。
func TestSyncWritesEverythingWithOneLogin(t *testing.T) {
	fake := newFakeGkill(t)
	shared := setSyncEnv(t, fake.URL)

	events := filepath.Join(shared, "events")
	shots := filepath.Join(shared, "screenshots")
	for _, dir := range []string{events, shots} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 1時間前に終わった10分間のアプリ利用（合成値）
	end := time.Now().Add(-time.Hour).Truncate(time.Second)
	event, err := json.Marshal(map[string]any{
		"schema_version": rawlog.SchemaVersion, "captured_at": end.Format(time.RFC3339),
		"event_id": "app-1", "event_type": "app_usage", "device": "Phone",
		"start_time": end.Add(-10 * time.Minute).Format(time.RFC3339), "end_time": end.Format(time.RFC3339),
		"payload": map[string]any{"package_name": "com.example.app", "app_label": "Example"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(events, "Phone-1-1.jsonl"), append(event, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	shot := filepath.Join(shots, "Phone_2026-01-10_09-00-00.webp")
	if err := os.WriteFile(shot, []byte("image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(shot, end, end); err != nil {
		t.Fatal(err)
	}
	uploads, err := json.Marshal([]map[string]string{{"kind": "screenshot", "dir": shots, "rep": "Shots"}})
	if err != nil {
		t.Fatal(err)
	}

	result, err := runSyncCommand(t, "--uploads", string(uploads))
	if err != nil {
		t.Fatalf("sync: %v（%+v）", err, result)
	}
	if result.Written != 1 || len(result.Uploads) != 1 || result.Uploads[0].Sent != 1 {
		t.Errorf("result = %+v", result)
	}
	if fake.logins != 1 {
		t.Errorf("ログインした回数 = %d, want 1", fake.logins)
	}
	if fake.files["Shots/Phone_2026-01-10_09-00-00.webp"] != "image" {
		t.Error("スクリーンショットが届いていない")
	}

	if result, err = runSyncCommand(t, "--uploads", string(uploads)); err != nil {
		t.Fatalf("2回目: %v", err)
	}
	if result.Written != 0 || fake.paths["/api/upload_files"] != 1 || fake.paths["/api/add_timeis"] != 1 {
		t.Errorf("2回目で増えた: %+v, %v", result, fake.paths)
	}
}

func TestSyncErrorKinds(t *testing.T) {
	t.Run("ログインを断られた", func(t *testing.T) {
		fake := newFakeGkill(t)
		fake.loginErr = "ERR000002"
		setSyncEnv(t, fake.URL)
		result, err := runSyncCommand(t)
		if err == nil || result.OK || result.ErrorKind != syncErrorLogin || result.Error == "" {
			t.Errorf("result = %+v, err = %v", result, err)
		}
		if fake.logins != 1 {
			t.Errorf("ログインした回数 = %d, want 1", fake.logins)
		}
	})
	t.Run("つながらない", func(t *testing.T) {
		fake := newFakeGkill(t)
		setSyncEnv(t, fake.URL)
		fake.Close()
		if result, _ := runSyncCommand(t); result.ErrorKind != syncErrorConnect {
			t.Errorf("result = %+v", result)
		}
	})
	t.Run("設定が足りない", func(t *testing.T) {
		setSyncEnv(t, "http://127.0.0.1:1")
		t.Setenv(config.EnvGkillUser, "")
		if result, _ := runSyncCommand(t); result.ErrorKind != syncErrorConfig {
			t.Errorf("result = %+v", result)
		}
	})
	t.Run("保存先の rep が無い", func(t *testing.T) {
		fake := newFakeGkill(t)
		setSyncEnv(t, fake.URL)
		// Track は位置情報の rep なので、画像の保存先にはできない。
		result, _ := runSyncCommand(t, "--uploads", `[{"kind":"screenshot","dir":"none","rep":"Track"}]`)
		if result.ErrorKind != syncErrorPartial || !strings.Contains(result.Uploads[0].Error, "Track") {
			t.Errorf("result = %+v", result)
		}
	})
}

// 自己署名の証明書は、アプリの確認画面に出せるようフィンガープリントを返す。
func TestSyncCheckReportsUnverifiedCert(t *testing.T) {
	server := httptest.NewUnstartedServer(newFakeGkill(t).Config.Handler)
	server.Config.ErrorLog = log.New(io.Discard, "", 0) // 証明書を断ったときの記録を出さない
	server.StartTLS()
	t.Cleanup(server.Close)
	sum := sha256.Sum256(server.Certificate().Raw)
	want := hex.EncodeToString(sum[:])

	setSyncEnv(t, server.URL)
	for name, pin := range map[string]string{"保存していない": "", "別の証明書を保存している": strings.Repeat("0", 64)} {
		t.Setenv(config.EnvGkillCertSHA256, pin)
		if result, _ := runSyncCommand(t, "check"); result.ErrorKind != syncErrorCert || result.CertSHA256 != want {
			t.Errorf("%s: result = %+v", name, result)
		}
	}
	t.Setenv(config.EnvGkillCertSHA256, want)
	if result, err := runSyncCommand(t, "check"); err != nil || result.CertSHA256 != "" {
		t.Errorf("保存した証明書でつながらない: %+v, %v", result, err)
	}
}
