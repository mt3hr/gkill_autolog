// Package setup はインストーラー（src/installer/windows/autolog.iss）から呼ぶ処理の本体。
//
// gkill の ADR-1004 と同じ分け方で、Inno Setup は画面と呼び出しだけを持ち、
// 何をどの順でするかはここが持つ。
//   - Detect: 画面の初期値を key=value で出す（今の config.env・手動で入れた環境・同じ PC の gkill）
//   - Apply: 画面で決めた値を受け取り、接続する→確かめる→止める→設定を書く→タスクを登録する→起動する
//
// Apply は何度実行しても同じ結果になるようにする。修復・更新・設定の変更でも同じ手順をもう一度通す。
// 外へ出る操作（レジストリ・schtasks・gkill_server・gkill への接続）は System で差し替えられる。
package setup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/autostart"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/localgkill"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// 手動で入れた環境（src/scripts/register_tasks.ps1）のタスク名。
const (
	legacyCollectTask = "gkill_autolog_collect"
	legacyImportTask  = "gkill_autolog_import"
)

// 画面で選ぶ値。
const (
	TargetSamePC = "same_pc"
	TargetRemote = "remote"

	DestExistingUser = "existing_user"
	DestAutoUsers    = "auto_users"
)

// InstalledSettingsFileName は Chrome 拡張が読む設定（拡張のフォルダに置く）。
const InstalledSettingsFileName = "installed_settings.json"

// collectKeys は収集する対象の画面の項目と config.env のキー。
var collectKeys = []struct {
	field string
	key   string
}{
	{"collect_app", config.EnvCollectApp},
	{"collect_wifi", config.EnvCollectWifi},
	{"collect_bluetooth", config.EnvCollectBluetooth},
	{"collect_charging", config.EnvCollectCharging},
	{"collect_screenshot", config.EnvCollectScreenshot},
	{"collect_browsing", config.EnvCollectBrowsing},
	{"collect_playback", config.EnvCollectPlayback},
}

// envOnlyKeys は手動で入れた環境から引き継がないキー。
// ホームと受け渡し場所は環境変数でしか指定できず、インストール版はホームを --home で決める。
var envOnlyKeys = []string{config.EnvHome, config.EnvSharedDir}

// LocalGkill は同じ PC に入っている gkill。
type LocalGkill struct {
	Server string
	Home   string
}

// TaskInfo はタスクが起動するもの。
type TaskInfo struct {
	Command   string
	Arguments string
}

// DefaultAdminUser は gkill が初回の起動で作る管理者（gkill の setup.go の setupAdminUserID）。
const DefaultAdminUser = "admin"

// System は外へ出る操作。
type System struct {
	FindLocalGkill func() (LocalGkill, bool)
	EnvOverrides   func() []string
	QueryTask      func(ctx context.Context, name string) (TaskInfo, bool)
	DeleteTask     func(ctx context.Context, name string) error
	EndTask        func(ctx context.Context, name string)
	// ProbeLocal は同じ PC の gkill の待ち受けを探す（localgkill.Probe）。
	ProbeLocal func(ctx context.Context, candidates []localgkill.Endpoint) (localgkill.Endpoint, error)
	// LinkLocal は管理者で入って端末別の利用者を整える（localgkill.LinkAsAdmin）。
	// 管理者のパスワードを再設定したら2つ目を true で返す。
	LinkLocal      func(ctx context.Context, local LocalGkill, endpoint localgkill.Endpoint, login localgkill.AdminLogin, req localgkill.LinkRequest) (localgkill.LinkResult, bool, error)
	CheckLogin     func(ctx context.Context, cfg *config.Config) error
	Controller     func(prefix string) *autostart.Controller
	CollectRunning func() bool
	DefaultDevice  func() string
	Now            func() time.Time
	Sleep          func(time.Duration)
	Version        string
}

// legacyInstall は手動で入れた環境。
type legacyInstall struct {
	tasks   []string
	envPath string
	env     map[string]string
}

