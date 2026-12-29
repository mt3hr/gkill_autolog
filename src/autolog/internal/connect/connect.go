// Package connect は設定から gkill への接続を組み立てる。
//
// 入り方（config.AuthMode）ごとの違いをここに閉じ込め、取り込み（cmd import）と
// インストーラーの接続の確かめ（autolog setup apply）が同じ作り方をするようにする。
package connect

// 編集前に読む: .claude/skills/autolog-gkill-api/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"strconv"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/gkillclient"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// ClientOptions は端末 device の記録を書き込む接続の設定を返す。
// password・auto_users のどちらも /api/login にパスワードで入る（IP ごとに15分で10回の枠を使う）。
func ClientOptions(cfg *config.Config, device rawlog.Device) (gkillclient.Options, error) {
	user := cfg.GkillUserFor(device)
	if user == "" {
		return gkillclient.Options{}, i18n.Error("CONNECT_USER_UNKNOWN", "device", strconv.Quote(string(device)), "key", config.EnvGkillUser)
	}
	opts := gkillclient.Options{
		BaseURL:        cfg.GkillBaseURL,
		User:           user,
		PasswordSHA256: cfg.GkillPasswordFor(device),
		Device:         device,
		Insecure:       cfg.GkillInsecure,
		CertSHA256:     cfg.GkillCertSHA256,
		ResolvedAddrs:  cfg.GkillResolvedAddrs,
		// gkill が返すエラー（error_message）も設定の言語にする。記録の値には影響しない。
		Locale: cfg.RecordLanguage(),
	}
	return opts, nil
}

// NewClient は端末 device の記録を書き込む接続を作る（まだ入らない）。
func NewClient(cfg *config.Config, device rawlog.Device) (*gkillclient.Client, error) {
	opts, err := ClientOptions(cfg, device)
	if err != nil {
		return nil, err
	}
	client, err := gkillclient.New(opts)
	if err != nil {
		return nil, i18n.Error("CONNECT_CLIENT_FAILED", "device", strconv.Quote(string(device)), "user", opts.User, "err", err)
	}
	return client, nil
}
