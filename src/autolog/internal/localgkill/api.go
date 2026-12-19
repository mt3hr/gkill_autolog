package localgkill

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// apiTimeout は1回の API の上限。add_user は利用者のファイルを作るので少し長めにする。
const apiTimeout = 60 * time.Second

// localeName は gkill のメッセージ（error_message）の言語。autolog の利用者に見える文言の言語にそろえる。
func localeName() string {
	return i18n.Language()
}

// Endpoint は gkill の待ち受け。
type Endpoint struct {
	BaseURL  string
	Insecure bool
}

// Account は gkill の利用者（get_server_configs の accounts）。
type Account struct {
	UserID                      string  `json:"user_id"`
	IsAdmin                     bool    `json:"is_admin"`
	IsEnable                    bool    `json:"is_enable"`
	PasswordResetToken          *string `json:"password_reset_token"`
	AllowPasswordlessLocalLogin bool    `json:"allow_passwordless_local_login"`
}

// Repository は gkill の rep（user_config.Repository と同じ形）。
//
// rep の名前（rep_name）は gkill がファイル名から付ける（拡張子を除いた部分）。送っても保存されない。
// rep の名前を決めたいときはファイルの名前を決める。
type Repository struct {
	ID                        string `json:"id"`
	UserID                    string `json:"user_id"`
	Device                    string `json:"device"`
	Type                      string `json:"type"`
	File                      string `json:"file"`
	UseToWrite                bool   `json:"use_to_write"`
	IsExecuteIDFWhenReload    bool   `json:"is_execute_idf_when_reload"`
	IsWatchTargetForUpdateRep bool   `json:"is_watch_target_for_update_rep"`
	IsEnable                  bool   `json:"is_enable"`
	RepName                   string `json:"rep_name"`
}

// ServerConfig は、この PC の gkill の設定（get_server_configs のうち enable_this_device のもの）。
type ServerConfig struct {
	EnableThisDevice bool          `json:"enable_this_device"`
	Device           string        `json:"device"`
	Accounts         []*Account    `json:"accounts"`
	Repositories     []*Repository `json:"repositories"`
}

// Admin は管理者で入った gkill。
type Admin struct {
	baseURL   string
	http      *http.Client
	sessionID string
}

// NewHTTPClient は gkill へつなぐ HTTP クライアント。insecure なら自己署名の証明書を受け入れる。
func NewHTTPClient(insecure bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &http.Client{Timeout: apiTimeout, Transport: transport}
}

// Probe は候補のうち応答した最初の待ち受けを返す。
//
// ログインの回数制限（IP ごとに15分で10回）を使わないよう、/api/login ではなくトップページを取る。
func Probe(ctx context.Context, candidates []Endpoint) (Endpoint, error) {
	var errs []error
	for _, candidate := range candidates {
		if candidate.BaseURL == "" {
			continue
		}
		client := NewHTTPClient(candidate.Insecure)
		client.Timeout = 5 * time.Second
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(candidate.BaseURL, "/")+"/", nil)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode < 500 {
			return candidate, nil
		}
		errs = append(errs, fmt.Errorf("%s: HTTP %d", candidate.BaseURL, resp.StatusCode))
	}
	return Endpoint{}, i18n.Error("LOCAL_GKILL_NO_RESPONSE", "err", errors.Join(errs...))
}

// LoginAdmin は管理者 user として入る。passwordSHA256 はパスワードの sha256 の16進。
// ログインは IP ごとに15分で10回の枠を使うので、1回の setup で1度だけ呼ぶ。
func LoginAdmin(ctx context.Context, endpoint Endpoint, user string, passwordSHA256 string) (*Admin, error) {
	a := &Admin{baseURL: strings.TrimRight(endpoint.BaseURL, "/"), http: NewHTTPClient(endpoint.Insecure)}
	var response struct {
		SessionID string `json:"session_id"`
	}
	if err := a.post(ctx, "/api/login", map[string]any{
		"user_id":         user,
		"password_sha256": passwordSHA256,
		"locale_name":     localeName(),
	}, &response); err != nil {
		return nil, i18n.Error("LOCAL_ADMIN_LOGIN_FAILED", "user", user, "err", err)
	}
	if response.SessionID == "" {
		return nil, i18n.Error("LOCAL_ADMIN_LOGIN_NO_SESSION", "user", user)
	}
	a.sessionID = response.SessionID
	return a, nil
}

// SetNewPassword はトークン token で利用者 user のパスワードを決める。ログインは要らない（gkill の初回設定の画面と同じ）。
func SetNewPassword(ctx context.Context, endpoint Endpoint, user string, token string, passwordSHA256 string) error {
	a := &Admin{baseURL: strings.TrimRight(endpoint.BaseURL, "/"), http: NewHTTPClient(endpoint.Insecure)}
	return a.SetNewPassword(ctx, user, token, passwordSHA256)
}