// findLegacy は手動で登録した古いタスクと、そのタスクが読む autolog.env を探す。
// デフォルトのプレフィックスのときだけ探す（試験用のプレフィックスで入れるときに、本番の手動のタスクへ触らない）。
func findLegacy(ctx context.Context, sys System, prefix string) (legacyInstall, error) {
	var legacy legacyInstall
	if prefix != autostart.DefaultPrefix || sys.QueryTask == nil {
		return legacy, nil
	}
	for _, name := range []string{legacyCollectTask, legacyImportTask} {
		task, ok := sys.QueryTask(ctx, name)
		if !ok || !isPowerShell(task.Command) {
			continue
		}
		legacy.tasks = append(legacy.tasks, name)
		if legacy.envPath == "" {
			legacy.envPath = legacyEnvPath(task.Arguments)
		}
	}
	if legacy.envPath != "" {
		env, err := config.ReadSettingsFile(legacy.envPath)
		if err != nil {
			return legacy, err
		}
		legacy.env = env
	}
	return legacy, nil
}

func isPowerShell(command string) bool {
	return strings.Contains(strings.ToLower(command), "powershell") || strings.Contains(strings.ToLower(command), "pwsh")
}

var (
	envFileArg = regexp.MustCompile(`(?i)-EnvFile\s+(?:"([^"]+)"|(\S+))`)
	fileArg    = regexp.MustCompile(`(?i)-File\s+(?:"([^"]+)"|(\S+))`)
)

