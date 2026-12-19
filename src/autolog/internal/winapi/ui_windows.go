//go:build windows

package winapi

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var procMessageBoxW = user32.NewProc("MessageBoxW")

const (
	mbOK              = 0x00000000
	mbIconError       = 0x00000010
	mbIconInformation = 0x00000040
	mbSetForeground   = 0x00010000
)

// MessageBox はメッセージボックスを出し、閉じられるまで待つ。
// ウィンドウなしの exe（autologw.exe）から、手動で起動した人へエラーを知らせるために使う。
func MessageBox(title string, text string, isError bool) {
	titlePtr, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	textPtr, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	flags := uintptr(mbOK | mbSetForeground | mbIconInformation)
	if isError {
		flags = mbOK | mbSetForeground | mbIconError
	}
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(textPtr)), uintptr(unsafe.Pointer(titlePtr)), flags)
}

// StdHandlesUsable は標準エラーが使えるかを返す。
// ウィンドウなしの exe（-H windowsgui）をタスクから起動すると、標準出力も標準エラーも無い。
func StdHandlesUsable() bool {
	handle, err := windows.GetStdHandle(windows.STD_ERROR_HANDLE)
	return err == nil && handle != 0 && handle != windows.InvalidHandle
}
