package normalize

// 収集する対象（config.env の AUTOLOG_COLLECT_*）を止めたときの境界。
// normalize は対象を知らない。止めた種別のイベントが「来ない」だけなので、
// その種別が丸ごと無い日でも、ほかの種別とカーソルが止まらないことを確かめる。

import (
	"testing"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// アプリの利用・Chrome の閲覧と再生・Bluetooth・充電を止めた日。端末の利用と Wi-Fi だけが来る。
func TestDayWithSomeKindsMissing(t *testing.T) {
	result := runNormalize(t, []*rawlog.Event{
		event(t, "s1", rawlog.EventSession, 0, nil, rawlog.SessionPayload{Action: rawlog.SessionUnlock}),
		event(t, "w1", rawlog.EventWifi, 10*min, nil, rawlog.WifiPayload{SSID: "TestSSID", Connected: true}),
		event(t, "w2", rawlog.EventWifi, 50*min, nil, rawlog.WifiPayload{SSID: "TestSSID", Connected: false}),
		event(t, "s2", rawlog.EventSession, 90*min, nil, rawlog.SessionPayload{Action: rawlog.SessionLock}),
	}, 120*min)

	if got := len(proposalsBySource(result, SourceDevice)); got != 1 {
		t.Errorf("端末の利用 = %d 件, want 1", got)
	}
	if got := len(proposalsBySource(result, SourceWifi)); got != 1 {
		t.Errorf("Wi-Fi = %d 件, want 1", got)
	}
	for _, source := range []string{SourceWindow, SourceBrowser, SourceMedia, SourceBluetooth, SourceCharge} {
		if got := len(proposalsBySource(result, source)); got != 0 {
			t.Errorf("%s = %d 件, want 0（来ていない種別から書き込み候補を作った）", source, got)
		}
	}
	// 来ない種別を待ってカーソルが止まらない
	if cursor := result.SafeCursor.Sub(base()); cursor != 120*min {
		t.Errorf("SafeCursor = %v, want %v", cursor, 120*min)
	}
	if len(result.OpenStates) != 0 {
		t.Errorf("持ち越し = %+v, want なし", result.OpenStates)
	}
}

// Wi-Fi を止めたとき。設定を変えた setup apply が収集を止めて起動し直すので、
// 止めるときの collector_stop が開いていた接続の区間を閉じる。閉じないと、二度と切断が来ない
// 区間が永久に持ち越される。
func TestCollectorStopClosesIntervalOfStoppedTarget(t *testing.T) {
	result := runNormalize(t, []*rawlog.Event{
		event(t, "s1", rawlog.EventSession, 0, nil, rawlog.SessionPayload{Action: rawlog.SessionCollectorStart}),
		event(t, "w1", rawlog.EventWifi, 10*min, nil, rawlog.WifiPayload{SSID: "TestSSID", Connected: true}),
		// ここで Wi-Fi を止める設定にした。以後 Wi-Fi のイベントは来ない
		event(t, "s2", rawlog.EventSession, 60*min, nil, rawlog.SessionPayload{Action: rawlog.SessionCollectorStop}),
		event(t, "s3", rawlog.EventSession, 61*min, nil, rawlog.SessionPayload{Action: rawlog.SessionCollectorStart}),
	}, 180*min)

	wifi := proposalsBySource(result, SourceWifi)
	if len(wifi) != 1 {
		t.Fatalf("Wi-Fi = %d 件, want 1 (%+v)", len(wifi), wifi)
	}
	if wifi[0].StartTime.Sub(base()) != 10*min || wifi[0].EndTime.Sub(base()) != 60*min {
		t.Errorf("区間 = %v..%v, want 10m..1h0m（collector_stop で閉じる）",
			wifi[0].StartTime.Sub(base()), wifi[0].EndTime.Sub(base()))
	}
	for _, open := range result.OpenStates {
		if open.Source == SourceWifi {
			t.Errorf("Wi-Fi の区間を持ち越した: %+v", open)
		}
	}
}
