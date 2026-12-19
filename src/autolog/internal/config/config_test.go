package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeConfigFile はテスト用の config.env を書く。
func writeConfigFile(t *testing.T, home, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(home, ConfigFileName), []byte(content), 0o600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}
}

func TestLoadReadsConfigFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv(EnvHome, home)

	writeConfigFile(t, home, `# Android 用の設定
GKILL_BASE_URL=http://127.0.0.1:9999
GKILL_AUTO_USER_PREFIX=user_auto_
GKILL_AUTO_PASSWORD_SHA256=abc123
AUTOLOG_DEVICE=Phone
`)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.GkillBaseURL != "http://127.0.0.1:9999" {
		t.Errorf("GkillBaseURL = %s", cfg.GkillBaseURL)
	}
	if cfg.Device != "Phone" {
		t.Errorf("Device = %s, want Phone", cfg.Device)
	}
	if !cfg.UseAutoUsers() {
		t.Error("端末別ユーザーの設定として認識されなかった")
	}
	if got := cfg.GkillUserFor("Phone"); got != "user_auto_Phone" {
		t.Errorf("GkillUserFor = %s, want user_auto_Phone", got)
	}
}

// 環境変数が config.env より優先されること。
func TestEnvOverridesConfigFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv(EnvHome, home)
	t.Setenv(EnvDevice, "Laptop")

	writeConfigFile(t, home, "AUTOLOG_DEVICE=Phone\n")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Device != "Laptop" {
		t.Errorf("Device = %s, want Laptop (環境変数が優先されるはず)", cfg.Device)
	}
}

// config.env が無くても動くこと（PC は環境変数だけで動かす）。
func TestLoadWithoutConfigFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv(EnvHome, home)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.GkillBaseURL != DefaultGkillBaseURL {
		t.Errorf("GkillBaseURL = %s, want %s", cfg.GkillBaseURL, DefaultGkillBaseURL)
	}
}

func TestLoadConfigFileIgnoresCommentsAndBlanks(t *testing.T) {
	home := t.TempDir()
	writeConfigFile(t, home, "\n# コメント\n\nGKILL_USER=user\n値のない行\n  GKILL_INSECURE = true  \n")

	settings, err := loadConfigFile(filepath.Join(home, ConfigFileName))
	if err != nil {
		t.Fatalf("loadConfigFile: %v", err)
	}
	if settings["GKILL_USER"] != "user" {
		t.Errorf("GKILL_USER = %q", settings["GKILL_USER"])
	}
	// 前後の空白は取り除く。
	if settings["GKILL_INSECURE"] != "true" {
		t.Errorf("GKILL_INSECURE = %q", settings["GKILL_INSECURE"])
	}
	if len(settings) != 2 {
		t.Errorf("読み込んだ件数 = %d, want 2: %#v", len(settings), settings)
	}
}

// Windows のエディタで保存した BOM 付きファイルでも先頭行を読めること。
func TestLoadConfigFileHandlesBOM(t *testing.T) {
	home := t.TempDir()
	writeConfigFile(t, home, "\ufeffGKILL_USER=user\n")

	settings, err := loadConfigFile(filepath.Join(home, ConfigFileName))
	if err != nil {
		t.Fatalf("loadConfigFile: %v", err)
	}
	if settings["GKILL_USER"] != "user" {
		t.Errorf("BOM 付きの先頭行を読めていない: %#v", settings)
	}
}

// スクリーンショットの撮影間隔。設定しなければ毎時00分だったころと同じ1時間。
func TestScreenshotIntervalDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv(EnvHome, home)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ScreenshotInterval != time.Hour {
		t.Errorf("ScreenshotInterval = %s, want 1h", cfg.ScreenshotInterval)
	}
}

func TestScreenshotIntervalFromConfigFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv(EnvHome, home)

	writeConfigFile(t, home, "AUTOLOG_SCREENSHOT_INTERVAL=15m\n")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ScreenshotInterval != 15*time.Minute {
		t.Errorf("ScreenshotInterval = %s, want 15m", cfg.ScreenshotInterval)
	}
}

