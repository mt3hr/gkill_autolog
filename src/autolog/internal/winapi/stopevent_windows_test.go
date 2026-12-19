//go:build windows

package winapi

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestStopEventSignals(t *testing.T) {
	name := fmt.Sprintf(`Local\gkill_autolog_test_stop_%d`, os.Getpid())

	if ok, err := SignalStopEvent(name); err != nil || ok {
		t.Fatalf("監視する側がいないのに ok = %v, err = %v", ok, err)
	}

	stopped := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := WatchStopEvent(ctx, name, func() { close(stopped) }); err != nil {
		t.Fatalf("WatchStopEvent: %v", err)
	}
	if ok, err := SignalStopEvent(name); err != nil || !ok {
		t.Fatalf("ok = %v, err = %v", ok, err)
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("イベントを立てても止まらなかった")
	}
}
