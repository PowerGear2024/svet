package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadUsage(t *testing.T) {
	old := cfgDir
	defer func() { cfgDir = old }()
	cfgDir = t.TempDir()
	os.MkdirAll(filepath.Join(cfgDir, "usage"), 0755)
	now := time.Date(2026, 12, 12, 15, 0, 0, 0, time.Local)
	h := func(sec int, at int) string {
		s := ""
		for i := 0; i < 24; i++ {
			if i > 0 {
				s += ","
			}
			if i == at {
				s += itoa(sec)
			} else {
				s += "0"
			}
		}
		return s
	}
	os.WriteFile(filepath.Join(cfgDir, "usage", "2026-12-12.tsv"), []byte(
		"a\tchrome.exe\tGoogle Chrome\t"+h(3600, 10)+"\n"+
			"g\tcs2.exe\tCounter-Strike 2\t"+h(1800, 14)+"\n"+
			"s\tYouTube\tYouTube\t"+h(1200, 10)+"\n"+
			"a\tnoise.exe\tNoise\t"+h(3, 9)+"\n"+
			"битая строка\n"), 0644)
	os.WriteFile(filepath.Join(cfgDir, "usage", "2026-12-11.tsv"), []byte("a\tchrome.exe\tGoogle Chrome\t"+h(600, 20)+"\n"), 0644)

	g := loadUsage(1, now)
	if g.screen != 3600+1800+3 || g.games != 1800 || g.video != 1200 || g.hours[10] != 3600 {
		t.Fatalf("сегодня: %+v", g)
	}
	if len(g.apps) != 2 || g.apps[0].key != "chrome.exe" || g.apps[1].kind != "g" || len(g.sites) != 1 {
		t.Fatalf("списки: %+v %+v", g.apps, g.sites)
	}
	// версия 2: категории, переключения и строка «#» с первым и последним действием
	os.WriteFile(filepath.Join(cfgDir, "usage", "2026-12-12.tsv"), []byte(
		"#\t480\t900\n"+
			"a\tchrome.exe\tGoogle Chrome\t"+h(3600, 10)+"\tb\t4\n"+
			"a\ttelegram.exe\tTelegram\t"+h(600, 11)+"\tc\t9\n"+
			"g\tcs2.exe\tCounter-Strike 2\t"+h(1800, 14)+"\tg\t1\n"+
			"s\tYouTube\tYouTube\t"+h(1200, 10)+"\tv\t0\n"+
			"s\tGitHub\tGitHub\t"+h(900, 10)+"\tw\t0\n"), 0644)
	g2 := loadUsage(1, now)
	ci := func(c byte) int { return g2.cats[catIndex(c)] }
	if g2.first != 480 || g2.last != 900 || g2.video != 1200 || g2.screen != 6000 ||
		ci('b') != 1500 || ci('v') != 1200 || ci('w') != 900 || ci('c') != 600 || ci('g') != 1800 {
		t.Fatalf("версия 2: %+v", g2)
	}
	w := loadUsage(7, now)
	if len(w.days) != 7 || w.days[5] != 600 || w.days[6] != 6000 || w.apps[0].secs != 4200 {
		t.Fatalf("неделя: %v %+v", w.days, w.apps)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
