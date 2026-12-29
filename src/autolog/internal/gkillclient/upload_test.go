package gkillclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// uploadServer は送られたファイルを覚えるテスト用の gkill。
type uploadServer struct {
	*httptest.Server
	logins   int
	uploads  []map[string]any
	header   string
	lengths  []int64
	respond  func(w http.ResponseWriter, r *http.Request, attempt int) bool
	attempts int
}

func newUploadServer(t *testing.T) *uploadServer {
	t.Helper()
	server := &uploadServer{}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			server.logins++
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
			return
		}
		server.attempts++
		server.header = r.Header.Get(sessionHeader)
		server.lengths = append(server.lengths, r.ContentLength)
		if server.respond != nil && server.respond(w, r, server.attempts) {
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("本文が JSON ではない: %v", err)
		}
		server.uploads = append(server.uploads, body)
		writeJSON(t, w, map[string]any{})
	}))
	t.Cleanup(server.Close)
	return server
}

// writeTemp はテスト用のファイルを作る。
func writeTemp(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUploadFileSendsContentAndTime(t *testing.T) {
	server := newUploadServer(t)
	client := newTestClient(t, server.Server)

	// 長さが3の倍数でないものと、読み込みの区切りをまたぐもの（どちらも合成データ）
	for _, content := range [][]byte{{}, []byte("a"), []byte("ab"), bytes.Repeat([]byte("0123456789"), 20_001)} {
		server.uploads, server.lengths = nil, nil
		path := writeTemp(t, "x.webp", content)
		if err := client.UploadFile(context.Background(), "AutoScreenshot_Laptop", "x.webp", path, fixedTime, ConflictRename); err != nil {
			t.Fatalf("UploadFile: %v", err)
		}
		got := server.uploads[0]
		file := got["files"].([]any)[0].(map[string]any)
		decoded, err := base64.StdEncoding.DecodeString(file["data_base64"].(string))
		if err != nil || !bytes.Equal(decoded, content) {
			t.Fatalf("中身が変わった（%d バイト, err=%v）", len(content), err)
		}
		if server.lengths[0] <= 0 {
			t.Errorf("Content-Length が無い: %d", server.lengths[0])
		}
		if file["file_name"] != "x.webp" || file["last_modified"] != "2026-07-26T12:00:00+09:00" {
			t.Errorf("file = %v / %v", file["file_name"], file["last_modified"])
		}
		if got["target_rep_name"] != "AutoScreenshot_Laptop" || got["conflict_behavior"] != "rename" ||
			got["create_app"] != AppName || got["create_device"] != "Laptop" {
			t.Errorf("本文の値が違う: %v", got["target_rep_name"])
		}
	}
	if server.header != "session-1" {
		t.Errorf("%s = %q", sessionHeader, server.header)
	}
	if server.logins != 1 {
		t.Errorf("ログインした回数 = %d, want 1", server.logins)
	}
}

// セッション切れのときは、本文を最初から作り直して1度だけ送り直す。
func TestUploadFileRetriesAfterSessionExpired(t *testing.T) {
	server := newUploadServer(t)
	server.respond = func(w http.ResponseWriter, r *http.Request, attempt int) bool {
		if attempt > 1 {
			return false
		}
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusUnauthorized)
		writeJSONBody(t, w, map[string]any{"errors": []map[string]any{{"error_code": codeAccountSessionExpired}}})
		return true
	}
	client := newTestClient(t, server.Server)
	path := writeTemp(t, "x.webp", []byte("content"))
	if err := client.UploadFile(context.Background(), "rep", "x.webp", path, fixedTime, ConflictRename); err != nil {
		t.Fatalf("UploadFile: %v", err)
	}
	if server.logins != 2 || len(server.uploads) != 1 {
		t.Errorf("logins = %d, uploads = %d", server.logins, len(server.uploads))
	}
}

func TestUploadFileReturnsAPIError(t *testing.T) {
	server := newUploadServer(t)
	server.respond = func(w http.ResponseWriter, r *http.Request, _ int) bool {
		// 本文を読み終える前に断られても、理由を受け取れること。
		w.WriteHeader(http.StatusNotFound)
		writeJSONBody(t, w, map[string]any{"errors": []map[string]any{{"error_code": codeNotFoundTargetIDFRep}}})
		return true
	}
	client := newTestClient(t, server.Server)
	path := writeTemp(t, "x.webp", []byte("content"))
	err := client.UploadFile(context.Background(), "rep", "x.webp", path, fixedTime, ConflictRename)
	if !IsRepNotFound(err) {
		t.Fatalf("err = %v, want rep が見つからないエラー", err)
	}
}

