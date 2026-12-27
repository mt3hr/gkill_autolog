package gkillclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// fixedTime はテストで使う固定時刻。
var fixedTime = time.Date(2026, 7, 26, 12, 0, 0, 0, time.FixedZone("JST", 9*60*60))

// newTestClient はテスト用サーバに向いた Client を作る。
func newTestClient(t *testing.T, server *httptest.Server) *Client {
	t.Helper()
	client, err := New(Options{
		BaseURL:        server.URL,
		User:           "user_auto_Laptop",
		PasswordSHA256: strings.Repeat("a", 64),
		Device:         rawlog.Device("Laptop"),
		HTTPClient:     server.Client(),
		Now:            func() time.Time { return fixedTime },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}

// writeJSON はテスト用サーバの応答を書く。
func writeJSON(t *testing.T, w http.ResponseWriter, body any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(body); err != nil {
		t.Fatalf("failed to encode response: %v", err)
	}
}

// writeJSONBody は WriteHeader を呼んだあとの w へ本文だけを書く。
// writeJSON はヘッダも書くので、ステータスを自分で決めるテストではこちらを使う。
func writeJSONBody(t *testing.T, w http.ResponseWriter, body any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(body); err != nil {
		t.Fatalf("failed to encode response: %v", err)
	}
}

func TestAddTimeIsSendsAppAndDevice(t *testing.T) {
	var got map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
		case "/api/add_timeis":
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Errorf("failed to decode request: %v", err)
			}
			writeJSON(t, w, map[string]any{})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(t, server)
	start := fixedTime.Add(-time.Hour)
	id, err := client.AddTimeIs(context.Background(), TimeIs{
		Title:     "gkill - Google Chrome",
		StartTime: start,
		EndTime:   fixedTime,
	})
	if err != nil {
		t.Fatalf("AddTimeIs: %v", err)
	}
	if id == "" {
		t.Fatal("AddTimeIs が ID を返さなかった")
	}

	if got["session_id"] != "session-1" {
		t.Errorf("session_id = %v, want session-1", got["session_id"])
	}

	timeis, ok := got["timeis"].(map[string]any)
	if !ok {
		t.Fatalf("timeis がオブジェクトではない: %#v", got["timeis"])
	}
	// MCP 経由では固定値になってしまっていた項目。ここが本改修の要点。
	if timeis["create_app"] != AppName {
		t.Errorf("create_app = %v, want %s", timeis["create_app"], AppName)
	}
	if timeis["create_device"] != "Laptop" {
		t.Errorf("create_device = %v, want Laptop", timeis["create_device"])
	}
	if timeis["update_device"] != "Laptop" {
		t.Errorf("update_device = %v, want Laptop", timeis["update_device"])
	}
	if timeis["create_user"] != "user_auto_Laptop" {
		t.Errorf("create_user = %v, want user_auto_Laptop", timeis["create_user"])
	}
	if timeis["id"] != id {
		t.Errorf("送信した id = %v, 返した id = %s", timeis["id"], id)
	}
	if timeis["data_type"] != "timeis" {
		t.Errorf("data_type = %v, want timeis", timeis["data_type"])
	}
	if timeis["end_time"] == nil {
		t.Error("end_time が null になっている")
	}
}

// 書き込み候補ごとに端末が違う場合、その端末名で書き込む。
func TestAddURLogUsesPerProposalDevice(t *testing.T) {
	var got map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
		case "/api/add_urlog":
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Errorf("failed to decode request: %v", err)
			}
			writeJSON(t, w, map[string]any{})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(t, server)
	if _, err := client.AddURLog(context.Background(), URLog{
		Device:      rawlog.Device("Phone"),
		URL:         "https://example.com/",
		Title:       "Example",
		RelatedTime: fixedTime,
	}); err != nil {
		t.Fatalf("AddURLog: %v", err)
	}

	urlog := got["urlog"].(map[string]any)
	if urlog["create_device"] != "Phone" {
		t.Errorf("create_device = %v, want Phone", urlog["create_device"])
	}
	// タイトルを空で送るとサーバが対象URLを取得しに行くため、必ず埋めて送る。
	if urlog["title"] != "Example" {
		t.Errorf("title = %v, want Example", urlog["title"])
	}
}

