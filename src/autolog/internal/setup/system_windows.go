//go:build windows

package setup

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

// gkill のインストーラー（gkill リポジトリの src/installer/windows/gkill.iss）が書く場所。
const (
	gkillUninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\{6F2C5B1E-8D4A-4C7B-9E3F-2A1D5C8B7E40}_is1`
	gkillInstallerKey = `Software\gkill\installer`
)

func findLocalGkill() (LocalGkill, bool) {
	installDir := readHKCU(gkillUninstallKey, "InstallLocation")
	server := gkillServerIn(installDir)
	if server == "" {
		return LocalGkill{}, false
	}
	return LocalGkill{Server: server, Home: readHKCU(gkillInstallerKey, "GkillHomeDir")}, true
}

func readHKCU(path string, name string) string {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	value, _, err := key.GetStringValue(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}

// envOverrides は config.env より優先されてしまう利用者の環境変数（AUTOLOG_*・GKILL_*）の名前。
func envOverrides() []string {
	key, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()
	names, err := key.ReadValueNames(-1)
	if err != nil {
		return nil
	}
	var found []string
	for _, name := range names {
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "AUTOLOG_") || strings.HasPrefix(upper, "GKILL_") {
			found = append(found, name)
		}
	}
	return found
}
