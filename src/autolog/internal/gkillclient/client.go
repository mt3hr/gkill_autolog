// Package gkillclient は gkill の HTTP API を直接呼ぶ。
//
// 以前は gkill Write MCP サーバ (Node) を子プロセスで起動して stdio JSON-RPC で
// 話していたが、Android では Node を動かせないため純 Go の HTTP クライアントへ置き換えた。
//
// MCP との違いで重要なのは、エンティティを丸ごと送れることによって
// CreateApp / CreateDevice を自分で決められる点。
// MCP はこれらを gkill_mcp_write / mcp に固定していたため、
// 実際にどの端末で記録されたのかが Kyou に残らず、やむなくタグで代替していた。
package gkillclient

// 編集前に読む: .claude/skills/autolog-gkill-api/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// AppName は書き込んだ Kyou の create_app / update_app に入る値。
const AppName = "gkill_autolog"

// 認証に関わるエラーコード。gkill の api/message/error_codes.go に対応する。
// これらが返ったときだけセッションを取り直す。
const (
	codeAccountNotFound        = "ERR000002"
	codeAccountSessionNotFound = "ERR000013"
	codeAccountDisabled        = "ERR000238"
	codeAccountSessionExpired  = "ERR000373"
	// codeLoginRateLimit はログイン試行の回数制限。
	// gkill は IP ごとに 15 分で 10 回までしか受け付けない
	// (gkill_server_api_rate_limit.go の limit/window)。
	codeLoginRateLimit = "ERR000374"
)

// 同じ ID の記録が既にあるときに、追加の API が返すエラー（409）。
// gkill は上書きせずに断るので、記録は最初に書かれた1件のまま残る
// (gkill の usecase/timeis.go・urlog.go・kmemo.go・tag.go)。
const (
	codeAlreadyExistTag    = "ERR000056"
	codeAlreadyExistKmemo  = "ERR000058"
	codeAlreadyExistURLog  = "ERR000059"
	codeAlreadyExistTimeIs = "ERR000061"
)

// codeNotFoundTargetIDFRep は、ファイルの送り先に指定した rep が見つからないこと。
const codeNotFoundTargetIDFRep = "ERR000151"

// errorBodyLimit はエラー時に読み取るレスポンス本文の上限。
//
// HTTPS のサーバへ HTTP で繋いだときのように、JSON ではない応答が返ることがある。
// 原因が分かる程度には見せたいが、丸ごとログへ出したくはない。
const errorBodyLimit = 512

// Options は Client の設定。
type Options struct {
	// BaseURL は gkill サーバのアドレス。末尾のスラッシュは無くてよい。
	BaseURL string
	// User と PasswordSHA256 はログインに使う。パスワードは sha256 の16進表記。
	User           string
	PasswordSHA256 string
	// Device は書き込む Kyou の create_device に入るデフォルト値。
	// 各 Add の入力で個別に指定されていればそちらが優先される。
	Device rawlog.Device
	// Locale は API へ渡すロケール（gkill が返す error_message の言語）。空なら ja。
	// 取り込みは設定の言語を渡す（connect.ClientOptions）。
	Locale string
	// Insecure は TLS 証明書の検証を省くかどうか。
	// gkill を自己署名証明書の HTTPS で動かしている場合に要る。
	Insecure bool
	// CertSHA256 はサーバ証明書のフィンガープリント（SHA-256 の16進）。
	// 通常の検証に通らない証明書を、これと完全に一致するときだけ受け付ける。空なら通常の検証だけ。
	CertSHA256 string
	// ResolvedAddrs は BaseURL のホスト名を解決済みのアドレス。
	// Android ではこのプロセスから名前解決ができないので、アプリが解決したものを渡す。空なら自分で解決する。
	ResolvedAddrs []string
	// HTTPClient を指定するとそれを使う。テストで差し替える。
	HTTPClient *http.Client
	// Now は現在時刻。テストで差し替える。
	Now func() time.Time
}

