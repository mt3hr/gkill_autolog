package setup

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/autostart"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/connect"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/localgkill"
)

// Options は実際の System を組み立てるのに要るもの。
type Options struct {
	Home           string
	ExePath        string // タスクが起動する autologw.exe
	TaskHome       string // タスクへ --home で渡すホーム（空なら渡さない）
	UserID         string
	Version        string
	RequestStop    func() (bool, error)
	CollectRunning func() bool
}

// NewSystem は実際に外へ出る System を作る。
func NewSystem(opts Options) System {
	return System{
		FindLocalGkill: findLocalGkill,
		EnvOverrides:   envOverrides,
		QueryTask: func(ctx context.Context, name string) (TaskInfo, bool) {
			out, err := autostart.ExecRunner(ctx, "schtasks", "/Query", "/TN", name, "/XML")
			if err != nil {
				return TaskInfo{}, false
			}
			return parseTaskXML(out), true
		},
		DeleteTask: func(ctx context.Context, name string) error {
			if out, err := autostart.ExecRunner(ctx, "schtasks", "/Delete", "/TN", name, "/F"); err != nil {
				return i18n.Error("SETUP_LEGACY_TASK_DELETE_FAILED", "task", name, "output", strings.TrimSpace(string(out)))
			}
			return nil
		},
		EndTask: func(ctx context.Context, name string) {
			_, _ = autostart.ExecRunner(ctx, "schtasks", "/End", "/TN", name)
		},
		ProbeLocal: localgkill.Probe,
		LinkLocal: func(ctx context.Context, local LocalGkill, endpoint localgkill.Endpoint, login localgkill.AdminLogin, req localgkill.LinkRequest) (localgkill.LinkResult, bool, error) {
			return localgkill.LinkAsAdmin(ctx, localgkill.New(local.Server, local.Home), endpoint, login, req)
		},
		CheckLogin: func(ctx context.Context, cfg *config.Config) error {
			client, err := connect.NewClient(cfg, cfg.Device)
			if err != nil {
				return err
			}
			return client.Login(ctx)
		},
		Controller: func(prefix string) *autostart.Controller {
			return &autostart.Controller{
				Prefix:         prefix,
				ExePath:        opts.ExePath,
				Home:           opts.TaskHome,
				UserID:         opts.UserID,
				TempDir:        os.TempDir(),
				Run:            autostart.ExecRunner,
				RequestStop:    opts.RequestStop,
				CollectRunning: opts.CollectRunning,
			}
		},
		CollectRunning: opts.CollectRunning,
		DefaultDevice:  config.DefaultDeviceName,
		Now:            time.Now,
		Sleep:          time.Sleep,
		Version:        opts.Version,
	}
}

var (
	taskCommand   = regexp.MustCompile(`(?s)<Command>(.*?)</Command>`)
	taskArguments = regexp.MustCompile(`(?s)<Arguments>(.*?)</Arguments>`)
	xmlUnescaper  = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'")
)

// parseTaskXML は schtasks /Query /XML の出力から起動するものを読む。出力が UTF-16 でも読む。
func parseTaskXML(out []byte) TaskInfo {
	text := autostart.DecodeSchtasksOutput(out)
	var task TaskInfo
	if m := taskCommand.FindStringSubmatch(text); m != nil {
		task.Command = xmlUnescaper.Replace(strings.TrimSpace(m[1]))
	}
	if m := taskArguments.FindStringSubmatch(text); m != nil {
		task.Arguments = xmlUnescaper.Replace(strings.TrimSpace(m[1]))
	}
	return task
}

// gkillServerIn は gkill のインストール先から gkill_server.exe を返す。無ければ空。
func gkillServerIn(installDir string) string {
	if installDir == "" {
		return ""
	}
	path := filepath.Join(installDir, "gkill_server.exe")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}
