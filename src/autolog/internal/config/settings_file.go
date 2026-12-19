package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// ReadSettingsFile は KEY=VALUE の設定ファイル（config.env・手動で入れた環境の autolog.env）を読む。
// ファイルが無ければ空を返す。
func ReadSettingsFile(path string) (map[string]string, error) {
	return loadConfigFile(path)
}

// UpdateSettingsFile は設定ファイルの値を書き換える。インストーラー（autolog setup apply）が使う。
//
//   - set のキーは、既にある行をその場で書き換え、無ければ末尾に足す
//   - remove のキーの行は消す
//   - 未対応のキー・コメント・空行はそのまま残す（利用者が手動で書いたものを消さない）
//   - BOM 付きの UTF-8 で書く（Windows PowerShell 5.1 から読んでも化けない。autolog-powershell の約束）
//   - 一時ファイルへ書いてから置き換える（途中で異常終了しても書きかけの設定を残さない）
func UpdateSettingsFile(path string, set map[string]string, remove []string) error {
	content, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return i18n.Error("CONFIG_FILE_READ_FAILED", "path", path, "err", err)
	}
	text := strings.TrimPrefix(string(content), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")

	var lines []string
	if text != "" {
		lines = strings.Split(strings.TrimRight(text, "\n"), "\n")
	}
	written := map[string]bool{}
	out := make([]string, 0, len(lines)+len(set))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		key, _, found := strings.Cut(trimmed, "=")
		key = strings.TrimSpace(key)
		if !found || strings.HasPrefix(trimmed, "#") {
			out = append(out, line)
			continue
		}
		if slices.Contains(remove, key) {
			continue
		}
		if value, ok := set[key]; ok {
			if written[key] {
				// 同じキーが2行あれば後ろを消す（読むときは後の行が使われるので、残すと書いた値が使われない）
				continue
			}
			out = append(out, key+"="+value)
			written[key] = true
			continue
		}
		out = append(out, line)
	}
	keys := make([]string, 0, len(set))
	for key := range set {
		if !written[key] {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	for _, key := range keys {
		out = append(out, key+"="+set[key])
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return i18n.Error("CONFIG_MKDIR_FAILED", "path", filepath.Dir(path), "err", err)
	}
	tmp := path + ".tmp"
	body := "\ufeff" + strings.Join(out, "\r\n") + "\r\n"
	// パスワードの sha256 を含むので、所有者だけが読めるようにする。
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return i18n.Error("CONFIG_FILE_WRITE_FAILED", "path", tmp, "err", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return i18n.Error("CONFIG_FILE_REPLACE_FAILED", "path", path, "err", err)
	}
	return nil
}
