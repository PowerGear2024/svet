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

// surfToPNG — положить картинку поверхности (предумноженная BGRA + альфа) на
// тёмный фон и сохранить в PNG (для детерминированной проверки кадра).
func surfToPNG(pix []byte, w, h int, path string) error {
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
	return surfToPNG(s.pix, w, h, path)
}

// runMorphSnap — кадры морфинга «виджет → панель настроек» на нескольких стадиях
// (Widget.exe --msnap <папка>): проверить, что форма тянется и панель раскрывается.
func runMorphSnap(dir string) {
	now := time.Date(2026, 12, 20, 13, 31, 0, 0, time.Local)
	snapNow = now
	cfg.City, cfg.Queue, cfg.Theme, cfg.Opacity, cfg.Layout = "uzh", "4.2", 5, 100, 2
	sched = &Sched{City: "uzh", Today: &Day{Date: dayKey(now),
		Q: map[string][]Interval{"4.2": {{A: 16 * 60, B: 18 * 60}}}}}
	mu.Lock()
	fetchOK, fetchNoData, fetchFails = true, false, 0
	mu.Unlock()

	w, h := layoutSize(cfg.Layout)
	winW, winH = S(w), S(h)
	winX, winY = 1500, 850
	wr := widgetRect()
	saved := scale
	scale *= sScale
	settings.pw, settings.ph = S(stW), S(stH)
	scale = saved
	settings.pending = cfgCopy()
	settings.openField = -1
	settings.sx, settings.sy, settings.sw, settings.sh = wr.x, wr.y, wr.w, wr.h
	settings.ex = wr.x + wr.w/2 - settings.pw/2
	settings.ey = wr.y + wr.h/2 - settings.ph/2
	buildSettingsLay()

	_ = os.MkdirAll(dir, 0o755)
	for _, p := range []int{0, 30, 55, 80, 100} {
		settings.animT = float64(p) / 100
		s, u := renderSettingsMorph(now, wr, func(s *surf) { composeFrame(s, 0) })
		if err := surfToPNG(s.pix, u.w, u.h, filepath.Join(dir, fmt.Sprintf("morph_%03d.png", p))); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
}

// runWeatherSnap — детерминированный снимок погодной карточки (город без графика)
// на разных размерах шрифта: проверить, что увеличенный текст не обрезается.
func runWeatherSnap(dir string) {
	now := time.Date(2026, 12, 20, 13, 31, 0, 0, time.Local)
	snapNow = now
	cfg.City, cfg.Queue, cfg.Theme, cfg.Opacity, cfg.Layout = "uzh", "4.2", 1, 100, 1
	// город без источника графика → показываем погоду (как в живом виджете)
	mu.Lock()
	fetchOK, fetchNoData, fetchFails = false, true, 0
	sched = nil
	mu.Unlock()
	curWeather = weatherState{
		ok: true, fetchedCity: "uzh", at: now,
		tempC: 8, code: 0, isDay: true, hiC: 8, loC: 2, cond: condClear,
		sunriseMin: 8*60 + 22, sunsetMin: 16*60 + 40,
	}
	_ = os.MkdirAll(dir, 0o755)
	for _, sc := range []int{100, 135} {
		cfg.Scale = sc
		cardRadius = layoutRadius(cfg.Layout)
		w, h := layoutSize(cfg.Layout)
		if err := renderPNG(S(w), S(h), filepath.Join(dir, fmt.Sprintf("weather_%d.png", sc))); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	cfg.Scale = 100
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
	names := []string{"", "ring", "glow", "strip", "big", "scale", "badge"}
	shot := func(file string) {
		cardRadius = layoutRadius(cfg.Layout)
		w, h := layoutSize(cfg.Layout)
		if err := renderPNG(S(w), S(h), filepath.Join(dir, file)); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	// 1) все 5 видов (тема 1)
	cfg.Theme = 1
	for layout := 1; layout <= 6; layout++ {
		cfg.Layout = layout
		shot(fmt.Sprintf("layout%d_%s.png", layout, names[layout]))
	}
	// 2) все 5 цветов на одном виде (Свечение) + вид «Большой» на синей теме
	cfg.Layout = 2
	for t := 1; t <= len(palettes); t++ {
		cfg.Theme = t
		shot(fmt.Sprintf("theme%d_%s.png", t, paletteOf(t).name))
	}
	cfg.Theme, cfg.Layout = 3, 4
	shot("theme_blue_big.png")

	// состояние «нет света» (идёт отключение) для всех 5 видов
	snapNow = time.Date(2026, 12, 20, 17, 0, 0, 0, time.Local)
	cfg.City, cfg.Queue, cfg.Theme = "uzh", "4.2", 1
	sched = &Sched{City: "uzh", Today: &Day{Date: dayKey(snapNow),
		Q: map[string][]Interval{"4.2": {{A: 16 * 60, B: 18 * 60}}}}}
	for layout := 1; layout <= 6; layout++ {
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
	for layout := 1; layout <= 6; layout++ {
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
}
