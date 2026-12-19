// Package autostart は autolog のタスク（タスクスケジューラ）を扱う。
//
// gkill の autostart（gkill リポジトリの src/server/gkill/main/common/autostart.go）と同じ作り:
// schtasks /Create /XML で登録し、管理者権限は要らない。タスクは2つ。
//   - <プレフィックス>_tray: ログオン時に autologw.exe tray（ウィンドウなしの常駐とトレイ）
//   - <プレフィックス>_import: 毎日決めた時刻に autologw.exe import --until-now
//
// セッション0で動かさない約束は XML の InteractiveToken・LeastPrivilege で守る
// （セッション0では入力デスクトップを開けず、画面も前面ウィンドウも取れない）。
package autostart

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// DefaultPrefix はタスク名のデフォルトのプレフィックス。試験では別のプレフィックスにして本番のタスクと衝突させない。
const DefaultPrefix = "gkill_autolog"

// DefaultImportTime は定期の取り込みのデフォルトの時刻。
const DefaultImportTime = "04:30"

// stopWaitTimeout は止める依頼の後に常駐が止まるのを待つ上限。
// 常駐の停止は最後の書き出し（ロック待ち3秒）と撮影・受信サーバーの後片付けで、数秒で終わる。
const stopWaitTimeout = 20 * time.Second

// CommandRunner は外部コマンド（schtasks）を実行する。テストで差し替える。
type CommandRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

// ExecRunner は実際に起動する。
func ExecRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	hideWindow(cmd)
	return cmd.CombinedOutput()
}

// Controller はタスクの登録・解除・起動・停止。
type Controller struct {
	// Prefix はタスク名のプレフィックス。
	Prefix string
	// ExePath はタスクが起動する autologw.exe。
	ExePath string
	// Home は --home で渡すホーム。空なら渡さない（デフォルトのホーム）。
	Home string
	// UserID はタスクを動かす Windows 利用者（DOMAIN\name）。
	UserID string
	// TempDir はタスクの XML を一時的に書く場所。
	TempDir string
	Run     CommandRunner

	// RequestStop は常駐に止まるよう頼む（名前付きイベント）。常駐していなければ false。
	RequestStop func() (bool, error)
	// CollectRunning は収集が動いているか（collect.lock がロックされているか）を返す。
	CollectRunning func() bool

	StopTimeout time.Duration
	Sleep       func(time.Duration)
}

// TrayTask は常駐のタスクの名前。
func (c *Controller) TrayTask() string { return c.Prefix + "_tray" }

// ImportTask は定期の取り込みのタスクの名前。
func (c *Controller) ImportTask() string { return c.Prefix + "_import" }

// RegisterOptions は登録の設定。
type RegisterOptions struct {
	// ImportTime は定期の取り込みの時刻（HH:MM）。
	ImportTime string
	// ImportScreenshots は取り込みのあとにスクリーンショットも取り込むか（同じ PC の gkill のとき）。
	ImportScreenshots bool
}

// Register は2つのタスクを登録する。同じ名前のタスクがあれば置き換える（/F）。
func (c *Controller) Register(ctx context.Context, out io.Writer, opts RegisterOptions) error {
	trayXML, err := buildTrayTaskXML(c.UserID, c.ExePath, c.homeArgs())
	if err != nil {
		return err
	}
	importArgs := append([]string{"import", "--until-now"}, c.homeArgs()...)
	if opts.ImportScreenshots {
		importArgs = append(importArgs, "--screenshots")
	}
	importXML, err := buildImportTaskXML(c.UserID, c.ExePath, importArgs, opts.ImportTime)
	if err != nil {
		return err
	}
	if err := c.create(ctx, c.TrayTask(), trayXML); err != nil {
		return err
	}
	if err := c.create(ctx, c.ImportTask(), importXML); err != nil {
		return err
	}
	fmt.Fprintf(out, "registered: %s\nregistered: %s\n", c.TrayTask(), c.ImportTask())
	return nil
}

func (c *Controller) homeArgs() []string {
	if c.Home == "" {
		return nil
	}
	return []string{"--home", c.Home}
}

