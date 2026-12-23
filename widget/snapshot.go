package main

// Снимки всех 5 видов виджета для проверки отрисовки:
//   Widget.exe --snapshot <папка>

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"time"
)

// flattenPNG кладёт предумноженный BGRA-буфер (alpha в +3) на тёмный фон и
// пишет PNG с полями вокруг карточки.
func flattenPNG(w, h int, pix []byte, path string) error {
	const m = 20
	img := image.NewRGBA(image.Rect(0, 0, w+2*m, h+2*m))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 0x16, 0x18, 0x22, 255
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			si := (y*w + x) * 4
			di := ((y+m)*(w+2*m) + x + m) * 4
			a := int(pix[si+3])
			for k := 0; k < 3; k++ {
				bgc := int(img.Pix[di+k])
				img.Pix[di+k] = byte(int(pix[si+2-k]) + bgc*(255-a)/255)
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func renderPNG(w, h int, path string) error {
	s := getSurf(w, h)
	composeFrame(s, 12.5)
	return flattenPNG(w, h, s.pix, path)
}

// renderLayered рисует произвольную карточку + содержимое (как окно тревоги)
// через тот же слоёный композитинг, что и виджет, — чтобы текст не терял альфу.
func renderLayered(bw, bh float64, path string, card, content func(canvas)) error {
	w, h := S(bw), S(bh)
	s := getSurf(w, h)
	var l layers
	l.build(s, contentKey{}, bw, bh, card, content)
	return flattenPNG(w, h, l.base, path)
}

func runSnapshot(dir string) {
	now := time.Date(2026, 12, 20, 13, 31, 0, 0, time.Local)
	snapNow = now
	cfg.City, cfg.Queue, cfg.Theme, cfg.Opacity = "uzh", "4.2", 1, 100
	sched = &Sched{
		City: "uzh",
		Today: &Day{
			Date: dayKey(now),
			Q: map[string][]Interval{
				"4.2": {{A: 16 * 60, B: 18 * 60}},
			},
		},
	}
	_ = os.MkdirAll(dir, 0o755)
	names := []string{"", "ring", "glow", "strip", "big", "scale"}
	shot := func(file string) {
		cardRadius = layoutRadius(cfg.Layout)
		w, h := layoutSize(cfg.Layout)
		if err := renderPNG(S(w), S(h), filepath.Join(dir, file)); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	// 1) все 5 видов (тема 1)
	cfg.Theme = 1
	for layout := 1; layout <= 5; layout++ {
		cfg.Layout = layout
		shot(fmt.Sprintf("layout%d_%s.png", layout, names[layout]))
	}
	// 2) все 5 цветов на одном виде (Свечение) + вид «Большой» на синей теме
	cfg.Layout = 2
	for t := 1; t <= len(palettes); t++ {
		cfg.Theme = t
		shot(fmt.Sprintf("theme%d.png", t))
	}
	cfg.Theme, cfg.Layout = 3, 4
	shot("theme_blue_big.png")

	// состояние «нет света» (идёт отключение) для всех 5 видов
	snapNow = time.Date(2026, 12, 20, 17, 0, 0, 0, time.Local)
	cfg.City, cfg.Queue, cfg.Theme = "uzh", "4.2", 1
	sched = &Sched{City: "uzh", Today: &Day{Date: dayKey(snapNow),
		Q: map[string][]Interval{"4.2": {{A: 16 * 60, B: 18 * 60}}}}}
	for layout := 1; layout <= 5; layout++ {
		cfg.Layout = layout
		shot(fmt.Sprintf("off%d_%s.png", layout, names[layout]))
	}
	snapNow = now

	// самый длинный отсчёт: ближайшее отключение завтра
	snapNow = time.Date(2026, 12, 20, 22, 42, 0, 0, time.Local)
	cfg.City, cfg.Theme = "ivano", 2
	sched = &Sched{City: "ivano",
		Today:    &Day{Date: dayKey(snapNow), Q: map[string][]Interval{"4.2": {{A: 16 * 60, B: 18 * 60}}}},
		Tomorrow: &Day{Date: dayKey(snapNow.AddDate(0, 0, 1)), Q: map[string][]Interval{"4.2": {{A: 16 * 60, B: 18 * 60}}}}}
	for layout := 1; layout <= 5; layout++ {
		cfg.Layout = layout
		shot(fmt.Sprintf("long%d_%s.png", layout, names[layout]))
	}
	snapNow = now

	// 3) Днепр (ДТЕК): 18 очередей, вид «Шкала»
	dn := &Sched{City: "dnipro", Today: &Day{
		Date: dayKey(now),
		Q: map[string][]Interval{
			"5.1": {{A: 9 * 60, B: 12 * 60}, {A: 16 * 60, B: 18*60 + 30}},
		},
	}}
	mu.Lock()
	sched = dn
	scheds["dnipro"] = dn
	mu.Unlock()
	cfg.City, cfg.Queue, cfg.Theme, cfg.Layout = "dnipro", "5.1", 2, 5
	shot("dnipro_5_1.png")

	// 4) Карточки тревог (окно поверх виджета)
	cfg.Theme = 1
	applyTheme()
	na := time.Date(2026, 12, 20, 13, 31, 0, 0, time.Local)
	shotAlert := func(file string, ev alertEvent) {
		applyTheme()
		cardRadius = alrR
		bw, bh := ev.size()
		card := func(c canvas) { alertCard(c, bw, bh, alrR, ev.color()) }
		content := func(c canvas) { drawAlertContent(c, ev) }
		if err := renderLayered(bw, bh, filepath.Join(dir, file), card, content); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	shotAlert("alert_red.png", alertEvent{level: levelRed, city: "uzh", since: na.Add(-18 * time.Minute)})
	shotAlert("alert_yellow.png", alertEvent{level: levelYellow, city: "uzh", since: na.Add(-5 * time.Minute)})
	shotAlert("alert_outage.png", alertEvent{level: levelOutage, city: "uzh", queue: "4.2",
		until: na.Add(29 * time.Minute), dur: 29 * time.Minute})
	shotAlert("alert_clear.png", alertEvent{level: levelNone, city: "uzh", dur: 42 * time.Minute})
	shotAlert("alert_news.png", alertEvent{level: levelNews})

	// 5) Панель с погодой — разные города и погодные условия
	np := time.Date(2026, 12, 23, 8, 14, 0, 0, time.Local)
	snapNow = np
	cfg.Theme, cfg.Layout = 1, 6
	cardRadius = layoutRadius(6)
	pw, ph := layoutSize(6)
	panelShot := func(file, city, queue string, w weather) {
		s := &Sched{City: city, Today: &Day{Date: dayKey(np),
			Q: map[string][]Interval{queue: {{A: 600, B: 720}, {A: 960, B: 1080}}}}}
		mu.Lock()
		cfg.City, cfg.Queue = city, queue
		wxCache[city] = w
		sched, scheds[city] = s, s
		mu.Unlock()
		if err := renderPNG(S(pw), S(ph), filepath.Join(dir, file)); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	panelShot("panel_uzh_clear.png", "uzh", "4.2", weather{temp: 3, code: 0, day: true, ok: true})
	panelShot("panel_kyiv_overcast.png", "kyiv", "4.2", weather{temp: 1, code: 3, day: true, ok: true})
	panelShot("panel_kharkiv_snow.png", "kharkiv", "4.2", weather{temp: -4, code: 73, day: true, ok: true})
	panelShot("panel_dnipro_storm.png", "dnipro", "4.2", weather{temp: 14, code: 95, day: true, ok: true})
	panelShot("panel_lviv_night.png", "lviv", "4.2", weather{temp: -2, code: 0, day: false, ok: true})

	// 6) Кадры анимации (для GIF-превью): гроза и снег
	animShot := func(sub, city, queue string, w weather, frames int, period float64) {
		s := &Sched{City: city, Today: &Day{Date: dayKey(np),
			Q: map[string][]Interval{queue: {{A: 600, B: 720}, {A: 960, B: 1080}}}}}
		mu.Lock()
		cfg.City, cfg.Queue = city, queue
		wxCache[city] = w
		sched, scheds[city] = s, s
		mu.Unlock()
		ww, hh := S(pw), S(ph)
		for i := 0; i < frames; i++ {
			t := period * float64(i) / float64(frames)
			su := getSurf(ww, hh)
			composeFrame(su, t)
			flattenPNG(ww, hh, su.pix, filepath.Join(dir, sub, fmt.Sprintf("f%02d.png", i)))
		}
	}
	animShot("anim_storm", "dnipro", "4.2", weather{temp: 14, code: 95, day: true, ok: true}, 35, 7.0)
	animShot("anim_snow", "kharkiv", "4.2", weather{temp: -4, code: 73, day: true, ok: true}, 36, 36.0)
	animShot("anim_clear", "uzh", "4.2", weather{temp: 3, code: 0, day: true, ok: true}, 45, 5.625)

	// 7) Все 6 видов с погодой — показать фон и иконку в каждом
	su := &Sched{City: "uzh", Today: &Day{Date: dayKey(np),
		Q: map[string][]Interval{"4.2": {{A: 600, B: 720}, {A: 960, B: 1080}}}}}
	allShot := func(sub string, wv weather) {
		mu.Lock()
		cfg.City, cfg.Queue = "uzh", "4.2"
		wxCache["uzh"] = wv
		sched, scheds["uzh"] = su, su
		mu.Unlock()
		for layout := 1; layout <= 6; layout++ {
			cfg.Layout = layout
			cardRadius = layoutRadius(layout)
			ww, hh := layoutSize(layout)
			if err := renderPNG(S(ww), S(hh), filepath.Join(dir, sub, fmt.Sprintf("v%d.png", layout))); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		}
	}
	allShot("all_clear", weather{temp: 3, code: 0, day: true, ok: true})
	allShot("all_snow", weather{temp: -4, code: 73, day: true, ok: true})
	allShot("all_storm", weather{temp: 14, code: 95, day: true, ok: true})
	allShot("all_night", weather{temp: -2, code: 0, day: false, ok: true})

	// 8) Шесть фонов панели (полная копия вариантов из макета)
	bgSched := &Sched{City: "uzh", Today: &Day{Date: dayKey(np),
		Q: map[string][]Interval{"4.2": {{A: 600, B: 720}, {A: 960, B: 1080}}}}}
	styleShot := func(file string, style int, wv weather) {
		mu.Lock()
		cfg.City, cfg.Queue, cfg.Layout = "uzh", "4.2", 6
		wxCache["uzh"] = wv
		sched, scheds["uzh"] = bgSched, bgSched
		mu.Unlock()
		cfg.PanelStyle = style
		cardRadius = layoutRadius(6)
		if err := renderPNG(S(pw), S(ph), filepath.Join(dir, file)); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	overcast := weather{temp: -1, code: 3, day: true, ok: true} // как в макете: «-1°C Пасмурно»
	styleShot("bg0_green.png", 0, overcast)
	styleShot("bg1_blue.png", 1, weather{temp: -1, code: 73, day: true, ok: true}) // сланец + снег
	styleShot("bg2_mountains.png", 2, overcast)
	styleShot("bg3_city.png", 3, weather{temp: -1, code: 3, day: false, ok: true})
	styleShot("bg4_storm.png", 4, weather{temp: -1, code: 2, day: false, ok: true}) // «Облачно»
	styleShot("bg5_ring.png", 5, overcast)

	// 9) Пять видов с погодой, как на макете №1
	mu.Lock()
	cfg.City, cfg.Queue, cfg.Theme, cfg.PanelStyle = "uzh", "4.2", 1, 0
	wxCache["uzh"] = weather{temp: 3, code: 0, day: true, ok: true}
	sched, scheds["uzh"] = bgSched, bgSched
	mu.Unlock()
	for layout := 1; layout <= 5; layout++ {
		cfg.Layout = layout
		cardRadius = layoutRadius(layout)
		ww, hh := layoutSize(layout)
		if err := renderPNG(S(ww), S(hh), filepath.Join(dir, fmt.Sprintf("mock_layout%d.png", layout))); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}

	// кадры анимации значка (единственная анимация) — солнце на чёрном фоне
	iconAnim := func(frames int, period float64) {
		mu.Lock()
		cfg.City, cfg.Queue, cfg.Layout = "uzh", "4.2", 6
		wxCache["uzh"] = weather{temp: 3, code: 0, day: true, ok: true}
		sched, scheds["uzh"] = bgSched, bgSched
		mu.Unlock()
		cfg.PanelStyle = 0
		cardRadius = layoutRadius(6)
		ww, hh := S(pw), S(ph)
		for i := 0; i < frames; i++ {
			su := getSurf(ww, hh)
			composeFrame(su, period*float64(i)/float64(frames))
			flattenPNG(ww, hh, su.pix, filepath.Join(dir, "icon_anim", fmt.Sprintf("f%02d.png", i)))
		}
	}
	iconAnim(45, 5.625)
	cfg.PanelStyle = 0

	// 10) Четыре новые темы на всех шести видах
	mu.Lock()
	cfg.City, cfg.Queue, cfg.PanelStyle = "uzh", "4.2", 0
	wxCache["uzh"] = weather{temp: -1, code: 3, day: true, ok: true}
	sched, scheds["uzh"] = bgSched, bgSched
	mu.Unlock()
	for _, theme := range []int{6, 7, 8, 9} {
		cfg.Theme = theme
		applyTheme()
		for layout := 1; layout <= 6; layout++ {
			cfg.Layout = layout
			cardRadius = layoutRadius(layout)
			ww, hh := layoutSize(layout)
			name := fmt.Sprintf("theme%d_layout%d.png", theme, layout)
			if err := renderPNG(S(ww), S(hh), filepath.Join(dir, name)); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		}
	}
	cfg.Theme = 1
	applyTheme()
}
