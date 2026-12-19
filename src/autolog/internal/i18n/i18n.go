// Package i18n は autolog の多言語対応（gkill と同じ7言語: ja en zh ko es fr de）。
//
// 言語は設定（config.env または環境変数の AUTOLOG_LANGUAGE）で決まる。空・対応外の値なら OS の言語に合わせ、
// OS の言語が7言語のどれでもなければ英語にする。Windows のインストーラーは選ばれた言語を
// `autolog setup apply --language` 経由で config.env に書く（キーが無いときだけ。利用者が選んだ言語は上書きしない）。
//
// 訳は locales/<言語>.json（gkill 本体の src/locales と同じ、入れ子の無いキーと値の JSON。プレースホルダは {name}）に置き、
// go:embed でバイナリへ埋め込む。設計は gkill のプラグイン SDK（src/server/gkill/plugin/sdk/i18n.go）をコピーしたもの
// （autolog は gkill のモジュールに依存しないので、コピーして持つ）。
//
// 訳すのは2種類:
//   - gkill へ書く記録の値（normalize が組み立てるタイトル・本文）。書く時点の言語で書く。
//     書いた後の記録は書き換えない（書き込み履歴が持っている）。言語を指定して使うので T を使う
//   - 利用者に見える文言（トレイ・status・import の要約・設定とインストーラーのエラー）。M と Error を使う
//
// **ID・重複判定・書き込み履歴のキーには訳した文字列を混ぜないこと。** 言語を変えると ID が変わり、
// 同じ記録が別の Kyou として二重に書かれる（normalize の makeID・通知の内容ハッシュ）。
// ログの行（slog）は内部の診断なので訳さない。
package i18n

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// SupportedLanguages は対応する言語（gkill 本体と同じ7言語）。
var SupportedLanguages = []string{"ja", "en", "zh", "ko", "es", "fr", "de"}

// FallbackLanguage は OS の言語が対応外のとき・訳が欠けているときに使う言語。
const FallbackLanguage = "en"

// NormalizeLanguage は "ja-JP"・"ja_JP.UTF-8"・"zh-Hans-CN"・"EN" のような値を対応言語のコードにする。
// 対応外・空なら "" を返す。
func NormalizeLanguage(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	// "ja_JP.UTF-8@euro" → "ja"
	base := strings.ToLower(value)
	if i := strings.IndexAny(base, "-_.@"); i >= 0 {
		base = base[:i]
	}
	if slices.Contains(SupportedLanguages, base) {
		return base
	}
	return ""
}

// Resolve は設定に書かれた言語から、使う言語を決める。書かれていない・対応外なら OS の言語。
func Resolve(configured string) string {
	if lang := NormalizeLanguage(configured); lang != "" {
		return lang
	}
	return OSLanguage()
}

var (
	currentMu       sync.RWMutex
	currentLanguage string
)

// SetLanguage は利用者に見える文言（M・Error）の言語を決める。"" や対応外なら OS の言語に合わせる。
// config.Load が設定を読んだときに呼ぶ。
func SetLanguage(lang string) {
	currentMu.Lock()
	defer currentMu.Unlock()
	currentLanguage = NormalizeLanguage(lang)
}

// Language は利用者に見える文言の言語を返す（SetLanguage で決めたもの、無ければ OS の言語）。
func Language() string {
	currentMu.RLock()
	lang := currentLanguage
	currentMu.RUnlock()
	if lang != "" {
		return lang
	}
	return OSLanguage()
}

var (
	osLanguageOnce  sync.Once
	osLanguageMu    sync.RWMutex
	osLanguageValue string
)

// OSLanguage は OS の表示言語を対応言語のコードで返す。読めない・対応外なら FallbackLanguage。
// プロセスの間は変わらないものとして1回だけ読む。
func OSLanguage() string {
	osLanguageOnce.Do(func() {
		value := detectOSLanguage(runtime.GOOS, os.Getenv, platformLanguages, androidLanguages)
		osLanguageMu.Lock()
		osLanguageValue = value
		osLanguageMu.Unlock()
	})
	osLanguageMu.RLock()
	defer osLanguageMu.RUnlock()
	return osLanguageValue
}

