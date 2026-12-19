package collect

// 編集前に読む: .claude/skills/autolog-windows-collect/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"context"
	"errors"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// ErrUnsupportedPlatform はこの環境では収集できないことを表す。
//
// 一時的な失敗 (画面に繋がらない、D-Bus が動いていない) とは区別する。
// こちらは何度やり直しても変わらないので、呼び出し側は常駐を諦めてよい。
var ErrUnsupportedPlatform = errors.New("autolog collect is not supported on this platform")

// Options は収集の設定。
//
// config パッケージを import せずに済ませるため、必要な値だけを受け取る。
// collect のテストが config.Load の環境解決の影響を受けないようにする狙いもある。
type Options struct {
	// Device は収集元の端末名。
	Device rawlog.Device

	// Linux は Linux でだけ使う設定。他のプラットフォームでは無視される。
	Linux LinuxOptions

	// Targets は集める対象。ゼロ値は「全部集める」。
	//
	// 止める側を書く形にしてあるのは、設定に何も書いていない利用者（更新前からの利用者）が
	// 気づかないまま何かを集めなくならないようにするため（Android の記録種別のデフォルト値と同じ約束）。
	// 「端末の利用」（ロック・解除・ログオン・ログオフ・電源）は止められない。
	// collector_start / collector_stop が他の区間を閉じる基準だから。
	Targets Targets

	// Stop は、OS から終了の通知（Windows のログオフ・シャットダウン）を受けたときに呼ぶ。
	// 収集の外で動いているもの（撮影・Chrome 拡張の受信サーバー）も止めるため、呼び出し側の ctx を止める関数を渡す。
	// nil なら収集だけを止める。
	Stop func()

	// Tray はタスクトレイのアイコン。nil なら出さない。Windows だけで使い、ほかでは無視する。
	// 終了の通知を受けるウィンドウを1つにするため、アイコンはセッションの監視と同じウィンドウで扱う。
	Tray *TrayOptions
}

// Targets は集めない対象。どれも false（ゼロ値）なら全部集める。
type Targets struct {
	// SkipApp はアプリの利用（操作を伴う前面ウィンドウ）を集めない。入力のフックも掛けない。
	SkipApp bool
	// SkipWifi は Wi-Fi の SSID を集めない。
	SkipWifi bool
	// SkipBluetooth は Bluetooth の接続を集めない。
	SkipBluetooth bool
	// SkipCharging は充電の状態を集めない。
	SkipCharging bool
}

// TrayOptions はタスクトレイのアイコンとメニュー。
type TrayOptions struct {
	// Icon は .ico ファイルの中身。
	Icon []byte
	// Tooltip はアイコンに重ねたときに出す文。
	Tooltip string
	// Items はメニューの項目。Label が空の項目は区切り線。
	// Action はメッセージループとは別のゴルーチンで呼ぶので、時間が掛かってもよい。
	Items []TrayItem
	// Ready はアイコンを出した後に1度だけ呼ぶ。通知を出す関数を渡す（どのゴルーチンから呼んでもよい）。
	Ready func(notify func(title string, message string))
}

// TrayItem はタスクトレイのメニューの1項目。
type TrayItem struct {
	Label  string
	Action func()
}

// LinuxOptions は Linux の収集手段に関する設定。
//
// どれもデフォルトは空で、空なら環境から手段を導く。特定環境の決め打ちは置かない。
type LinuxOptions struct {
	// WindowCommand は前面ウィンドウを JSON で出すコマンド。
	// 標準の手段でウィンドウを取れないデスクトップ環境のための代わりの手段。
	WindowCommand string

	// InputMethod は入力の観測手段。auto / evdev / x11 / none。
	InputMethod string

	// InputDevices は使う /dev/input/event* を固定するときに指定する。
	InputDevices []string

	// SSIDCommand は SSID を1行で出すコマンド。
	SSIDCommand string
}

// collectorFunc は1つの収集を回す。ctx が終わるまで返らない。
type collectorFunc func(context.Context) error

// foregroundWindow は前面ウィンドウの情報。
//
// winapi.ForegroundWindow / linuxapi.ForegroundWindow を collect 側へ翻訳したもの。
// 翻訳は platform_*.go が行い、collect のロジックはどちらも知らない。
type foregroundWindow struct {
	AppName        string
	AppDisplayName string
	WindowTitle    string
	ProcessPath    string
	PID            uint32
}

// foregroundWindowFunc は前面ウィンドウを取得する。
// 2つ目の戻り値が false のときは前面ウィンドウが無い (ロック中など)。
type foregroundWindowFunc func() (foregroundWindow, bool, error)

// eventSource は入力フックとセッション監視に共通の形。
//
// 要素型を型パラメータにしてあるのは、winapi と linuxapi が
// それぞれ自分の列挙型でチャネルを持つため。変換用のゴルーチンを挟むと
// 「Events() が閉じたことの検出」と「Run の終了待ち」という
// 既存の停止処理をもう一度包む必要があるので、型をそろえて済ませる。
type eventSource[K ~string] interface {
	// Events は観測したものを送る。Run が終わるときに閉じる。
	Events() <-chan K
	// Run は観測を回す。ctx が終わるまで返らない。
	Run(ctx context.Context) error
}

// netPowerProbes は接続状態の観測関数。
//
// 2つ目の戻り値が false のときは取得に失敗しており、状態は分からない。
// 「取れなかった」を「切断」として扱わないための約束で、
// 失敗したときのログの文言はプラットフォームごとに違うため、
// ここへ渡す時点で警告まで済ませてある関数を受け取る。
type netPowerProbes struct {
	ssid      func() (string, bool)
	bluetooth func() ([]string, bool)
	charging  func() (bool, bool)
}
