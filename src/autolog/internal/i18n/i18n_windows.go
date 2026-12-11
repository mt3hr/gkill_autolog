//go:build windows

package i18n

import "golang.org/x/sys/windows"

// platformLanguages は Windows の表示言語（例 ja-JP）を優先順に返す。
func platformLanguages() []string {
	languages, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		return nil
	}
	return languages
}
