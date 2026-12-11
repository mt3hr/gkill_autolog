package gkillclient

import (
	"os"
	"testing"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// TestMain は OS の言語を ja に固定する。このパッケージのテストは日本語の文言を見ており、
// 設定に言語が無いときの文言は OS の言語で決まる（CI の Linux は英語、手元は日本語）ため。
func TestMain(m *testing.M) {
	restore := i18n.SetOSLanguageForTesting("ja")
	code := m.Run()
	restore()
	os.Exit(code)
}