// Client は gkill の HTTP API クライアント。
//
// 並行利用は想定していない。取り込みは1件ずつ順に行う。
type Client struct {
	baseURL  string
	user     string
	password string
	device   rawlog.Device
	locale   string
	http     *http.Client
	now      func() time.Time

	sessionID string
	// loginErr は直近のログイン失敗。
	//
	// 一度失敗したらこの実行中は再試行しない。書き込み候補ごとに再ログインすると、
	// ログイン試行の回数制限 (IP ごとに 15 分で 10 回) をさらに使い切り、
	// 復帰を遅らせるだけになる。書けなかった分は書き込み履歴へ記録されないので、
	// 次回の取り込みでやり直される。
	loginErr error
}

// New は Client を作る。この時点ではログインしない。
func New(opts Options) (*Client, error) {
	if strings.TrimSpace(opts.BaseURL) == "" {
		return nil, i18n.Error("GKILL_BASE_URL_MISSING")
	}
	if strings.TrimSpace(opts.User) == "" {
		return nil, i18n.Error("GKILL_USER_MISSING")
	}
	if strings.TrimSpace(opts.PasswordSHA256) == "" {
		return nil, i18n.Error("GKILL_PASSWORD_MISSING")
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		transport, err := newTransport(opts)
		if err != nil {
			return nil, err
		}
		httpClient = &http.Client{Timeout: time.Minute, Transport: transport}
	}

	locale := opts.Locale
	if locale == "" {
		locale = "ja"
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	return &Client{
		baseURL:  strings.TrimRight(opts.BaseURL, "/"),
		user:     opts.User,
		password: opts.PasswordSHA256,
		device:   opts.Device,
		locale:   locale,
		http:     httpClient,
		now:      now,
	}, nil
}

// User はログインに使うユーザー名を返す。ログの表示に使う。
func (c *Client) User() string { return c.user }

// GkillError は API が返すエラー1件。
type GkillError struct {
	ErrorCode    string `json:"error_code"`
	ErrorMessage string `json:"error_message"`
}

// APIError は API が errors を返したことを表す。
//
// gkill は異常時に 4xx/5xx を返すが、**エラーの中身は本文の errors にしか入っていない**。
// ステータスコードだけを見ていると error_code が読めず、セッション切れなのか
// 権限不足なのか判別できない。逆に HTTP 200 でも errors に中身が入ることがあるので、
// post() は先に本文をデコードしてから両方を見る。
type APIError struct {
	Path   string
	Errors []GkillError
}

func (e *APIError) Error() string {
	parts := make([]string, 0, len(e.Errors))
	for _, gkillError := range e.Errors {
		parts = append(parts, fmt.Sprintf("%s: %s", gkillError.ErrorCode, gkillError.ErrorMessage))
	}
	return i18n.M("GKILL_API_FAILED", "path", e.Path, "errors", strings.Join(parts, "; "))
}

// isAuthError はセッションを取り直せば直る可能性があるかを返す。
func (e *APIError) isAuthError() bool {
	for _, gkillError := range e.Errors {
		switch gkillError.ErrorCode {
		case codeAccountNotFound, codeAccountSessionNotFound,
			codeAccountDisabled, codeAccountSessionExpired:
			return true
		}
	}
	return false
}

// isRateLimited はログイン試行の回数制限に当たったかを返す。
func (e *APIError) isRateLimited() bool {
	for _, gkillError := range e.Errors {
		if gkillError.ErrorCode == codeLoginRateLimit {
			return true
		}
	}
	return false
}

// hasErrorCode は、err が API のエラーで、code を含むかを返す。
func hasErrorCode(err error, code string) bool {
	var apiError *APIError
	if !errors.As(err, &apiError) {
		return false
	}
	for _, gkillError := range apiError.Errors {
		if gkillError.ErrorCode == code {
			return true
		}
	}
	return false
}

// isTimeout は HTTP の待ち時間を超えたために失敗したかを返す。
func isTimeout(err error) bool {
	var netError net.Error
	return errors.As(err, &netError) && netError.Timeout()
}

// IsConnectError は、gkill へ接続できなかった・応答を受け取れなかったための失敗かを返す。
func IsConnectError(err error) bool {
	var urlError *url.Error
	return errors.As(err, &urlError)
}

// IsRepNotFound は、送り先の rep が見つからないと gkill が断ったかを返す。
func IsRepNotFound(err error) bool {
	return hasErrorCode(err, codeNotFoundTargetIDFRep)
}

// Login はセッションを取得する。既に持っていても取り直す。
//
// 一度失敗したら、この Client ではもうログインを試みない。
// 失敗を覚えたまま同じエラーを返し続ける。
func (c *Client) Login(ctx context.Context) error {
	if c.loginErr != nil {
		return c.loginErr
	}

	err := c.login(ctx)
	if err != nil {
		c.loginErr = err
	}
	return err
}

func (c *Client) login(ctx context.Context) error {
	body := map[string]any{
		"user_id":         c.user,
		"password_sha256": c.password,
		"locale_name":     c.locale,
	}

	var response struct {
		Errors    []GkillError `json:"errors"`
		SessionID string       `json:"session_id"`
	}
	if err := c.post(ctx, "/api/login", body, &response); err != nil {
		return err
	}
	if len(response.Errors) > 0 {
		apiError := &APIError{Path: "/api/login", Errors: response.Errors}
		if apiError.isRateLimited() {
			return i18n.Error("GKILL_LOGIN_RATE_LIMITED", "err", apiError)
		}
		return apiError
	}
	if response.SessionID == "" {
		return i18n.Error("GKILL_LOGIN_NO_SESSION", "user", c.user)
	}

	c.sessionID = response.SessionID
	return nil
}

// call は認証付きの API を呼ぶ。
//
// セッション切れは1度だけログインし直して再試行する（withSession）。
// build はリクエスト本文を作る関数で、session_id は呼び出し側で入れる必要がない。
func (c *Client) call(ctx context.Context, path string, build func(sessionID string) map[string]any) error {
	return c.withSession(ctx, func(sessionID string) error {
		return c.callOnce(ctx, path, sessionID, build)
	})
}

// withSession はセッション ID を渡して run を行う。
// セッションが無効だと分かったら、1度だけログインし直して run をやり直す。
func (c *Client) withSession(ctx context.Context, run func(sessionID string) error) error {
	if c.sessionID == "" {
		if err := c.Login(ctx); err != nil {
			return err
		}
	}

	err := run(c.sessionID)
	var apiError *APIError
	expired := errors.Is(err, errUnauthorized) || (errors.As(err, &apiError) && apiError.isAuthError())
	if !expired {
		return err
	}

	// セッションが無効になっている。取り直して1度だけやり直す。
	c.sessionID = ""
	if err := c.Login(ctx); err != nil {
		return err
	}
	return run(c.sessionID)
}

// callAdd は追加の API を呼ぶ。同じ ID が既にある (alreadyExistCode) と断られたら、書き込み済みとして扱う。
//
// ID は書き込み候補から毎回同じ値になるように決めているので、書き込みは成功したのに応答を受け取れなかった・
// 書き込み履歴へ記録する前に異常終了した、という場合のやり直しにあたる。失敗として返すと、
// 次の取り込みでも同じ記録が断られ、取り込みの開始位置がその手前へ戻され続ける。
func (c *Client) callAdd(ctx context.Context, path string, alreadyExistCode string, build func(sessionID string) map[string]any) error {
	err := c.call(ctx, path, build)
	if hasErrorCode(err, alreadyExistCode) {
		return nil
	}
	return err
}

func (c *Client) callOnce(ctx context.Context, path string, sessionID string, build func(sessionID string) map[string]any) error {
	var response struct {
		Errors []GkillError `json:"errors"`
	}
	if err := c.post(ctx, path, build(sessionID), &response); err != nil {
		return err
	}
	if len(response.Errors) > 0 {
		return &APIError{Path: path, Errors: response.Errors}
	}
	return nil
}

// maxResponseBodyLimit は応答本文を読む上限。
// autolog が呼ぶのは追加系とrep名一覧だけなので、実用上は当たらない。
const maxResponseBodyLimit = 8 * 1024 * 1024

// post は JSON を POST してレスポンスを out へ読む。
func (c *Client) post(ctx context.Context, path string, body any, out any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return i18n.Error("GKILL_REQUEST_ENCODE_FAILED", "path", path, "err", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(encoded))
	if err != nil {
		return i18n.Error("GKILL_REQUEST_CREATE_FAILED", "path", path, "err", err)
	}
	request.Header.Set("Content-Type", "application/json")
	return c.do(c.http, request, path, out)
}

// do はリクエストを送り、応答の JSON を out へ読む。
func (c *Client) do(client *http.Client, request *http.Request, path string, out any) error {
	response, err := client.Do(request)
	if err != nil {
		return i18n.Error("GKILL_CONNECT_FAILED", "url", c.baseURL, "err", err)
	}
	defer response.Body.Close()

	// **ステータスで打ち切る前に本文を読む。**
	// gkill は 2026-08 から異常時に 4xx/5xx を返すが、エラーの中身(error_code)は
	// 今までどおり本文の errors 配列にしか入っていない。ここで打ち切ると
	// 呼び出し側の call() が *APIError を受け取れず、
	// **セッション切れの再ログイン(isAuthError)も、回数制限の案内(isRateLimited)も
	// 一切働かなくなる**。取り込みがその端末の分すべてが止まる。
	rawBody, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBodyLimit))
	if err != nil {
		return i18n.Error("GKILL_RESPONSE_READ_FAILED", "path", path, "status", response.StatusCode, "err", err)
	}

	if err := json.Unmarshal(rawBody, out); err != nil {
		// 本文が JSON ですらない場合。
		// HTTPS のサーバへ HTTP で繋いだ場合などにこうなる。
		snippet := rawBody
		if len(snippet) > errorBodyLimit {
			snippet = snippet[:errorBodyLimit]
		}
		if response.StatusCode != http.StatusOK {
			return i18n.Error("GKILL_HTTP_STATUS", "path", path, "status", response.StatusCode, "body", strings.TrimSpace(string(snippet)))
		}
		return i18n.Error("GKILL_RESPONSE_PARSE_FAILED", "path", path, "err", err)
	}
	return nil
}

