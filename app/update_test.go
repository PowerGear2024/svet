package main

import (
	"os"
	"strings"
	"testing"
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

func TestVersionsAre211(t *testing.T) {
	if appVer != "2.11" {
		t.Fatal("app", appVer)
	}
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
	// svetalert остаётся 1.0.0; у сторожа своя версия, exe при этом 2.11.
	checkRC("svetalert/svetalert.rc", "1.0.0", "1,0,0,0")
	checkRC("svetguard/svetguard.rc", "1.1.0", "1,1,0,0")
}