// legacyEnvPath はタスクの引数から autolog.env の場所を導く（-EnvFile があればそれ、無ければ -File と同じフォルダ）。
func legacyEnvPath(arguments string) string {
	if m := envFileArg.FindStringSubmatch(arguments); m != nil {
		return firstNonEmpty(m[1], m[2])
	}
	if m := fileArg.FindStringSubmatch(arguments); m != nil {
		script := firstNonEmpty(m[1], m[2])
		dir := script[:max(strings.LastIndexAny(script, `\/`), 0)]
		if dir == "" {
			return ""
		}
		return dir + `\autolog.env`
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// Detect は画面の初期値を key=value で出す。
//
// 初期値は「今の config.env → 手動で入れた環境の autolog.env → 同じ PC の gkill → デフォルト値」の順で決める。
// パスワードの sha256 そのものは出さない（あるかどうかだけ）。
func Detect(ctx context.Context, sys System, home string, prefix string, w io.Writer) error {
	current, err := config.ReadSettingsFile(filepath.Join(home, config.ConfigFileName))
	if err != nil {
		return err
	}
	_, statErr := os.Stat(filepath.Join(home, config.ConfigFileName))
	configExists := statErr == nil

	legacy, err := findLegacy(ctx, sys, prefix)
	if err != nil {
		return err
	}
	merged := mergedSettings(current, legacy.env)

	out := newKVWriter(w)
	out.put("version", sys.Version)
	out.put("home", home)
	out.put("config_exists", strconv.FormatBool(configExists))
	out.put("legacy_tasks", strings.Join(legacy.tasks, ","))
	out.put("legacy_env", legacy.envPath)
	if legacyHome := legacy.env[config.EnvHome]; legacyHome != "" && !samePath(legacyHome, home) {
		// 手動で入れた環境が別の場所に記録を置いていた。引き継ぐと記録が2か所に分かれる。
		out.put("legacy_home", legacyHome)
	}
	if sys.EnvOverrides != nil {
		out.put("env_override", strings.Join(sys.EnvOverrides(), ","))
	}

	local, hasLocal := LocalGkill{}, false
	if sys.FindLocalGkill != nil {
		local, hasLocal = sys.FindLocalGkill()
	}
	var endpoint localgkill.Endpoint
	out.put("local_gkill", strconv.FormatBool(hasLocal))
	if hasLocal {
		out.put("local_gkill_server", local.Server)
		out.put("local_gkill_home", local.Home)
		found, err := probeLocal(ctx, sys, merged)
		if err != nil {
			// gkill が動いていないなど。画面で知らせ、同じ PC の選択肢は出したまま入れ直せるようにする。
			out.put("local_gkill_error", err.Error())
		}
		endpoint = found
		out.put("local_gkill_base_url", endpoint.BaseURL)
		out.put("local_gkill_insecure", strconv.FormatBool(endpoint.Insecure))
	}

	// 端末名
	device := merged[config.EnvDevice]
	_, rawErr := os.Stat(filepath.Join(home, "raw.db"))
	deviceLocked := device != "" || rawErr == nil
	if device == "" && sys.DefaultDevice != nil {
		device = sys.DefaultDevice()
	}
	out.put("initial.device", device)
	// 一度決めた端末名は変えさせない。Kyou の create_device やファイル名に含まれていて、変えると記録が別の端末として分かれる。
	out.put("initial.device_locked", strconv.FormatBool(deviceLocked))

	// 接続先と取り込み先
	target := initialTarget(merged, hasLocal, endpoint)
	dest := initialDest(merged)
	out.put("initial.target", target)
	out.put("initial.dest", dest)
	out.put("initial.user", merged[config.EnvGkillUser])
	// 記録を見せる利用者。空なら apply が gkill の自動ログインと同じ条件で決める。
	out.put("initial.main_user", merged[config.EnvGkillMainUser])
	out.put("initial.admin_user", DefaultAdminUser)
	out.put("initial.base_url", firstNonEmpty(merged[config.EnvGkillBaseURL], endpoint.BaseURL, config.DefaultGkillBaseURL))
	out.put("initial.insecure", strconv.FormatBool(isTrue(merged[config.EnvGkillInsecure]) || (merged[config.EnvGkillBaseURL] == "" && endpoint.Insecure)))
	out.put("initial.auto_prefix", merged[config.EnvAutoUserPrefix])
	out.put("initial.has_password", strconv.FormatBool(merged[config.EnvGkillPasswordSHA256] != ""))
	out.put("initial.has_auto_password", strconv.FormatBool(merged[config.EnvAutoPasswordSHA256] != ""))
	// 同じ PC の端末別の利用者が整っていれば、設定を変えるだけなら管理者のパスワードは要らない。
	out.put("initial.admin_needed", strconv.FormatBool(!(target == TargetSamePC && dest == DestAutoUsers && linkedBefore(merged))))
	out.put("initial.quick_available", strconv.FormatBool(hasLocal))

	// 収集の設定
	out.put("initial.usage_title", merged[config.EnvUsageTitle])
	out.put("initial.screenshot_interval", firstNonEmpty(merged[config.EnvScreenshotInterval], "1h"))
	out.put("initial.import_time", firstNonEmpty(merged[config.EnvImportTime], autostart.DefaultImportTime))
	out.put("initial.ingest_port", ingestPort(merged[config.EnvIngestAddr]))
	for _, c := range collectKeys {
		out.put("initial."+c.field, onOff(!isOffValue(merged[c.key])))
	}
	return out.err
}

// mergedSettings は手動で入れた環境の値に、今の config.env を重ねる。
func mergedSettings(current map[string]string, legacy map[string]string) map[string]string {
	merged := map[string]string{}
	for key, value := range legacy {
		if !slices.Contains(envOnlyKeys, key) {
			merged[key] = value
		}
	}
	for key, value := range current {
		merged[key] = value
	}
	return merged
}

// probeLocal は同じ PC の gkill の待ち受けを探す。今の設定が同じ PC を指していればそれを先に試す。
// gkill のデフォルトの待ち受けは 127.0.0.1:9999（gkill の server_config.DefaultListenAddress）。TLS の有無は gkill の設定による。
func probeLocal(ctx context.Context, sys System, merged map[string]string) (localgkill.Endpoint, error) {
	var candidates []localgkill.Endpoint
	if baseURL := merged[config.EnvGkillBaseURL]; baseURL != "" && isLoopbackURL(baseURL) {
		candidates = append(candidates, localgkill.Endpoint{BaseURL: baseURL, Insecure: isTrue(merged[config.EnvGkillInsecure])})
	}
	candidates = append(candidates,
		localgkill.Endpoint{BaseURL: "http://127.0.0.1:9999"},
		localgkill.Endpoint{BaseURL: "https://127.0.0.1:9999", Insecure: true},
	)
	if sys.ProbeLocal == nil {
		return candidates[0], nil
	}
	return sys.ProbeLocal(ctx, candidates)
}

// linkedBefore は、同じ PC の端末別の利用者を前に整えたか（プレフィックスとパスワードを持っているか）を返す。
func linkedBefore(merged map[string]string) bool {
	return merged[config.EnvAutoUserPrefix] != "" && merged[config.EnvAutoPasswordSHA256] != ""
}

func initialTarget(merged map[string]string, hasLocal bool, endpoint localgkill.Endpoint) string {
	if merged[config.EnvGkillLocalServer] != "" {
		return TargetSamePC
	}
	baseURL := merged[config.EnvGkillBaseURL]
	switch {
	case baseURL == "" && hasLocal:
		return TargetSamePC
	case baseURL == "":
		return TargetRemote
	case hasLocal && endpoint.BaseURL != "" && strings.EqualFold(strings.TrimRight(baseURL, "/"), strings.TrimRight(endpoint.BaseURL, "/")):
		return TargetSamePC
	case hasLocal && isLoopbackURL(baseURL):
		return TargetSamePC
	default:
		return TargetRemote
	}
}

func isLoopbackURL(url string) bool {
	lower := strings.ToLower(url)
	return strings.Contains(lower, "://127.0.0.1") || strings.Contains(lower, "://localhost") || strings.Contains(lower, "://[::1]")
}

// initialDest は取り込み先の初期値。デフォルトは端末別の専用利用者。
// 今ある利用者へパスワードで書く形で入れていたなら、その形のまま（何も知らせずに切り替えない）。
func initialDest(merged map[string]string) string {
	switch merged[config.EnvGkillAuth] {
	case string(config.AuthAutoUsers):
		return DestAutoUsers
	case string(config.AuthPassword):
		return DestExistingUser
	}
	if linkedBefore(merged) {
		return DestAutoUsers
	}
	if merged[config.EnvGkillUser] != "" && merged[config.EnvGkillPasswordSHA256] != "" {
		return DestExistingUser
	}
	return DestAutoUsers
}

func ingestPort(addr string) string {
	if addr == "" {
		addr = config.DefaultIngestAddr
	}
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		return addr[i+1:]
	}
	return addr
}

// Apply は画面で決めた値で入れる（接続する→確かめる→止める→設定を書く→タスクを登録する→起動する）。
// input はパスワードを含みうるので、コマンドラインではなくファイルで受け取り、読んだら消す。
func Apply(ctx context.Context, sys System, home string, inputPath string, w io.Writer) error {
	in, err := config.ReadSettingsFile(inputPath)
	if err != nil {
		return err
	}
	// 画面に出すエラーと案内は、インストーラーの言語（language。[Languages] の名前がそのまま言語コード）で出す。
	// 書く設定の言語は plan が決める（キーが無いときだけ書く）。
	if lang := i18n.NormalizeLanguage(in["language"]); lang != "" {
		i18n.SetLanguage(lang)
	}
	if err := os.Remove(inputPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return i18n.Error("SETUP_INPUT_REMOVE_FAILED", "path", inputPath, "err", err)
	}
	if _, ok := in["target"]; !ok {
		return i18n.Error("SETUP_INPUT_NO_TARGET", "path", inputPath)
	}

	prefix := firstNonEmpty(in["task_prefix"], autostart.DefaultPrefix)
	cfgPath := filepath.Join(home, config.ConfigFileName)
	current, err := config.ReadSettingsFile(cfgPath)
	if err != nil {
		return err
	}
	legacy, err := findLegacy(ctx, sys, prefix)
	if err != nil {
		return err
	}
	existing := mergedSettings(current, legacy.env)

	set, remove, err := plan(ctx, sys, in, current, existing, w)
	if err != nil {
		return err
	}

	// 書く前の設定で、入れることを1回だけ確かめる。止める前に確かめるので、入れなければ何も変えずに戻る。
	// パスワードで入るときは IP ごとに15分で10回の枠を使うので、何度も試さない。
	final := applied(current, set, remove)
	cfg, err := config.FromSettings(home, final)
	if err != nil {
		return err
	}
	if in["skip_check"] != "true" && sys.CheckLogin != nil {
		if err := sys.CheckLogin(ctx, cfg); err != nil {
			return i18n.Error("SETUP_LOGIN_CHECK_FAILED", "err", err)
		}
		fmt.Fprintln(w, "checked: "+i18n.M("SETUP_LOGIN_CHECKED"))
	}

	controller := sys.Controller(prefix)
	if err := controller.Stop(ctx, w); err != nil {
		return err
	}
	if slices.Contains(legacy.tasks, legacyCollectTask) {
		// 手動で登録した常駐も止める。2つの常駐が同じ raw.db を扱うと記録が正しく残らない。
		sys.EndTask(ctx, legacyCollectTask)
		if !waitFor(sys, func() bool { return sys.CollectRunning == nil || !sys.CollectRunning() }) {
			return i18n.Error("SETUP_LEGACY_COLLECT_NOT_STOPPED", "task", legacyCollectTask)
		}
	}

	if err := config.UpdateSettingsFile(cfgPath, set, remove); err != nil {
		return err
	}
	fmt.Fprintf(w, "wrote: %s\n", cfgPath)

	if dir := in["chrome_ext_dir"]; dir != "" && !(cfg.Collect.SkipBrowsing && cfg.Collect.SkipPlayback) {
		path, err := writeInstalledSettings(cfg, dir, sys.Now())
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "wrote: %s\n", path)
	}

	// 手動で登録した古いタスクを消す。古い取り込みのタスクは新しいものと同じ名前なので、
	// 登録（/F で置き換え）の前に、起動するもので見分けて消しておく。
	for _, name := range legacy.tasks {
		if err := sys.DeleteTask(ctx, name); err != nil {
			return err
		}
		fmt.Fprintf(w, "removed legacy task: %s\n", name)
	}
	importTime := firstNonEmpty(final[config.EnvImportTime], autostart.DefaultImportTime)
	if err := controller.Register(ctx, w, autostart.RegisterOptions{
		ImportTime:        importTime,
		ImportScreenshots: cfg.ImportsScreenshotsLocally(),
	}); err != nil {
		return err
	}
	if in["start"] == "false" {
		return nil
	}
	return controller.Start(ctx, w)
}

