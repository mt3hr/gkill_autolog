//go:build windows

package localgkill

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// hideWindow は子プロセスのコンソール画面を出さない。
// ウィンドウなしの autologw.exe からコンソールの exe を起動すると、そのままでは黒いコンソール画面が開く。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
