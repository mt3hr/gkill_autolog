//go:build windows

package winapi

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/windows"
)

// 名前付きイベントで常駐を穏やかに止める。
//
// schtasks /End はプロセスを強制終了するので、collector_stop が残らず、次の起動が
// recovered lock を書く。止める側（autolog autostart stop・インストーラー）はこのイベントを立て、
// 常駐側は立ったら通常の停止の手順（最後の書き出しまで）を通る。
// 名前は Local\ に置く（同じログオンセッションの中だけで見える）。

// stopEventPollInterval は ctx の終わりを見に行く間隔。
const stopEventPollInterval = 500 * time.Millisecond

// WatchStopEvent は名前付きイベントを作り、シグナル状態になったら onStop を1度呼ぶ。ctx が終わったら監視をやめる。
func WatchStopEvent(ctx context.Context, name string, onStop func()) error {
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	// 手動リセット・初期状態は立っていない。
	handle, err := windows.CreateEvent(nil, 1, 0, namePtr)
	if handle == 0 {
		return fmt.Errorf("failed to create stop event: %w", err)
	}
	go func() {
		defer windows.CloseHandle(handle)
		for {
			event, _ := windows.WaitForSingleObject(handle, uint32(stopEventPollInterval/time.Millisecond))
			if event == windows.WAIT_OBJECT_0 {
				onStop()
				return
			}
			if ctx.Err() != nil {
				return
			}
		}
	}()
	return nil
}

// SignalStopEvent は名前付きイベントを立てる。常駐していなければ（イベントが無ければ）false を返す。
func SignalStopEvent(name string) (bool, error) {
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false, err
	}
	handle, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, namePtr)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to open stop event: %w", err)
	}
	defer windows.CloseHandle(handle)
	if err := windows.SetEvent(handle); err != nil {
		return false, fmt.Errorf("failed to signal stop event: %w", err)
	}
	return true, nil
}