// gkill は異常時も HTTP 200 を返し、本文の errors に載せてくる。
func TestErrorsInBodyAreTreatedAsFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
		default:
			writeJSON(t, w, map[string]any{
				"errors": []map[string]string{
					{"error_code": "ERR000123", "error_message": "書き込みに失敗しました"},
				},
			})
		}
	}))
	defer server.Close()

	client := newTestClient(t, server)
	_, err := client.AddKmemo(context.Background(), Kmemo{
		Content:     "通知本文",
		RelatedTime: fixedTime,
	})
	if err == nil {
		t.Fatal("errors があるのにエラーにならなかった")
	}

	apiError, ok := err.(*APIError)
	if !ok {
		t.Fatalf("APIError ではない: %T (%v)", err, err)
	}
	if len(apiError.Errors) != 1 || apiError.Errors[0].ErrorCode != "ERR000123" {
		t.Errorf("エラー内容が違う: %#v", apiError.Errors)
	}
	if !strings.Contains(err.Error(), "ERR000123") {
		t.Errorf("エラーメッセージにコードが含まれない: %v", err)
	}
}

// セッション切れは1度だけログインし直して再試行する。
func TestSessionExpiryRetriesOnce(t *testing.T) {
	var logins, attempts int

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			logins++
			writeJSON(t, w, map[string]any{"session_id": "session-2"})
		case "/api/add_kmemo":
			attempts++
			if attempts == 1 {
				writeJSON(t, w, map[string]any{
					"errors": []map[string]string{
						{"error_code": codeAccountSessionNotFound, "error_message": "セッションがありません"},
					},
				})
				return
			}
			writeJSON(t, w, map[string]any{})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(t, server)
	if _, err := client.AddKmemo(context.Background(), Kmemo{
		Content:     "通知本文",
		RelatedTime: fixedTime,
	}); err != nil {
		t.Fatalf("AddKmemo: %v", err)
	}

	if attempts != 2 {
		t.Errorf("add_kmemo の呼び出し回数 = %d, want 2", attempts)
	}
	if logins != 2 {
		t.Errorf("login の回数 = %d, want 2 (初回 + 再取得)", logins)
	}
}

// gkill は 2026-08 から異常時に 4xx/5xx を返す(ADR-0045)。
// エラーの中身は今までどおり本文の errors にしか入っていないので、
// **ステータスで打ち切ると再ログインできなくなる**。ここが失敗したら、
// その端末の取り込みが丸ごと止まる。
func TestSessionExpiryRetriesOnceWithHTTP401(t *testing.T) {
	var logins, attempts int

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			logins++
			writeJSON(t, w, map[string]any{"session_id": "session-2"})
		case "/api/add_kmemo":
			attempts++
			if attempts == 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				writeJSONBody(t, w, map[string]any{
					"errors": []map[string]string{
						{"error_code": codeAccountSessionExpired, "error_message": "セッションの期限が切れています"},
					},
				})
				return
			}
			writeJSON(t, w, map[string]any{})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(t, server)
	if _, err := client.AddKmemo(context.Background(), Kmemo{
		Content:     "通知本文",
		RelatedTime: fixedTime,
	}); err != nil {
		t.Fatalf("AddKmemo: %v", err)
	}

	if attempts != 2 {
		t.Errorf("add_kmemo の呼び出し回数 = %d, want 2", attempts)
	}
	if logins != 2 {
		t.Errorf("login の回数 = %d, want 2 (初回 + 再取得)", logins)
	}
}

