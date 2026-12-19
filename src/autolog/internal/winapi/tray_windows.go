//go:build windows

package winapi

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// タスクトレイのアイコン。
//
// ウィンドウは SessionWatcher のものを使う（自分では作らない）。ログオフ・シャットダウンの通知
// （WM_ENDSESSION）を受けるウィンドウを1つにして、最後の書き出しを待つ場所を1か所にするため。
// 外部の systray のライブラリは自分のウィンドウを持ち、そのウィンドウの WM_ENDSESSION を扱えないので使わない。

var (
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	procShellNotifyIconW         = shell32.NewProc("Shell_NotifyIconW")
	procCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	procAppendMenuW              = user32.NewProc("AppendMenuW")
	procTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	procDestroyMenu              = user32.NewProc("DestroyMenu")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon              = user32.NewProc("DestroyIcon")
)

const (
	nimAdd    = 0x0
	nimModify = 0x1
	nimDelete = 0x2

	nifMessage = 0x01
	nifIcon    = 0x02
	nifTip     = 0x04
	nifInfo    = 0x10

	niifInfo = 0x1

	wmNull         = 0x0000
	wmLButtonUp    = 0x0202
	wmRButtonUp    = 0x0205
	wmApp          = 0x8000
	wmTrayCallback = wmApp + 1

	mfString    = 0x0000
	mfSeparator = 0x0800

	tpmRightButton = 0x0002
	tpmNoNotify    = 0x0080
	tpmReturnCmd   = 0x0100

	smCxSmIcon = 49

	trayIconID       = 1
	trayMenuIDOffset = 1000
)

// TrayConfig はタスクトレイのアイコンとメニュー。
type TrayConfig struct {
	// Icon は .ico ファイルの中身。
	Icon []byte
	// Tooltip はアイコンに重ねたときに出す文（127文字まで）。
	Tooltip string
	// Items はメニューの項目。Label が空なら区切り線。
	Items []TrayMenuItem
	// Ready はアイコンを用意した後に1度だけ呼ぶ。通知を出す関数を渡す。
	Ready func(notify func(title string, message string))
}

// TrayMenuItem はメニューの1項目。Action はメッセージループとは別のゴルーチンで呼ぶ。
type TrayMenuItem struct {
	Label  string
	Action func()
}

// notifyIconData は NOTIFYICONDATAW。
type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     uintptr
}

type trayIcon struct {
	hwnd           uintptr
	config         *TrayConfig
	icon           uintptr
	taskbarCreated uint32

	mu    sync.Mutex
	added bool
}

func newTrayIcon(hwnd uintptr, config *TrayConfig) *trayIcon {
	t := &trayIcon{hwnd: hwnd, config: config}
	if name, err := windows.UTF16PtrFromString("TaskbarCreated"); err == nil {
		id, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(name)))
		t.taskbarCreated = uint32(id)
	}
	if icon, err := createIconFromICO(config.Icon); err == nil {
		t.icon = icon
	}
	return t
}

// add はアイコンを出す。ログオン直後は Explorer がまだ無く失敗することがあるが、
// そのときは Explorer の起動（TaskbarCreated）を受けて出し直す。
func (t *trayIcon) add() {
	data := t.data(nifMessage | nifIcon | nifTip)
	data.uCallbackMessage = wmTrayCallback
	copyUTF16(data.szTip[:], t.config.Tooltip)
	ok, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&data)))
	t.mu.Lock()
	t.added = ok != 0
	t.mu.Unlock()
}

func (t *trayIcon) remove() {
	data := t.data(0)
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&data)))
	t.mu.Lock()
	t.added = false
	t.mu.Unlock()
	if t.icon != 0 {
		procDestroyIcon.Call(t.icon)
		t.icon = 0
	}
}

// notify は通知（吹き出し）を出す。どのゴルーチンから呼んでもよい。アイコンが出ていなければ何もしない。
func (t *trayIcon) notify(title string, message string) {
	t.mu.Lock()
	added := t.added
	t.mu.Unlock()
	if !added {
		return
	}
	data := t.data(nifInfo)
	copyUTF16(data.szInfoTitle[:], title)
	copyUTF16(data.szInfo[:], message)
	data.dwInfoFlags = niifInfo
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&data)))
}

func (t *trayIcon) data(flags uint32) notifyIconData {
	data := notifyIconData{
		hWnd:   t.hwnd,
		uID:    trayIconID,
		uFlags: flags,
		hIcon:  t.icon,
	}
	data.cbSize = uint32(unsafe.Sizeof(data))
	return data
}