func (c *Controller) create(ctx context.Context, name string, taskXML string) error {
	file, err := os.CreateTemp(c.TempDir, "gkill_autolog_task_*.xml")
	if err != nil {
		return i18n.Error("AUTOSTART_XML_WRITE_FAILED", "err", err)
	}
	xmlPath := file.Name()
	defer func() { _ = os.Remove(xmlPath) }()
	if _, err := file.Write(encodeUTF16LEWithBOM(taskXML)); err != nil {
		_ = file.Close()
		return i18n.Error("AUTOSTART_XML_WRITE_FAILED", "err", err)
	}
	if err := file.Close(); err != nil {
		return i18n.Error("AUTOSTART_XML_WRITE_FAILED", "err", err)
	}
	if output, err := c.Run(ctx, "schtasks", "/Create", "/TN", name, "/XML", xmlPath, "/F"); err != nil {
		return i18n.Error("AUTOSTART_REGISTER_FAILED", "task", name, "err", err, "output", strings.TrimSpace(string(output)))
	}
	return nil
}

// Unregister は常駐を止めて2つのタスクを消す。無ければ何もしない（アンインストールを何度呼んでもよい）。
func (c *Controller) Unregister(ctx context.Context, out io.Writer) error {
	if err := c.Stop(ctx, out); err != nil {
		return err
	}
	var errs []error
	for _, name := range []string{c.TrayTask(), c.ImportTask()} {
		exists, owned := c.ownedTask(ctx, name)
		if !exists {
			fmt.Fprintf(out, "not registered: %s\n", name)
			continue
		}
		if !owned {
			// デフォルトのプレフィックスでは、手動で登録した古い取り込みのタスク（powershell.exe で run_import.ps1）と名前が重なる。
			// 設定が途中で失敗した後のアンインストールでそれを消すと、手動で入れた取り込みがエラーも出ずに止まる。
			fmt.Fprintf(out, "skipped (not started by autolog): %s\n", name)
			continue
		}
		if output, err := c.Run(ctx, "schtasks", "/Delete", "/TN", name, "/F"); err != nil {
			errs = append(errs, i18n.Error("AUTOSTART_DELETE_FAILED", "task", name, "err", err, "output", strings.TrimSpace(string(output))))
			continue
		}
		fmt.Fprintf(out, "unregistered: %s\n", name)
	}
	return errors.Join(errs...)
}

// Start は常駐のタスクを今すぐ起動し、収集が始まる（collect.lock がロックされる）まで待つ。
func (c *Controller) Start(ctx context.Context, out io.Writer) error {
	if output, err := c.Run(ctx, "schtasks", "/Run", "/TN", c.TrayTask()); err != nil {
		return i18n.Error("AUTOSTART_RUN_FAILED", "task", c.TrayTask(), "err", err, "output", strings.TrimSpace(string(output)))
	}
	if c.CollectRunning != nil {
		if !c.waitUntil(func() bool { return c.CollectRunning() }) {
			return i18n.Error("AUTOSTART_NOT_STARTED", "task", c.TrayTask())
		}
	}
	fmt.Fprintf(out, "started: %s\n", c.TrayTask())
	return nil
}

// Stop は常駐を穏やかに止める。止まっていれば何もしない。
//
// まず名前付きイベントで止めるよう頼み（最後の書き出しまで通る。collector_stop が残る）、
// collect.lock が空くのを待つ。止まらなければ最後の手段で /End（強制終了。次の起動が recovered lock を書く）。
// 定期の取り込みが動いていれば、それも /End する（書き込み履歴には成功した分しか載らないので、途中で止めてもやり直される）。
func (c *Controller) Stop(ctx context.Context, out io.Writer) error {
	if c.RequestStop != nil {
		requested, err := c.RequestStop()
		if err != nil {
			fmt.Fprintf(out, "warning: %s\n", i18n.M("AUTOSTART_STOP_REQUEST_FAILED", "err", err))
		}
		if requested && c.CollectRunning != nil {
			if c.waitUntil(func() bool { return !c.CollectRunning() }) {
				fmt.Fprintf(out, "stopped: %s\n", c.TrayTask())
				c.endImport(ctx)
				return nil
			}
			fmt.Fprintf(out, "warning: %s\n", i18n.M("AUTOSTART_STOP_TIMEOUT", "timeout", c.stopTimeout()))
		}
	}
	if c.TaskExists(ctx, c.TrayTask()) {
		// 動いていないタスクへの /End は失敗を返すが、止めたい状態にはなっているので気にしない
		_, _ = c.Run(ctx, "schtasks", "/End", "/TN", c.TrayTask())
	}
	c.endImport(ctx)
	if c.CollectRunning != nil && !c.waitUntil(func() bool { return !c.CollectRunning() }) {
		return i18n.Error("AUTOSTART_NOT_STOPPED")
	}
	fmt.Fprintf(out, "stopped: %s\n", c.TrayTask())
	return nil
}