// ServerConfig はこの PC の gkill の設定を返す。利用者と、全利用者の rep が入っている。
func (a *Admin) ServerConfig(ctx context.Context) (*ServerConfig, error) {
	var response struct {
		ServerConfigs []*ServerConfig `json:"server_configs"`
	}
	if err := a.post(ctx, "/api/get_server_configs", map[string]any{
		"session_id":  a.sessionID,
		"locale_name": localeName(),
	}, &response); err != nil {
		return nil, err
	}
	for _, sc := range response.ServerConfigs {
		if sc != nil && sc.EnableThisDevice {
			return sc, nil
		}
	}
	return nil, i18n.Error("LOCAL_NO_THIS_DEVICE_CONFIG")
}

// AddUser は一般の利用者 user を作る。gkill がデフォルトの rep とファイルも作る（do_initialize）。
// 作った利用者はパスワードが決まっていない（トークン待ち）ので、続けて SetNewPassword で決める。
func (a *Admin) AddUser(ctx context.Context, user string) error {
	return a.post(ctx, "/api/add_user", map[string]any{
		"session_id":    a.sessionID,
		"account_info":  map[string]any{"user_id": user, "is_admin": false, "is_enable": true},
		"do_initialize": true,
		"locale_name":   localeName(),
	}, nil)
}

// ResetToken は利用者 user のパスワードを無効にし、再設定するためのトークンを返す。
func (a *Admin) ResetToken(ctx context.Context, user string) (string, error) {
	var response struct {
		// gkill はこの欄にトークンそのものを入れる（名前と違ってパスではない）。
		Token string `json:"password_reset_path_without_host"`
	}
	if err := a.post(ctx, "/api/reset_password", map[string]any{
		"session_id":     a.sessionID,
		"target_user_id": user,
		"locale_name":    localeName(),
	}, &response); err != nil {
		return "", err
	}
	if response.Token == "" {
		return "", i18n.Error("LOCAL_RESET_TOKEN_NOT_RETURNED", "user", user)
	}
	return response.Token, nil
}

// SetNewPassword はトークン token で利用者 user のパスワードを決める。
func (a *Admin) SetNewPassword(ctx context.Context, user string, token string, passwordSHA256 string) error {
	return a.post(ctx, "/api/set_new_password", map[string]any{
		"user_id":             user,
		"reset_token":         token,
		"new_password_sha256": passwordSHA256,
		"locale_name":         localeName(),
	}, nil)
}

// UpdateUserReps は利用者 user の rep を reps で**全件置き換える**。
// 足すときは、今の rep を ServerConfig で読んでから、それに足したものを渡す（autolog-gkill-api）。
func (a *Admin) UpdateUserReps(ctx context.Context, user string, reps []*Repository) error {
	return a.post(ctx, "/api/update_user_reps", map[string]any{
		"session_id":     a.sessionID,
		"target_user_id": user,
		"updated_reps":   reps,
		"locale_name":    localeName(),
	}, nil)
}

// Logout は管理者のセッションを閉じる。失敗しても期限で消えるので、エラーは返さない。
func (a *Admin) Logout(ctx context.Context) {
	if a == nil || a.sessionID == "" {
		return
	}
	_ = a.post(ctx, "/api/logout", map[string]any{"session_id": a.sessionID, "locale_name": localeName()}, nil)
	a.sessionID = ""
}

// gkillErrors は gkill の応答の errors。
type gkillErrors struct {
	Errors []struct {
		ErrorCode    string `json:"error_code"`
		ErrorMessage string `json:"error_message"`
	} `json:"errors"`
}

// post は API を呼ぶ。ステータスで打ち切らず、必ず本文の errors を見る
// （gkill は 200 でも errors を入れることがあり、4xx/5xx の理由も本文にしか無い。autolog-gkill-api）。
func (a *Admin) post(ctx context.Context, path string, body any, response any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return i18n.Error("LOCAL_RESPONSE_READ_FAILED", "path", path, "err", err)
	}
	var errs gkillErrors
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &errs); err != nil {
			return i18n.Error("LOCAL_RESPONSE_PARSE_FAILED", "path", path, "status", resp.StatusCode, "err", err)
		}
	}
	if len(errs.Errors) > 0 {
		var messages []string
		for _, e := range errs.Errors {
			messages = append(messages, strings.TrimSpace(e.ErrorMessage+" ("+e.ErrorCode+")"))
		}
		return fmt.Errorf("%s: %s", path, strings.Join(messages, " / "))
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	if response != nil {
		if err := json.Unmarshal(raw, response); err != nil {
			return i18n.Error("LOCAL_RESPONSE_READ_FAILED", "path", path, "err", err)
		}
	}
	return nil
}
