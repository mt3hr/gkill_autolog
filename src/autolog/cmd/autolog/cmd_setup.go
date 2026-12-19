package main

import (
	"os/user"
	"path/filepath"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/autostart"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/setup"
	"github.com/spf13/cobra"
)

// newSetupCmd はインストーラーから呼ぶサブコマンド。処理の本体は internal/setup。
// インストーラー（src/installer/windows/autolog.iss）は画面と呼び出しだけを持つ。
func newSetupCmd() *cobra.Command {
	var (
		prefix string
		exe    string
		input  string
	)
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "インストーラーから呼ぶ（detect: 画面の初期値を出す / apply: 決めた値で入れる）",
	}
	cmd.PersistentFlags().StringVar(&prefix, "task_prefix", autostart.DefaultPrefix, "タスク名のプレフィックス（試験では別のプレフィックスにする）")
	cmd.PersistentFlags().StringVar(&exe, "exe", "", "タスクが起動する autologw.exe（デフォルトはこの exe の隣）")

	newSystem := func(cmd *cobra.Command) (setup.System, string, error) {
		if !isWindows() {
			return setup.System{}, "", i18n.Error("SETUP_WINDOWS_ONLY")
		}
		home, err := config.ResolveHome()
		if err != nil {
			return setup.System{}, "", err
		}
		current, err := user.Current()
		if err != nil {
			return setup.System{}, "", i18n.Error("CMD_CURRENT_USER_FAILED", "err", err)
		}
		exePath := exe
		if exePath == "" {
			exePath = filepath.Join(executableDir(), guiExeName)
		}
		taskHome := ""
		if cmd.Flags().Changed("home") {
			taskHome = home
		}
		return setup.NewSystem(setup.Options{
			Home:           home,
			ExePath:        exePath,
			TaskHome:       taskHome,
			UserID:         current.Username,
			Version:        version,
			RequestStop:    func() (bool, error) { return requestStop(home) },
			CollectRunning: func() bool { return lockBusy(filepath.Join(home, "collect.lock")) },
		}), home, nil
	}

	detect := &cobra.Command{
		Use:   "detect",
		Short: "画面の初期値を key=value で出す（今の設定・手動で入れた環境・同じ PC の gkill）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			sys, home, err := newSystem(cmd)
			if err != nil {
				return err
			}
			return setup.Detect(cmd.Context(), sys, home, prefix, cmd.OutOrStdout())
		},
	}
	apply := &cobra.Command{
		Use:   "apply",
		Short: "決めた値で入れる（確かめる→止める→設定を書く→タスクを登録する→起動する）。何度呼んでもよい",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if input == "" {
				return i18n.Error("SETUP_INPUT_REQUIRED")
			}
			sys, home, err := newSystem(cmd)
			if err != nil {
				return err
			}
			return setup.Apply(cmd.Context(), sys, home, input, cmd.OutOrStdout())
		},
	}
	apply.Flags().StringVar(&input, "input", "", "画面で決めた値（key=value）のファイル。読んだら消す")
	cmd.AddCommand(detect, apply)
	return cmd
}