func (c *Controller) endImport(ctx context.Context) {
	if _, owned := c.ownedTask(ctx, c.ImportTask()); owned {
		_, _ = c.Run(ctx, "schtasks", "/End", "/TN", c.ImportTask())
	}
}

// TaskExists はタスクがあるかを返す。
func (c *Controller) TaskExists(ctx context.Context, name string) bool {
	_, err := c.Run(ctx, "schtasks", "/Query", "/TN", name)
	return err == nil
}

// ownedTask は、名前のタスクがあるかと、その操作がこの autologw.exe（同じファイル名）を起動するものかを返す。
func (c *Controller) ownedTask(ctx context.Context, name string) (exists bool, owned bool) {
	output, err := c.Run(ctx, "schtasks", "/Query", "/TN", name, "/XML")
	if err != nil {
		return false, false
	}
	exe := "autologw.exe"
	if c.ExePath != "" {
		exe = filepath.Base(c.ExePath)
	}
	return true, strings.Contains(strings.ToLower(DecodeSchtasksOutput(output)), strings.ToLower(exe))
}

// DecodeSchtasksOutput は schtasks の出力を文字列にする（/XML は UTF-16 で出ることがある）。
func DecodeSchtasksOutput(b []byte) string {
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		b = b[2:]
	} else if len(b) < 2 || b[1] != 0 {
		return string(b)
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(units))
}

func (c *Controller) stopTimeout() time.Duration {
	if c.StopTimeout > 0 {
		return c.StopTimeout
	}
	return stopWaitTimeout
}

func (c *Controller) waitUntil(done func() bool) bool {
	sleep := c.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	const poll = 250 * time.Millisecond // 止まったかを確かめる間隔（コード上の定数）
	for waited := time.Duration(0); ; waited += poll {
		if done() {
			return true
		}
		if waited >= c.stopTimeout() {
			return false
		}
		sleep(poll)
	}
}

// buildTrayTaskXML はログオン時のタスク。
//   - ログオン時（その利用者）に、その利用者の対話トークン・最小権限で動かす（管理者権限は要らない）
//   - 実行時間の上限なし（デフォルトの 72 時間で止められないように）。電池の条件なし。多重起動は無視
func buildTrayTaskXML(userID string, exePath string, homeArgs []string) (string, error) {
	if err := checkTaskInputs(userID, exePath); err != nil {
		return "", err
	}
	args := append([]string{"tray", "--autostart"}, homeArgs...)
	trigger := "<LogonTrigger><Enabled>true</Enabled><UserId>" + escapeXMLText(userID) + "</UserId></LogonTrigger>"
	// 説明はタスク スケジューラの画面に出るので、登録する時点の言語にする。
	return buildTaskXML(i18n.M("AUTOSTART_TRAY_TASK_DESCRIPTION"), userID, trigger, false, "PT0S", exePath, args), nil
}

// buildImportTaskXML は毎日の取り込みのタスク。
//   - 時刻に PC がスリープしていたら、復帰したときに実行する（StartWhenAvailable）。--until-now なので遅れても1日分を取りこぼさない
//   - 取り込みが止まったまま残らないよう、実行時間の上限を2時間にする
func buildImportTaskXML(userID string, exePath string, args []string, importTime string) (string, error) {
	if err := checkTaskInputs(userID, exePath); err != nil {
		return "", err
	}
	clock, err := time.Parse("15:04", strings.TrimSpace(importTime))
	if err != nil {
		return "", i18n.Error("AUTOSTART_IMPORT_TIME_INVALID", "value", strconv.Quote(importTime), "err", err)
	}
	// 始まりの日付は繰り返しの起点でしかないので、切りのよい過去の日にする。
	start := fmt.Sprintf("2026-01-01T%02d:%02d:00", clock.Hour(), clock.Minute())
	trigger := "<CalendarTrigger><StartBoundary>" + start + "</StartBoundary><Enabled>true</Enabled>" +
		"<ScheduleByDay><DaysInterval>1</DaysInterval></ScheduleByDay></CalendarTrigger>"
	return buildTaskXML(i18n.M("AUTOSTART_IMPORT_TASK_DESCRIPTION"), userID, trigger, true, "PT2H", exePath, args), nil
}

