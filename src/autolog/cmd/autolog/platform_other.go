//go:build !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
)

func stdHandlesUsable() bool { return true }

// watchStopRequest は Windows 以外では何もしない（SIGTERM で止める）。
func watchStopRequest(context.Context, string, func(), *slog.Logger) {}

func requestStop(string) (bool, error) {
	return false, errors.New("停止の依頼は Windows だけ。SIGTERM で止めてください")
}

func hideChildWindow(*exec.Cmd) {}

func startDetached(path string, args ...string) error {
	cmd := exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func openFolder(string) error { return errors.New("Windows だけ") }

func showMessage(title string, text string, _ bool) { fmt.Fprintf(os.Stderr, "%s: %s\n", title, text) }

func uiIsJapanese() bool { return true }

func isWindows() bool { return false }