// 単位を書き忘れやすいので、数値だけなら秒として読む。
func TestScreenshotIntervalAcceptsBareSeconds(t *testing.T) {
	home := t.TempDir()
	t.Setenv(EnvHome, home)
	t.Setenv(EnvScreenshotInterval, "90")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ScreenshotInterval != 90*time.Second {
		t.Errorf("ScreenshotInterval = %s, want 90s", cfg.ScreenshotInterval)
	}
}

// 範囲外の値と読めない値は、PC に負荷をかけすぎないよう丸める。
func TestScreenshotIntervalIsClamped(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"短すぎる", "1s", MinScreenshotInterval},
		{"長すぎる", "48h", MaxScreenshotInterval},
		{"負", "-5m", DefaultScreenshotInterval},
		{"零", "0", DefaultScreenshotInterval},
		{"読めない", "まいじ", DefaultScreenshotInterval},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv(EnvHome, home)
			t.Setenv(EnvScreenshotInterval, c.value)

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.ScreenshotInterval != c.want {
				t.Errorf("%q -> %s, want %s", c.value, cfg.ScreenshotInterval, c.want)
			}
		})
	}
}

// GKILL_AUTH を書いていない（手動で入れた）設定は、今までどおりほかのキーからログイン方法を決める。
func TestResolveAuthMode(t *testing.T) {
	cases := []struct {
		name     string
		explicit string
		prefix   string
		password string
		want     AuthMode
		wantErr  bool
	}{
		{name: "書いていない・プレフィックスとパスワードあり", prefix: "user_auto_", password: "abc", want: AuthAutoUsers},
		{name: "書いていない・プレフィックスだけ", prefix: "user_auto_", want: AuthPassword},
		{name: "書いていない・何も無い", want: AuthPassword},
		{name: "local_session は読めない値", explicit: "local_session", wantErr: true},
		{name: "大文字と空白", explicit: " Password ", want: AuthPassword},
		{name: "auto_users を書いた", explicit: "auto_users", want: AuthAutoUsers},
		{name: "読めない値", explicit: "oauth", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := resolveAuthMode(c.explicit, c.prefix, c.password)
			if c.wantErr {
				if err == nil {
					t.Fatalf("エラーにならなかった（%q）", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveAuthMode: %v", err)
			}
			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// 集める対象のキーを書いていなければ全部集める。off などで書いたものだけ止める。
func TestLoadCollectTargets(t *testing.T) {
	home := t.TempDir()
	t.Setenv(EnvHome, home)
	t.Setenv(EnvDevice, "Laptop")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Collect != (CollectTargets{}) {
		t.Fatalf("キーを書いていないのに止まっている対象がある: %+v", cfg.Collect)
	}

	writeConfigFile(t, home, "AUTOLOG_COLLECT_WIFI=off\nAUTOLOG_COLLECT_BROWSING=false\nAUTOLOG_COLLECT_APP=on\nAUTOLOG_COLLECT_PLAYBACK=0\nAUTOLOG_COLLECT_SCREENSHOT=typo\n")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := CollectTargets{SkipWifi: true, SkipBrowsing: true, SkipPlayback: true}
	if cfg.Collect != want {
		t.Errorf("Collect = %+v, want %+v", cfg.Collect, want)
	}
}

// --home は AUTOLOG_HOME より優先する（タスクの XML には環境変数を書けないため）。
func TestHomeOverride(t *testing.T) {
	envHome := t.TempDir()
	flagHome := t.TempDir()
	t.Setenv(EnvHome, envHome)
	t.Setenv(EnvDevice, "Laptop")
	SetHomeOverride(flagHome)
	t.Cleanup(func() { SetHomeOverride("") })

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Home != flagHome {
		t.Errorf("Home = %s, want %s", cfg.Home, flagHome)
	}
}
