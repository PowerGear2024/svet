package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkipSearchDir(t *testing.T) {
	if !skipSearchDir("Windows") || !skipSearchDir("node_modules") {
		t.Fatal("system dirs must be skipped")
	}
	if skipSearchDir("Desktop") || skipSearchDir("Users") {
		t.Fatal("user dirs must be searched")
	}
}

func TestMergeCopiesKeepsDiskOnly(t *testing.T) {
	got := mergeCopies(
		[]runningCopy{{path: `C:\a\Widget.exe`, pid: 10}},
		[]string{`C:\a\Widget.exe`, `D:\b\Widget.exe`},
	)
	if len(got) != 2 {
		t.Fatalf("got %#v", got)
	}
}

func TestDiskSearchFindsWidgetExe(t *testing.T) {
	if os.Getenv("SVET_DISK_TEST") == "" {
		t.Skip("долгий обход дисков")
	}
	self := filepath.Join(t.TempDir(), "self.exe")
	found := findDiskCopies(self)
	if len(found) == 0 {
		t.Fatal("на дисках не найден Widget.exe")
	}
	for _, p := range found {
		if !strings.EqualFold(filepath.Base(p), "Widget.exe") {
			t.Fatalf("unexpected %s", p)
		}
		if !isWidgetFile(p) {
			t.Fatalf("not a widget: %s", p)
		}
		t.Log(p)
	}
}
