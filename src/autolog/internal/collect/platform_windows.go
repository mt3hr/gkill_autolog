//go:build windows

package collect

// 編集前に読む: .claude/skills/autolog-windows-collect/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"errors"
	"log/slog"
	"os"
	"slices"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/winapi"
)

// newPlatformCollectors は Windows で回す収集を組み立てる。
//
// 収集そのもののロジックは OS を知らないタグ無しのファイルにあり、
// ここは winapi との接続だけを行う。
func newPlatformCollectors(emitter *Emitter, opts Options, logger *slog.Logger, end *endSession) ([]collectorFunc, error) {
	watcher := winapi.NewSessionWatcher()
	session := newSessionCollector(emitter, logger, watcher)
	session.abandon = end.started

	// ログオフ・シャットダウンの通知（WM_ENDSESSION）は、通知を受けたウィンドウの処理の中で
	// 最後の書き出しを待ってから返す。返した直後にプロセスは強制終了されうる。
	// user32 を読み込んだプロセスにはコンソールのログオフ・シャットダウンの通知が届かず、
	// ウィンドウなしの exe（autologw.exe）にはコンソールそのものが無いので、ここが唯一の経路になる。
	// kind が空なのは、ログオフでもシャットダウンでもない終了（Restart Manager など）。
	watcher.OnEndSession = func(kind winapi.SessionEventKind) {
		if kind != "" {
			session.record(kind)
		}
		if !end.begin() {
			logger.Warn("終了の通知の後、最後の書き出しが時間内に終わらなかった")
		}
	}
	if opts.Tray != nil {
		watcher.Tray = trayConfigOf(opts.Tray)
	}

	collectors := []collectorFunc{session.run}

	if opts.Targets.SkipApp {
		logger.Info("アプリの利用は集めない設定になっている")
	} else {
		window := newWindowCollector(emitter, logger, winapi.NewInputHook(), foregroundWindowOf)
		window.abandon = end.started
		collectors = append(collectors, window.run)
	}

	windows := &windowsProbes{logger: logger}
	probes := netPowerProbes{
		ssid:      windows.pollSSID,
		bluetooth: windows.pollBluetooth,
		charging:  windows.pollCharging,
	}.without(opts.Targets)
	if probes.any() {
		netPower := newNetPowerCollector(emitter, logger, probes)
		// スリープ復帰をセッションの収集から接続の収集へ伝える。
		// suspend で normalize が接続区間を閉じるため、復帰後は状態を取り直して
		// 「つながっているもの」を記録し直す必要がある。ポーリング間隔からの
		// 自前検知 (sleepGapThreshold) では30秒未満のスリープを取りこぼす。
		session.onResume = netPower.requestReobserve
		collectors = append(collectors, netPower.run)
	} else {
		logger.Info("Wi-Fi・Bluetooth・充電はどれも集めない設定になっている")
	}

	return collectors, nil
}

// trayConfigOf はタスクトレイの設定を winapi の形に変換する。
func trayConfigOf(tray *TrayOptions) *winapi.TrayConfig {
	items := make([]winapi.TrayMenuItem, 0, len(tray.Items))
	for _, item := range tray.Items {
		items = append(items, winapi.TrayMenuItem{Label: item.Label, Action: item.Action})
	}
	return &winapi.TrayConfig{
		Icon:    tray.Icon,
		Tooltip: tray.Tooltip,
		Items:   items,
		Ready:   tray.Ready,
	}
}

// foregroundWindowOf は winapi の前面ウィンドウを collect 側の型に変換する。
//
// 自分のプロセスのウィンドウは「前面ウィンドウなし」として扱う。トレイのメニューを開くと、Windows の決まりで
// 常駐の隠しウィンドウ（セッション監視用のウィンドウ）が前面になる。そのまま記録すると、ウィンドウの内部の名前が
// アプリの利用の TimeIs として gkill に並ぶ。なしにすれば、入力はそれまでのウィンドウへも付かずに捨てられる。
func foregroundWindowOf() (foregroundWindow, bool, error) {
	info, ok, err := winapi.GetForegroundWindow()
	if err != nil || !ok {
		return foregroundWindow{}, false, err
	}
	if info.PID == uint32(os.Getpid()) {
		return foregroundWindow{}, false, nil
	}
	return foregroundWindow{
		AppName:        info.AppName,
		AppDisplayName: info.AppDisplayName,
		WindowTitle:    info.WindowTitle,
		ProcessPath:    info.ProcessPath,
		PID:            info.PID,
	}, true, nil
}

// windowsProbes は接続状態の観測を winapi へ委ねる。
//
// 失敗したときの案内は Windows 固有 (位置情報の許可) なので、
// 共通側 (netpower.go) へは持ち上げずここに置く。
type windowsProbes struct {
	logger *slog.Logger

	// wifiPermissionWarned は位置情報の許可が無い旨の警告を一度だけ出すためのフラグ。
	wifiPermissionWarned bool
}

// pollSSID は現在の SSID を返す。
// 2つ目の戻り値が false のときは取得に失敗しており、状態は分からない。
func (p *windowsProbes) pollSSID() (string, bool) {
	ssid, ok, err := winapi.CurrentSSID()
	switch {
	case errors.Is(err, winapi.ErrWlanPermissionDenied):
		if !p.wifiPermissionWarned {
			p.wifiPermissionWarned = true
			p.logger.Warn("位置情報が許可されていないため Wi-Fi の収集を行わない。" +
				"設定 > プライバシーとセキュリティ > 位置情報 で" +
				"「位置情報サービス」と「デスクトップ アプリが位置情報にアクセスできるようにする」を有効にすること")
		}
		return "", false
	case err != nil:
		p.logger.Warn("SSIDを取得できなかった", "error", err)
		return "", false
	case !ok:
		// 取得はできて、つながっていないことが分かった。
		return "", true
	}
	return ssid, true
}

// pollBluetooth は接続中の Bluetooth 機器名を返す。
// 比較を安定させるため名前順に並べる。
// 2つ目の戻り値が false のときは取得に失敗しており、状態は分からない。
func (p *windowsProbes) pollBluetooth() ([]string, bool) {
	devices, err := winapi.ConnectedBluetoothDevices()
	if err != nil {
		p.logger.Warn("Bluetooth機器を列挙できなかった", "error", err)
		return nil, false
	}
	slices.Sort(devices)
	return devices, true
}

// pollCharging は充電中かを返す。
// 2つ目の戻り値が false のときは取得に失敗しており、状態は分からない。
func (p *windowsProbes) pollCharging() (bool, bool) {
	charging, err := winapi.IsCharging()
	if err != nil {
		p.logger.Warn("充電状態を取得できなかった", "error", err)
		return false, false
	}
	return charging, true
}
