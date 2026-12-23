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
	defer func(s float64) { probe, scale, panelStyle = nil, s, 0; fonts = map[string]uintptr{} }(scale)
	for _, sc := range []float64{1, 1.25, 1.5, 2} {
		scale, fonts = sc, map[string]uintptr{}
		for layout := 1; layout <= 6; layout++ {
			w, h := layoutSize(layout)
			styles := []int{0}
			if layout == 6 {
				styles = []int{0, 5} // обычная панель и «часы-кольцо»
			}
			for _, st := range styles {
				panelStyle = st
				for _, v := range longCases() {
					var bs []box
					probe = func(n string, x, y, w, h float64) { bs = append(bs, box{n, x, y, w, h}) }
					rasterize(getSurf(S(w), S(h)), 0, func(c canvas) { drawContent(c, layout, w, h, v) })
					for i, a := range bs {
						if a.x < 4 || a.y < 3 || a.x+a.w > w-4 || a.y+a.h > h-3 {
							t.Errorf("вид %d x%.2f: %q за краем %+v", layout, sc, a.name, a)
						}
						for _, b := range bs[i+1:] {
							ox := math.Min(a.x+a.w, b.x+b.w) - math.Max(a.x, b.x)
							oy := math.Min(a.y+a.h, b.y+b.h) - math.Max(a.y, b.y)
							if ox > 0.5 && oy > 0.5 {
								t.Errorf("вид %d x%.2f: %q × %q (%.1f×%.1f)", layout, sc, a.name, b.name, ox, oy)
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
