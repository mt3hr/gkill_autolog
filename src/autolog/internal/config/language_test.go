package config

import (
	"testing"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// config.env の言語を読み、利用者に見える文言の言語にもする。
func TestLoadReadsLanguage(t *testing.T) {
	restore := i18n.SetOSLanguageForTesting("ja")
	defer restore()
	defer i18n.SetLanguage("")

	home := t.TempDir()
	t.Setenv(EnvHome, home)
	t.Setenv(EnvDevice, "Laptop")
	writeConfigFile(t, home, EnvLanguage+"=fr-FR\n")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Language != "fr" || cfg.RecordLanguage() != "fr" {
		t.Errorf("Language = %q / RecordLanguage = %q, want fr", cfg.Language, cfg.RecordLanguage())
	}
	if got := i18n.Language(); got != "fr" {
		t.Errorf("文言の言語 = %q, want fr", got)
	}
}

// 書いていない・対応外の値なら OS の言語に合わせる。
func TestLoadLanguageFallsBackToOS(t *testing.T) {
	restore := i18n.SetOSLanguageForTesting("ko")
	defer restore()
	defer i18n.SetLanguage("")

	for _, content := range []string{"", EnvLanguage + "=pt\n"} {
		home := t.TempDir()
		t.Setenv(EnvHome, home)
		t.Setenv(EnvDevice, "Laptop")
		writeConfigFile(t, home, content)

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Language != "" || cfg.RecordLanguage() != "ko" {
			t.Errorf("%q: Language = %q / RecordLanguage = %q, want \"\" / ko", content, cfg.Language, cfg.RecordLanguage())
		}
		if got := i18n.Language(); got != "ko" {
			t.Errorf("%q: 文言の言語 = %q, want ko", content, got)
		}
	}
}

// 設定のエラーも、設定に書いた言語で出す（エラーを出す前に言語を決める）。
func TestLoadErrorUsesConfiguredLanguage(t *testing.T) {
	restore := i18n.SetOSLanguageForTesting("ja")
	defer restore()
	defer i18n.SetLanguage("")

	home := t.TempDir()
	t.Setenv(EnvHome, home)
	t.Setenv(EnvDevice, "Laptop")
	writeConfigFile(t, home, EnvLanguage+"=en\n"+EnvGkillAuth+"=unknown\n")

	_, err := Load()
	if err == nil {
		t.Fatal("読めない GKILL_AUTH で通った")
	}
	want := i18n.T("en", "CONFIG_AUTH_INVALID", "key", EnvGkillAuth, "value", `"unknown"`, "password", AuthPassword, "auto_users", AuthAutoUsers)
	if err.Error() != want {
		t.Errorf("エラー = %q, want %q", err.Error(), want)
	}
}