// 位置情報の API は末尾に = のある base64 を受け付けない。
func TestUploadGPXHasNoPadding(t *testing.T) {
	server := newUploadServer(t)
	client := newTestClient(t, server.Server)
	content := []byte("<gpx/>x")
	if err := client.UploadGPX(context.Background(), "GPSLogs_Laptop", "20260101.gpx", content, fixedTime, ConflictOverride); err != nil {
		t.Fatalf("UploadGPX: %v", err)
	}
	file := server.uploads[0]["gps_log_files"].([]any)[0].(map[string]any)
	encoded := file["data_base64"].(string)
	if strings.Contains(encoded, "=") {
		t.Errorf("= が付いている: %s", encoded)
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(encoded); err != nil || !bytes.Equal(decoded, content) {
		t.Errorf("中身が変わった: %v", err)
	}
}

func TestCompareFile(t *testing.T) {
	remote := map[string][]byte{"same.webp": []byte("content"), "other.webp": []byte("c0ntent"), "long.webp": []byte("content!")}
	server := newUploadServer(t)
	server.respond = func(w http.ResponseWriter, r *http.Request, _ int) bool {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || cookie.Value != "session-1" {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		name, ok := strings.CutPrefix(r.URL.Path, "/files/写真 #1/")
		content, found := remote[name]
		if !ok || !found {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		_, _ = w.Write(content)
		return true
	}
	client := newTestClient(t, server.Server)
	path := writeTemp(t, "local", []byte("content"))
	for name, want := range map[string]RemoteFile{
		"same.webp": RemoteSame, "other.webp": RemoteDifferent, "long.webp": RemoteDifferent, "none.webp": RemoteMissing,
	} {
		got, err := client.CompareFile(context.Background(), "写真 #1", name, path)
		if err != nil || got != want {
			t.Errorf("%s: got %v, %v, want %v", name, got, err, want)
		}
	}
}

// /files/ が 401 を返したら、ログインし直して確かめる。403 は「無い」とみなさない。
func TestCompareFileStatus(t *testing.T) {
	server := newUploadServer(t)
	status := http.StatusUnauthorized
	server.respond = func(w http.ResponseWriter, _ *http.Request, attempt int) bool {
		if attempt == 1 {
			w.WriteHeader(status)
		} else {
			w.WriteHeader(http.StatusForbidden)
		}
		return true
	}
	client := newTestClient(t, server.Server)
	path := writeTemp(t, "local", []byte("content"))
	_, err := client.CompareFile(context.Background(), "rep", "x.webp", path)
	if err == nil {
		t.Fatal("403 なのにエラーにならない")
	}
	if server.logins != 2 {
		t.Errorf("ログインした回数 = %d, want 2", server.logins)
	}
}

// tlsClient は自己署名証明書のサーバへつなぐ Client を作る。HTTPClient を渡さず、本物の接続の作り方を使う。
func tlsClient(t *testing.T, opts Options) *Client {
	t.Helper()
	opts.User, opts.PasswordSHA256 = "testuser", strings.Repeat("a", 64)
	client, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}

func newTLSLoginServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, map[string]any{"session_id": "session-1"})
	}))
	server.Config.ErrorLog = nil
	server.StartTLS()
	t.Cleanup(server.Close)
	sum := sha256.Sum256(server.Certificate().Raw)
	return server, hex.EncodeToString(sum[:])
}

func TestCertPinning(t *testing.T) {
	server, fingerprint := newTLSLoginServer(t)

	if err := tlsClient(t, Options{BaseURL: server.URL}).Login(context.Background()); err == nil {
		t.Error("フィンガープリントなしで自己署名の証明書を受け付けた")
	}

	upper := strings.ToUpper(fingerprint)
	var colons []string
	for i := 0; i < len(upper); i += 2 {
		colons = append(colons, upper[i:i+2])
	}
	for _, pin := range []string{fingerprint, strings.Join(colons, ":")} {
		if err := tlsClient(t, Options{BaseURL: server.URL, CertSHA256: pin}).Login(context.Background()); err != nil {
			t.Errorf("一致する証明書を断った: %v", err)
		}
	}

	err := tlsClient(t, Options{BaseURL: server.URL, CertSHA256: strings.Repeat("0", 64)}).Login(context.Background())
	var mismatch *CertMismatchError
	if !errors.As(err, &mismatch) || mismatch.Actual != fingerprint {
		t.Errorf("一致しない証明書の結果 = %v", err)
	}

	if _, err := New(Options{BaseURL: server.URL, User: "testuser", PasswordSHA256: "a", CertSHA256: "abc"}); err == nil {
		t.Error("読めないフィンガープリントを受け付けた")
	}
}

// 名前解決のできない名前でも、渡されたアドレスへつなぎ、Host は元の名前のまま送る。
func TestResolvedAddrs(t *testing.T) {
	var host string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host = r.Host
		writeJSON(t, w, map[string]any{"session_id": "session-1"})
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	address, port, err := net.SplitHostPort(base.Host)
	if err != nil {
		t.Fatal(err)
	}

	client := tlsClient(t, Options{BaseURL: "http://gkill.invalid:" + port, ResolvedAddrs: []string{address}})
	if err := client.Login(context.Background()); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if host != "gkill.invalid:"+port {
		t.Errorf("Host = %s", host)
	}
}