// 回数制限(429)でも「15分待ってください」の案内が出ること。
//
// ここが働かないと、端末ごとに順にログインするスクリプトが
// **制限に当たったままログインを続けて回数制限を使い切る**。
func TestRateLimitErrorExplainsWaitWithHTTP429(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		writeJSONBody(t, w, map[string]any{
			"errors": []map[string]string{
				{"error_code": codeLoginRateLimit, "error_message": "回数制限です"},
			},
		})
	}))
	defer server.Close()

	client := newTestClient(t, server)
	_, err := client.AddKmemo(context.Background(), Kmemo{
		Content:     "本文",
		RelatedTime: fixedTime,
	})
	if err == nil {
		t.Fatal("回数制限はエラーになるべき")
	}
	if !strings.Contains(err.Error(), "15 分") {
		t.Errorf("回数制限の案内が出ていない: %v", err)
	}
}

// 非200でも本文の errors が読めること(業務エラーの一般形)。
func TestNon200WithErrorsIsAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		writeJSONBody(t, w, map[string]any{
			"errors": []map[string]string{
				{"error_code": "ERR000123", "error_message": "書き込みに失敗しました"},
			},
		})
	}))
	defer server.Close()

	client := newTestClient(t, server)
	_, err := client.AddKmemo(context.Background(), Kmemo{
		Content:     "本文",
		RelatedTime: fixedTime,
	})
	if err == nil {
		t.Fatal("409 はエラーになるべき")
	}
	var apiError *APIError
	if !errors.As(err, &apiError) {
		t.Fatalf("*APIError で返るべき(ステータスで打ち切っていないか確認): %v", err)
	}
	if len(apiError.Errors) != 1 || apiError.Errors[0].ErrorCode != "ERR000123" {
		t.Errorf("error_code が読めていない: %+v", apiError.Errors)
	}
}

// 認証と無関係なエラーでは再試行しない。無駄な書き込みを増やさないため。
func TestNonAuthErrorDoesNotRetry(t *testing.T) {
	var attempts int

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
		case "/api/add_kmemo":
			attempts++
			writeJSON(t, w, map[string]any{
				"errors": []map[string]string{
					{"error_code": "ERR000123", "error_message": "失敗"},
				},
			})
		}
	}))
	defer server.Close()

	client := newTestClient(t, server)
	if _, err := client.AddKmemo(context.Background(), Kmemo{
		Content:     "通知本文",
		RelatedTime: fixedTime,
	}); err == nil {
		t.Fatal("エラーにならなかった")
	}
	if attempts != 1 {
		t.Errorf("add_kmemo の呼び出し回数 = %d, want 1", attempts)
	}
}

// HTTPS のサーバへ HTTP で繋いだ場合など、JSON ではない応答の原因が分かること。
func TestNonJSONResponseReportsBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		if _, err := w.Write([]byte("Client sent an HTTP request to an HTTPS server.")); err != nil {
			t.Errorf("failed to write response: %v", err)
		}
	}))
	defer server.Close()

	client := newTestClient(t, server)
	err := client.Login(context.Background())
	if err == nil {
		t.Fatal("エラーにならなかった")
	}
	if !strings.Contains(err.Error(), "HTTPS server") {
		t.Errorf("本文が含まれない: %v", err)
	}
}

func TestLoginFailureIsReported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, map[string]any{
			"errors": []map[string]string{
				{"error_code": "ERR000002", "error_message": "アカウントが見つかりません"},
			},
		})
	}))
	defer server.Close()

	client := newTestClient(t, server)
	if err := client.Login(context.Background()); err == nil {
		t.Fatal("ログイン失敗がエラーにならなかった")
	}
}