// showMenu はカーソルの位置にメニューを出し、選ばれた項目の Action を別のゴルーチンで呼ぶ。
// メッセージループのスレッドで呼ぶこと。
func (t *trayIcon) showMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	for i, item := range t.config.Items {
		if item.Label == "" {
			procAppendMenuW.Call(menu, mfSeparator, 0, 0)
			continue
		}
		label, err := windows.UTF16PtrFromString(item.Label)
		if err != nil {
			continue
		}
		procAppendMenuW.Call(menu, mfString, uintptr(trayMenuIDOffset+i), uintptr(unsafe.Pointer(label)))
	}

	var cursor struct{ x, y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
	// 前面にしないと、メニューの外をクリックしてもメニューが閉じない（TrackPopupMenu の決まった使い方）。
	procSetForegroundWindow.Call(t.hwnd)
	selected, _, _ := procTrackPopupMenu.Call(menu, tpmRightButton|tpmReturnCmd|tpmNoNotify,
		uintptr(cursor.x), uintptr(cursor.y), 0, t.hwnd, 0)
	procPostMessageW.Call(t.hwnd, wmNull, 0, 0)

	index := int(selected) - trayMenuIDOffset
	if selected == 0 || index < 0 || index >= len(t.config.Items) {
		return
	}
	if action := t.config.Items[index].Action; action != nil {
		go action()
	}
}

// handle はトレイ宛てのメッセージを処理する。処理したら true を返す。
func (t *trayIcon) handle(message uint32, lParam uintptr) bool {
	switch {
	case message == wmTrayCallback:
		if lParam == wmLButtonUp || lParam == wmRButtonUp {
			t.showMenu()
		}
		return true
	case t.taskbarCreated != 0 && message == t.taskbarCreated:
		// Explorer が起動し直した（または、ログオン直後に遅れて起動した）。アイコンを出し直す。
		t.add()
		return true
	}
	return false
}

func copyUTF16(dst []uint16, s string) {
	encoded, err := windows.UTF16FromString(s)
	if err != nil {
		return
	}
	if len(encoded) > len(dst) {
		encoded = encoded[:len(dst)]
		encoded[len(encoded)-1] = 0
	}
	copy(dst, encoded)
}

// createIconFromICO は .ico の中から小さいアイコンの大きさに合う1枚を選んで HICON にする。
func createIconFromICO(ico []byte) (uintptr, error) {
	want, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	if want == 0 {
		want = 16
	}
	image, size, err := pickICOImage(ico, int(want))
	if err != nil {
		return 0, err
	}
	icon, _, callErr := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&image[0])), uintptr(len(image)), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	if icon == 0 {
		return 0, fmt.Errorf("failed to create icon: %w", callErr)
	}
	return icon, nil
}

// pickICOImage は .ico の画像のうち、want 以上で最も小さいもの（無ければ最も大きいもの）を返す。
func pickICOImage(ico []byte, want int) ([]byte, int, error) {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[0:2]) != 0 || binary.LittleEndian.Uint16(ico[2:4]) != 1 {
		return nil, 0, errors.New("not an .ico file")
	}
	count := int(binary.LittleEndian.Uint16(ico[4:6]))
	if count == 0 || len(ico) < 6+count*16 {
		return nil, 0, errors.New("broken .ico directory")
	}
	bestIndex, bestSize := -1, 0
	largestIndex, largestSize := -1, 0
	for i := range count {
		entry := ico[6+i*16 : 6+(i+1)*16]
		size := int(entry[0])
		if size == 0 {
			size = 256
		}
		if size > largestSize {
			largestIndex, largestSize = i, size
		}
		if size >= want && (bestIndex < 0 || size < bestSize) {
			bestIndex, bestSize = i, size
		}
	}
	if bestIndex < 0 {
		bestIndex, bestSize = largestIndex, largestSize
	}
	entry := ico[6+bestIndex*16 : 6+(bestIndex+1)*16]
	length := int(binary.LittleEndian.Uint32(entry[8:12]))
	offset := int(binary.LittleEndian.Uint32(entry[12:16]))
	if length <= 0 || offset < 0 || offset+length > len(ico) {
		return nil, 0, errors.New("broken .ico image entry")
	}
	return ico[offset : offset+length], bestSize, nil
}
