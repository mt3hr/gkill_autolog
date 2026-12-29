package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/connect"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/gkillclient"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/inbox"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/ledger"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/localgkill"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/normalize"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/proclock"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
	"github.com/spf13/cobra"
)

func newImportCmd() *cobra.Command {
	var (
		opts        importOptions
		logLevel    string
		screenshots bool
	)

	cmd := &cobra.Command{
		Use:   "import",
		Short: "収集したログを整理してローカルの gkill へ取り込む",
		Long: "収集したログを Kyou へ変換し、この端末の gkill サーバへ直接書き込む。\n" +
			"normalize と write を1回で行うため、中間ファイルを介さない。\n" +
			"書き込みに成功した分だけ書き込み履歴へ記録し、処理カーソルを進める。\n" +
			"URL の取捨は閾値と $AUTOLOG_HOME/url_denylist.txt だけで決まる。",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadImportConfig()
			if err != nil {
				return err
			}
			logger, err := newLogger(logLevel)
			if err != nil {
				return err
			}
			if !opts.dryRun {
				opts.resolve = newClientResolver(cmd.Context(), cfg, logger)
			}
			if _, err := runImport(cmd.Context(), cfg, logger, cmd.OutOrStdout(), opts); err != nil {
				return err
			}
			if !screenshots || opts.dryRun {
				return nil
			}
			return importScreenshots(cmd)
		},
	}

	cmd.Flags().BoolVar(&screenshots, "screenshots", false,
		"取り込みのあとに、スクリーンショットも同じ PC の gkill へ取り込む（転送して gkill_server idf で登録する）")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "gkill を呼ばず、書き込む予定の内容だけを表示する")
	cmd.Flags().BoolVar(&opts.untilNow, "until-now", false,
		"デフォルトの午前4時ではなく、いまの2分手前までを処理する (結合の許容間隔の途中で確定するのを防ぐための猶予)")
	cmd.Flags().StringVar(&logLevel, "log", "info", "ログレベル (debug, info, warn, error)")
	cmd.Flags().StringVar(&opts.cutoffFlag, "cutoff", "", "この時刻までを処理する (RFC3339)。デフォルトは直近の午前4時")
	cmd.Flags().StringVar(&opts.sinceFlag, "since", "", "開始位置 (RFC3339)。デフォルトは前回の処理カーソル")
	cmd.Flags().StringVar(&opts.dumpDir, "dump-proposals", "", "書き込み候補を jsonl として書き出すディレクトリ")
	return cmd
}

// importOptions は取り込みの指定。import と sync が使う。
type importOptions struct {
	dryRun     bool
	untilNow   bool
	cutoffFlag string
	sinceFlag  string
	dumpDir    string
	// resolve は書き込み先の接続を返す。dry-run では使わない。
	resolve gkillclient.ClientResolver
}