// plan は画面の値から config.env に書く値と消すキーを決める。同じ PC の gkill はここで呼ぶ（端末別の専用利用者の用意）。
func plan(ctx context.Context, sys System, in map[string]string, current map[string]string, existing map[string]string, w io.Writer) (map[string]string, []string, error) {
	set := map[string]string{}
	var remove []string

	// 手動で入れた環境から引き継ぐ値（今の config.env に無いものだけ）。画面の値はこの後で上書きする。
	for key, value := range existing {
		if _, ok := current[key]; !ok {
			set[key] = value
		}
	}

	// 端末名は、既に決まっているなら変えない。
	device := existing[config.EnvDevice]
	if device == "" {
		device = strings.TrimSpace(in["device"])
		if err := rawlog.ValidateDeviceName(rawlog.Device(device)); err != nil {
			return nil, nil, i18n.Error("SETUP_DEVICE_INVALID", "err", err)
		}
		set[config.EnvDevice] = device
	}

	// 表示と記録の言語。インストーラーの言語を、config.env（と手動で入れた環境の autolog.env）にキーが
	// 無いときだけ書く。キーがあれば（空＝OS に合わせる、も含めて）利用者の選択なので、再インストール・
	// 修復・設定の変更で上書きしない。
	if lang := i18n.NormalizeLanguage(in["language"]); lang != "" {
		if _, ok := existing[config.EnvLanguage]; !ok {
			set[config.EnvLanguage] = lang
		}
	}

	if value, ok := in["usage_title"]; ok {
		if strings.TrimSpace(value) == "" {
			remove = append(remove, config.EnvUsageTitle)
			delete(set, config.EnvUsageTitle)
		} else {
			set[config.EnvUsageTitle] = strings.TrimSpace(value)
		}
	}
	if value := strings.TrimSpace(in["screenshot_interval"]); value != "" {
		if config.ParseDuration(value, 0) <= 0 {
			return nil, nil, i18n.Error("SETUP_INTERVAL_INVALID", "value", strconv.Quote(value))
		}
		set[config.EnvScreenshotInterval] = value
	}
	if value := strings.TrimSpace(in["import_time"]); value != "" {
		if _, err := time.Parse("15:04", value); err != nil {
			return nil, nil, i18n.Error("SETUP_IMPORT_TIME_INVALID", "value", strconv.Quote(value))
		}
		set[config.EnvImportTime] = value
	}
	if value := strings.TrimSpace(in["ingest_port"]); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return nil, nil, i18n.Error("SETUP_PORT_INVALID", "value", strconv.Quote(value))
		}
		// 受信サーバーは 127.0.0.1 だけで待ち受ける（autolog-chrome-ext）。
		set[config.EnvIngestAddr] = "127.0.0.1:" + value
	}
	for _, c := range collectKeys {
		if value, ok := in[c.field]; ok {
			set[c.key] = onOff(!isOffValue(value))
		}
	}

	dest := in["dest"]
	if dest != DestExistingUser && dest != DestAutoUsers {
		return nil, nil, i18n.Error("SETUP_DEST_INVALID", "value", strconv.Quote(dest), "existing_user", DestExistingUser, "auto_users", DestAutoUsers)
	}

	switch in["target"] {
	case TargetSamePC:
		local, ok := LocalGkill{}, false
		if sys.FindLocalGkill != nil {
			local, ok = sys.FindLocalGkill()
		}
		local.Server = firstNonEmpty(in["gkill_server"], local.Server)
		local.Home = firstNonEmpty(in["gkill_home"], local.Home)
		if local.Server == "" || (!ok && in["gkill_server"] == "") {
			return nil, nil, i18n.Error("SETUP_NO_LOCAL_GKILL")
		}
		endpoint := localgkill.Endpoint{BaseURL: strings.TrimSpace(in["base_url"]), Insecure: isTrue(in["insecure"])}
		if endpoint.BaseURL == "" {
			found, err := probeLocal(ctx, sys, existing)
			if err != nil {
				return nil, nil, err
			}
			endpoint = found
		}
		set[config.EnvGkillBaseURL] = endpoint.BaseURL
		set[config.EnvGkillInsecure] = strconv.FormatBool(endpoint.Insecure)
		set[config.EnvGkillLocalServer] = local.Server
		if local.Home != "" {
			set[config.EnvGkillLocalHome] = local.Home
		} else {
			remove = append(remove, config.EnvGkillLocalHome)
			delete(set, config.EnvGkillLocalHome)
		}

		if dest == DestExistingUser {
			// スクリーンショットは転送しない（転送先の rep を足すには管理者が要り、今ある利用者の rep は利用者が決める）。
			remove = append(remove, config.EnvGkillLocalScreenshotDir, config.EnvGkillMainUser)
			delete(set, config.EnvGkillLocalScreenshotDir)
			delete(set, config.EnvGkillMainUser)
			return planExistingUser(in, existing, set, remove)
		}

		// 端末別の専用利用者（デフォルト）。
		password := existing[config.EnvAutoPasswordSHA256]
		login := localgkill.AdminLogin{
			User:           firstNonEmpty(strings.TrimSpace(in["admin_user"]), DefaultAdminUser),
			PasswordSHA256: hashPassword(in["admin_password"]),
			Reset:          isTrue(in["admin_reset"]),
		}
		if login.PasswordSHA256 == "" && !login.Reset {
			// 前に整えていて、設定を変えるだけなら管理者は要らない（gkill には触らない）。
			if !linkedBefore(existing) || existing[config.EnvGkillAuth] == string(config.AuthPassword) {
				return nil, nil, i18n.Error("SETUP_ADMIN_PASSWORD_REQUIRED")
			}
			set[config.EnvGkillAuth] = string(config.AuthAutoUsers)
			return set, remove, nil
		}
		mainUser := strings.TrimSpace(in["main_user"])
		result, reset, err := sys.LinkLocal(ctx, local, endpoint, login, localgkill.LinkRequest{
			Device:     firstNonEmpty(existing[config.EnvDevice], set[config.EnvDevice]),
			MainUser:   mainUser,
			UserPrefix: firstNonEmpty(strings.TrimSpace(in["auto_prefix"]), existing[config.EnvAutoUserPrefix]),
			// パスワードが手元に無ければ再設定する（端末別の利用者のパスワードは autolog しか使わない）。
			ResetPassword: password == "",
		})
		if reset {
			fmt.Fprintln(w, i18n.M("SETUP_ADMIN_PASSWORD_RESET", "user", login.User))
		}
		for _, note := range result.Notes {
			fmt.Fprintln(w, "gkill: "+note)
		}
		if err != nil {
			return nil, nil, i18n.Error("SETUP_LINK_FAILED", "err", err)
		}
		password = firstNonEmpty(result.PasswordSHA256, password)
		if password == "" {
			return nil, nil, i18n.Error("SETUP_AUTO_PASSWORD_UNDECIDED")
		}
		set[config.EnvGkillAuth] = string(config.AuthAutoUsers)
		set[config.EnvAutoUserPrefix] = result.UserPrefix
		set[config.EnvAutoPasswordSHA256] = password
		set[config.EnvGkillMainUser] = result.MainUser
		if result.ScreenshotDir != "" {
			set[config.EnvGkillLocalScreenshotDir] = result.ScreenshotDir
		}
		return set, remove, nil

	case TargetRemote:
		baseURL := strings.TrimSpace(in["base_url"])
		if baseURL == "" {
			return nil, nil, i18n.Error("SETUP_BASE_URL_EMPTY")
		}
		set[config.EnvGkillBaseURL] = baseURL
		set[config.EnvGkillInsecure] = strconv.FormatBool(isTrue(in["insecure"]))
		for _, key := range []string{config.EnvGkillLocalServer, config.EnvGkillLocalHome, config.EnvGkillLocalScreenshotDir, config.EnvGkillMainUser} {
			remove = append(remove, key)
			delete(set, key)
		}
		if dest == DestExistingUser {
			return planExistingUser(in, existing, set, remove)
		}
		prefix := firstNonEmpty(strings.TrimSpace(in["auto_prefix"]), existing[config.EnvAutoUserPrefix])
		if prefix == "" {
			return nil, nil, i18n.Error("SETUP_AUTO_PREFIX_EMPTY")
		}
		password := firstNonEmpty(hashPassword(in["auto_password"]), existing[config.EnvAutoPasswordSHA256])
		if password == "" {
			return nil, nil, i18n.Error("SETUP_AUTO_PASSWORD_EMPTY")
		}
		set[config.EnvGkillAuth] = string(config.AuthAutoUsers)
		set[config.EnvAutoUserPrefix] = prefix
		set[config.EnvAutoPasswordSHA256] = password
		return set, remove, nil

	default:
		return nil, nil, i18n.Error("SETUP_TARGET_INVALID", "value", strconv.Quote(in["target"]), "same_pc", TargetSamePC, "remote", TargetRemote)
	}
}