// SetOSLanguageForTesting は OSLanguage の結果を lang に固定し、元に戻す関数を返す。テスト専用。
// OS の言語は CI（Linux の LANG=C.UTF-8 → 英語）と手元（日本語）で違うので、
// 日本語の出力を見るテストのパッケージは TestMain でこれを呼んで ja に固定すること。
func SetOSLanguageForTesting(lang string) (restore func()) {
	OSLanguage() // 先に1回読ませて、あとで Once が上書きしないようにする
	osLanguageMu.Lock()
	previous := osLanguageValue
	osLanguageValue = lang
	osLanguageMu.Unlock()
	return func() {
		osLanguageMu.Lock()
		osLanguageValue = previous
		osLanguageMu.Unlock()
	}
}

// detectOSLanguage は OSLanguage の本体。読み手を差し替えられるようにしてある（テスト用）。
//
// Windows は表示言語の API を先に見る（Git Bash などは LANG を英語で立てるので、環境変数を先に見ると外れる）。
// Android は getprop を先に見る（Termux から起動したプロセスの LANG は端末の言語と限らない）。
// ほかは POSIX の順（LC_ALL → LC_MESSAGES → LANG → LANGUAGE）。"C" / "POSIX" は「指定なし」として飛ばす。
func detectOSLanguage(goos string, getenv func(string) string, platform func() []string, android func() []string) string {
	var candidates []string
	switch goos {
	case "windows":
		if platform != nil {
			candidates = append(candidates, platform()...)
		}
	case "android":
		if android != nil {
			candidates = append(candidates, android()...)
		}
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		value := getenv(key)
		if key == "LANGUAGE" {
			// "ja:en" のような優先順の並び
			value, _, _ = strings.Cut(value, ":")
		}
		candidates = append(candidates, value)
	}
	for _, candidate := range candidates {
		trimmed := strings.TrimSpace(candidate)
		upper := strings.ToUpper(trimmed)
		if trimmed == "" || upper == "C" || upper == "POSIX" || strings.HasPrefix(upper, "C.") {
			continue
		}
		if lang := NormalizeLanguage(trimmed); lang != "" {
			return lang
		}
		// 対応外の言語が指定されていれば、それ以降（優先度の低い指定）は見ずにデフォルトにする
		return FallbackLanguage
	}
	return FallbackLanguage
}

// androidLanguages は端末の言語（例 ja-JP）を getprop で読む。
func androidLanguages() []string {
	var languages []string
	for _, prop := range []string{"persist.sys.locale", "ro.product.locale"} {
		out, err := exec.Command("/system/bin/getprop", prop).Output()
		if err != nil {
			continue
		}
		if value := strings.TrimSpace(string(out)); value != "" {
			languages = append(languages, value)
		}
	}
	return languages
}

// catalog は訳の一式。
type catalog struct {
	messages map[string]map[string]string
}

// placeholderPattern はプレースホルダの {name}。
var placeholderPattern = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)

// loadCatalog は fsys の dir/<言語>.json を7言語ぶん読む。
// どれか1つでも欠けていたり正しく読めなかったりすればエラーにする（埋め込みなのでビルドの間違い）。
func loadCatalog(fsys fs.FS, dir string) (*catalog, error) {
	c := &catalog{messages: map[string]map[string]string{}}
	for _, lang := range SupportedLanguages {
		data, err := fs.ReadFile(fsys, path.Join(dir, lang+".json"))
		if err != nil {
			return nil, fmt.Errorf("error at read locale %s: %w", lang, err)
		}
		messages := map[string]string{}
		if err := json.Unmarshal(data, &messages); err != nil {
			return nil, fmt.Errorf("error at parse locale %s: %w", lang, err)
		}
		c.messages[lang] = messages
	}
	return c, nil
}

// t は key の訳を lang で返す。lang に訳が無ければ英語、それも無ければ日本語、それも無ければキーそのもの。
func (c *catalog) t(lang, key string, params ...any) string {
	text, ok := c.lookup(lang, key)
	if !ok {
		text = key
	}
	if len(params) == 0 {
		return text
	}
	values := map[string]string{}
	for i := 0; i+1 < len(params); i += 2 {
		name, _ := params[i].(string)
		values[name] = fmt.Sprint(params[i+1])
	}
	return placeholderPattern.ReplaceAllStringFunc(text, func(match string) string {
		name := match[1 : len(match)-1]
		if value, ok := values[name]; ok {
			return value
		}
		return match
	})
}