// ログインに失敗したら、その後は何度呼ばれてもログインを試みないこと。
//
// 書き込み候補ごとに再ログインすると、ログイン試行の回数制限
// (IP ごとに 15 分で 10 回) をさらに使い切って復帰を遅らせる。
func TestLoginFailureIsNotRetried(t *testing.T) {
	var logins int

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			logins++
			writeJSON(t, w, map[string]any{
				"errors": []map[string]string{
					{"error_code": codeLoginRateLimit, "error_message": "ログイン試行回数の上限を超えました"},
				},
			})
			return
		}
		t.Errorf("ログインできていないのに %s を呼んだ", r.URL.Path)
	}))
	defer server.Close()

	client := newTestClient(t, server)

	// 100 件の書き込み候補を書こうとしたのと同じことをする。
	for range 100 {
		if _, err := client.AddKmemo(context.Background(), Kmemo{
			Content: "通知本文", RelatedTime: fixedTime,
		}); err == nil {
			t.Fatal("エラーにならなかった")
		}
	}

	if logins != 1 {
		t.Errorf("ログインの回数 = %d, want 1 (一度失敗したら試さない)", logins)
	}
}

// 回数制限のときは、待てば直ることが分かる案内を出すこと。
func TestRateLimitErrorExplainsWait(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, map[string]any{
			"errors": []map[string]string{
				{"error_code": codeLoginRateLimit, "error_message": "ログイン試行回数の上限を超えました"},
			},
		})
	}))
	defer server.Close()

	client := newTestClient(t, server)
	err := client.Login(context.Background())
	if err == nil {
		t.Fatal("エラーにならなかった")
	}
	if !strings.Contains(err.Error(), "15 分") {
		t.Errorf("待てば直ることが伝わらない: %v", err)
	}
}

func TestNewRequiresCredentials(t *testing.T) {
	cases := map[string]Options{
		"BaseURL が空": {User: "u", PasswordSHA256: "p"},
		"User が空":    {BaseURL: "http://127.0.0.1:9999", PasswordSHA256: "p"},
		"パスワードが空":    {BaseURL: "http://127.0.0.1:9999", User: "u"},
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := New(opts); err == nil {
				t.Error("エラーにならなかった")
			}
		})
	}
}

func TestAddTimeIsRejectsMissingInterval(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("検証前に API を呼んではいけない")
		writeJSON(t, w, map[string]any{})
	}))
	defer server.Close()

	client := newTestClient(t, server)
	if _, err := client.AddTimeIs(context.Background(), TimeIs{Title: "t", StartTime: fixedTime}); err == nil {
		t.Error("終了時刻が無いのにエラーにならなかった")
	}
}

// slowURLogServer は、ページの取得を省く指定が無い add_urlog にだけ、テストが終わるまで応答しないサーバ。
//
// gkill と同じく、同じ ID の URLog が既にあれば ERR000059（409）で断る。
type slowURLogServer struct {
	*httptest.Server

	// arrived は add_urlog が届くたびに1つ入る。
	arrived chan struct{}

	mu sync.Mutex
	// requests は届いた add_urlog の本文。
	requests []map[string]any
	// saved は ID ごとの保存した回数。
	saved map[string]int
}

// newSlowURLogServer は slowURLogServer を作る。
// saveSlowRequest が true なら、応答しなかった要求も保存する（時間切れの後で書き込まれた場合）。
func newSlowURLogServer(t *testing.T, saveSlowRequest bool) *slowURLogServer {
	t.Helper()
	s := &slowURLogServer{arrived: make(chan struct{}, 10), saved: map[string]int{}}
	release := make(chan struct{})

	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("failed to decode request: %v", err)
			return
		}
		id := body["urlog"].(map[string]any)["id"].(string)
		slow := body["skip_fetch_metadata"] != true || body["skip_fetch_favicon"] != true

		s.mu.Lock()
		s.requests = append(s.requests, body)
		exists := s.saved[id] > 0
		if !exists && (!slow || saveSlowRequest) {
			s.saved[id]++
		}
		s.mu.Unlock()
		s.arrived <- struct{}{}

		if exists {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			writeJSONBody(t, w, map[string]any{
				"errors": []map[string]string{
					{"error_code": codeAlreadyExistURLog, "error_message": "URLogの追加に失敗しました"},
				},
			})
			return
		}
		if slow {
			<-release
			return
		}
		writeJSON(t, w, map[string]any{})
	}))
	// Cleanup は後に登録したものから実行される。応答待ちの要求を終わらせてからサーバを閉じる。
	t.Cleanup(s.Server.Close)
	t.Cleanup(func() { close(release) })
	return s
}

