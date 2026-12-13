package main

import "testing"

func TestPopupWidthIgnoresModules(t *testing.T) {
	mu.Lock()
	prevA, prevG := cfg.AlertOn, cfg.GuardOn
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		cfg.AlertOn, cfg.GuardOn = prevA, prevG
		mu.Unlock()
	})
	set := func(a, g bool) {
		mu.Lock()
		cfg.AlertOn, cfg.GuardOn = a, g
		mu.Unlock()
	}
	set(false, false)
	off := popupWidth()
	set(true, false)
	alert := popupWidth()
	set(false, true)
	guard := popupWidth()
	set(true, true)
	both := popupWidth()
	if off != popupW || alert != off || guard != off || both != off {
		t.Fatalf("ширина off=%v alert=%v guard=%v both=%v, ждали %v", off, alert, guard, both, popupW)
	}
	for _, sc := range []float64{1, 1.25, 1.5, 1.75, 2} {
		if dpiWidth(off, sc) != dpiWidth(both, sc) {
			t.Fatalf("dpi %v: %v != %v", sc, dpiWidth(off, sc), dpiWidth(both, sc))
		}
	}
}

func TestFourTabsFitCompactWidth(t *testing.T) {
	defer setLang("ru")
	for _, lang := range []string{"uk", "ru", "en"} {
		setLang(lang)
		labels := []string{tr("Сегодня"), tr("Завтра"), tr("Неделя"), tr("Тревоги")}
		assertTabsFit(t, lang, labels)
		five := append(append([]string{}, labels...), tr("Сторож"))
		assertTabsFit(t, lang+"+guard", five)
	}
}

func assertTabsFit(t *testing.T, name string, labels []string) {
	t.Helper()
	xs, ws, size := layoutMainTabs(labels, popupW, wideText)
	if len(xs) != len(labels) || len(ws) != len(labels) {
		t.Fatalf("%s: вкладок %d", name, len(xs))
	}
	if size < 10 || size > 12 {
		t.Fatalf("%s: шрифт %v", name, size)
	}
	left, right := 18.0, popupW-18
	for i, lab := range labels {
		need := wideText(lab, size, fSemibold)
		if ws[i]+0.2 < need {
			t.Fatalf("%s %q: поле %v < текст %v", name, lab, ws[i], need)
		}
		if xs[i] < left-0.01 {
			t.Fatalf("%s %q левее ряда", name, lab)
		}
		if xs[i]+ws[i] > right+0.2 {
			t.Fatalf("%s %q правее ряда (%v)", name, lab, xs[i]+ws[i])
		}
		if i+1 < len(xs) && xs[i]+ws[i] > xs[i+1]+0.01 {
			t.Fatalf("%s наезд %q", name, lab)
		}
	}
}

func TestTabFixturesFitAtRealWidths(t *testing.T) {
	// Ширины Segoe UI Semibold 12px, как в проверке ряда вкладок.
	sets := map[string][]float64{
		"ru": {62, 52, 54, 64, 58},
		"uk": {74, 54, 62, 68, 60},
		"en": {48, 78, 42, 52, 50},
	}
	for lang, all := range sets {
		for n := 4; n <= 5; n++ {
			base := append([]float64{}, all[:n]...)
			measure := fixtureMeasure(base)
			labels := make([]string, n)
			for i := range labels {
				labels[i] = "x"
			}
			xs, ws, size := layoutMainTabs(labels, popupW, measure)
			if len(xs) != n {
				t.Fatalf("%s n=%d", lang, n)
			}
			right := popupW - 18
			for i := range xs {
				need := base[i] * size / 12
				if ws[i]+0.2 < need {
					t.Fatalf("%s n=%d tab %d поле %v < %v (size %v)", lang, n, i, ws[i], need, size)
				}
				if xs[i]+ws[i] > right+0.2 {
					t.Fatalf("%s n=%d вылезло %v", lang, n, xs[i]+ws[i])
				}
				if i+1 < len(xs) && xs[i]+ws[i] > xs[i+1]+0.01 {
					t.Fatalf("%s n=%d наезд", lang, n)
				}
			}
		}
	}
}

func fixtureMeasure(base []float64) func(string, float64, int) float64 {
	n := 0
	last := -1.0
	return func(_ string, size float64, _ int) float64 {
		if size != last {
			n = 0
			last = size
		}
		w := base[n] * size / 12
		n++
		if n >= len(base) {
			n = 0
		}
		return w
	}
}

func TestMiniAlertSitsAbovePill(t *testing.T) {
	const pillX, pillY = 80, 500
	off := layoutMiniWindow(pillX, pillY, 0)
	if off.showLabel || off.labelH != 0 {
		t.Fatal("без тревоги подписи нет")
	}
	if off.winX != pillX || off.winY != pillY || off.winW != S(miniW) || off.winH != S(miniH) {
		t.Fatalf("окно без тревоги %+v", off)
	}
	if off.pillX != pillX || off.pillY != pillY || off.pillW != off.winW || off.pillH != off.winH {
		t.Fatalf("плашка должна совпадать с окном %+v", off)
	}

	on := layoutMiniWindow(pillX, pillY, miniAlertBand)
	if !on.showLabel || on.labelH != S(miniAlertBand) {
		t.Fatalf("подпись %+v", on)
	}
	if on.pillX != pillX || on.pillY != pillY || on.pillW != S(miniW) || on.pillH != S(miniH) {
		t.Fatalf("плашка сдвинулась %+v", on)
	}
	if on.winX != pillX || on.winY != pillY-on.labelH {
		t.Fatalf("окно должно вырасти вверх %+v", on)
	}
	if on.winY+on.winH != on.pillY+on.pillH {
		t.Fatal("низ плашки уехал")
	}
	if on.winY+on.labelH > on.pillY {
		t.Fatal("подпись заезжает на плашку")
	}
}

func TestMiniAlertCaption(t *testing.T) {
	defer setLang("ru")
	prevOK, prevCur := alertOK, alertCur
	mu.Lock()
	prevOn := cfg.AlertOn
	mu.Unlock()
	t.Cleanup(func() {
		alertOK, alertCur = prevOK, prevCur
		mu.Lock()
		cfg.AlertOn = prevOn
		mu.Unlock()
		setLang("ru")
	})

	mu.Lock()
	cfg.AlertOn = false
	mu.Unlock()
	alertOK = true
	alertCur = alertSnap{Active: true, Elapsed: 60}
	if miniBand() != 0 || miniAlertCaption() != "" {
		t.Fatal("модуль выключен — над плашкой пусто")
	}

	mu.Lock()
	cfg.AlertOn = true
	mu.Unlock()
	alertCur = alertSnap{}
	if miniBand() != 0 || miniAlertCaption() != "" {
		t.Fatal("тишина — над плашкой пусто")
	}

	alertCur = alertSnap{Active: true, Elapsed: 60}
	if miniBand() != miniAlertBand {
		t.Fatal(miniBand())
	}
	setLang("uk")
	if miniAlertCaption() != "Тривога · 1 хв" {
		t.Fatal(miniAlertCaption())
	}
	setLang("ru")
	if miniAlertCaption() != "Тревога · 1 мин" {
		t.Fatal(miniAlertCaption())
	}
	setLang("en")
	if miniAlertCaption() != "Alert · 1 min" {
		t.Fatal(miniAlertCaption())
	}
	alertCur.Stale = true
	if miniBand() != 0 || miniAlertCaption() != "" {
		t.Fatal("устаревший снимок не должен висеть над плашкой")
	}
}
