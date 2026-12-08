// Package connect は設定から gkill への接続を組み立てる。
//
// 入り方（config.AuthMode）ごとの違いをここに閉じ込め、取り込み（cmd import）と
// インストーラーの接続の確かめ（autolog setup apply）が同じ作り方をするようにする。
package connect

// 編集前に読む: .claude/skills/autolog-gkill-api/SKILL.md（この領域の不変条件の正本）

import (
	"fmt"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/gkillclient"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// ClientOptions は端末 device の記録を書き込む接続の設定を返す。
// password・auto_users のどちらも /api/login にパスワードで入る（IP ごとに15分で10回の枠を使う）。
func ClientOptions(cfg *config.Config, device rawlog.Device) (gkillclient.Options, error) {
	user := cfg.GkillUserFor(device)
	if user == "" {
		return gkillclient.Options{}, fmt.Errorf("端末 %q の書き込み先ユーザーが決まらない（%s を設定してください）", device, config.EnvGkillUser)
	}
	opts := gkillclient.Options{
		BaseURL:        cfg.GkillBaseURL,
		User:           user,
		PasswordSHA256: cfg.GkillPasswordFor(device),
		Device:         device,
		Insecure:       cfg.GkillInsecure,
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
		return nil, fmt.Errorf("端末 %q 用の接続を作れない (gkill user %s): %w", device, opts.User, err)
	}
	return client, nil
}