// deviceOf は書き込みに使う端末名を決める。
func (c *Client) deviceOf(device rawlog.Device) string {
	if device != "" {
		return string(device)
	}
	return string(c.device)
}

// newMeta は Kyou 共通のメタ情報を作る。
//
// id が空ならランダムな値を発行する。呼び出し側 (writer) は書き込み候補から決めた
// 毎回同じになる id を渡してくる。gkill は同じ id の追加を上書きせずに断るため、
// 書き込み成功の応答を受け取れずに再試行しても、同じ Kyou がもう1つ増えることはない。
// 断られたときは書き込み済みとして扱う (callAdd)。
func (c *Client) newMeta(dataType string, device rawlog.Device, id string) meta {
	if id == "" {
		id = uuid.NewString()
	}
	now := c.now()
	deviceName := c.deviceOf(device)
	return meta{
		ID:       id,
		DataType: dataType,
		// RepName は送っても usecase 側が書き込み用 rep 固定で無視する
		// (usecase/timeis.go の WriteTimeIsRep など)。混乱を避けるため空にしておく。
		RepName:      "",
		IsDeleted:    false,
		CreateTime:   now,
		CreateApp:    AppName,
		CreateDevice: deviceName,
		CreateUser:   c.user,
		UpdateTime:   now,
		UpdateApp:    AppName,
		UpdateDevice: deviceName,
		UpdateUser:   c.user,
	}
}

