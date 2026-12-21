package main

import "testing"

func TestChartMinutesAndHalves(t *testing.T) {
	iv := []Interval{{900, 1050}, {1000, 1100}} // 15:00–17:30 и пересечение до 18:20
	off, on := chartMinutes(iv)
	if off != 200 || on != 1440-200 {
		t.Fatalf("минуты: без света %d, со светом %d", off, on)
	}
	// 15:00–15:30 (сектор 30) без света, 14:30–15:00 (29) со светом,
	// 18:00–18:30 (36) ещё задевает слитый интервал до 18:20, 18:30 (37) — уже нет
	if halfOff(iv, 29) || !halfOff(iv, 30) || !halfOff(iv, 36) || halfOff(iv, 37) {
		t.Fatalf("секторы: 29=%v 30=%v 36=%v 37=%v", halfOff(iv, 29), halfOff(iv, 30), halfOff(iv, 36), halfOff(iv, 37))
	}
	if off0, on0 := chartMinutes(nil); off0 != 0 || on0 != 1440 {
		t.Fatalf("пустой день: %d %d", off0, on0)
	}
}

func TestChartModeDefaultIsBar(t *testing.T) {
	old := cfg.Chart
	defer func() { cfg.Chart = old }()
	cfg.Chart = ""
	if chartMode() != "bar" {
		t.Fatal(chartMode())
	}
	cfg.Chart = "ring"
	if chartMode() != "ring" {
		t.Fatal(chartMode())
	}
	cfg.Chart = "nope"
	if chartMode() != "bar" {
		t.Fatal(chartMode())
	}
}

func TestChartHeightStable(t *testing.T) {
	oldTab, oldChart := tab, cfg.Chart
	defer func() { tab, cfg.Chart = oldTab, oldChart }()
	d := mainData{q: "4.2", hasDay: true, day: []Interval{{900, 1050}}}
	tab = 0
	cfg.Chart = "bar"
	hb := chartBodyH(d)
	if chartBodyH(d) != hb {
		t.Fatal("высота шкалы прыгает")
	}
	cfg.Chart = "ring"
	hr := chartBodyH(d)
	if hr <= hb {
		t.Fatalf("коло %v не выше шкалы %v", hr, hb)
	}
	tab = 1
	cfg.Chart = "bar"
	if chartBodyH(d) >= hb {
		t.Fatal("завтрашняя шкала должна быть ниже: нет метки «сейчас»")
	}
	tab = 2
	if chartBodyH(d) != 178 {
		t.Fatal(chartBodyH(d))
	}
}

func TestAppVersion(t *testing.T) {
	if appVer != "2.29" {
		t.Fatal(appVer)
	}
}