func (c *catalog) lookup(lang, key string) (string, bool) {
	if c == nil {
		return "", false
	}
	for _, l := range []string{lang, FallbackLanguage, "ja"} {
		if text, ok := c.messages[l][key]; ok && text != "" {
			return text, true
		}
	}
	return "", false
}

// checkCatalog は訳の一式を検査する。
//   - 7言語の全部がある
//   - どの言語も同じキーの集合を持つ（訳し漏れ・消し漏れを出さない）
//   - 値が空でない
//   - プレースホルダ（{name}）の集合が言語をまたいで同じ（訳でプレースホルダが抜けると値が出なくなる）
func checkCatalog(fsys fs.FS, dir string) error {
	c, err := loadCatalog(fsys, dir)
	if err != nil {
		return err
	}
	var problems []error
	base := c.messages["ja"]
	for _, lang := range SupportedLanguages {
		messages := c.messages[lang]
		for key := range base {
			if _, ok := messages[key]; !ok {
				problems = append(problems, fmt.Errorf("%s: missing key %s", lang, key))
			}
		}
		for key, text := range messages {
			baseText, ok := base[key]
			if !ok {
				problems = append(problems, fmt.Errorf("%s: extra key %s (not in ja)", lang, key))
				continue
			}
			if strings.TrimSpace(text) == "" {
				problems = append(problems, fmt.Errorf("%s: empty value for %s", lang, key))
			}
			if !samePlaceholders(baseText, text) {
				problems = append(problems, fmt.Errorf("%s: placeholders of %s differ from ja", lang, key))
			}
		}
	}
	return errors.Join(problems...)
}

func samePlaceholders(a, b string) bool {
	collect := func(s string) []string {
		var names []string
		for _, m := range placeholderPattern.FindAllStringSubmatch(s, -1) {
			names = append(names, m[1])
		}
		slices.Sort(names)
		return slices.Compact(names)
	}
	return slices.Equal(collect(a), collect(b))
}

//go:embed locales/*.json
var locales embed.FS

// messages は autolog の訳。埋め込みなので読めないのはビルドの間違い（先に TestCatalogIsComplete が失敗する）。
var messages = func() *catalog {
	c, err := loadCatalog(locales, "locales")
	if err != nil {
		panic(err)
	}
	return c
}()

// CheckCatalog は埋め込んだ訳の一式を検査する（テストから呼ぶ）。
func CheckCatalog() error {
	return checkCatalog(locales, "locales")
}

// Has は key が日本語の訳にあるかを返す（テスト用）。
func Has(key string) bool {
	_, ok := messages.messages["ja"][key]
	return ok
}

// T は key の訳を lang で返す。params は名前と値の組（"count", 3, "path", p）で、{count} {path} に埋め込む。
// 記録の値（normalize）のように、言語を呼び出し側が決めるときに使う。
func T(lang, key string, params ...any) string {
	return messages.t(lang, key, params...)
}

// M は key の訳を、利用者に見える文言の言語（Language）で返す。
func M(key string, params ...any) string {
	return messages.t(Language(), key, params...)
}

// Error は key の訳を本文にした error を返す。params の値のうち error のものは、
// 本文に埋め込むうえで errors.Is / errors.As からも辿れるようにする（fmt.Errorf の %w と同じ）。
func Error(key string, params ...any) error {
	var wrapped []error
	for i := 1; i < len(params); i += 2 {
		if err, ok := params[i].(error); ok && err != nil {
			wrapped = append(wrapped, err)
		}
	}
	return &localizedError{message: M(key, params...), wrapped: wrapped}
}

// localizedError は Error が返すエラー。
type localizedError struct {
	message string
	wrapped []error
}

func (e *localizedError) Error() string { return e.message }

func (e *localizedError) Unwrap() []error { return e.wrapped }
