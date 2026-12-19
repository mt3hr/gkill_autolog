//go:build windows

package autostart

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// hideWindow は schtasks のコンソール画面を出さない（ウィンドウなしの autologw.exe やインストーラーから呼ばれるため）。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
