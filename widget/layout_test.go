package main

import (
	"fmt"
	"math"
	"testing"
	"time"
)

type box struct {
	name       string
	x, y, w, h float64
}

func longCases() []view {
	iv := []Interval{{A: 60, B: 120}, {A: 960, B: 1080}}
	var out []view
	for _, city := range []string{"Ужгород", "Ивано-Франковск", "Кропивницкий", "Хмельницкий"} {
		for _, dur := range []string{"23 ч 59 мин", "17 ч 18 мин", "меньше минуты", "2 ч"} {
			for _, off := range []bool{false, true} {
				for _, next := range []bool{false, true} {
					out = append(out, view{city: city, queue: "6.2", hasData: true, off: off, hasUntil: true,
						untilClock: "16:00", untilDur: dur, nextDay: next, now: 700, ivs: iv})
				}
			}
		}
		out = append(out, view{city: city, queue: "60.1", hasData: true, now: 1300, ivs: iv},
			view{city: city, queue: "60.1"}, view{city: city, queue: "60.1", loading: true}, view{city: city, queue: "60.1", failed: true})
	}
	// половина случаев — с погодой (для вида «Панель»): самая длинная строка условия
	n := len(out)
	for i := 0; i < n; i++ {
		w := out[i]
		w.wxOK, w.wxTemp, w.wxCond, w.wxIcon = true, "-12°C", "Облачно с прояснениями", "overcast-day"
		out = append(out, w)
	}
	return out
}

// Ни одна надпись не заходит на другую, на шкалу, на плашку и за край карточки.
func TestLayoutsDoNotOverlap(t *testing.T) {
	gdipStart()
	defer func(s float64) {
		probe, scale, cfg.Theme, cfg.PanelStyle = nil, s, 1, 0
		fonts = map[string]uintptr{}
		applyTheme()
	}(scale)
	cfg.Theme = 1
	applyTheme()
	for _, sc := range []float64{1, 1.25, 1.5, 2} {
		scale, fonts = sc, map[string]uintptr{}
		for layout := 1; layout <= 6; layout++ {
			w, h := layoutSize(layout)
			styles := []int{0}
			if layout == 6 {
				styles = []int{0, 1, 2, 3, 4, 5} // все фоны «Панели»
			}
			for _, st := range styles {
				cfg.PanelStyle = st
				for _, v := range longCases() {
					var bs []box
					probe = func(n string, x, y, w, h float64) { bs = append(bs, box{n, x, y, w, h}) }
					rasterize(getSurf(S(w), S(h)), 0, func(c canvas) { drawContent(c, layout, w, h, v) })
					for i, a := range bs {
						if a.x < 4 || a.y < 3 || a.x+a.w > w-4 || a.y+a.h > h-3 {
							t.Errorf("вид %d стиль %d x%.2f: %q за краем %+v", layout, st, sc, a.name, a)
						}
						for _, b := range bs[i+1:] {
							if cardContains(a, b) || cardContains(b, a) {
								continue
							}
							ox := math.Min(a.x+a.w, b.x+b.w) - math.Max(a.x, b.x)
							oy := math.Min(a.y+a.h, b.y+b.h) - math.Max(a.y, b.y)
							if ox > 0.5 && oy > 0.5 {
								t.Errorf("вид %d стиль %d x%.2f: %q × %q (%.1f×%.1f)", layout, st, sc, a.name, b.name, ox, oy)
							}
						}
					}
					if layout == 6 {
						var texts, bars, cards int
						for _, b := range bs {
							switch {
							case len(b.name) >= 5 && b.name[:5] == "text ":
								texts++
							case b.name == "bars":
								bars++
							case len(b.name) >= 5 && b.name[:5] == "card:":
								cards++
							}
						}
						if texts < 6 || bars != 1 || cards < 1 {
							t.Errorf("вид 6 стиль %d x%.2f: мало элементов text=%d bars=%d card=%d", st, sc, texts, bars, cards)
						}
					}
					if t.Failed() {
						return
					}
				}
			}
		}
	}
}

