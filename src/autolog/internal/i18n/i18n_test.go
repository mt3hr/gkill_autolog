package i18n

import (
	"errors"
	"testing"
)

// 訳が7言語そろっていること（キーの集合・空値・プレースホルダ）。
func TestCatalogIsComplete(t *testing.T) {
	if err := CheckCatalog(); err != nil {
		t.Fatal(err)
	}
}

// 訳全体の検査が、欠け・空・プレースホルダの違いを見つけること。
func TestCheckCatalogFindsProblems(t *testing.T) {
	if !samePlaceholders("{path}: {err}", "{err} ({path})") {
		t.Error("並び順だけ違うプレースホルダを違うと判定した")
	}
	if samePlaceholders("{path}: {err}", "{path}") {
		t.Error("プレースホルダの欠けを見逃した")
	}
}

func TestNormalizeLanguage(t *testing.T) {
	cases := map[string]string{
		"ja":          "ja",
		"ja-JP":       "ja",
		"ja_JP.UTF-8": "ja",
		"EN":          "en",
		"en-US":       "en",
		"zh-Hans-CN":  "zh",
		"zh_TW":       "zh",
		"de-DE@euro":  "de",
		"pt-BR":       "",
		"":            "",
		"  fr  ":      "fr",
	}
	for in, want := range cases {
		if got := NormalizeLanguage(in); got != want {
			t.Errorf("NormalizeLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDetectOSLanguage(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	list := func(values ...string) func() []string {
		return func() []string { return values }
	}
	cases := []struct {
		name     string
		goos     string
		env      map[string]string
		platform func() []string
		android  func() []string
		want     string
	}{
		{"windows は表示言語の API を環境変数より先に見る", "windows", map[string]string{"LANG": "en_US.UTF-8"}, list("ja-JP"), nil, "ja"},
		{"windows で API が空なら環境変数", "windows", map[string]string{"LANG": "fr_FR.UTF-8"}, list(), nil, "fr"},
		{"android は getprop を見る", "android", map[string]string{"LANG": "en_US.UTF-8"}, nil, list("ko-KR"), "ko"},
		{"android で getprop が空なら環境変数", "android", map[string]string{"LANG": "es_ES.UTF-8"}, nil, list(), "es"},
		{"linux は LC_ALL を LANG より先に見る", "linux", map[string]string{"LC_ALL": "de_DE.UTF-8", "LANG": "ja_JP.UTF-8"}, nil, nil, "de"},
		{"C と POSIX は指定なしとして飛ばす", "linux", map[string]string{"LC_ALL": "C", "LC_MESSAGES": "POSIX", "LANG": "C.UTF-8", "LANGUAGE": "zh_CN:en"}, nil, nil, "zh"},
		{"対応外の言語は英語にし、優先度の低い指定は見ない", "linux", map[string]string{"LC_ALL": "pt_BR.UTF-8", "LANG": "ja_JP.UTF-8"}, nil, nil, "en"},
		{"何も無ければ英語", "linux", nil, nil, nil, "en"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := detectOSLanguage(c.goos, env(c.env), c.platform, c.android); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// 設定の言語が優先で、無い・対応外なら OS の言語。
func TestResolveAndLanguage(t *testing.T) {
	restore := SetOSLanguageForTesting("ko")
	defer restore()
	defer SetLanguage("")

	if got := Resolve("fr"); got != "fr" {
		t.Errorf("Resolve(fr) = %q", got)
	}
	if got := Resolve("xx"); got != "ko" {
		t.Errorf("対応外は OS の言語 = %q, want ko", got)
	}
	if got := Resolve(""); got != "ko" {
		t.Errorf("未設定は OS の言語 = %q, want ko", got)
	}

	SetLanguage("")
	if got := Language(); got != "ko" {
		t.Errorf("Language() = %q, want ko", got)
	}
	SetLanguage("de-DE")
	if got := Language(); got != "de" {
		t.Errorf("Language() = %q, want de", got)
	}
	SetLanguage("pt")
	if got := Language(); got != "ko" {
		t.Errorf("対応外の設定は OS の言語 = %q, want ko", got)
	}
}

// 訳が無い言語は英語、キーが無ければキーそのもの（画面を空にしない）。プレースホルダは {name}。
func TestTFallbackAndPlaceholders(t *testing.T) {
	if got := T("xx", "TRAY_IMPORT_NOW"); got != T("en", "TRAY_IMPORT_NOW") {
		t.Errorf("未知の言語 = %q, want 英語", got)
	}
	if got := T("ja", "NO_SUCH_KEY"); got != "NO_SUCH_KEY" {
		t.Errorf("無いキー = %q", got)
	}
	if got := T("ja", "TRAY_STATUS_DEVICE", "device", "TestPC"); got != "端末名: TestPC" {
		t.Errorf("埋め込んだ結果 = %q", got)
	}
	// 埋め込む値に {…} があっても、もう一度は展開しない。
	if got := T("en", "TRAY_STATUS_DEVICE", "device", "{device}"); got != "Device: {device}" {
		t.Errorf("値の中の {…} = %q", got)
	}
}

// Error は埋め込んだエラーを errors.Is で辿れるようにする（fmt.Errorf の %w と同じ）。
func TestErrorWrapsErrors(t *testing.T) {
	restore := SetOSLanguageForTesting("ja")
	defer restore()
	cause := errors.New("cause")
	err := Error("CONFIG_FILE_READ_FAILED", "path", "settings.env", "err", cause)
	if !errors.Is(err, cause) {
		t.Error("errors.Is で元のエラーを辿れない")
	}
	if got, want := err.Error(), "設定ファイルを読めない settings.env: cause"; got != want {
		t.Errorf("本文 = %q, want %q", got, want)
	}
}

// どの言語でも、記録の値の見出しは区切りで終わる（値をそのまま後ろに付けるので、詰まって読めなくならない）。
func TestRecordNotificationLabelsEndWithSeparator(t *testing.T) {
	for _, lang := range SupportedLanguages {
		for _, key := range []string{"RECORD_NOTIFICATION_APP", "RECORD_NOTIFICATION_TITLE", "RECORD_NOTIFICATION_BODY"} {
			text := []rune(T(lang, key))
			last := text[len(text)-1]
			if last != ' ' && last != '：' {
				t.Errorf("%s %s = %q（区切りで終わっていない）", lang, key, string(text))
			}
		}
	}
}
