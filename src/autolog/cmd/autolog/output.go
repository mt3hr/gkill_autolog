package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/spf13/cobra"
)

// logOutput はロガーと最後のエラーの出力先。
// ウィンドウなしの exe（autologw.exe）をタスクから起動すると標準エラーが無いので、prepareOutput が
// $AUTOLOG_HOME\logs\<サブコマンド>_YYYYMMDD.log へ向け直す。
var logOutput io.Writer = os.Stderr

// prepareOutput は、標準エラーが使えなければ出力をログファイルへ向ける。
// 向け直したら、cobra の出力と panic の出力も同じ所へ書く。
func prepareOutput(cmd *cobra.Command) {
	if stdHandlesUsable() {
		return
	}
	home, err := config.ResolveHome()
	if err != nil {
		return
	}
	log := &dailyLog{dir: filepath.Join(home, "logs"), prefix: cmd.Name(), now: time.Now}
	logOutput = log
	cmd.SetOut(log)
	cmd.SetErr(log)
	// panic はランタイムが直接書くので、ファイルを渡しておく（その日のファイルへ追記する）。
	if file, err := log.open(); err == nil {
		_ = debug.SetCrashOutput(file, debug.CrashOptions{})
		_ = file.Close()
	}
}

// dailyLog は日ごとのファイルへ追記する。日をまたいだら次のファイルへ切り替える。
type dailyLog struct {
	dir    string
	prefix string
	now    func() time.Time

	mu   sync.Mutex
	day  string
	file *os.File
}

func (d *dailyLog) path(day string) string {
	return filepath.Join(d.dir, fmt.Sprintf("%s_%s.log", d.prefix, day))
}

func (d *dailyLog) open() (*os.File, error) {
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(d.path(d.now().Format("20060102")), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
}

func (d *dailyLog) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	day := d.now().Format("20060102")
	if d.file == nil || day != d.day {
		if d.file != nil {
			_ = d.file.Close()
			d.file = nil
		}
		file, err := d.open()
		if err != nil {
			// 書けなくても本体は止めない（ログが原因で収集を止めない）。
			return len(p), nil
		}
		d.file, d.day = file, day
	}
	return d.file.Write(p)
}
