package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateSettingsFileKeepsUnknownLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), ConfigFileName)
	original := "\ufeff# 手動で書いたコメント\r\nAUTOLOG_DEVICE=Laptop\r\nMY_OWN_KEY=keep\r\nGKILL_USER=old\r\nGKILL_USER=older\r\n\r\nAUTOLOG_COLLECT_WIFI=off\r\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	err := UpdateSettingsFile(path, map[string]string{
		"GKILL_USER": "testuser",
		"GKILL_AUTH": "auto_users",
	}, []string{"AUTOLOG_COLLECT_WIFI"})
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(content)
	if !strings.HasPrefix(got, "\ufeff") {
		t.Error("BOM が無い")
	}
	want := "\ufeff# 手動で書いたコメント\r\nAUTOLOG_DEVICE=Laptop\r\nMY_OWN_KEY=keep\r\nGKILL_USER=testuser\r\n\r\nGKILL_AUTH=auto_users\r\n"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}

	settings, err := ReadSettingsFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if settings["GKILL_USER"] != "testuser" || settings["MY_OWN_KEY"] != "keep" {
		t.Errorf("読み直した値が違う: %v", settings)
	}
}

func TestUpdateSettingsFileCreatesNew(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", ConfigFileName)
	if err := UpdateSettingsFile(path, map[string]string{"B": "2", "A": "1"}, nil); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(path)
	if string(content) != "\ufeffA=1\r\nB=2\r\n" {
		t.Errorf("got %q", content)
	}
}