func checkTaskInputs(userID string, exePath string) error {
	if userID == "" {
		return i18n.Error("AUTOSTART_USER_UNKNOWN")
	}
	if exePath == "" {
		return i18n.Error("AUTOSTART_EXE_UNKNOWN")
	}
	return nil
}

func buildTaskXML(description string, userID string, trigger string, startWhenAvailable bool, limit string, exePath string, args []string) string {
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, quoteWindowsArg(arg))
	}
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-16"?>` + "\n")
	b.WriteString(`<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">` + "\n")
	b.WriteString("  <RegistrationInfo><Description>" + escapeXMLText(description) + "</Description></RegistrationInfo>\n")
	b.WriteString("  <Triggers>" + trigger + "</Triggers>\n")
	b.WriteString(`  <Principals><Principal id="Author"><UserId>` + escapeXMLText(userID) + "</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>\n")
	b.WriteString("  <Settings>")
	b.WriteString("<MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>")
	b.WriteString("<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>")
	b.WriteString("<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>")
	b.WriteString("<AllowHardTerminate>true</AllowHardTerminate>")
	fmt.Fprintf(&b, "<StartWhenAvailable>%t</StartWhenAvailable>", startWhenAvailable)
	b.WriteString("<RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>")
	b.WriteString("<IdleSettings><StopOnIdleEnd>false</StopOnIdleEnd><RestartOnIdle>false</RestartOnIdle></IdleSettings>")
	b.WriteString("<AllowStartOnDemand>true</AllowStartOnDemand>")
	b.WriteString("<Enabled>true</Enabled>")
	b.WriteString("<Hidden>false</Hidden>")
	b.WriteString("<RunOnlyIfIdle>false</RunOnlyIfIdle>")
	b.WriteString("<WakeToRun>false</WakeToRun>")
	b.WriteString("<ExecutionTimeLimit>" + limit + "</ExecutionTimeLimit>")
	b.WriteString("<Priority>7</Priority>")
	b.WriteString("</Settings>\n")
	b.WriteString(`  <Actions Context="Author"><Exec>`)
	b.WriteString("<Command>" + escapeXMLText(quoteWindowsArg(exePath)) + "</Command>")
	if len(quoted) != 0 {
		b.WriteString("<Arguments>" + escapeXMLText(strings.Join(quoted, " ")) + "</Arguments>")
	}
	b.WriteString("<WorkingDirectory>" + escapeXMLText(windowsDir(exePath)) + "</WorkingDirectory>")
	b.WriteString("</Exec></Actions>\n")
	b.WriteString("</Task>\n")
	return b.String()
}

// windowsDir は Windows のパスの親ディレクトリを、動いている OS に依らず返す。
func windowsDir(p string) string {
	i := strings.LastIndexAny(p, `\/`)
	if i < 0 {
		return "."
	}
	dir := p[:i]
	if dir == "" || strings.HasSuffix(dir, ":") {
		return p[:i+1]
	}
	return dir
}

var xmlTextEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func escapeXMLText(s string) string {
	return xmlTextEscaper.Replace(s)
}

// quoteWindowsArg は空白や引用符を含む引数を、Windows のコマンドラインの規則で二重引用符に包む。
func quoteWindowsArg(arg string) string {
	if arg != "" && !strings.ContainsAny(arg, " \t\"") {
		return arg
	}
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for _, r := range arg {
		switch r {
		case '\\':
			backslashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, backslashes*2+1))
			b.WriteRune('"')
			backslashes = 0
		default:
			b.WriteString(strings.Repeat(`\`, backslashes))
			backslashes = 0
			b.WriteRune(r)
		}
	}
	b.WriteString(strings.Repeat(`\`, backslashes*2))
	b.WriteByte('"')
	return b.String()
}

// encodeUTF16LEWithBOM は schtasks /XML が読む UTF-16（BOM 付きリトルエンディアン）にする。
func encodeUTF16LEWithBOM(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 2+len(units)*2)
	out[0], out[1] = 0xFF, 0xFE
	for i, unit := range units {
		binary.LittleEndian.PutUint16(out[2+i*2:], unit)
	}
	return out
}
