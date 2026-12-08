package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/collect"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
	"github.com/spf13/cobra"
)

//go:embed assets/autolog.ico
var trayIconICO []byte

// setupExeName はインストーラーの写し。トレイの「設定を変える」から起動する。
const setupExeName = "autolog_setup.exe"

// importTimeout は「今すぐ取り込む」の上限。これを超えたら取り込みを止める。
const importTimeout = 30 * time.Minute

func newTrayCmd() *cobra.Command {
	var (
		params    collectParams
		autostart bool
	)

	cmd := &cobra.Command{
		Use:   "tray",
		Short: "タスクトレイに常駐して操作ログを収集する（Windows）",
		Long: "collect と同じ収集を、タスクトレイのアイコンを出して窓なしで行う。\n" +
			"ログオン時のタスク（autolog autostart register）が autologw.exe tray を起動する。",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if runtime.GOOS != "windows" {
				return errors.New("tray は Windows だけ。ほかでは autolog collect を使ってください")
			}
			params.tray = buildTray
			err := runCollect(cmd, params)
			if err != nil && !autostart {
				// 手で起動した人には、窓が無いので見えるところへ出す（タスクからの起動ではログだけ）。
				text := trayText()
				if errors.Is(err, errAlreadyCollecting) {
					showMessage("gkill_autolog", text.alreadyRunning, false)
				} else {
					showMessage("gkill_autolog", text.failed+"\n\n"+err.Error(), true)
				}
			}
			return err
		},
	}
	cmd.Flags().StringVar(&params.logLevel, "log", "info", "ログレベル (debug, info, warn, error)")
	cmd.Flags().BoolVar(&autostart, "autostart", false, "ログオン時のタスクから起動された（誤りを画面に出さない）")
	_ = cmd.Flags().MarkHidden("autostart")
	return cmd
}

// trayTexts はトレイの文言。Windows の表示言語で日本語と英語を切り替える。
type trayTexts struct {
	tooltip        string
	status         string
	importNow      string
	settings       string
	openLogs       string
	stop           string
	importing      string
	importBusy     string
	importDone     string
	importFailed   string
	setupMissing   string
	alreadyRunning string
	failed         string
	statusTitle    string
}

func trayText() trayTexts {
	if uiIsJapanese() {
		return trayTexts{
			tooltip:        "gkill_autolog（収集中）",
			status:         "状況を見る",
			importNow:      "今すぐ取り込む",
			settings:       "設定を変える",
			openLogs:       "ログのフォルダを開く",
			stop:           "収集を止める",
			importing:      "取り込みを始めました",
			importBusy:     "別の取り込みが実行中です。終わってからもう一度試してください",
			importDone:     "取り込みが終わりました",
			importFailed:   "取り込みに失敗しました。ログのフォルダを見てください",
			setupMissing:   "設定の画面（autolog_setup.exe）が見つかりません。インストーラーをもう一度実行してください",
			alreadyRunning: "gkill_autolog は既にタスクトレイに常駐しています。",
			failed:         "gkill_autolog を起動できませんでした。",
			statusTitle:    "gkill_autolog の状況",
		}
	}
	return trayTexts{
		tooltip:        "gkill_autolog (collecting)",
		status:         "Show status",
		importNow:      "Import now",
		settings:       "Change settings",
		openLogs:       "Open log folder",
		stop:           "Stop collecting",
		importing:      "Import started",
		importBusy:     "Another import is running. Try again after it finishes",
		importDone:     "Import finished",
		importFailed:   "Import failed. See the log folder",
		setupMissing:   "The settings program (autolog_setup.exe) was not found. Run the installer again",
		alreadyRunning: "gkill_autolog is already running in the notification area.",
		failed:         "gkill_autolog could not start.",
		statusTitle:    "gkill_autolog status",
	}
}

