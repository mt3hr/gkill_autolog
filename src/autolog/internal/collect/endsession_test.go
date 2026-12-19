package collect

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// stuckSessionWatcher は、終了の通知の処理の中でメッセージループが止まった監視の代わり。
// ctx が終わっても Run が返らない（ウィンドウのスレッドが通知の処理でふさがっているため）。
type stuckSessionWatcher struct {
	events  chan testSessionKind
	release chan struct{}
}

func (w *stuckSessionWatcher) Events() <-chan testSessionKind { return w.events }

func (w *stuckSessionWatcher) Run(context.Context) error {
	<-w.release
	return nil
}

// 終了の通知を受けたら、監視の終了を待たずに collector_stop を出して返る。
// 待つと、通知の処理の中で止まっているメッセージループが返るのを待つことになり、書き出しが始まらない。
func TestSessionCollectorDoesNotWaitWatcherOnEndSession(t *testing.T) {
	emitter := newTestEmitter(t)
	watcher := &stuckSessionWatcher{events: make(chan testSessionKind, 1), release: make(chan struct{})}
	defer close(watcher.release)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	end := newEndSession(cancel, nil)

	c := newSessionCollector(emitter, slog.New(slog.DiscardHandler), watcher)
	c.abandon = end.started

	done := make(chan error, 1)
	go func() { done <- c.run(ctx) }()
	waitForEvents(t, emitter, 1)

	// 通知を受けたウィンドウは、ログオフを記録してから終了の手順を始める。
	c.record(testSessionKind(rawlog.SessionLogoff))
	go end.begin()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("終了の通知の後も、セッションの収集が監視の終了を待ち続けた")
	}

	got := sessionActions(t, drainEmitter(emitter))
	want := []rawlog.SessionAction{rawlog.SessionCollectorStart, rawlog.SessionLogoff, rawlog.SessionCollectorStop}
	if len(got) != len(want) {
		t.Fatalf("記録 = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("記録[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// 終了の通知がなければ、これまでどおり監視の終了を待つ。
func TestAwaitSourceWaitsWithoutAbandon(t *testing.T) {
	done := make(chan error, 1)
	returned := make(chan struct{})
	go func() {
		_ = awaitSource(done, nil)
		close(returned)
	}()
	select {
	case <-returned:
		t.Fatal("監視が終わる前に返った")
	case <-time.After(50 * time.Millisecond):
	}
	done <- nil
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("監視が終わっても返らなかった")
	}
}

func TestEndSessionBeginWaitsForFlush(t *testing.T) {
	stopped := 0
	cancelled := 0
	end := newEndSession(func() { cancelled++ }, func() { stopped++ })

	go func() {
		<-end.started
		time.Sleep(20 * time.Millisecond)
		end.finished()
	}()
	if !end.begin() {
		t.Fatal("書き出しが終わったのに、時間切れを返した")
	}
	// 2回目は止め直さない（待つだけ）
	if !end.begin() {
		t.Fatal("2回目の begin が時間切れを返した")
	}
	if cancelled != 1 || stopped != 1 {
		t.Fatalf("cancel = %d, stopAll = %d, want 1, 1", cancelled, stopped)
	}
}

func TestEndSessionBeginTimesOut(t *testing.T) {
	end := newEndSession(func() {}, nil)
	end.waitLimit = 30 * time.Millisecond
	if end.begin() {
		t.Fatal("書き出しが終わっていないのに true を返した")
	}
}

// 集めない対象は「取れなかった」と同じ扱いになり、イベントを1件も出さない。
func TestNetPowerProbesWithoutTargets(t *testing.T) {
	probes := netPowerProbes{
		ssid:      func() (string, bool) { return "SSID-A", true },
		bluetooth: func() ([]string, bool) { return []string{"DeviceA"}, true },
		charging:  func() (bool, bool) { return true, true },
	}
	if !probes.without(Targets{SkipWifi: true, SkipBluetooth: true}).any() {
		t.Fatal("充電が残っているのに any() が false")
	}
	if probes.without(Targets{SkipWifi: true, SkipBluetooth: true, SkipCharging: true}).any() {
		t.Fatal("全部止めたのに any() が true")
	}

	emitter := newTestEmitter(t)
	c := newNetPowerCollector(emitter, slog.New(slog.DiscardHandler), probes.without(Targets{SkipWifi: true, SkipBluetooth: true}))
	// テストの固定時刻（合成値）
	c.poll(time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC))
	events := drainEmitter(emitter)
	if len(events) != 1 || events[0].EventType != rawlog.EventPower {
		types := make([]rawlog.EventType, 0, len(events))
		for _, e := range events {
			types = append(types, e.EventType)
		}
		t.Fatalf("イベント = %v, want 充電の1件だけ", types)
	}
}