func TestNewThemeLayoutsDoNotOverlap(t *testing.T) {
	gdipStart()
	defer func(s float64) {
		probe, scale, cfg.Theme, cfg.PanelStyle = nil, s, 1, 0
		fonts = map[string]uintptr{}
		applyTheme()
	}(scale)
	if !tekturOK {
		t.Fatal("Tektur не загрузился")
	}
	cases := longCases()
	if len(cases) > 24 {
		cases = cases[:24]
	}
	for _, theme := range []int{6, 7, 8, 9} {
		cfg.Theme = theme
		applyTheme()
		for _, sc := range []float64{1, 1.5} {
			scale, fonts = sc, map[string]uintptr{}
			for layout := 1; layout <= 6; layout++ {
				w, h := layoutSize(layout)
				for _, v := range cases {
					var bs []box
					probe = func(n string, x, y, w, h float64) { bs = append(bs, box{n, x, y, w, h}) }
					rasterize(getSurf(S(w), S(h)), 0, func(c canvas) { drawContent(c, layout, w, h, v) })
					for i, a := range bs {
						if a.x < 4 || a.y < 3 || a.x+a.w > w-4 || a.y+a.h > h-3 {
							t.Errorf("тема %d вид %d x%.2f: %q за краем %+v", theme, layout, sc, a.name, a)
						}
						for _, b := range bs[i+1:] {
							if cardContains(a, b) || cardContains(b, a) {
								continue
							}
							ox := math.Min(a.x+a.w, b.x+b.w) - math.Max(a.x, b.x)
							oy := math.Min(a.y+a.h, b.y+b.h) - math.Max(a.y, b.y)
							if ox > 0.5 && oy > 0.5 {
								t.Errorf("тема %d вид %d x%.2f: %q × %q (%.1f×%.1f)", theme, layout, sc, a.name, b.name, ox, oy)
							}
						}
					}
					if t.Failed() {
						return
					}
				}
			}
		}
	}
}

func TestDisplayFontHasClockGlyphs(t *testing.T) {
	gdipStart()
	setupDPI()
	if !tekturOK {
		t.Fatal("Tektur не загрузился")
	}
	s := getSurf(200, 80)
	c := newCanvas(s.dc)
	for _, sample := range []string{"08:14", "01:46", "1 ч 46 мин", "-1°C"} {
		if w := c.measureFace("Tektur", sample, 28, fBold); w < 8 {
			t.Fatalf("нет глифов Tektur для %q, ширина %.1f", sample, w)
		}
	}
	c.done()
}

func cardContains(card, inner box) bool {
	if len(card.name) < 5 || card.name[:5] != "card:" {
		return false
	}
	if len(inner.name) >= 5 && inner.name[:5] == "card:" {
		return false
	}
	return inner.x >= card.x-0.5 && inner.y >= card.y-0.5 &&
		inner.x+inner.w <= card.x+card.w+0.5 && inner.y+inner.h <= card.y+card.h+0.5
}

func withState(t *testing.T, city, queue string, s *Sched) {
	c, sc := cfg, sched
	t.Cleanup(func() { cfg, sched = c, sc })
	cfg.City, cfg.Queue, sched = city, queue, s
}

func TestOtherCityScheduleIsNotShown(t *testing.T) {
	now := time.Now()
	withState(t, "lviv", "4.2", &Sched{City: "uzh", Today: &Day{Date: dayKey(now), Q: map[string][]Interval{"4.2": {{0, 1440}}}}})
	if v := buildView(now); v.hasData || v.off {
		t.Fatalf("показан график другого города: %+v", v)
	}
}

func TestTomorrowBecomesTodayAfterMidnight(t *testing.T) {
	now := time.Date(2026, 12, 22, 0, 5, 0, 0, time.Local)
	withState(t, "uzh", "4.2", &Sched{City: "uzh",
		Today:    &Day{Date: "2026-12-21", Q: map[string][]Interval{"4.2": {}}},
		Tomorrow: &Day{Date: "2026-12-22", Q: map[string][]Interval{"4.2": {{0, 60}}}}})
	if v := buildView(now); !v.hasData || !v.off || v.untilClock != "01:00" {
		t.Fatalf("после полуночи потеряли график: %+v", v)
	}
}

func TestMissingGroupIsNotLightOn(t *testing.T) {
	now := time.Now()
	withState(t, "dnipro", "9.1", &Sched{City: "dnipro", Today: &Day{Date: dayKey(now), Q: map[string][]Interval{"1.1": {}}}})
	if v := buildView(now); v.hasData {
		t.Fatal("группы нет в графике, а виджет обещает свет")
	}
}

func TestFrameStep(t *testing.T) {
	for _, c := range []struct {
		hz   int
		cost float64
		want int
	}{{165, 0.5, 1}, {165, 5, 2}, {144, 9, 2}, {60, 0.5, 1}, {60, 30, 1}, {240, 30, 4}} {
		got := frameStep(c.hz, c.cost)
		if got != c.want || c.hz/got < 60 {
			t.Errorf("%d Гц, %.1f мс: шаг %d, нужен %d", c.hz, c.cost, got, c.want)
		}
	}
}

func BenchmarkFrame(b *testing.B) {
	gdipStart()
	setupDPI()
	for layout := 1; layout <= 5; layout++ {
		b.Run(fmt.Sprint("layout", layout), func(b *testing.B) {
			cfg.Layout = layout
			w, h := layoutSize(layout)
			s := getSurf(S(w), S(h))
			for i := 0; i < b.N; i++ {
				composeFrame(s, float64(i)/60)
			}
		})
	}
}
