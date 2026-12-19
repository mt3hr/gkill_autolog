package collect

// 編集前に読む: .claude/skills/autolog-windows-collect/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"context"
	"sync"
	"time"
)

// endSessionWaitLimit は、OS から終了の通知を受けたウィンドウが、最後の書き出しを待つ上限。
//
// Windows はログオフ・シャットダウンの通知（WM_ENDSESSION）を処理し終えた GUI のプロセスを、
// その後いつでも強制終了できる。通知の処理の中で待たずに返すと、collector_stop と直前の入力が書けずに消える。
// 一方で待ちすぎると、5秒で「このアプリがシャットダウンを妨げています」が出る。
// 停止時の書き出しのロック待ち（finalFlushBusyWait の3秒）に余裕を足し、5秒の枠に収める。
const endSessionWaitLimit = 4 * time.Second

// endSession は、OS から終了の通知を受けたときの手順。
//
// 通知を受けるウィンドウのスレッドは、メッセージループを回しているスレッドそのものなので、
// そこで書き出しを待つ間はメッセージループが止まる。止まったメッセージループの終了を待つコレクタ
// （セッションの監視）がいると、コレクタが返らず、書き出しも始まらず、時間切れで強制終了される。
// そこで通知を受けたら started を閉じ、コレクタには監視の終了を待たずに返ってもらう。
type endSession struct {
	once sync.Once

	// started は終了の通知を受けたら閉じる。コレクタは監視の終了を待たずに返る。
	started chan struct{}
	// flushed は collect.Run が最後の書き出しを終えたら閉じる。
	flushed     chan struct{}
	flushedOnce sync.Once

	// cancel はコレクタを止める。
	cancel context.CancelFunc
	// stopAll は収集の外で動いているもの（撮影・Chrome 拡張の受信サーバー）も止める。nil でよい。
	stopAll func()

	waitLimit time.Duration
}

func newEndSession(cancel context.CancelFunc, stopAll func()) *endSession {
	return &endSession{
		started:   make(chan struct{}),
		flushed:   make(chan struct{}),
		cancel:    cancel,
		stopAll:   stopAll,
		waitLimit: endSessionWaitLimit,
	}
}

// begin は終了の通知を受けたウィンドウのスレッドから呼ぶ。収集を止め、最後の書き出しが終わるまで
// （上限 waitLimit）待つ。時間内に書き出しが終わったら true を返す。
// 何度呼んでもよい（止めるのは1度だけ。待つのは毎回）。
func (e *endSession) begin() bool {
	e.once.Do(func() {
		close(e.started)
		e.cancel()
		if e.stopAll != nil {
			e.stopAll()
		}
	})
	timer := time.NewTimer(e.waitLimit)
	defer timer.Stop()
	select {
	case <-e.flushed:
		return true
	case <-timer.C:
		return false
	}
}

// finished は collect.Run が最後の書き出しを終えたときに呼ぶ。
func (e *endSession) finished() {
	e.flushedOnce.Do(func() { close(e.flushed) })
}

// awaitSource は監視（入力フック・セッションの監視）の終了を待つ。
// abandon が閉じたら待たずに返る（終了の通知の処理の中で、監視のメッセージループが止まっているため）。
// abandon が nil なら、終了まで待つ。
func awaitSource(done <-chan error, abandon <-chan struct{}) error {
	select {
	case err := <-done:
		return err
	case <-abandon:
		return nil
	}
}
