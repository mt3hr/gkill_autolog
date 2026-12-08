//go:build !windows

package localgkill

import "os/exec"

func hideWindow(*exec.Cmd) {}