// loadImportConfig は設定を読み、書き込み先のディレクトリを用意する。
func loadImportConfig() (*config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// runImport は生ログを整理して gkill へ書き込む。経過は out へ書く。
// 取り込む範囲が無かったときは 0 件を返す。dry-run の件数は「書き込む予定」の件数。
func runImport(ctx context.Context, cfg *config.Config, logger *slog.Logger, out io.Writer, opts importOptions) (*gkillclient.WriteStats, error) {
	// 取り込みの多重起動を防ぐ。
	// Kyou の ID は書き込み候補から毎回同じ値になるように導くので単純な二重登録にはならないが、
	// 並行して動くと2つの実行が読む範囲・持ち越し・書き込み履歴スナップショットで
	// ずれて別 ID の書き込み候補が組み上がりうるうえ、URLog のサーバ取得と
	// ログイン枠 (IP ごとに 15 分で 10 回) を二重に消費する。
	// (午前4時のタスクと手動実行・同期スクリプトの重なりが現実に起きる)
	lock, err := proclock.Acquire(filepath.Join(cfg.Home, "import.lock"))
	if errors.Is(err, proclock.ErrBusy) {
		return nil, i18n.Error("IMPORT_BUSY", "err", err)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = lock.Release() }()

	store, err := rawlog.OpenStore(cfg.RawDBPath())
	if err != nil {
		return nil, err
	}
	defer store.Close()

	// 収集アプリが共有ディレクトリへ置いた分を先に取り込む（Android）。
	// Windows では共有ディレクトリを使わないので何もしない。
	inboxStats, err := inbox.Ingest(ctx, store, inbox.Options{
		Dir:            cfg.InboxDir(),
		AllowedDevices: cfg.AllowedDevices,
		DefaultDevice:  cfg.Device,
		// dry-run では Android の受信フォルダのファイルを消さない。
		// 生ログの取り込み自体は何度行っても結果が同じなので消しても失われはしないが、
		// 「試しただけ」のつもりで手元のファイルが消えるのは意図に反する。
		KeepFiles: opts.dryRun,
	}, logger)
	if err != nil {
		return nil, err
	}
	if inboxStats.Files > 0 {
		fmt.Fprintln(out, i18n.M("IMPORT_INBOX_SUMMARY",
			"files", inboxStats.Files, "read", inboxStats.Read, "inserted", inboxStats.Inserted, "skipped", inboxStats.Skipped))
	}

	cutoff, err := resolveImportCutoff(opts.cutoffFlag, opts.untilNow)
	if err != nil {
		return nil, err
	}
	from, backfillMark, err := resolveFrom(ctx, store, opts.sinceFlag)
	if err != nil {
		return nil, err
	}
	// 上限が処理済みの位置に届いていなければ、何もせずに終える。
	// --until-now の取り込み（トレイ・同期スクリプト）でカーソルが「いま」近くまで
	// 進んだ後に、デフォルトの上限（直近の午前4時）で取り込むと、上限がカーソルより前に来る。
	// そのまま実行すると何も読まないのに、カーソルを上限まで巻き戻し、
	// 空の実行から作った持ち越しで前回の持ち越しを上書きしてしまう。
	// --since を明示したときは、読み直す範囲を利用者が決めているので位置では止めない。
	processed, hasProcessed, err := store.GetCursor(ctx, rawlog.CursorNormalize)
	if err != nil {
		return nil, err
	}
	if opts.sinceFlag != "" {
		hasProcessed = false
	}
	if cutoffNotAhead(cutoff, from, processed, hasProcessed) {
		fmt.Fprintln(out, i18n.M("IMPORT_CUTOFF_NOT_AHEAD", "cutoff", rawlog.FormatTime(cutoff)))
		return &gkillclient.WriteStats{}, nil
	}
	if !backfillMark.IsZero() && backfillMark.Equal(from) {
		fmt.Fprintln(out, i18n.M("IMPORT_BACKFILL", "from", rawlog.FormatTime(from)))
	}

	// 読む範囲をここで確定した位置。Range の後に収集プロセスが挿入した
	// イベントは今回のバッチに入らないので、カーソルを進める前に
	// この位置より後の挿入を調べて取りこぼしを防ぐ (AdvanceCursorChecked)。
	rangedRowID, err := store.MaxRowID(ctx)
	if err != nil {
		return nil, err
	}
	events, err := store.Range(ctx, rawlog.RangeQuery{From: from, To: cutoff})
	if err != nil {
		return nil, err
	}

	denyList, denyPath, err := loadDenyList(cfg)
	if err != nil {
		return nil, err
	}
	notificationDenyList, notificationDenyPath, err := loadNotificationDenyList(cfg)
	if err != nil {
		return nil, err
	}

	// 前回から持ち越した区間を渡す。
	// これが無いと、開始イベントが処理範囲の外に出た時点で接続区間を作れなくなり、
	// アプリ利用やメディア再生は処理範囲の境目で細切れになる。
	openStates, err := store.LoadOpenStates(ctx)
	if err != nil {
		return nil, err
	}
	// 前回までに記録した通知の内容を渡す。
	// これが無いと、処理範囲の境目をまたいだ同内容の再通知が重複したまま残る。
	notificationSeen, err := store.LoadNotificationSeen(ctx)
	if err != nil {
		return nil, err
	}

	result, err := normalize.Run(events, normalize.Options{
		Cutoff:               cutoff,
		DenyList:             denyList,
		NotificationDenyList: notificationDenyList,
		OpenStates:           openStates,
		NotificationSeen:     notificationSeen,
		UsageTitle:           cfg.UsageTitle,
		// 記録の値（デフォルトのタイトル・通知の見出し）は取り込む時点の言語で書く。ID には混ぜない。
		Language: cfg.RecordLanguage(),
	})
	if err != nil {
		return nil, err
	}

	fmt.Fprintln(out, i18n.M("IMPORT_RANGE", "from", rawlog.FormatTime(from), "to", rawlog.FormatTime(cutoff)))
	fmt.Fprintln(out, i18n.M("IMPORT_EVENTS", "count", len(events)))
	fmt.Fprintln(out, i18n.M("IMPORT_PROPOSALS", "count", len(result.Proposals)))
	fmt.Fprintln(out, i18n.M("IMPORT_URL_DENYLIST", "count", denyList.Len(), "path", denyPath))
	fmt.Fprintln(out, i18n.M("IMPORT_NOTIFICATION_DENYLIST", "count", notificationDenyList.Len(), "path", notificationDenyPath))
	fmt.Fprintln(out)

	// 中身を確かめたいときのために、書き込み候補をそのまま書き出せるようにしておく。
	if opts.dumpDir != "" {
		path := filepath.Join(opts.dumpDir, proposalsFileName)
		if err := writeJSONL(path, result.Proposals); err != nil {
			return nil, err
		}
		fmt.Fprintf(out, "%s\n\n", i18n.M("IMPORT_PROPOSALS_DUMPED", "path", path))
	}

	ledgerDB, err := ledger.Open(cfg.LedgerDBPath())
	if err != nil {
		return nil, err
	}
	defer ledgerDB.Close()

	writer := gkillclient.NewWriter(opts.resolve, ledgerDB, logger, gkillclient.WriteOptions{
		DryRun:       opts.dryRun,
		DescribeUser: cfg.GkillUserFor,
	})
	stats, err := writer.WriteAll(ctx, result.Proposals)
	if err != nil {
		return nil, err
	}

	fmt.Fprintln(out, i18n.M("IMPORT_WRITTEN", "count", stats.Written))
	fmt.Fprintln(out, i18n.M("IMPORT_SKIPPED", "count", stats.Skipped))
	if stats.Overlapped > 0 {
		fmt.Fprintln(out, i18n.M("IMPORT_OVERLAPPED", "count", stats.Overlapped))
	}
	fmt.Fprintln(out, i18n.M("IMPORT_FAILED", "count", stats.Failed))
	fmt.Fprintln(out, i18n.M("IMPORT_TAGS_ADDED", "count", stats.TagsAdded))

	if opts.dryRun {
		fmt.Fprintln(out, "\n"+i18n.M("IMPORT_DRY_RUN"))
		return stats, nil
	}

	cursor := pullBackCursor(result.SafeCursor, result.Proposals, stats.FailedProposalIDs)

	// まだ確定していない区間を次回へ渡す。
	// カーソルの更新より先に保存する。ここで異常終了しても、次回は
	// 同じ範囲を読み直すだけで区間を失わない。
	if err := store.SaveOpenStates(ctx, result.OpenStates); err != nil {
		return nil, err
	}
	// 通知の重複判定に使う記録も次回へ渡す。
	// 判定の期間を過ぎたものは捨てる。残しても使わないので溜める意味がない。
	// ただし基準は cutoff ではなくカーソルにする。カーソルより後の通知は
	// 引き戻しで読み直されるので、その再判定に使う分まで捨てると
	// 一度抑えた再通知が Kmemo として復活してしまう。
	expireBefore := cursor
	if expireBefore.IsZero() {
		expireBefore = result.SafeCursor
	}
	if err := store.SaveNotificationSeen(ctx, result.NotificationSeen, expireBefore.Add(-normalize.NotificationDedupeWindow)); err != nil {
		return nil, err
	}

	if cursor.IsZero() {
		fmt.Fprintln(out, "\n"+i18n.M("IMPORT_CURSOR_UNCHANGED"))
		return stats, nil
	}
	// カーソルの前進と合わせて、Range の後に挿入された遅れて届いたイベントの
	// 検査と、読み直した低水位マークの削除も1つのトランザクションで行う。
	// 取り込みの最中に新しい遅れて届いたイベントがマークを更新していたら
	// 値が一致せず、消えずに次回へ引き継がれる。
	if err := store.AdvanceCursorChecked(ctx, rawlog.CursorNormalize, cursor, rangedRowID, backfillMark); err != nil {
		return nil, err
	}
	fmt.Fprintln(out, "\n"+i18n.M("IMPORT_CURSOR_ADVANCED", "cursor", rawlog.FormatTime(cursor)))
	return stats, nil
}

// newClientResolver は端末ごとの gkill 接続を返す関数を作る。
//
// 端末別ユーザー（<プレフィックス>+<端末名>）へ書き分けるため、接続も端末ごとに要る。
// 実際に書き込む端末の分だけ遅延して作る。
//
// 接続を作った時点でログインまで済ませる。ログインの成否を最初の1件で確定させ、
// 失敗を覚えておくことで、書き込み候補ごとにログインを繰り返さないようにする
// （gkill のログイン試行は IP ごとに 15 分で 10 回まで）。
func newClientResolver(ctx context.Context, cfg *config.Config, logger *slog.Logger) gkillclient.ClientResolver {
	type entry struct {
		client *gkillclient.Client
		err    error
	}
	entries := map[rawlog.Device]entry{}

	return func(device rawlog.Device) (*gkillclient.Client, error) {
		if e, ok := entries[device]; ok {
			return e.client, e.err
		}

		user := cfg.GkillUserFor(device)
		if user == "" {
			err := i18n.Error("IMPORT_USER_UNKNOWN", "device", strconv.Quote(string(device)))
			entries[device] = entry{err: err}
			return nil, err
		}

		client, err := connect.NewClient(cfg, device)
		if err != nil {
			entries[device] = entry{err: err}
			return nil, err
		}

		if err := client.Login(ctx); err != nil {
			err = i18n.Error("IMPORT_LOGIN_FAILED", "device", strconv.Quote(string(device)), "user", user, "err", err)
			logger.Error("ログインできないため、この端末の分は書き込まない",
				"device", device, "gkill_user", user, "error", err)
			entries[device] = entry{err: err}
			return nil, err
		}

		logger.Info("gkill へ書き込む", "device", device, "gkill_user", user, "base_url", cfg.GkillBaseURL)
		entries[device] = entry{client: client}
		return client, nil
	}
}

// newClientForSync はこの端末の記録を書き込む接続を作る（まだログインしない）。
func newClientForSync(cfg *config.Config) (*gkillclient.Client, error) {
	return connect.NewClient(cfg, cfg.Device)
}

// singleClientResolver は、ログイン済みの client をこの端末の書き込み先として返す関数を作る。
// ほかの端末名の記録（AUTOLOG_ALLOWED_DEVICES）は、今までどおり端末ごとの接続を作って書く。
func singleClientResolver(cfg *config.Config, client *gkillclient.Client, logger *slog.Logger) gkillclient.ClientResolver {
	others := newClientResolver(context.Background(), cfg, logger)
	return func(device rawlog.Device) (*gkillclient.Client, error) {
		if cfg.GkillUserFor(device) == client.User() {
			return client, nil
		}
		return others(device)
	}
}

// untilNowCutoffLag は --until-now のときに「いま」から引く猶予。
//
// 接続系 (Wi-Fi・Bluetooth・充電) やウィンドウの結合は「次のイベント」を見て
// 初めて判定される。直近ちょうどまで処理すると、切断・切替の直後が
// 結合相手を待たずに確定しうる。最長の結合の許容間隔 (1分) を確実に超える値にし、
// run_import.ps1 が自前で持つ 2 分と揃える。直近 2 分は次回にまわるだけで失われない。
const untilNowCutoffLag = 2 * time.Minute

// resolveImportCutoff は取り込みの上限時刻を決める。
func resolveImportCutoff(flag string, untilNow bool) (time.Time, error) {
	if untilNow {
		if flag != "" {
			return time.Time{}, i18n.Error("IMPORT_UNTIL_NOW_WITH_CUTOFF")
		}
		return time.Now().Add(-untilNowCutoffLag), nil
	}
	return resolveCutoff(flag)
}

// cutoffNotAhead は、取り込みの上限が読み始める位置（または処理カーソル）より先に無いかを返す。
// true なら読む範囲が空で、カーソルを進めるどころか巻き戻してしまうので、取り込みを行わない。
// 低水位マークで from がカーソルより前に下がっていても、上限がカーソルに届いていなければ止める
// （マークの分は、上限がカーソルを越える次の取り込みが読み直す）。
func cutoffNotAhead(cutoff time.Time, from time.Time, cursor time.Time, hasCursor bool) bool {
	if !cutoff.After(from) {
		return true
	}
	return hasCursor && !cutoff.After(cursor)
}

// pullBackCursor は次回の開始位置を決める。
//
// normalize が出した安全な位置を上限としつつ、
// 書き込めなかったものが再処理されるよう、その手前まで引き戻す。
func pullBackCursor(safeCursor time.Time, proposals []normalize.Proposal, failedProposalIDs []string) time.Time {
	if len(failedProposalIDs) == 0 {
		return safeCursor
	}

	failed := map[string]struct{}{}
	for _, id := range failedProposalIDs {
		failed[id] = struct{}{}
	}

	cursor := safeCursor
	for _, proposal := range proposals {
		if _, ok := failed[proposal.ID]; !ok {
			continue
		}
		if at := proposal.Time(); !at.IsZero() && at.Before(cursor) {
			cursor = at
		}
	}
	return cursor
}

// importScreenshots は撮りためたスクリーンショットを同じ PC の gkill へ取り込む。
// gkill が読むフォルダ（インストーラーが整えた GKILL_LOCAL_SCREENSHOT_DIR。デフォルトの利用者の rep
// 「AutoScreenshot_<端末名>」が指す）へ mtime を撮影時刻のまま転送し、gkill の既存の gkill_server idf で登録する。
// 別の PC の gkill のときと、転送先を決めていないときは何もしない。
func importScreenshots(cmd *cobra.Command) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if !cfg.ImportsScreenshotsLocally() {
		fmt.Fprintln(out, i18n.M("IMPORT_SCREENSHOTS_SKIPPED"))
		return nil
	}
	server := localgkill.New(cfg.GkillLocalServer, cfg.GkillLocalHome)
	moved, err := server.ImportScreenshots(cmd.Context(), cfg.ScreenshotDir, cfg.GkillLocalScreenshotDir, time.Now())
	if err != nil {
		return i18n.Error("IMPORT_SCREENSHOTS_FAILED", "count", moved, "err", err)
	}
	fmt.Fprintln(out, i18n.M("IMPORT_SCREENSHOTS_DONE", "count", moved))
	return nil
}