// meta は gkill の各エンティティが共通で持つ項目。
//
// gkill 本体の reps.TimeIs などをそのまま使えるとよいが、
// 取り込むと gkill サーバの依存関係をすべて含めることになるため、
// 必要な項目だけをここにコピーしている。
type meta struct {
	IsDeleted    bool      `json:"is_deleted"`
	ID           string    `json:"id"`
	RepName      string    `json:"rep_name"`
	DataType     string    `json:"data_type"`
	CreateTime   time.Time `json:"create_time"`
	CreateApp    string    `json:"create_app"`
	CreateDevice string    `json:"create_device"`
	CreateUser   string    `json:"create_user"`
	UpdateTime   time.Time `json:"update_time"`
	UpdateApp    string    `json:"update_app"`
	UpdateDevice string    `json:"update_device"`
	UpdateUser   string    `json:"update_user"`
}

// TimeIs は追加する時間区間。
type TimeIs struct {
	// ID は Kyou の識別子。空ならランダムな値を発行する。
	// 再試行しても二重にならないようにするため、呼び出し側が毎回同じになる値を渡すのが望ましい。
	ID        string
	Device    rawlog.Device
	Title     string
	StartTime time.Time
	EndTime   time.Time
}

// URLog は追加するブックマーク。
type URLog struct {
	// ID は Kyou の識別子。空ならランダムな値を発行する。
	ID          string
	Device      rawlog.Device
	URL         string
	Title       string
	RelatedTime time.Time
}

