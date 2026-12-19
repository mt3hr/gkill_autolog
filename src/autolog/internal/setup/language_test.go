package setup

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// applyWithLanguage は language を付けた入力で Apply を回す。Apply は画面に出す文言の言語を
// インストーラーの言語へ切り替える（プロセス全体の設定）ので、終わったら戻す。
func applyWithLanguage(t *testing.T, e *fakeEnv, input string) error {
	t.Helper()
	t.Cleanup(func() { i18n.SetLanguage("") })
	return Apply(context.Background(), e.system(), e.home, e.writeInput(input), io.Discard)
}

const languageTestInput = "target=same_pc\ndest=existing_user\nuser=testuser\npassword=test-password\ndevice=NewPC\n"

// インストーラーの言語は、config.env に言語のキーが無いときだけ書く。
func TestApplyWritesLanguageWhenAbsent(t *testing.T) {
	e := newFakeEnv(t)
	if err := applyWithLanguage(t, e, languageTestInput+"language=fr\n"); err != nil {
		t.Fatal(err)
	}
	if got := e.config()[config.EnvLanguage]; got != "fr" {
		t.Errorf("%s = %q, want fr", config.EnvLanguage, got)
	}
}

// 再インストール・修復・設定の変更では、利用者が選んだ言語を上書きしない（別の言語のインストーラーで入れ直しても）。
func TestApplyKeepsExistingLanguage(t *testing.T) {
	e := newFakeEnv(t)
	if err := applyWithLanguage(t, e, languageTestInput+"language=de\n"); err != nil {
		t.Fatal(err)
	}
	if err := applyWithLanguage(t, e, languageTestInput+"language=ko\n"); err != nil {
		t.Fatal(err)
	}
	if got := e.config()[config.EnvLanguage]; got != "de" {
		t.Errorf("%s = %q, want de（2回目のインストーラーの言語で上書きした）", config.EnvLanguage, got)
	}
}

// 空の値（OS の言語に合わせる）も利用者の選択として残す。
func TestApplyKeepsEmptyLanguage(t *testing.T) {
	e := newFakeEnv(t)
	path := filepath.Join(e.home, config.ConfigFileName)
	if err := os.WriteFile(path, []byte(config.EnvLanguage+"=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := applyWithLanguage(t, e, languageTestInput+"language=es\n"); err != nil {
		t.Fatal(err)
	}
	cfg := e.config()
	if value, ok := cfg[config.EnvLanguage]; !ok || value != "" {
		t.Errorf("%s = %q (ok=%v), want 空のまま", config.EnvLanguage, value, ok)
	}
}

// 言語を渡されないとき・対応外の値のときは書かない（OS の言語に合わせたまま）。
func TestApplyWithoutLanguageDoesNotWrite(t *testing.T) {
	for _, input := range []string{languageTestInput, languageTestInput + "language=pt\n"} {
		e := newFakeEnv(t)
		if err := applyWithLanguage(t, e, input); err != nil {
			t.Fatal(err)
		}
		if value, ok := e.config()[config.EnvLanguage]; ok {
			t.Errorf("%s = %q を書いた（入力 %q）", config.EnvLanguage, value, input)
		}
	}
}

// 画面に出すエラーはインストーラーの言語で出す。
func TestApplyErrorsUseInstallerLanguage(t *testing.T) {
	e := newFakeEnv(t)
	err := applyWithLanguage(t, e, "target=remote\ndest=existing_user\ndevice=NewPC\nlanguage=en\n")
	if err == nil {
		t.Fatal("URL が空なのに通った")
	}
	if want := i18n.T("en", "SETUP_BASE_URL_EMPTY"); err.Error() != want {
		t.Errorf("エラー = %q, want %q", err.Error(), want)
	}
	if strings.ContainsAny(err.Error(), "つなぐ") {
		t.Errorf("英語のインストーラーで日本語のエラーを出した: %q", err.Error())
	}
}
