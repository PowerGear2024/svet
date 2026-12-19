package main

// Скрытый режим для проверки отрисовки без показа окон:
//   Свет.exe --snapshot <папка> [ЧЧ:ММ] [очередь] [uzh|kharkiv]
// сохраняет PNG всех экранов (главный сегодня/завтра, меню, настройки, предупреждение).

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var snapNow time.Time // подменённое «сейчас» для снимков

// renderPNG рисует экран тем же путём, что и окно, и кладёт его на тёмный «рабочий стол».
func renderPNG(w, h int, draw func(canvas), radius float64, noise bool, path string) error {
	s := getSurf(0, w, h)
	paintSurf(s, draw, float64(S(radius)), noise, 0)
	const m = 24
	img := image.NewRGBA(image.Rect(0, 0, w+2*m, h+2*m))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 0x16, 0x18, 0x22, 255
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			si := (y*w + x) * 4
			di := ((y+m)*(w+2*m) + x + m) * 4
			a := int(s.pix[si+3])
			for k := 0; k < 3; k++ { // предумноженный цвет поверх фона
				bgc := int(img.Pix[di+k])
				img.Pix[di+k] = byte(int(s.pix[si+2-k]) + bgc*(255-a)/255)
			}
		}
	}
	delete(surfs, 0)
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func runSnapshot(dir string, args []string) {
	now := time.Now()
	if len(args) > 0 {
		if t, err := time.Parse("15:04", args[0]); err == nil {
			now = time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		}
	}
	snapNow, snapFx = now, time.Now()
	if len(args) > 1 {
		cfg.Queue = args[1]
	}
	if len(args) > 2 {
		cfg.City = args[2]
	}
	if s, err := fetchSched(cityID(cfg.City), time.Now()); err == nil {
		sched = s
	}
	placesInit()
	setLang(os.Getenv("SVET_LANG")) // снимки на нужном языке; по умолчанию — язык Windows
	scheds[cityID(cfg.City)] = sched
	trayKey = statusInfo(now).key
	fxFrom, fxTo = trayKey, trayKey

	for _, th := range []string{cityID(cfg.City)} {
		R := 24.0
		shot := func(name string) {
			renderPNG(S(popupW), S(popupHeight()), drawPopup, R, true, filepath.Join(dir, th+"_"+name))
		}
		view, tab, dropOpen = "main", 0, false
		cfg.Chart = "bar"
		shot("1_today.png")
		cfg.Chart = "ring"
		shot("1c_ring.png")
		cfg.Chart = "bar"
		{ // сколько стоит кадр: для 60 кадров/с нужно меньше 16 мс
			perf := func(w, h int, draw func(canvas), r float64) time.Duration {
				s := getSurf(9, w, h)
				t0 := time.Now()
				for i := 0; i < 60; i++ {
					paintSurf(s, draw, r, true, 0)
				}
				delete(surfs, 9)
				return time.Since(t0) / 60
			}
			view = "settings"
			ps := perf(S(popupW), S(popupHeight()), drawPopup, float64(S(24)))
			view = "stats"
			pst := perf(S(popupW), S(popupHeight()), drawPopup, float64(S(24)))
			view = "main"
			defer func() {
				f, _ := os.OpenFile(filepath.Join(dir, "perf.txt"), os.O_APPEND|os.O_WRONLY, 0644)
				fmt.Fprintf(f, "settings %v\nstats %v\n", ps, pst)
				f.Close()
			}()
			os.WriteFile(filepath.Join(dir, "perf.txt"), []byte(fmt.Sprintf("popup %v\nmini %v\n",
				perf(S(popupW), S(popupHeight()), drawPopup, float64(S(24))), perf(S(miniW), S(miniH), drawMini, float64(S(18))))+fmt.Sprintf("empty %v\nbg %v\n", perf(S(popupW), S(popupHeight()), func(canvas) {}, float64(S(24))), perf(S(popupW), S(popupHeight()), func(c canvas) { auroraPanel(c, popupW, popupHeight(), 24, auroraPal()) }, float64(S(24))))), 0644)
		}
		tab = 1
		shot("2_tomorrow.png")
		tab, dropOpen = 0, true
		shot("3_dropdown.png")
		autoOn = autostartEnabled()
		dropOpen, view = false, "settings"
		shot("4_settings.png")
		view = "cities"
		shot("4b_cities.png")
		cityQuery = "хар"
		shot("4c_cities_search.png")
		cityQuery, view = "", "alert"
		alertColor, alertGlyph, alertTitle, alertBody = cAmber, icWarning, tr("Скоро отключение"), tr("Окно со звуком заранее")
		shot("4d_notice.png")
		alertAsk = true
		shot("4e_notice_ask.png")
		alertAsk, view = false, "main"

		alertColor, alertGlyph, alertTitle, alertBody = cAmber, icWarning, trf("Через %s отключат свет", durText(30*time.Minute)),
			trf("%s, очередь %s: без света %s – %s по графику. Зарядите устройства.", tr("Дом"), cfg.Queue, "16:00", "18:00")
		renderPNG(S(alertW), S(alertH), drawAlert, 22, true, filepath.Join(dir, th+"_5_alert.png"))

		// кадры эффектов: все восемь стилей разряда и появление предупреждения
		strikeT0 = snapFx.Add(-110 * time.Millisecond)
		for v := 0; v < strikeKinds; v++ {
			strikeVariant = v
			shot(fmt.Sprintf("6_strike%d.png", v))
		}
		strikeVariant = 0
		strikeT0 = time.Time{}
		alertZapT0 = snapFx.Add(-120 * time.Millisecond)
		renderPNG(S(alertW), S(alertH), drawAlert, 22, true, filepath.Join(dir, th+"_7_alert_zap.png"))
		alertZapT0 = time.Time{}
		togT["sw:warn"], view = snapFx.Add(-90*time.Millisecond), "settings"
		shot("8_toggle.png")
		view = "main"
		// кадр посреди смены вкладки: окно растёт, содержимое проявляется
		h0 := popupHeight()
		tab = 1
		h1 := popupHeight()
		snapH, tabOld, tabT0 = (h0+h1)/2, 0, snapFx.Add(-150*time.Millisecond)
		renderPNG(S(popupW), S(snapH), drawPopup, R, true, filepath.Join(dir, th+"_11_tab_anim.png"))
		snapH, tab, tabT0 = 0, 0, time.Time{}
		dragging, dragMoved, liftT0, cfg.Pinned = true, true, snapFx.Add(-300*time.Millisecond), true
		shot("12_drag.png")
		dragging, dragMoved, liftT0, cfg.Pinned = false, false, time.Time{}, false
		// неделя: пример статистики (только для снимка)
		demo := map[string]int{}
		for i, m := range []int{240, 360, 0, 480, 300, 420, 120} {
			demo[dayKey(now.AddDate(0, 0, i-6))] = m
		}
		hist[histKey(cfg.City, cfg.Queue)] = demo
		tab, tabT0 = 2, time.Time{}
		shot("13_week.png")
		// общая статистика: пример реальных отключений по ноутбуку (только для снимка)
		statsLink := histKey(cfg.City, cfg.Queue)
		at := func(d, h, m int) time.Time {
			t := now.AddDate(0, 0, -d)
			return time.Date(t.Year(), t.Month(), t.Day(), h, m, 0, 0, t.Location())
		}
		events.Outages = []Outage{
			{at(6, 8, 2), at(6, 11, 55), true, statsLink}, {at(5, 16, 1), at(5, 21, 40), true, statsLink},
			{at(3, 9, 0), at(3, 16, 50), true, statsLink}, {at(2, 13, 4), at(2, 14, 12), false, statsLink},
			{at(1, 18, 0), at(1, 23, 58), true, statsLink}, {at(0, 7, 31), at(0, 9, 45), true, statsLink},
		}
		events.Skipped = []Skipped{{at(4, 12, 0), at(4, 16, 0), statsLink}, {at(0, 12, 0), at(0, 14, 0), statsLink}}
		view = "stats"
		shot("17_stats.png")
		statsDays = 30
		shot("18_stats_month.png")
		statsDays, view = 7, "settings"
		setScroll, setScrollT = 260, 260
		shot("19_settings_scrolled.png")
		setScroll, setScrollT, view = 0, 0, "main"
		alertColor, alertGlyph, alertTitle, alertBody, alertAsk = cAmber, icPower, tr("Ноутбук перешёл на батарею"),
			trf("По графику свет должен быть. Это отключение? Заряд %d%%.", 64), true
		renderPNG(S(alertW), S(alertH), drawAlert, 22, true, filepath.Join(dir, th+"_20_ask.png"))
		alertAsk = false
		cfg.Power, batNow, acNow, pctNow = true, true, 1, 90
		tab = 0
		trayKey = statusInfo(now).key
		fxFrom, fxTo = trayKey, trayKey
		shot("21_laptop_on_ac.png")
		events.Skipped = nil
		events.Outages = append(events.Outages, Outage{Start: now.Add(-47 * time.Minute), Planned: false, Place: statsLink})
		renderPNG(S(miniW), S(miniH), drawMini, 18, true, filepath.Join(dir, th+"_25_mini_skip.png"))
		acNow = 0
		trayKey = statusInfo(now).key
		fxFrom, fxTo = trayKey, trayKey
		shot("22_unplanned.png")
		batNow, acNow, events = false, -1, eventLog{}
		view = "stats"
		shot("23_stats_empty.png")
		hist[statsLink] = map[string]int{dayKey(now): 270}
		shot("24_stats_one_day.png")
		view = "main"
		trayKey = statusInfo(now).key
		fxFrom, fxTo = trayKey, trayKey
		tab = 0
		renderPNG(S(miniW), S(miniH), drawMini, 18, true, filepath.Join(dir, th+"_15_mini.png"))
		dragL, dragPushV = miniL, 1 // упёрли в край экрана — красные края
		renderPNG(S(miniW), S(miniH), drawMini, 18, true, filepath.Join(dir, th+"_30_push.png"))
		dragL, dragPushV = nil, 0
		// несколько адресов
		cfg.Places = append(cfg.Places, Place{Name: "Работа", City: "kharkiv", Queue: "2.1"})
		placesOpen = true
		shot("14_places.png")
		placesOpen = false
		shot("16_two_places.png")
		dropOpen, dropT0 = true, snapFx.Add(-time.Second)
		shot("25_city_queue.png")
		dropOpen = false
		// использование ПК на демо-данных
		cfgDir = filepath.Join(dir, "demo")
		writeUsageDemo(now)
		view, usageDays, usageCache.days, usageT0 = "usage", 1, 0, time.Time{}
		shot("27_usage_today.png")
		usageDays, usageCache.days = 7, 0
		shot("28_usage_week.png")
		view = "main"
		// превращение виджета в окошко: кадры на пути
		pl := &lwin{hwnd: 101, draw: drawPopup, radius: func() float64 { return 24 }, noise: func() bool { return true }}
		ml := &lwin{hwnd: 102, draw: drawMini, radius: func() float64 { return 18 }, noise: func() bool { return true }}
		pl.w, pl.h = S(popupW), S(popupHeight())
		ml.w, ml.h, ml.x, ml.y = S(miniW), S(miniH), S(popupW)-S(miniW), 0
		pl.x, pl.y = 0, S(miniH)+S(40)
		for i, p := range []float64{0, 0.2, 0.4, 0.6, 0.8, 1} {
			_, _, fs := composeMorph(pl, ml, p)
			savePix(fs, filepath.Join(dir, fmt.Sprintf("%s_26_morph_%d.png", th, i)))
		}
		cfg.Places = cfg.Places[:1]
		cfg.Pinned, pinT0 = true, snapFx.Add(-160*time.Millisecond)
		shot("9_pinned.png")
		pinT0 = time.Time{}
		view = "settings"
		shot("10_settings_pinned.png")
		view, cfg.Pinned = "main", false
	}
}