// planExistingUser は今ある利用者へパスワードで書く設定にする。
// パスワードは、同じ利用者のまま空にしたときだけ今のものを使い続ける（別の利用者のパスワードを使い回さない）。
func planExistingUser(in map[string]string, existing map[string]string, set map[string]string, remove []string) (map[string]string, []string, error) {
	user := strings.TrimSpace(in["user"])
	if user == "" {
		return nil, nil, i18n.Error("SETUP_USER_EMPTY")
	}
	password := hashPassword(in["password"])
	if password == "" && existing[config.EnvGkillUser] == user {
		password = existing[config.EnvGkillPasswordSHA256]
	}
	if password == "" {
		return nil, nil, i18n.Error("SETUP_PASSWORD_EMPTY")
	}
	set[config.EnvGkillAuth] = string(config.AuthPassword)
	set[config.EnvGkillUser] = user
	set[config.EnvGkillPasswordSHA256] = password
	return set, remove, nil
}

// applied は current に set と remove を当てた結果。
func applied(current map[string]string, set map[string]string, remove []string) map[string]string {
	result := map[string]string{}
	for key, value := range current {
		if !slices.Contains(remove, key) {
			result[key] = value
		}
	}
	for key, value := range set {
		result[key] = value
	}
	return result
}

// installedSettings は Chrome 拡張が読む設定。revision が適用済みのものより大きいときだけ拡張が取り込む。
type installedSettings struct {
	Endpoint string `json:"endpoint"`
	Token    string `json:"token"`
	Revision int64  `json:"revision"`
}

