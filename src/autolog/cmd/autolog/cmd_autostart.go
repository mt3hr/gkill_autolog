package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/autostart"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/proclock"
	"github.com/spf13/cobra"
)

// guiExeName はウィンドウなしの exe。タスクはこちらを起動する。
const guiExeName = "autologw.exe"

type autostartFlags struct {
	prefix string
	exe    string
}

func newAutostartCmd() *cobra.Command {
	var flags autostartFlags
	cmd := &cobra.Command{
		Use:   "autostart",
		Short: "autolog のタスク（ログオン時の常駐・毎日の取り込み）を扱う（Windows。register / unregister / start / stop）",
	}
	cmd.PersistentFlags().StringVar(&flags.prefix, "task_prefix", autostart.DefaultPrefix, "タスク名のプレフィックス（試験では別のプレフィックスにする）")
	cmd.PersistentFlags().StringVar(&flags.exe, "exe", "", "タスクが起動する autologw.exe（デフォルトはこの exe の隣）")

	sub := func(use string, short string, run func(ctx context.Context, c *autostart.Controller, cfg *config.Config, out io.Writer) error) *cobra.Command {
		return &cobra.Command{
			Use:   use,
			Short: short,
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				controller, err := newAutostartController(cmd, flags)
				if err != nil {
					return err
				}
				// 設定は register だけが使う。読めなくても止める・消すはできるようにする。
				cfg, cfgErr := config.Load()
				if use == "register" && cfgErr != nil {
					return cfgErr
				}
				return run(cmd.Context(), controller, cfg, cmd.OutOrStdout())
			},
		}
	}
	cmd.AddCommand(
		sub("register", "タスクを登録する（あれば置き換える）", func(ctx context.Context, c *autostart.Controller, cfg *config.Config, out io.Writer) error {
			importTime := cfg.ImportTime
			if importTime == "" {
				importTime = autostart.DefaultImportTime
			}
			return c.Register(ctx, out, autostart.RegisterOptions{
				ImportTime:        importTime,
				ImportScreenshots: cfg.ImportsScreenshotsLocally(),
			})
		}),
		sub("unregister", "常駐を止めてタスクを消す（無ければ何もしない）", func(ctx context.Context, c *autostart.Controller, _ *config.Config, out io.Writer) error {
			return c.Unregister(ctx, out)
		}),
		sub("start", "常駐のタスクを今すぐ起動し、収集が始まるまで待つ", func(ctx context.Context, c *autostart.Controller, _ *config.Config, out io.Writer) error {
			return c.Start(ctx, out)
		}),
		sub("stop", "常駐を穏やかに止める（止まらなければ強制終了）。動いていなければ何もしない", func(ctx context.Context, c *autostart.Controller, _ *config.Config, out io.Writer) error {
			return c.Stop(ctx, out)
		}),
	)
	return cmd
}

func newAutostartController(cmd *cobra.Command, flags autostartFlags) (*autostart.Controller, error) {
	if !isWindows() {
		return nil, i18n.Error("AUTOSTART_WINDOWS_ONLY")
	}
	home, err := config.ResolveHome()
	if err != nil {
		return nil, err
	}
	exe := flags.exe
	if exe == "" {
		exe = filepath.Join(executableDir(), guiExeName)
	}
	current, err := user.Current()
	if err != nil {
		return nil, i18n.Error("CMD_CURRENT_USER_FAILED", "err", err)
	}
	// --home を明示したときだけタスクにも渡す（デフォルトのホームならタスクの引数に書かない）。
	taskHome := ""
	if cmd.Flags().Changed("home") {
		taskHome = home
	}
	return &autostart.Controller{
		Prefix:  flags.prefix,
		ExePath: exe,
		Home:    taskHome,
		UserID:  current.Username,
		TempDir: os.TempDir(),
		Run:     autostart.ExecRunner,
		RequestStop: func() (bool, error) {
			return requestStop(home)
		},
		CollectRunning: func() bool {
			return lockBusy(filepath.Join(home, "collect.lock"))
		},
	}, nil
}

// lockBusy はロックが別のプロセスに取られているかを返す。取れたらすぐ解放する。
func lockBusy(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	lock, err := proclock.Acquire(path)
	if errors.Is(err, proclock.ErrBusy) {
		return true
	}
	if err == nil {
		_ = lock.Release()
	}
	return false
}