// newShortTimeoutClient は HTTP の待ち時間を1秒にした Client を作る。
func newShortTimeoutClient(t *testing.T, server *httptest.Server) *Client {
	t.Helper()
	client := newTestClient(t, server)
	client.http.Timeout = time.Second
	return client
}

func slowURLog() URLog {
	return URLog{
		ID:          "urlog-1",
		URL:         "https://example.com/slow",
		Title:       "Example",
		RelatedTime: fixedTime,
	}
}

// 相手のサイトが遅くて時間切れになったら、取得を省いて同じ ID で1回だけ送り直す。
//
// 失敗のままにすると、次の取り込みがその手前から読み直し、同じ URL でまた時間切れになる。
// 時間切れにした要求が後から書き込まれていても、記録は1件のままにする。
func TestAddURLogRetriesWithoutFetchOnTimeout(t *testing.T) {
	tests := []struct {
		name            string
		saveSlowRequest bool
	}{
		{name: "最初の要求は書き込まれなかった", saveSlowRequest: false},
		{name: "最初の要求が後から書き込まれていた", saveSlowRequest: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newSlowURLogServer(t, tt.saveSlowRequest)
			client := newShortTimeoutClient(t, server.Server)

			id, err := client.AddURLog(context.Background(), slowURLog())
			if err != nil {
				t.Fatalf("AddURLog: %v", err)
			}
			if id != "urlog-1" {
				t.Errorf("id = %q, want urlog-1", id)
			}

			server.mu.Lock()
			defer server.mu.Unlock()
			if len(server.requests) != 2 {
				t.Fatalf("add_urlog の呼び出し回数 = %d, want 2", len(server.requests))
			}
			// 1回目は今までどおり、説明とサムネイルを gkill に取ってもらう。
			for _, key := range []string{"skip_fetch_metadata", "skip_fetch_favicon"} {
				if _, ok := server.requests[0][key]; ok {
					t.Errorf("1回目に %s が付いている", key)
				}
				if server.requests[1][key] != true {
					t.Errorf("2回目の %s = %v, want true", key, server.requests[1][key])
				}
			}
			if len(server.saved) != 1 || server.saved["urlog-1"] != 1 {
				t.Errorf("保存した記録 = %v, want urlog-1 が1回だけ", server.saved)
			}
		})
	}
}

// 前回の取り込みで時間切れにした要求が後から書き込まれていると、次の取り込みは1回目から
// 「同じ ID がある」と断られる。これを失敗にすると、取り込みの開始位置が進まない。
func TestAddURLogTreatsExistingIDAsWritten(t *testing.T) {
	server := newSlowURLogServer(t, false)
	server.saved["urlog-1"] = 1
	client := newTestClient(t, server.Server)

	id, err := client.AddURLog(context.Background(), slowURLog())
	if err != nil {
		t.Fatalf("AddURLog: %v", err)
	}
	if id != "urlog-1" {
		t.Errorf("id = %q, want urlog-1", id)
	}

	server.mu.Lock()
	defer server.mu.Unlock()
	if len(server.requests) != 1 {
		t.Errorf("add_urlog の呼び出し回数 = %d, want 1", len(server.requests))
	}
}

// 送り直しても時間切れなら失敗として返す。何度も送り直さない。
func TestAddURLogRetriesOnlyOnce(t *testing.T) {
	var attempts atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
			return
		}
		attempts.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		<-release
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	client := newShortTimeoutClient(t, server)
	if _, err := client.AddURLog(context.Background(), slowURLog()); err == nil {
		t.Fatal("2回とも時間切れなのにエラーにならなかった")
	}
	if got := attempts.Load(); got != 2 {
		t.Errorf("add_urlog の呼び出し回数 = %d, want 2", got)
	}
}

