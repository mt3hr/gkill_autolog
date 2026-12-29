package upload

import (
	"os"
	"testing"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// TestMain は OS の言語を ja に、端末のタイムゾーンを +09:00 に固定する。
// 位置情報の日付の分け方が端末のタイムゾーンで変わるため。
func TestMain(m *testing.M) {
	restore := i18n.SetOSLanguageForTesting("ja")
	time.Local = time.FixedZone("JST", 9*60*60)
	code := m.Run()
	restore()
	os.Exit(code)
}