// buildTray はトレイのアイコンとメニューを作る。
func buildTray(cfg *config.Config, stop func(), logger *slog.Logger) *collect.TrayOptions {
	text := trayText()
	var notify atomic.Pointer[func(string, string)]
	show := func(message string) {
		if fn := notify.Load(); fn != nil {
			(*fn)("gkill_autolog", message)
		}
	}
	var importing atomic.Bool

	return &collect.TrayOptions{
		Icon:    trayIconICO,
		Tooltip: text.tooltip,
		Ready: func(fn func(title string, message string)) {
			notify.Store(&fn)
		},
		Items: []collect.TrayItem{
			{Label: text.status, Action: func() {
				summary, err := statusSummary(context.Background(), cfg)
				if err != nil {
					showMessage(text.statusTitle, err.Error(), true)
					return
				}
				showMessage(text.statusTitle, summary, false)
			}},
			{Label: text.importNow, Action: func() {
				if !importing.CompareAndSwap(false, true) {
					show(text.importBusy)
					return
				}
				defer importing.Store(false)
				show(text.importing)
				message := runImportNow(cfg, text, logger)
				show(message)
			}},
			{Label: text.settings, Action: func() {
				setup := filepath.Join(executableDir(), setupExeName)
				if _, err := os.Stat(setup); err != nil {
					show(text.setupMissing)
					return
				}
				if err := startDetached(setup); err != nil {
					logger.Warn("設定の画面を起動できなかった", "path", setup, "error", err)
					show(text.setupMissing)
				}
			}},
			{Label: text.openLogs, Action: func() {
				if err := openFolder(cfg.LogDir()); err != nil {
					logger.Warn("ログのフォルダを開けなかった", "error", err)
				}
			}},
			{},
			{Label: text.stop, Action: func() {
				logger.Info("トレイのメニューから止める")
				stop()
			}},
		},
	}
}

// runImportNow は同じ exe で import --until-now を起動し、結果を1行で返す。
func runImportNow(cfg *config.Config, text trayTexts, logger *slog.Logger) string {
	exe, err := os.Executable()
	if err != nil {
		return text.importFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), importTimeout)
	defer cancel()
	args := []string{"import", "--until-now", "--home", cfg.Home}
	if cfg.ImportsScreenshotsLocally() {
		args = append(args, "--screenshots")
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	hideChildWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		logger.Info("トレイから取り込んだ", "result", lastLine(stdout.String()))
		if line := lastLine(stdout.String()); line != "" {
			return text.importDone + "\n" + line
		}
		return text.importDone
	case errors.As(err, &exitErr) && exitErr.ExitCode() == exitCodeBusy:
		return text.importBusy
	default:
		logger.Error("トレイからの取り込みに失敗した", "error", err, "stderr", lastLine(stderr.String()))
		return text.importFailed
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// statusSummary はトレイの「状況を見る」に出す要約。
func statusSummary(ctx context.Context, cfg *config.Config) (string, error) {
	store, err := rawlog.OpenStore(cfg.RawDBPath())
	if err != nil {
		return "", err
	}
	defer store.Close()

	since := time.Now().Add(-24 * time.Hour)
	counts, err := store.Count(ctx, rawlog.RangeQuery{From: since})
	if err != nil {
		return "", err
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	cursor, ok, err := store.GetCursor(ctx, rawlog.CursorNormalize)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	ja := uiIsJapanese()
	if ja {
		fmt.Fprintf(&b, "端末名: %s\n", cfg.Device)
		fmt.Fprintf(&b, "直近24時間の記録: %d 件\n", total)
		if ok {
			fmt.Fprintf(&b, "取り込み済みの位置: %s\n", cursor.Format("2006-01-02 15:04"))
		} else {
			fmt.Fprintln(&b, "取り込み済みの位置: まだ取り込んでいません")
		}
		fmt.Fprintf(&b, "記録の置き場: %s", cfg.Home)
	} else {
		fmt.Fprintf(&b, "Device: %s\n", cfg.Device)
		fmt.Fprintf(&b, "Records in the last 24 hours: %d\n", total)
		if ok {
			fmt.Fprintf(&b, "Imported up to: %s\n", cursor.Format("2006-01-02 15:04"))
		} else {
			fmt.Fprintln(&b, "Imported up to: not imported yet")
		}
		fmt.Fprintf(&b, "Data folder: %s", cfg.Home)
	}
	return b.String(), nil
}