func writeInstalledSettings(cfg *config.Config, dir string, now time.Time) (string, error) {
	token, err := cfg.ResolveIngestToken()
	if err != nil {
		return "", err
	}
	body, err := json.MarshalIndent(installedSettings{
		Endpoint: "http://" + cfg.IngestAddr + "/ingest",
		Token:    token,
		Revision: now.UnixMilli(),
	}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", i18n.Error("SETUP_EXT_DIR_CREATE_FAILED", "path", dir, "err", err)
	}
	path := filepath.Join(dir, InstalledSettingsFileName)
	if err := os.WriteFile(path, append(body, '\n'), 0o600); err != nil {
		return "", i18n.Error("SETUP_EXT_SETTINGS_WRITE_FAILED", "path", path, "err", err)
	}
	return path, nil
}

func waitFor(sys System, done func() bool) bool {
	sleep := sys.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	for range 80 { // 250ms × 80 = 20秒
		if done() {
			return true
		}
		sleep(250 * time.Millisecond)
	}
	return done()
}

// hashPassword は gkill のログインに使うパスワードの sha256（16進の小文字）。空なら空。
func hashPassword(password string) string {
	if password == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(password))
	return hex.EncodeToString(sum[:])
}

func isTrue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "1", "yes", "on":
		return true
	}
	return false
}

func isOffValue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "off", "false", "0", "no":
		return true
	}
	return false
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func samePath(a string, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// kvWriter は key=value を1行ずつ書く。値の改行は空白にする（1行1項目の形を崩さない）。
type kvWriter struct {
	w   io.Writer
	err error
}

func newKVWriter(w io.Writer) *kvWriter { return &kvWriter{w: w} }

var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

func (k *kvWriter) put(key string, value string) {
	if k.err != nil {
		return
	}
	_, k.err = fmt.Fprintf(k.w, "%s=%s\n", key, lineBreaks.Replace(value))
}
