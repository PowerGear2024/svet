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
	if appVer != "2.10" {
		t.Fatal(appVer)
	}
}

func TestScheduleToggleDoesNotOverlapTabs(t *testing.T) {
	type lang struct {
		name string
		tabs [3]float64
		tog  [2]float64
	}
	// Ширины с запасом больше реальных Segoe UI 12/11 semibold, и те же ×1.25 и ×1.5
	// (хуже, чем подсказка шрифта на 125% и 150% DPI: логическая ширина от DPI почти не растёт).
	base := []lang{
		{"uk", [3]float64{78, 58, 70}, [2]float64{48, 40}}, // Сьогодні / Завтра / Тиждень, Шкала / Коло
		{"ru", [3]float64{70, 58, 62}, [2]float64{48, 42}}, // Сегодня / Завтра / Неделя, Шкала / Круг
		{"en", [3]float64{48, 78, 42}, [2]float64{28, 36}}, // Today / Tomorrow / Week, Bar / Ring
	}
	scales := []float64{1, 1.25, 1.5}
	for _, L := range base {
		for _, sc := range scales {
			tw, gw := L.tabs, L.tog
			for i := range tw {
				tw[i] *= sc
			}
			for i := range gw {
				gw[i] *= sc
			}
			for _, show := range []bool{true, false} {
				tabs, tog, segs, y := scheduleChrome(popupW, tw, gw, show)
				for i := 0; i < 3; i++ {
					for j := i + 1; j < 3; j++ {
						if tabs[i].overlaps(tabs[j]) {
							t.Fatalf("%s ×%.2f вкладки %d и %d пересекаются", L.name, sc, i, j)
						}
					}
					if show && (tabs[i].overlaps(tog) || tabs[i].overlaps(segs[0]) || tabs[i].overlaps(segs[1])) {
						t.Fatalf("%s ×%.2f вкладка %d задевает «Шкала | Коло»", L.name, sc, i)
					}
				}
				if show {
					if tog.Y < tabs[0].Y+tabs[0].H+6 {
						t.Fatalf("%s ×%.2f мало воздуха под вкладками: %v", L.name, sc, tog.Y-(tabs[0].Y+tabs[0].H))
					}
					if segs[0].overlaps(segs[1]) {
						t.Fatalf("%s ×%.2f половины переключателя пересекаются", L.name, sc)
					}
					if tog.X < 16 || tog.X+tog.W > popupW-16 {
						t.Fatalf("%s ×%.2f переключатель вылез из карточки", L.name, sc)
					}
					if y < tog.Y+tog.H+8 {
						t.Fatalf("%s ×%.2f график наползает на переключатель", L.name, sc)
					}
				} else if !tog.empty() {
					t.Fatalf("%s неделя не должна рисовать переключатель", L.name)
				}
			}
			_, _, _, yOn := scheduleChrome(popupW, tw, gw, true)
			_, togOff, _, yOff := scheduleChrome(popupW, tw, gw, false)
			if !togOff.empty() || yOn-yOff != schedTogGap+schedTogH {
				t.Fatalf("%s ×%.2f высота шапки: сегодня %v, неделя %v", L.name, sc, yOn, yOff)
			}
		}
	}
	// Реальные строки интерфейса, если GDI измерил шрифт. Логические ширины на 100/125/150%.
	if textW("Сьогодні", 12, fSemibold) <= 0 {
		return
	}
	old := scale
	defer func() {
		scale = old
		fonts = map[string]uintptr{}
		setLang("ru")
	}()
	for _, id := range []string{"uk", "ru", "en"} {
		setLang(id)
		for _, sc := range scales {
			scale = sc
			fonts = map[string]uintptr{}
			var tw [3]float64
			for i, s := range []string{tr("Сегодня"), tr("Завтра"), tr("Неделя")} {
				tw[i] = textW(s, 12, fSemibold)
			}
			gw := [2]float64{textW(tr("Шкала"), 11, fSemibold), textW(tr("Коло"), 11, fSemibold)}
			tabs, tog, segs, _ := scheduleChrome(popupW, tw, gw, true)
			for i := range tabs {
				if tabs[i].overlaps(tog) || tabs[i].overlaps(segs[0]) || tabs[i].overlaps(segs[1]) {
					t.Fatalf("%s scale %.2f вкладка %d (%q, ширина %.1f) пересекает переключатель", id, sc, i, tr([]string{"Сегодня", "Завтра", "Неделя"}[i]), tw[i])
				}
			}
			if sc == 1 && tw[2] > 0 && tw[2] < 140 && tabs[2].X+tabs[2].W > popupW-8 {
				t.Fatalf("%s вкладка не помещается: правый край %.1f", id, tabs[2].X+tabs[2].W)
			}
		}
	}
	setLang("ru")
}

func TestAuroraHeightIncludesToggleRow(t *testing.T) {
	oldTab, oldChart := tab, cfg.Chart
	defer func() { tab, cfg.Chart = oldTab, oldChart }()
	d := mainData{q: "1.1", hasDay: true, day: []Interval{{100, 200}}}
	tab, cfg.Chart = 0, "bar"
	hToday := auroraHeight(d)
	tab = 2
	hWeek := auroraHeight(d)
	// один интервал на шкале занимает столько же, сколько неделя (178);
	// разница высоты окна — только строка «Шкала | Коло»
	if hToday-hWeek != schedTogGap+schedTogH {
		t.Fatalf("сегодня %v, неделя %v, ждали разницу %v", hToday, hWeek, schedTogGap+schedTogH)
	}
	if scheduleContentY() != schedTabY+schedTabH+schedBelow {
		t.Fatal(scheduleContentY())
	}
	tab = 0
	if scheduleContentY() != schedTabY+schedTabH+schedTogGap+schedTogH+schedBelow {
		t.Fatal(scheduleContentY())
	}
}
