package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/autostart"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/localgkill"
)

// テストの固定時刻（合成値）
var fixedNow = time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)

// linkCall は LinkLocal（管理者で入って端末別の利用者を整える）の呼び出し。
type linkCall struct {
	login localgkill.AdminLogin
	req   localgkill.LinkRequest
}

// fakeEnv は System の外の世界（タスク・gkill）を記録する。
type fakeEnv struct {
	t        *testing.T
	home     string
	links    []linkCall
	probeErr error
	hasLocal bool
	tasks    map[string]TaskInfo
	calls    []string
	loginErr error
	logins   int
}

func newFakeEnv(t *testing.T) *fakeEnv {
	return &fakeEnv{
		t:        t,
		home:     t.TempDir(),
		hasLocal: true,
		tasks:    map[string]TaskInfo{},
	}
}

func (e *fakeEnv) system() System {
	return System{
		FindLocalGkill: func() (LocalGkill, bool) {
			if !e.hasLocal {
				return LocalGkill{}, false
			}
			return LocalGkill{Server: `C:\gkill\gkill_server.exe`, Home: `C:\gkill_home`}, true
		},
		EnvOverrides: func() []string { return nil },
		QueryTask: func(_ context.Context, name string) (TaskInfo, bool) {
			task, ok := e.tasks[name]
			return task, ok
		},
		DeleteTask: func(_ context.Context, name string) error {
			e.calls = append(e.calls, "delete "+name)
			delete(e.tasks, name)
			return nil
		},
		EndTask: func(_ context.Context, name string) { e.calls = append(e.calls, "end "+name) },
		ProbeLocal: func(_ context.Context, candidates []localgkill.Endpoint) (localgkill.Endpoint, error) {
			if e.probeErr != nil {
				return localgkill.Endpoint{}, e.probeErr
			}
			// 試した順に https の方で応答した、とする。
			return candidates[len(candidates)-1], nil
		},
		LinkLocal: func(_ context.Context, _ LocalGkill, _ localgkill.Endpoint, login localgkill.AdminLogin, req localgkill.LinkRequest) (localgkill.LinkResult, bool, error) {
			e.links = append(e.links, linkCall{login: login, req: req})
			e.calls = append(e.calls, "link")
			prefix := firstNonEmpty(req.UserPrefix, "testuser_auto_")
			result := localgkill.LinkResult{
				UserPrefix:    prefix,
				AutoUser:      prefix + req.Device,
				MainUser:      firstNonEmpty(req.MainUser, "testuser"),
				ScreenshotDir: `C:\gkill_data\` + prefix + req.Device + `\AutoScreenshot_` + req.Device,
			}
			if req.ResetPassword {
				result.PasswordSHA256 = strings.Repeat("b", 64)
			}
			return result, login.Reset, nil
		},
		CheckLogin: func(context.Context, *config.Config) error {
			e.logins++
			e.calls = append(e.calls, "login")
			return e.loginErr
		},
		Controller: func(prefix string) *autostart.Controller {
			return &autostart.Controller{
				Prefix:  prefix,
				ExePath: `C:\autolog\autologw.exe`,
				UserID:  `DOMAIN\testuser`,
				TempDir: e.t.TempDir(),
				Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
					if args[0] == "/Query" {
						return nil, errors.New("not found")
					}
					e.calls = append(e.calls, name+" "+args[0]+" "+args[2])
					return nil, nil
				},
				Sleep: func(time.Duration) {},
			}
		},
		CollectRunning: func() bool { return false },
		DefaultDevice:  func() string { return "HostPC" },
		Now:            func() time.Time { return fixedNow },
		Sleep:          func(time.Duration) {},
		Version:        "1.2.3",
	}
}

func (e *fakeEnv) writeInput(content string) string {
	path := filepath.Join(e.t.TempDir(), "input.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		e.t.Fatal(err)
	}
	return path
}

func (e *fakeEnv) config() map[string]string {
	settings, err := config.ReadSettingsFile(filepath.Join(e.home, config.ConfigFileName))
	if err != nil {
		e.t.Fatal(err)
	}
	return settings
}

func detect(t *testing.T, e *fakeEnv, prefix string) map[string]string {
	var out bytes.Buffer
	if err := Detect(context.Background(), e.system(), e.home, prefix, &out); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for line := range strings.SplitSeq(out.String(), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			values[key] = value
		}
	}
	return values
}

func TestDetectFreshWithLocalGkill(t *testing.T) {
	e := newFakeEnv(t)
	got := detect(t, e, autostart.DefaultPrefix)
	want := map[string]string{
		"config_exists":              "false",
		"local_gkill":                "true",
		"local_gkill_base_url":       "https://127.0.0.1:9999",
		"local_gkill_insecure":       "true",
		"initial.device":             "HostPC",
		"initial.device_locked":      "false",
		"initial.target":             TargetSamePC,
		"initial.dest":               DestAutoUsers,
		"initial.user":               "",
		"initial.main_user":          "",
		"initial.admin_user":         DefaultAdminUser,
		"initial.admin_needed":       "true",
		"initial.quick_available":    "true",
		"initial.import_time":        autostart.DefaultImportTime,
		"initial.ingest_port":        "19921",
		"initial.collect_wifi":       "on",
		"initial.collect_screenshot": "on",
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s = %q, want %q", key, got[key], value)
		}
	}
}

// gkill が動いていなくても、同じ PC の選択肢は出したまま知らせる。
func TestDetectGkillNotRunning(t *testing.T) {
	e := newFakeEnv(t)
	e.probeErr = errors.New("同じ PC の gkill が応答しない")
	got := detect(t, e, autostart.DefaultPrefix)
	if got["local_gkill_error"] == "" || got["initial.target"] != TargetSamePC || got["initial.quick_available"] != "true" {
		t.Errorf("got = %v", got)
	}
}

// skipUnlessWindows は、タスクスケジューラの引数にある Windows のパスを読むテストで使う。
func skipUnlessWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("手動で登録したタスクからの引き継ぎは Windows だけ")
	}
}

// 手動で入れた環境の autolog.env から端末名と取り込み先の形を引き継ぐ。パスワードの値は出さない。
func TestDetectLegacyInstall(t *testing.T) {
	skipUnlessWindows(t)
	e := newFakeEnv(t)
	scripts := t.TempDir()
	env := "\ufeffAUTOLOG_DEVICE=LegacyPC\nGKILL_BASE_URL=https://127.0.0.1:9999\nGKILL_AUTO_USER_PREFIX=testuser_auto_\nGKILL_AUTO_PASSWORD_SHA256=" + strings.Repeat("c", 64) + "\nAUTOLOG_COLLECT_WIFI=off\n"
	if err := os.WriteFile(filepath.Join(scripts, "autolog.env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	e.tasks[legacyCollectTask] = TaskInfo{
		Command:   `powershell.exe`,
		Arguments: `-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File "` + filepath.Join(scripts, "run_collect.ps1") + `"`,
	}

	got := detect(t, e, autostart.DefaultPrefix)
	for key, value := range map[string]string{
		"legacy_tasks":              legacyCollectTask,
		"initial.device":            "LegacyPC",
		"initial.device_locked":     "true",
		"initial.dest":              DestAutoUsers,
		"initial.auto_prefix":       "testuser_auto_",
		"initial.has_auto_password": "true",
		"initial.admin_needed":      "false",
		"initial.target":            TargetSamePC,
		"initial.collect_wifi":      "off",
	} {
		if got[key] != value {
			t.Errorf("%s = %q, want %q", key, got[key], value)
		}
	}
	for key, value := range got {
		if strings.Contains(value, strings.Repeat("c", 64)) {
			t.Errorf("%s にパスワードの sha256 が出た", key)
		}
	}

	// 試験用のプレフィックスで入れるときは、本番の手動のタスクを見ない。
	if got := detect(t, e, "gkill_autolog_test"); got["legacy_tasks"] != "" || got["initial.device"] != "HostPC" {
		t.Errorf("試験用のプレフィックスで手動のタスクを見つけた: %v", got)
	}
}

func TestApplySamePCExistingUser(t *testing.T) {
	e := newFakeEnv(t)
	extDir := t.TempDir()
	input := e.writeInput("target=same_pc\ndest=existing_user\nuser=testuser\npassword=test-password\ndevice=NewPC\nimport_time=05:00\ningest_port=19922\ncollect_wifi=off\ncollect_app=on\nchrome_ext_dir=" + extDir + "\n")

	var out bytes.Buffer
	if err := Apply(context.Background(), e.system(), e.home, input, &out); err != nil {
		t.Fatalf("Apply: %v\n%s", err, out.String())
	}
	if _, err := os.Stat(input); !errors.Is(err, os.ErrNotExist) {
		t.Error("入力のファイル（パスワードを含みうる）が残っている")
	}
	cfg := e.config()
	for key, value := range map[string]string{
		config.EnvDevice:              "NewPC",
		config.EnvGkillAuth:           "password",
		config.EnvGkillUser:           "testuser",
		config.EnvGkillPasswordSHA256: hashPassword("test-password"),
		config.EnvGkillLocalServer:    `C:\gkill\gkill_server.exe`,
		config.EnvGkillLocalHome:      `C:\gkill_home`,
		config.EnvGkillBaseURL:        "https://127.0.0.1:9999",
		config.EnvGkillInsecure:       "true",
		config.EnvImportTime:          "05:00",
		config.EnvIngestAddr:          "127.0.0.1:19922",
		config.EnvCollectWifi:         "off",
		config.EnvCollectApp:          "on",
	} {
		if cfg[key] != value {
			t.Errorf("%s = %q, want %q", key, cfg[key], value)
		}
	}
	if _, ok := cfg[config.EnvGkillLocalScreenshotDir]; ok {
		t.Error("今ある利用者なのにスクリーンショットの転送先を書いた")
	}

	// 確かめる → 止める → タスクを登録 → 起動、の順
	want := []string{"login", "schtasks /Create gkill_autolog_tray", "schtasks /Create gkill_autolog_import", "schtasks /Run gkill_autolog_tray"}
	if !slices.Equal(e.calls, want) {
		t.Errorf("calls = %v, want %v", e.calls, want)
	}

	var settings installedSettings
	body, err := os.ReadFile(filepath.Join(extDir, InstalledSettingsFileName))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Endpoint != "http://127.0.0.1:19922/ingest" || settings.Token == "" || settings.Revision != fixedNow.UnixMilli() {
		t.Errorf("installed_settings = %+v", settings)
	}
}

// 2回目（修復・設定の変更）でも同じ結果になる。端末名は入力で変えようとしても変わらない。
func TestApplyIsIdempotentAndKeepsDevice(t *testing.T) {
	e := newFakeEnv(t)
	first := "target=same_pc\ndest=existing_user\nuser=testuser\npassword=test-password\ndevice=FirstPC\n"
	if err := Apply(context.Background(), e.system(), e.home, e.writeInput(first), io.Discard); err != nil {
		t.Fatal(err)
	}
	before := e.config()
	second := "target=same_pc\ndest=existing_user\nuser=testuser\ndevice=RenamedPC\n"
	if err := Apply(context.Background(), e.system(), e.home, e.writeInput(second), io.Discard); err != nil {
		t.Fatal(err)
	}
	after := e.config()
	if after[config.EnvDevice] != "FirstPC" {
		t.Errorf("端末名が変わった: %q", after[config.EnvDevice])
	}
	if len(before) != len(after) || after[config.EnvGkillPasswordSHA256] != before[config.EnvGkillPasswordSHA256] {
		t.Errorf("2回目で設定が変わった: %v → %v", before, after)
	}
}

// 入れなければ、何も止めず・何も書かずに戻る。
func TestApplyStopsNothingWhenLoginFails(t *testing.T) {
	e := newFakeEnv(t)
	e.loginErr = errors.New("ERR000002")
	input := e.writeInput("target=remote\ndest=existing_user\nbase_url=https://192.0.2.1:9999\nuser=testuser\npassword=test-password\ndevice=NewPC\n")
	if err := Apply(context.Background(), e.system(), e.home, input, io.Discard); err == nil {
		t.Fatal("入れなかったのに成功した")
	}
	if !slices.Equal(e.calls, []string{"login"}) {
		t.Errorf("確かめた後に何かした: %v", e.calls)
	}
	if _, err := os.Stat(filepath.Join(e.home, config.ConfigFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Error("config.env を書いた")
	}
}

func TestApplyRemotePasswordHashes(t *testing.T) {
	e := newFakeEnv(t)
	input := e.writeInput("target=remote\ndest=existing_user\nbase_url=https://192.0.2.1:9999\ninsecure=true\nuser=testuser\npassword=test-password\ndevice=NewPC\nstart=false\n")
	if err := Apply(context.Background(), e.system(), e.home, input, io.Discard); err != nil {
		t.Fatal(err)
	}
	cfg := e.config()
	if cfg[config.EnvGkillAuth] != "password" || cfg[config.EnvGkillUser] != "testuser" {
		t.Errorf("auth = %q, user = %q", cfg[config.EnvGkillAuth], cfg[config.EnvGkillUser])
	}
	if cfg[config.EnvGkillPasswordSHA256] != hashPassword("test-password") || len(cfg[config.EnvGkillPasswordSHA256]) != 64 {
		t.Errorf("password = %q", cfg[config.EnvGkillPasswordSHA256])
	}
	if _, ok := cfg[config.EnvGkillLocalServer]; ok {
		t.Error("別の PC の gkill なのに同じ PC の gkill_server を残した")
	}
	if slices.Contains(e.calls, "schtasks /Run gkill_autolog_tray") {
		t.Error("start=false なのに起動した")
	}
}

// 同じ PC で端末別の専用利用者（デフォルト）: 管理者のパスワードで1回だけログインして用意する。管理者のパスワードは保存しない。
func TestApplySamePCAutoUsers(t *testing.T) {
	e := newFakeEnv(t)
	input := e.writeInput("target=same_pc\ndest=auto_users\nadmin_password=admin-password\ndevice=NewPC\n")
	if err := Apply(context.Background(), e.system(), e.home, input, io.Discard); err != nil {
		t.Fatal(err)
	}
	cfg := e.config()
	for key, value := range map[string]string{
		config.EnvGkillAuth:               "auto_users",
		config.EnvAutoUserPrefix:          "testuser_auto_",
		config.EnvAutoPasswordSHA256:      strings.Repeat("b", 64),
		config.EnvGkillMainUser:           "testuser",
		config.EnvGkillLocalScreenshotDir: `C:\gkill_data\testuser_auto_NewPC\AutoScreenshot_NewPC`,
		config.EnvGkillLocalServer:        `C:\gkill\gkill_server.exe`,
		config.EnvGkillBaseURL:            "https://127.0.0.1:9999",
		config.EnvGkillInsecure:           "true",
	} {
		if cfg[key] != value {
			t.Errorf("%s = %q, want %q", key, cfg[key], value)
		}
	}
	for key, value := range cfg {
		if strings.Contains(value, hashPassword("admin-password")) {
			t.Errorf("%s に管理者のパスワードを書いた", key)
		}
	}
	if len(e.links) != 1 {
		t.Fatalf("links = %+v", e.links)
	}
	link := e.links[0]
	if link.login.User != DefaultAdminUser || link.login.PasswordSHA256 != hashPassword("admin-password") || link.login.Reset {
		t.Errorf("login = %+v", link.login)
	}
	if !link.req.ResetPassword || link.req.Device != "NewPC" || link.req.MainUser != "" {
		t.Errorf("req = %+v", link.req)
	}
	// 整える → 確かめる（端末別の利用者で入る）→ タスク、の順
	if slices.Index(e.calls, "link") > slices.Index(e.calls, "login") {
		t.Errorf("calls = %v", e.calls)
	}

	// 設定を変えるだけなら管理者は要らず、gkill に触らない。
	input = e.writeInput("target=same_pc\ndest=auto_users\ncollect_wifi=off\n")
	if err := Apply(context.Background(), e.system(), e.home, input, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(e.links) != 1 {
		t.Errorf("設定を変えるだけなのに gkill を触った: %+v", e.links)
	}
	if after := e.config(); after[config.EnvAutoPasswordSHA256] != strings.Repeat("b", 64) || after[config.EnvGkillLocalScreenshotDir] == "" {
		t.Errorf("2回目で失った: %v", after)
	}

	// 管理者のパスワードが分からないときは再設定する。端末別の利用者のパスワードは手元にあるので再設定しない。
	input = e.writeInput("target=same_pc\ndest=auto_users\nadmin_reset=true\n")
	var out bytes.Buffer
	if err := Apply(context.Background(), e.system(), e.home, input, &out); err != nil {
		t.Fatal(err)
	}
	if len(e.links) != 2 || !e.links[1].login.Reset || e.links[1].req.ResetPassword || e.links[1].req.UserPrefix != "testuser_auto_" {
		t.Errorf("links = %+v", e.links)
	}
	if !strings.Contains(out.String(), "再設定した") {
		t.Errorf("管理者のパスワードを再設定したことを知らせていない: %s", out.String())
	}
}

// 初めて整えるときに管理者のパスワードが無ければ、何もせずに戻る。
func TestApplyAutoUsersNeedsAdmin(t *testing.T) {
	e := newFakeEnv(t)
	input := e.writeInput("target=same_pc\ndest=auto_users\ndevice=NewPC\n")
	if err := Apply(context.Background(), e.system(), e.home, input, io.Discard); err == nil {
		t.Fatal("管理者のパスワードが無いのに成功した")
	}
	if len(e.calls) != 0 {
		t.Errorf("calls = %v", e.calls)
	}
}

// 手動で入れた環境から移る: 端末名・パスワード・未対応のキーを引き継ぎ、古いタスクを止めて消す。
func TestApplyMigratesLegacyInstall(t *testing.T) {
	skipUnlessWindows(t)
	e := newFakeEnv(t)
	scripts := t.TempDir()
	env := "AUTOLOG_DEVICE=LegacyPC\nAUTOLOG_HOME=C:\\somewhere\nGKILL_AUTO_USER_PREFIX=testuser_auto_\nGKILL_AUTO_PASSWORD_SHA256=" + strings.Repeat("c", 64) + "\nAUTOLOG_ALLOWED_DEVICES=PhoneA\n"
	if err := os.WriteFile(filepath.Join(scripts, "autolog.env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	args := `-NoProfile -File "` + filepath.Join(scripts, "run_collect.ps1") + `"`
	e.tasks[legacyCollectTask] = TaskInfo{Command: "powershell.exe", Arguments: args}
	e.tasks[legacyImportTask] = TaskInfo{Command: "powershell.exe", Arguments: `-NoProfile -File "` + filepath.Join(scripts, "run_import.ps1") + `"`}

	input := e.writeInput("target=same_pc\ndest=auto_users\ndevice=ShouldNotWin\n")
	if err := Apply(context.Background(), e.system(), e.home, input, io.Discard); err != nil {
		t.Fatal(err)
	}
	cfg := e.config()
	if cfg[config.EnvDevice] != "LegacyPC" {
		t.Errorf("端末名 = %q, want LegacyPC（引き継がないと記録が別の端末に分かれる）", cfg[config.EnvDevice])
	}
	if cfg[config.EnvAutoPasswordSHA256] != strings.Repeat("c", 64) || cfg[config.EnvAllowedDevices] != "PhoneA" {
		t.Errorf("引き継ぎが足りない: %v", cfg)
	}
	if _, ok := cfg[config.EnvHome]; ok {
		t.Error("環境変数でしか指定できない AUTOLOG_HOME を config.env へコピーした")
	}
	if cfg[config.EnvGkillAuth] != "auto_users" || cfg[config.EnvAutoUserPrefix] != "testuser_auto_" {
		t.Errorf("取り込み先の形を引き継いでいない: %v", cfg)
	}
	if len(e.links) != 0 {
		t.Error("手動で設定した端末別の利用者がいるのに、管理者なしで gkill を触ろうとした")
	}
	for _, want := range []string{"end " + legacyCollectTask, "delete " + legacyCollectTask, "delete " + legacyImportTask} {
		if !slices.Contains(e.calls, want) {
			t.Errorf("%s をしていない: %v", want, e.calls)
		}
	}
	// 古い取り込みのタスクを消してから、新しいものを登録する（名前が同じ）。
	if slices.Index(e.calls, "delete "+legacyImportTask) > slices.Index(e.calls, "schtasks /Create gkill_autolog_import") {
		t.Errorf("順序が逆: %v", e.calls)
	}
}

// 閲覧も再生も止めたら、拡張の設定を書かない。
func TestApplySkipsChromeSettingsWhenBothOff(t *testing.T) {
	e := newFakeEnv(t)
	extDir := t.TempDir()
	input := e.writeInput("target=same_pc\ndest=existing_user\nuser=testuser\npassword=test-password\ndevice=NewPC\ncollect_browsing=off\ncollect_playback=off\nchrome_ext_dir=" + extDir + "\n")
	if err := Apply(context.Background(), e.system(), e.home, input, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(extDir, InstalledSettingsFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Error("閲覧も再生も止めたのに拡張の設定を書いた")
	}
}

// 今ある利用者へ書くにはパスワードが要る。別の利用者に替えたら、前の利用者のパスワードを使い回さない。
func TestApplyExistingUserNeedsPassword(t *testing.T) {
	e := newFakeEnv(t)
	if err := Apply(context.Background(), e.system(), e.home, e.writeInput("target=same_pc\ndest=existing_user\nuser=testuser\ndevice=NewPC\n"), io.Discard); err == nil {
		t.Fatal("パスワードが無いのに成功した")
	}
	if err := Apply(context.Background(), e.system(), e.home, e.writeInput("target=same_pc\ndest=existing_user\nuser=testuser\npassword=test-password\ndevice=NewPC\n"), io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), e.system(), e.home, e.writeInput("target=same_pc\ndest=existing_user\nuser=testuser2\n"), io.Discard); err == nil {
		t.Fatal("別の利用者に前の利用者のパスワードを使い回した")
	}
}

func TestLegacyEnvPath(t *testing.T) {
	cases := map[string]string{
		`-NoProfile -File "C:\repo\src\scripts\run_collect.ps1"`:         `C:\repo\src\scripts\autolog.env`,
		`-File C:\repo\run_import.ps1`:                                   `C:\repo\autolog.env`,
		`-File "C:\repo\run_collect.ps1" -EnvFile "D:\conf\autolog.env"`: `D:\conf\autolog.env`,
		`-NoProfile -Command Get-Date`:                                   "",
	}
	for args, want := range cases {
		if got := legacyEnvPath(args); got != want {
			t.Errorf("legacyEnvPath(%q) = %q, want %q", args, got, want)
		}
	}
}

func TestParseTaskXMLReadsUTF16(t *testing.T) {
	xml := `<Task><Actions><Exec><Command>powershell.exe</Command><Arguments>-File "C:\a b\run.ps1" &amp; x</Arguments></Exec></Actions></Task>`
	units := []byte{0xFF, 0xFE}
	for _, r := range xml {
		units = append(units, byte(r), 0)
	}
	got := parseTaskXML(units)
	if got.Command != "powershell.exe" || got.Arguments != `-File "C:\a b\run.ps1" & x` {
		t.Errorf("got %+v", got)
	}
}
