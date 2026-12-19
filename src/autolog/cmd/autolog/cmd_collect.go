package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/collect"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/ingest"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/proclock"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/shot"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
)

func newCollectCmd() *cobra.Command {
	var (
		params             collectParams
		screenshotInterval time.Duration
	)

	cmd := &cobra.Command{
		Use:   "collect",
		Short: "常駐して操作ログを収集する",
		Long: "常駐して端末の操作ログを収集する（Windows / Linux）。\n" +
			"Ctrl-C・コンソールを閉じる・ログオフ・シャットダウン・autolog autostart stop で停止し、\n" +
			"停止時には端末の利用の終了をログへ記録する。",
		RunE: func(cmd *cobra.Command, _ []string) error {
			// フラグでの指定は設定より優先する。
			// 一度だけ間隔を変えて試したいときに設定ファイルを書き換えずに済む。
			if cmd.Flags().Changed("screenshot-interval") {
				params.screenshotInterval = &screenshotInterval
			}
			return runCollect(cmd, params)
		},
	}

	cmd.Flags().StringVar(&params.logLevel, "log", "info", "ログレベル (debug, info, warn, error)")
	cmd.Flags().BoolVar(&params.noScreenshot, "no-screenshot", false,
		"定期スクリーンショットを撮らない。タスクスケジューラから autolog screenshot を回す場合に使う")
	cmd.Flags().DurationVar(&screenshotInterval, "screenshot-interval", config.DefaultScreenshotInterval,
		"スクリーンショットの撮影間隔。指定すると "+config.EnvScreenshotInterval+" より優先する")
	return cmd
}

// collectParams は常駐の収集の起動のしかた。collect と tray で共通。
type collectParams struct {
	logLevel     string
	noScreenshot bool
	// screenshotInterval はフラグで指定したときだけ入る。
	screenshotInterval *time.Duration
	// tray はタスクトレイのアイコンを作る。nil なら出さない。stop は常駐全体を止める。
	tray func(cfg *config.Config, stop func(), logger *slog.Logger) *collect.TrayOptions
}

// errAlreadyCollecting は収集が既に常駐していることを表す。errors.Is で見分ける。
var errAlreadyCollecting error = alreadyCollectingError{}

// alreadyCollectingError は errAlreadyCollecting の型。文言は表示するときの言語で決める。
type alreadyCollectingError struct{}

func (alreadyCollectingError) Error() string { return i18n.M("COLLECT_ALREADY_RUNNING") }

