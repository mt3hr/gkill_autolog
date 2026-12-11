//go:build !windows

package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

func stdHandlesUsable() bool { return true }

// watchStopRequest は Windows 以外では何もしない（SIGTERM で止める）。
func watchStopRequest(context.Context, string, func(), *slog.Logger) {}

func requestStop(string) (bool, error) {
	return false, i18n.Error("STOP_REQUEST_WINDOWS_ONLY")
}

func hideChildWindow(*exec.Cmd) {}

func startDetached(path string, args ...string) error {
	cmd := exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func openFolder(string) error { return i18n.Error("WINDOWS_ONLY") }

func showMessage(title string, text string, _ bool) { fmt.Fprintf(os.Stderr, "%s: %s\n", title, text) }

func isWindows() bool { return false }