// 呼び出し元が取り消したとき・呼び出し元の期限が来たときは送り直さない。
func TestAddURLogDoesNotRetryWhenCallerStops(t *testing.T) {
	tests := []struct {
		name    string
		context func(server *slowURLogServer) (context.Context, context.CancelFunc)
	}{
		{name: "取り消し", context: func(server *slowURLogServer) (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				<-server.arrived
				cancel()
			}()
			return ctx, cancel
		}},
		{name: "期限", context: func(*slowURLogServer) (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), time.Second)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newSlowURLogServer(t, false)
			client := newTestClient(t, server.Server)
			if err := client.Login(context.Background()); err != nil {
				t.Fatalf("Login: %v", err)
			}

			ctx, cancel := tt.context(server)
			defer cancel()
			if _, err := client.AddURLog(ctx, slowURLog()); err == nil {
				t.Fatal("呼び出し元が止めたのにエラーにならなかった")
			}

			server.mu.Lock()
			defer server.mu.Unlock()
			if len(server.requests) != 1 {
				t.Errorf("add_urlog の呼び出し回数 = %d, want 1", len(server.requests))
			}
		})
	}
}

// 同じ ID が既にあると断られたら、どの種別でも書き込み済みとして扱うこと。
//
// 書き込めたのに応答を受け取れなかった記録は、次の取り込みで同じ ID のまま送られ、gkill が断る。
// 失敗にすると、取り込みの開始位置がその手前へ戻され続ける。
// 別の種別のコードは「既にある」ではないので、エラーのまま返す。
func TestAddTreatsExistingIDAsWritten(t *testing.T) {
	kinds := []struct {
		name string
		code string
		add  func(*Client) (string, error)
	}{
		{name: "TimeIs", code: "ERR000061", add: func(c *Client) (string, error) {
			return c.AddTimeIs(context.Background(), TimeIs{
				ID: "id-1", Title: "Chrome", StartTime: fixedTime.Add(-time.Hour), EndTime: fixedTime,
			})
		}},
		{name: "URLog", code: "ERR000059", add: func(c *Client) (string, error) {
			return c.AddURLog(context.Background(), URLog{
				ID: "id-1", URL: "https://example.com/", Title: "Example", RelatedTime: fixedTime,
			})
		}},
		{name: "Kmemo", code: "ERR000058", add: func(c *Client) (string, error) {
			return c.AddKmemo(context.Background(), Kmemo{
				ID: "id-1", Content: "通知本文", RelatedTime: fixedTime,
			})
		}},
		{name: "Tag", code: "ERR000056", add: func(c *Client) (string, error) {
			return c.AddTag(context.Background(), Tag{
				ID: "id-1", TargetID: "kyou-1", Tag: "TagA", RelatedTime: fixedTime,
			})
		}},
	}

	for _, kind := range kinds {
		for _, other := range kinds {
			t.Run(kind.name+"に"+other.code, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/api/login" {
						writeJSON(t, w, map[string]any{"session_id": "session-1"})
						return
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusConflict)
					writeJSONBody(t, w, map[string]any{
						"errors": []map[string]string{{"error_code": other.code, "error_message": "追加に失敗しました"}},
					})
				}))
				defer server.Close()

				id, err := kind.add(newTestClient(t, server))
				if other.code != kind.code {
					if err == nil {
						t.Fatal("別の種別のコードなのにエラーにならなかった")
					}
					return
				}
				if err != nil {
					t.Fatalf("書き込み済みとして扱われなかった: %v", err)
				}
				if id != "id-1" {
					t.Errorf("id = %q, want id-1", id)
				}
			})
		}
	}
}
