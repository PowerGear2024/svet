package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestVerNewer(t *testing.T) {
	cases := []struct {
		a, b  string
		newer bool
	}{
		{"2.9", "2.8", true},
		{"2.8", "2.9", false},
		{"2.9", "2.9", false},
		{"2.10", "2.9", true},
		{"2.9.1", "2.9", true},
		{"2.9", "2.9.1", false},
		{"v2.9", "2.8", false}, // нечисловой кусок — не новее
	}
	for _, c := range cases {
		if got := verNewer(c.a, c.b); got != c.newer {
			t.Errorf("verNewer(%q, %q)=%v, ждали %v", c.a, c.b, got, c.newer)
		}
	}
}

func TestDLLNeedsUpdate(t *testing.T) {
	old := strings.Repeat("ab", 32)
	neu := strings.Repeat("cd", 32)
	if !dllNeedsUpdate(neu, old) {
		t.Fatal("другой хеш должен обновляться")
	}
	if dllNeedsUpdate(strings.ToUpper(old), old) {
		t.Fatal("регистр хеша не должен считаться другой библиотекой")
	}
	if dllNeedsUpdate(old, old) || dllNeedsUpdate("", old) || dllNeedsUpdate(neu, "") || dllNeedsUpdate("abc", old) {
		t.Fatal("пустой или короткий хеш — не обновление")
	}
}

func TestVersionsAre213(t *testing.T) {
	if appVer != "2.28" {
		t.Fatal("app", appVer)
	}
}

func TestRemoveOldExeCyrillicAndBusy(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "Свет.exe.old")
	if err := os.WriteFile(p, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	removeOldExe(p)
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("кириллическое имя осталось", err)
	}

	oldGap, oldSpan, oldRm := oldExeGap, oldExeSpan, removePath
	defer func() { oldExeGap, oldExeSpan, removePath = oldGap, oldSpan, oldRm }()
	oldExeGap = time.Millisecond
	oldExeSpan = 300 * time.Millisecond
	n := 0
	removePath = func(path string) error {
		n++
		if !strings.HasSuffix(path, "Свет.exe.old") {
			t.Fatal(path)
		}
		if n < 3 {
			return &os.PathError{Op: "remove", Path: path, Err: syscall.Errno(32)}
		}
		return nil
	}
	removeOldExe(filepath.Join(dir, "Свет.exe.old"))
	if n != 3 {
		t.Fatal("повторов", n)
	}
	n = 0
	removePath = func(path string) error {
		n++
		return &os.PathError{Op: "remove", Path: path, Err: syscall.Errno(5)}
	}
	start := time.Now()
	removeOldExe("Свет.exe.old")
	if n < 2 || time.Since(start) > 2*time.Second {
		t.Fatal("тихий выход", n, time.Since(start))
	}
	n = 0
	removePath = func(string) error {
		n++
		return errors.New("disk")
	}
	removeOldExe("Свет.exe.old")
	if n != 1 {
		t.Fatal("чужая ошибка не должна крутиться", n)
	}
	if !isFileBusy(&os.PathError{Err: syscall.Errno(32)}) || isFileBusy(errors.New("disk")) {
		t.Fatal("busy")
	}
}

func TestVersionsAre213Rest(t *testing.T) {
	checkRC := func(rc, text, quad string) {
		b, err := os.ReadFile(rc)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, want := range []string{
			"FILEVERSION " + quad,
			"PRODUCTVERSION " + quad,
			`VALUE "FileVersion", "` + text + `"`,
			`VALUE "ProductVersion", "` + text + `"`,
		} {
			if !strings.Contains(s, want) {
				t.Errorf("%s: нет %s", rc, want)
			}
		}
	}
	checkRC("svetstat/svetstat.rc", "2.10", "2,10,0,0")
	checkRC("svetalert/svetalert.rc", "1.2.1", "1,2,1,0")
	checkRC("svetguard/svetguard.rc", "1.3.0", "1,3,0,0")
}