// Kmemo は追加するテキスト。
type Kmemo struct {
	// ID は Kyou の識別子。空ならランダムな値を発行する。
	ID          string
	Device      rawlog.Device
	Content     string
	RelatedTime time.Time
}

// Tag は追加するタグ。
type Tag struct {
	// ID はタグ行の識別子。空ならランダムな値を発行する。
	ID     string
	Device rawlog.Device
	// TargetID はタグを付ける Kyou の ID。
	TargetID string
	Tag      string
	// RelatedTime は対象 Kyou の時刻に合わせる。
	RelatedTime time.Time
}

type timeIsPayload struct {
	meta
	Title     string     `json:"title"`
	StartTime time.Time  `json:"start_time"`
	EndTime   *time.Time `json:"end_time"`
}

type urlogPayload struct {
	meta
	RelatedTime    time.Time `json:"related_time"`
	URL            string    `json:"url"`
	Title          string    `json:"title"`
	Description    string    `json:"description"`
	FaviconImage   string    `json:"favicon_image"`
	ThumbnailImage string    `json:"thumbnail_image"`
}

type kmemoPayload struct {
	meta
	RelatedTime time.Time `json:"related_time"`
	Content     string    `json:"content"`
}

type tagPayload struct {
	meta
	RelatedTime time.Time `json:"related_time"`
	TargetID    string    `json:"target_id"`
	Tag         string    `json:"tag"`
}

// AddTimeIs は TimeIs を追加し、作った Kyou の ID を返す。
func (c *Client) AddTimeIs(ctx context.Context, in TimeIs) (string, error) {
	if in.Title == "" {
		return "", i18n.Error("GKILL_TIMEIS_TITLE_EMPTY")
	}
	if in.StartTime.IsZero() || in.EndTime.IsZero() {
		return "", i18n.Error("GKILL_TIMEIS_TIME_MISSING", "title", strconv.Quote(in.Title))
	}

	endTime := in.EndTime
	payload := timeIsPayload{
		meta:      c.newMeta("timeis", in.Device, in.ID),
		Title:     in.Title,
		StartTime: in.StartTime,
		EndTime:   &endTime,
	}
	err := c.callAdd(ctx, "/api/add_timeis", codeAlreadyExistTimeIs, func(sessionID string) map[string]any {
		return map[string]any{
			"session_id":  sessionID,
			"timeis":      payload,
			"locale_name": c.locale,
		}
	})
	if err != nil {
		return "", err
	}
	return payload.ID, nil
}

