package localgkill

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newGkillStub(t *testing.T, handle func(path string, body map[string]any) (int, any)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{}
		if r.Method == http.MethodPost {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("本文を読めない: %v", err)
			}
		}
		status, response := handle(r.URL.Path, body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Errorf("応答を書けない: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestAdminLoginAndServerConfig(t *testing.T) {
	server := newGkillStub(t, func(path string, body map[string]any) (int, any) {
		switch path {
		case "/api/login":
			if body["user_id"] != "admin" || body["password_sha256"] != "abc" {
				t.Errorf("login = %v", body)
			}
			return 200, map[string]any{"session_id": "s1"}
		case "/api/get_server_configs":
			if body["session_id"] != "s1" {
				t.Errorf("session_id = %v", body["session_id"])
			}
			return 200, map[string]any{"server_configs": []any{
				map[string]any{"enable_this_device": false, "device": "Other"},
				map[string]any{"enable_this_device": true, "device": "TestServer",
					"accounts":     []any{map[string]any{"user_id": "testuser", "is_enable": true, "allow_passwordless_local_login": true}},
					"repositories": []any{map[string]any{"user_id": "testuser", "type": "timeis", "file": "TimeIs.db", "rep_name": "TimeIs"}}},
			}}
		}
		t.Errorf("unexpected %s", path)
		return 404, map[string]any{}
	})
	admin, err := LoginAdmin(context.Background(), Endpoint{BaseURL: server.URL}, "admin", "abc")
	if err != nil {
		t.Fatalf("LoginAdmin: %v", err)
	}
	sc, err := admin.ServerConfig(context.Background())
	if err != nil {
		t.Fatalf("ServerConfig: %v", err)
	}
	if sc.Device != "TestServer" || len(sc.Accounts) != 1 || !sc.Accounts[0].AllowPasswordlessLocalLogin || len(sc.Repositories) != 1 {
		t.Errorf("sc = %+v", sc)
	}
}

// gkill は 200 でも errors を入れることがある。ステータスで打ち切らずに本文を見る（autolog-gkill-api）。
func TestAdminReportsErrorsIn200(t *testing.T) {
	server := newGkillStub(t, func(path string, _ map[string]any) (int, any) {
		if path == "/api/login" {
			return 200, map[string]any{"session_id": "s1"}
		}
		return 200, map[string]any{"errors": []any{map[string]any{"error_code": "ERR000", "error_message": "利用者を作れません"}}}
	})
	admin, err := LoginAdmin(context.Background(), Endpoint{BaseURL: server.URL}, "admin", "abc")
	if err != nil {
		t.Fatalf("LoginAdmin: %v", err)
	}
	err = admin.AddUser(context.Background(), "testuser_auto_PC")
	if err == nil || !strings.Contains(err.Error(), "利用者を作れません") {
		t.Errorf("err = %v", err)
	}
}

func TestLoginAdminFailsWithoutSession(t *testing.T) {
	server := newGkillStub(t, func(string, map[string]any) (int, any) {
		return 401, map[string]any{"errors": []any{map[string]any{"error_code": "ERR001", "error_message": "パスワードが違います"}}}
	})
	_, err := LoginAdmin(context.Background(), Endpoint{BaseURL: server.URL}, "admin", "abc")
	if err == nil || !strings.Contains(err.Error(), "パスワードが違います") {
		t.Errorf("err = %v", err)
	}
}

// reset_password の応答は、欄の名前と違ってトークンそのもの。
func TestResetTokenReadsToken(t *testing.T) {
	server := newGkillStub(t, func(path string, body map[string]any) (int, any) {
		if path == "/api/login" {
			return 200, map[string]any{"session_id": "s1"}
		}
		if body["target_user_id"] != "testuser_auto_PC" {
			t.Errorf("target = %v", body["target_user_id"])
		}
		return 200, map[string]any{"password_reset_path_without_host": "token-1"}
	})
	admin, err := LoginAdmin(context.Background(), Endpoint{BaseURL: server.URL}, "admin", "abc")
	if err != nil {
		t.Fatal(err)
	}
	token, err := admin.ResetToken(context.Background(), "testuser_auto_PC")
	if err != nil || token != "token-1" {
		t.Errorf("token = %q, err = %v", token, err)
	}
}

func TestProbePicksAnsweringEndpoint(t *testing.T) {
	server := newGkillStub(t, func(string, map[string]any) (int, any) { return 200, map[string]any{} })
	got, err := Probe(context.Background(), []Endpoint{{BaseURL: "http://127.0.0.1:1"}, {BaseURL: server.URL}})
	if err != nil || got.BaseURL != server.URL {
		t.Errorf("got = %+v, err = %v", got, err)
	}
	if _, err := Probe(context.Background(), []Endpoint{{BaseURL: "http://127.0.0.1:1"}}); err == nil {
		t.Error("応答しないのに成功した")
	}
}