// clock — текущее время (в режиме снимка — подменённое).
func clock() time.Time {
	if !snapNow.IsZero() {
		return snapNow
	}
	return time.Now()
}

var snapH float64 // высота кадра в снимке посреди анимации

// savePix — готовый кадр (предумноженный BGRA) в PNG на тёмном фоне.
func savePix(s *surf, path string) error {
	const m = 16
	w, h := s.w, s.h
	img := image.NewRGBA(image.Rect(0, 0, w+2*m, h+2*m))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 0x16, 0x18, 0x22, 255
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			si := (y*w + x) * 4
			di := ((y+m)*(w+2*m) + x + m) * 4
			a := int(s.pix[si+3])
			for k := 0; k < 3; k++ {
				img.Pix[di+k] = byte(int(s.pix[si+2-k]) + int(img.Pix[di+k])*(255-a)/255)
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// writeUsageDemo — неделя правдоподобных данных svetstat.dll для снимков.
func writeUsageDemo(now time.Time) {
	os.MkdirAll(filepath.Join(cfgDir, "usage"), 0755)
	rows := []struct {
		kind, key, name, cat string
		from, to, mins       int // часы и минут в час
	}{
		{"a", "chrome.exe", "Google Chrome", "b", 9, 23, 34},
		{"a", "code.exe", "Visual Studio Code", "w", 10, 18, 22},
		{"a", "telegram.exe", "Telegram Desktop", "c", 8, 22, 6},
		{"g", "cs2.exe", "Counter-Strike 2", "g", 20, 23, 41},
		{"a", "explorer.exe", "Провідник", "o", 8, 23, 3},
		{"a", "winword.exe", "Microsoft Word", "w", 11, 14, 12},
		{"s", "YouTube", "YouTube", "v", 19, 23, 18},
		{"s", "TikTok", "TikTok", "v", 21, 23, 9},
		{"s", "ChatGPT", "ChatGPT", "w", 10, 16, 5},
		{"s", "Gmail", "Gmail", "w", 9, 11, 4},
	}
	for d := 0; d < 7; d++ {
		var b strings.Builder
		day := now.AddDate(0, 0, -d)
		b.WriteString("#\t487\t" + strconv.Itoa(now.Hour()*60+now.Minute()) + "\n")
		for i, r := range rows {
			var hs []string
			for h := 0; h < 24; h++ {
				v := 0
				if h >= r.from && h < r.to && (d > 0 || h <= now.Hour()) {
					v = r.mins * 60 * (90 + (h*7+d*13+i*5)%25) / 100
				}
				hs = append(hs, strconv.Itoa(v))
			}
			fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\t%d\n", r.kind, r.key, r.name, strings.Join(hs, ","), r.cat, 3+i)
		}
		os.WriteFile(filepath.Join(cfgDir, "usage", dayKey(day)+".tsv"), []byte(b.String()), 0644)
	}
}
