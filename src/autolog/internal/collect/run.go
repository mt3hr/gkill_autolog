package collect

// 編集前に読む: .claude/skills/autolog-windows-collect/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"context"
	"errors"
	"log/slog"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
	"golang.org/x/sync/errgroup"
)

// Run は常駐して端末の操作ログを収集する。ctx が終わるまで返らない。
//
// 収集するもの:
//   - 操作を伴うアクティブウィンドウ（クリック・ホイール・キー入力のみ）
//   - ロック・解除・ログオン・ログオフ・電源
//   - Wi-Fi・Bluetooth・充電の接続状態
//
// 何をどう観測するかは platform_*.go が決める。この関数は
// 「どのコレクタを動かすか」を受け取って動かすだけで、OS を知らない。
//
// Chrome 拡張と Android からの受信は ingest パッケージが担当する。
func Run(ctx context.Context, store *rawlog.Store, opts Options, logger *slog.Logger) error {
	if err := validateDevice(opts.Device); err != nil {
		return err
	}

	emitter := NewEmitter(store, opts.Device, logger)

	// コレクタだけを止める ctx。OS から終了の通知を受けたときは、
	// 呼び出し側の ctx を待たずにこれで止め、最後の書き出しを急ぐ。
	ctx, cancelCollectors := context.WithCancel(ctx)
	defer cancelCollectors()
	end := newEndSession(cancelCollectors, opts.Stop)
	// どの経路で返っても、終了の通知を受けたウィンドウを待たせたままにしない。
	defer end.finished()

	// プラットフォームの判定を recoverUnfinishedSession より先に行う。
	// 逆にすると、収集できない環境 (Android・macOS) の autolog collect が
	// 実際には無い recovered lock を1件書いてからエラー終了する。
	collectorFns, err := newPlatformCollectors(emitter, opts, logger, end)
	if err != nil {
		return err
	}

	// 前回が異常終了していれば、先に未終了セッションを閉じておく。
	if err := recoverUnfinishedSession(ctx, store, emitter, logger); err != nil {
		// 復元に失敗しても収集は続ける。生ログは残っているので後から対処できる。
		logger.Error("未終了セッションの補完に失敗した", "error", err)
	}

	// 終了は2段階にする。コレクタと emitter を同じ ctx で止めると、
	// emitter が残りを書き出して返った**あと**にコレクタが collector_stop や
	// 最終入力を Emit することがあり、それらがキューに残ったまま消える。
	// コレクタが全員終わってから emitter を止めれば取りこぼさない。
	emitterCtx, stopEmitter := context.WithCancel(context.WithoutCancel(ctx))
	defer stopEmitter()
	emitterDone := make(chan error, 1)
	go func() {
		emitterDone <- emitter.Run(emitterCtx)
	}()

	collectors, collectorsCtx := errgroup.WithContext(ctx)
	for _, fn := range collectorFns {
		collectors.Go(func() error {
			return fn(collectorsCtx)
		})
	}

	logger.Info("収集を開始した", "device", opts.Device, "raw_db", store.Path())

	err = collectors.Wait()
	stopEmitter()
	if emitterErr := <-emitterDone; emitterErr != nil && !errors.Is(emitterErr, context.Canceled) {
		err = errors.Join(err, emitterErr)
	}
	// 最後の書き出しが済んだ。終了の通知を受けたウィンドウは、これを待ってから返る。
	end.finished()
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
