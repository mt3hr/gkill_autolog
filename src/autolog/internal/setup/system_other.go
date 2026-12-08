//go:build !windows

package setup

func findLocalGkill() (LocalGkill, bool) { return LocalGkill{}, false }

func envOverrides() []string { return nil }
