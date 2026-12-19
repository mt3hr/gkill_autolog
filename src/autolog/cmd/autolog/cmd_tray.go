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
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
	"github.com/spf13/cobra"
)

//go:embed assets/autolog.ico
var trayIconICO []byte

// setupExeName はインストーラーのコピー。トレイの「設定を変える」から起動する。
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
		Long: "collect と同じ収集を、タスクトレイのアイコンを出してウィンドウなしで行う。\n" +
			"ログオン時のタスク（autolog autostart register）が autologw.exe tray を起動する。",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if runtime.GOOS != "windows" {
				return i18n.Error("TRAY_WINDOWS_ONLY")
			}
			params.tray = buildTray
			err := runCollect(cmd, params)
			if err != nil && !autostart {
				// 手動で起動した人には、ウィンドウが無いので見えるところへ出す（タスクからの起動ではログだけ）。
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
	cmd.Flags().BoolVar(&autostart, "autostart", false, "ログオン時のタスクから起動された（エラーを画面に出さない）")
	_ = cmd.Flags().MarkHidden("autostart")
	return cmd
}

// trayTexts はトレイの文言。設定の言語（AUTOLOG_LANGUAGE。無ければ OS の表示言語）で出す。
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
	return trayTexts{
		tooltip:        i18n.M("TRAY_TOOLTIP"),
		status:         i18n.M("TRAY_STATUS"),
		importNow:      i18n.M("TRAY_IMPORT_NOW"),
		settings:       i18n.M("TRAY_SETTINGS"),
		openLogs:       i18n.M("TRAY_OPEN_LOGS"),
		stop:           i18n.M("TRAY_STOP"),
		importing:      i18n.M("TRAY_IMPORTING"),
		importBusy:     i18n.M("TRAY_IMPORT_BUSY"),
		importDone:     i18n.M("TRAY_IMPORT_DONE"),
		importFailed:   i18n.M("TRAY_IMPORT_FAILED"),
		setupMissing:   i18n.M("TRAY_SETUP_MISSING"),
		alreadyRunning: i18n.M("TRAY_ALREADY_RUNNING"),
		failed:         i18n.M("TRAY_FAILED"),
		statusTitle:    i18n.M("TRAY_STATUS_TITLE"),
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
	fmt.Fprintln(&b, i18n.M("TRAY_STATUS_DEVICE", "device", cfg.Device))
	fmt.Fprintln(&b, i18n.M("TRAY_STATUS_RECENT", "count", total))
	if ok {
		fmt.Fprintln(&b, i18n.M("TRAY_STATUS_CURSOR", "cursor", cursor.Format("2006-01-02 15:04")))
	} else {
		fmt.Fprintln(&b, i18n.M("TRAY_STATUS_CURSOR_NONE"))
	}
	fmt.Fprint(&b, i18n.M("TRAY_STATUS_HOME", "path", cfg.Home))
	return b.String(), nil
}
