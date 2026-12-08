//go:build windows

package main

import (
	"context"
	"log/slog"
	"os/exec"
	"syscall"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/winapi"
	"golang.org/x/sys/windows"
)

func stdHandlesUsable() bool { return winapi.StdHandlesUsable() }

// watchStopRequest は、autolog autostart stop（インストーラーも使う）からの停止の依頼を待つ。
func watchStopRequest(ctx context.Context, home string, stop func(), logger *slog.Logger) {
	if err := winapi.WatchStopEvent(ctx, stopEventName(home), func() {
		logger.Info("停止を頼まれたため止める")
		stop()
	}); err != nil {
		logger.Warn("停止の依頼を受ける準備ができなかった。止めるときは強制終了になる", "error", err)
	}
}

// requestStop は常駐に止まるよう頼む。常駐していなければ false。
func requestStop(home string) (bool, error) {
	return winapi.SignalStopEvent(stopEventName(home))
}

// hideChildWindow は子プロセスのコンソールの窓を出さない。
func hideChildWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// startDetached は子プロセスを起動して待たない。タスクのジョブから外して起動し、
// 常駐（タスク）が止まっても道連れにしない（トレイから起動したインストーラーのため）。
// ジョブが外すことを許していなければ、そのまま起動し直す。
func startDetached(path string, args ...string) error {
	cmd := exec.Command(path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_BREAKAWAY_FROM_JOB}
	if err := cmd.Start(); err == nil {
		return cmd.Process.Release()
	}
	cmd = exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// openFolder はエクスプローラーでフォルダを開く。
func openFolder(path string) error {
	return startDetached("explorer.exe", path)
}

func showMessage(title string, text string, isError bool) { winapi.MessageBox(title, text, isError) }

func uiIsJapanese() bool { return winapi.UIIsJapanese() }

func isWindows() bool { return true }
