package autostart

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

type fakeSchtasks struct {
	calls    []string
	existing map[string]bool
	// legacy は手動で登録した古いタスク（powershell.exe を起動する）。名前は existing にも入れる
	legacy map[string]bool
}

func (f *fakeSchtasks) run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := name + " " + strings.Join(args, " ")
	if args[0] == "/Create" {
		// XML の一時ファイル名は毎回変わるので取り除く
		call = name + " /Create /TN " + args[2]
		f.existing[args[2]] = true
	}
	f.calls = append(f.calls, call)
	if args[0] == "/Query" {
		if !f.existing[args[2]] {
			return nil, errors.New("not found")
		}
		if f.legacy[args[2]] {
			return []byte(`<Command>powershell.exe</Command><Arguments>-File run_import.ps1</Arguments>`), nil
		}
		return []byte(`<Command>"C:\Program Files\gkill_autolog\autologw.exe"</Command>`), nil
	}
	if args[0] == "/Delete" {
		delete(f.existing, args[2])
	}
	return nil, nil
}

func newTestController(t *testing.T, f *fakeSchtasks) *Controller {
	return &Controller{
		Prefix:      "gkill_autolog_test",
		ExePath:     `C:\Program Files\gkill_autolog\autologw.exe`,
		Home:        `C:\autolog test home`,
		UserID:      `DOMAIN\testuser`,
		TempDir:     t.TempDir(),
		Run:         f.run,
		StopTimeout: time.Second,
		Sleep:       func(time.Duration) {},
	}
}

func TestTrayTaskXML(t *testing.T) {
	xml, err := buildTrayTaskXML(`DOMAIN\testuser`, `C:\Program Files\gkill_autolog\autologw.exe`, []string{"--home", `C:\autolog test home`})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<LogonTrigger>",
		"<LogonType>InteractiveToken</LogonType>",
		"<RunLevel>LeastPrivilege</RunLevel>",
		"<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>",
		"<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>",
		`<Command>"C:\Program Files\gkill_autolog\autologw.exe"</Command>`,
		`<Arguments>tray --autostart --home "C:\autolog test home"</Arguments>`,
		`<WorkingDirectory>C:\Program Files\gkill_autolog</WorkingDirectory>`,
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("XML に %s が無い:\n%s", want, xml)
		}
	}
}

func TestImportTaskXML(t *testing.T) {
	xml, err := buildImportTaskXML(`DOMAIN\testuser`, `C:\autolog\autologw.exe`, []string{"import", "--until-now", "--screenshots"}, "05:30")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<StartBoundary>2026-01-01T05:30:00</StartBoundary>",
		"<DaysInterval>1</DaysInterval>",
		"<StartWhenAvailable>true</StartWhenAvailable>",
		"<LogonType>InteractiveToken</LogonType>",
		"<Arguments>import --until-now --screenshots</Arguments>",
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("XML に %s が無い:\n%s", want, xml)
		}
	}
	if _, err := buildImportTaskXML(`DOMAIN\testuser`, `C:\autolog\autologw.exe`, nil, "25:00"); err == nil {
		t.Error("読めない時刻を受け付けた")
	}
}

func TestRegisterCreatesBothTasks(t *testing.T) {
	f := &fakeSchtasks{existing: map[string]bool{}}
	c := newTestController(t, f)
	if err := c.Register(context.Background(), io.Discard, RegisterOptions{ImportTime: DefaultImportTime}); err != nil {
		t.Fatal(err)
	}
	want := []string{"schtasks /Create /TN gkill_autolog_test_tray", "schtasks /Create /TN gkill_autolog_test_import"}
	if !slices.Equal(f.calls, want) {
		t.Errorf("calls = %v, want %v", f.calls, want)
	}
}

// 止める依頼で止まれば /End（強制終了）しない。collector_stop が残るのはこちらの道だけ。
func TestStopPrefersRequest(t *testing.T) {
	f := &fakeSchtasks{existing: map[string]bool{"gkill_autolog_test_tray": true}}
	c := newTestController(t, f)
	running := true
	c.RequestStop = func() (bool, error) { running = false; return true, nil }
	c.CollectRunning = func() bool { return running }

	if err := c.Stop(context.Background(), io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, call := range f.calls {
		if strings.Contains(call, "/End /TN gkill_autolog_test_tray") {
			t.Errorf("止まったのに強制終了した: %v", f.calls)
		}
	}
}

// 依頼しても止まらなければ、最後の手段で /End する。
func TestStopFallsBackToEnd(t *testing.T) {
	f := &fakeSchtasks{existing: map[string]bool{"gkill_autolog_test_tray": true}}
	c := newTestController(t, f)
	running := true
	c.RequestStop = func() (bool, error) { return true, nil }
	c.CollectRunning = func() bool { return running }
	c.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if args[0] == "/End" {
			running = false
		}
		return f.run(ctx, name, args...)
	}

	if err := c.Stop(context.Background(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.calls, "schtasks /End /TN gkill_autolog_test_tray") {
		t.Errorf("強制終了しなかった: %v", f.calls)
	}
}

// 何も登録していなくても、消す処理はエラーにならない（アンインストールを何度呼んでもよい）。
func TestUnregisterIsIdempotent(t *testing.T) {
	f := &fakeSchtasks{existing: map[string]bool{}}
	c := newTestController(t, f)
	for range 2 {
		if err := c.Unregister(context.Background(), io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	for _, call := range f.calls {
		if strings.Contains(call, "/Delete") {
			t.Errorf("無いタスクを消そうとした: %v", f.calls)
		}
	}
}

// デフォルトのプレフィックスでは手動で登録した古い取り込みのタスクと名前が重なる。autolog が登録したものでなければ止めも消しもしない。
func TestUnregisterLeavesLegacyTask(t *testing.T) {
	f := &fakeSchtasks{existing: map[string]bool{}, legacy: map[string]bool{}}
	c := newTestController(t, f)
	f.existing[c.ImportTask()] = true
	f.legacy[c.ImportTask()] = true
	f.existing[c.TrayTask()] = true
	if err := c.Unregister(context.Background(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if !f.existing[c.ImportTask()] {
		t.Errorf("手動で登録した取り込みのタスクを消した: %v", f.calls)
	}
	if f.existing[c.TrayTask()] {
		t.Errorf("autolog のタスクを消していない: %v", f.calls)
	}
	if slices.Contains(f.calls, "schtasks /End /TN "+c.ImportTask()) {
		t.Errorf("手動で登録した取り込みを止めた: %v", f.calls)
	}
}

func TestDecodeSchtasksOutput(t *testing.T) {
	if got := DecodeSchtasksOutput([]byte{0xFF, 0xFE, 'A', 0, 'B', 0}); got != "AB" {
		t.Errorf("UTF-16 = %q", got)
	}
	if got := DecodeSchtasksOutput([]byte("<Task>")); got != "<Task>" {
		t.Errorf("ASCII = %q", got)
	}
}

func TestEncodeUTF16LEWithBOM(t *testing.T) {
	got := encodeUTF16LEWithBOM("A")
	if !slices.Equal(got, []byte{0xFF, 0xFE, 'A', 0}) {
		t.Errorf("got %v", got)
	}
}