// AddURLog は URLog を追加し、作った Kyou の ID を返す。
//
// タイトルは必ず埋めて送る。空にすると gkill サーバが対象 URL を取得しに行き、
// タイトルを補おうとする (handle_add_urlog.go -> FillURLogField)。
//
// gkill はタイトルが埋まっていてもページと favicon を取りに行くので、相手のサイトが遅いと
// こちらの HTTP の待ち時間を超える。そのままにすると、同じ URL が毎回失敗し、取り込みの開始位置が
// その手前へ戻され続ける。時間切れのときだけ、取得を省く指定を付けて同じ ID で1回送り直す。
// 説明とサムネイルは入らないが、URL・タイトル・時刻は残る。
// 時間切れにした要求が後から書き込まれていれば、送り直しは断られ、書き込み済みとして扱う (callAdd)。
func (c *Client) AddURLog(ctx context.Context, in URLog) (string, error) {
	if in.URL == "" {
		return "", i18n.Error("GKILL_URLOG_URL_EMPTY")
	}
	if in.RelatedTime.IsZero() {
		return "", i18n.Error("GKILL_URLOG_TIME_MISSING", "url", strconv.Quote(in.URL))
	}

	payload := urlogPayload{
		meta:        c.newMeta("urlog", in.Device, in.ID),
		RelatedTime: in.RelatedTime,
		URL:         in.URL,
		Title:       in.Title,
	}
	err := c.addURLog(ctx, payload, false)
	// 呼び出し元が取り消した・呼び出し元の期限が来たときは送り直さない。
	if isTimeout(err) && ctx.Err() == nil {
		err = c.addURLog(ctx, payload, true)
	}
	if err != nil {
		return "", err
	}
	return payload.ID, nil
}

// addURLog は add_urlog を1回呼ぶ。
// skipFetch が true なら、gkill にページと favicon を取りに行かせない。
func (c *Client) addURLog(ctx context.Context, payload urlogPayload, skipFetch bool) error {
	return c.callAdd(ctx, "/api/add_urlog", codeAlreadyExistURLog, func(sessionID string) map[string]any {
		body := map[string]any{
			"session_id":  sessionID,
			"urlog":       payload,
			"locale_name": c.locale,
		}
		if skipFetch {
			body["skip_fetch_metadata"] = true
			body["skip_fetch_favicon"] = true
		}
		return body
	})
}

// AddKmemo は Kmemo を追加し、作った Kyou の ID を返す。
func (c *Client) AddKmemo(ctx context.Context, in Kmemo) (string, error) {
	if in.Content == "" {
		return "", i18n.Error("GKILL_KMEMO_CONTENT_EMPTY")
	}
	if in.RelatedTime.IsZero() {
		return "", i18n.Error("GKILL_KMEMO_TIME_MISSING")
	}

	payload := kmemoPayload{
		meta:        c.newMeta("kmemo", in.Device, in.ID),
		RelatedTime: in.RelatedTime,
		Content:     in.Content,
	}
	err := c.callAdd(ctx, "/api/add_kmemo", codeAlreadyExistKmemo, func(sessionID string) map[string]any {
		return map[string]any{
			"session_id":  sessionID,
			"kmemo":       payload,
			"locale_name": c.locale,
		}
	})
	if err != nil {
		return "", err
	}
	return payload.ID, nil
}

// AddTag は既存の Kyou へタグを付ける。
func (c *Client) AddTag(ctx context.Context, in Tag) (string, error) {
	if in.Tag == "" {
		return "", i18n.Error("GKILL_TAG_EMPTY")
	}
	if in.TargetID == "" {
		return "", i18n.Error("GKILL_TAG_TARGET_EMPTY", "tag", strconv.Quote(in.Tag))
	}

	relatedTime := in.RelatedTime
	if relatedTime.IsZero() {
		relatedTime = c.now()
	}

	payload := tagPayload{
		meta:        c.newMeta("tag", in.Device, in.ID),
		RelatedTime: relatedTime,
		TargetID:    in.TargetID,
		Tag:         in.Tag,
	}
	err := c.callAdd(ctx, "/api/add_tag", codeAlreadyExistTag, func(sessionID string) map[string]any {
		return map[string]any{
			"session_id":  sessionID,
			"tag":         payload,
			"locale_name": c.locale,
		}
	})
	if err != nil {
		return "", err
	}
	return payload.ID, nil
}
