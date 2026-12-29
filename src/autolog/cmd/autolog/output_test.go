package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// 日をまたいだら次の日のファイルへ切り替える。
func TestDailyLogRotates(t *testing.T) {
	dir := t.TempDir()
	// テストの固定時刻（合成値）
	now := time.Date(2024, 1, 1, 23, 59, 0, 0, time.UTC)
	log := &dailyLog{dir: dir, prefix: "tray", now: func() time.Time { return now }}

	if _, err := log.Write([]byte("一日目\n")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := log.Write([]byte("二日目\n")); err != nil {
		t.Fatal(err)
	}
	_ = log.file.Close()

	for name, want := range map[string]string{"tray_20240101.log": "一日目", "tray_20240102.log": "二日目"} {
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.TrimSpace(string(content)) != want {
			t.Errorf("%s = %q, want %q", name, content, want)
		}
	}
}

// 止める依頼はホームごとに分ける（試験用のホームの autolog を止めても本番を止めない）。
func TestStopEventNameIsPerHome(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("名前付きイベントで止めるのは Windows だけ")
	}
	a := stopEventName(`C:\autolog_home_a`)
	if a != stopEventName(`c:\AUTOLOG_HOME_A\`) {
		t.Error("同じホームの書き方の違いで名前が変わった")
	}
	if a == stopEventName(`C:\autolog_home_b`) {
		t.Error("別のホームが同じ名前になった")
	}
	if !strings.HasPrefix(a, `Local\`) {
		t.Errorf("Local の名前空間に置いていない: %s", a)
	}
}
