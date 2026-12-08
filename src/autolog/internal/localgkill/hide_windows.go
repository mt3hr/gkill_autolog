//go:build windows

package localgkill

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// hideWindow は子プロセスのコンソールの窓を出さない。
// 窓なしの autologw.exe からコンソールの exe を起動すると、そのままでは黒い窓が開く。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