// runCollect は常駐して収集する。止まるまで返らない。
func runCollect(cmd *cobra.Command, params collectParams) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.EnsureDirs(); err != nil {
		return err
	}

	// 収集の多重起動を防ぐ。raw.db に触る前に取ること。
	// 2個目のインスタンスは、稼働中インスタンスの開きっぱなしセッションを
	// 「前回の異常終了」と誤認して実際には無い recovered lock を書き、
	// さらに collector_start / collector_stop を書いてから
	// Chrome の受信ポートの衝突で終了する。利用セッションが分断され、
	// 接続区間も観測の切れ目として閉じられてしまう。
	lock, err := proclock.Acquire(filepath.Join(cfg.Home, "collect.lock"))
	if errors.Is(err, proclock.ErrBusy) {
		return i18n.Error("COLLECT_ALREADY_RUNNING_DETAIL", "running", errAlreadyCollecting, "err", err)
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()

	if params.screenshotInterval != nil {
		cfg.ScreenshotInterval = config.ClampScreenshotInterval(*params.screenshotInterval)
	}

	logger, err := newLogger(params.logLevel)
	if err != nil {
		return err
	}

	// ログオン時のタスクから起動されると黒いコンソール画面が出たままになる。
	// コンソール画面を消すためにセッション0で動かすと画面が取れなくなるので、
	// 対話セッションのまま画面だけ隠す。
	hideConsoleIfLaunchedByScheduler(logger)

	store, err := rawlog.OpenStore(cfg.RawDBPath())
	if err != nil {
		return err
	}
	defer store.Close()

	chromeOff := cfg.Collect.SkipBrowsing && cfg.Collect.SkipPlayback
	ingestToken := ""
	if !chromeOff {
		ingestToken, err = cfg.ResolveIngestToken()
		if err != nil {
			return err
		}
		if cfg.IngestToken != "" {
			// 環境変数や config.env で指定されている。ファイルは読まれないので、
			// 古い ingest_token.txt を案内すると Chrome 拡張の設定を誤らせる。
			logger.Info("共有トークンは設定 (" + config.EnvIngestToken + ") の値を使う")
		} else {
			logger.Info("共有トークンの保存先", "chrome", cfg.TokenPath("ingest_token.txt"))
		}
	}

	// Ctrl-C とコンソールを閉じたときは、シグナルで後片付けをしてから終わる。
	// ログオフ・シャットダウンは、user32 を読み込んだプロセスにはコンソールの通知が届かないので、
	// セッションの監視用のウィンドウが受ける WM_ENDSESSION から止める（collect.Options.Stop）。
	ctx, stopSignals := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	watchStopRequest(ctx, cfg.Home, stop, logger)

	var tray *collect.TrayOptions
	if params.tray != nil {
		tray = params.tray(cfg, stop, logger)
	}

	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		err := collect.Run(groupCtx, store, collect.Options{
			Device: cfg.Device,
			Linux: collect.LinuxOptions{
				WindowCommand: cfg.Linux.WindowCommand,
				InputMethod:   cfg.Linux.InputMethod,
				InputDevices:  cfg.Linux.InputDevices,
				SSIDCommand:   cfg.Linux.SSIDCommand,
			},
			Targets: collect.Targets{
				SkipApp:       cfg.Collect.SkipApp,
				SkipWifi:      cfg.Collect.SkipWifi,
				SkipBluetooth: cfg.Collect.SkipBluetooth,
				SkipCharging:  cfg.Collect.SkipCharging,
			},
			Stop: stop,
			Tray: tray,
		}, logger)
		if errors.Is(err, collect.ErrUnsupportedPlatform) {
			// 操作ログの収集はできないが、Chrome 拡張の受信サーバーと定期撮影は
			// このプロセスの役目で、収集とは独立に動く。
			// ここで errgroup を終えると受信サーバーも一緒に止まる。
			logger.Warn("この環境では操作ログを収集しない。Chrome 拡張の受信サーバーと定期撮影は続ける",
				"error", err)
			<-groupCtx.Done()
			return nil
		}
		return err
	})
	switch {
	case params.noScreenshot:
		logger.Info("スクリーンショットの定期撮影を行わない")
	case cfg.Collect.SkipScreenshot:
		logger.Info("スクリーンショットを集めない設定のため、定期撮影を行わない", "key", config.EnvCollectScreenshot)
	default:
		group.Go(func() error {
			return shot.Run(groupCtx, cfg, logger)
		})
	}
	if !chromeOff {
		group.Go(func() error {
			return ingest.Run(groupCtx, store, ingest.Options{
				LocalDevice:  cfg.Device,
				ChromeAddr:   cfg.IngestAddr,
				ChromeToken:  ingestToken,
				SkipBrowsing: cfg.Collect.SkipBrowsing,
				SkipPlayback: cfg.Collect.SkipPlayback,
			}, logger)
		})
	} else {
		logger.Info("Chrome の閲覧も再生も集めない設定のため、Chrome 拡張の受信サーバーを起動しない")
	}
	return group.Wait()
}

// newLogger はロガーを作る。出力先は標準エラー（無ければログファイル。prepareOutput）。
func newLogger(level string) (*slog.Logger, error) {
	var slogLevel slog.Level
	if err := slogLevel.UnmarshalText([]byte(level)); err != nil {
		return nil, err
	}
	handler := slog.NewTextHandler(logOutput, &slog.HandlerOptions{Level: slogLevel})
	return slog.New(handler), nil
}
