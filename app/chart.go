package main

// Сутки на главном экране: «Шкала» — полоса 00:00–24:00, «Коло» — сплошное светящееся кольцо.
// Режим один и тот же в меню и в настройках, хранится в config.json.

import (
	"math"
	"time"
)

const (
	chartOn   = col(0x34D399) // есть свет
	chartOff  = col(0xE11D48) // нет света — алый, не серый сланец
	chartRowH = 34.0
	chartSumH = 64.0
	chartGap  = 8.0
	chartRing = 252.0 // запас вокруг подписей часов, чтобы «12:00» и боковые «06:00»/«18:00» не упирались в край
)

var chartT0 time.Time // смена шкалы и кола — проявление содержимого

func chartMode() string {
	mu.Lock()
	defer mu.Unlock()
	if cfg.Chart == "ring" {
		return "ring"
	}
	return "bar"
}

func setChart(mode string) {
	if mode != "ring" {
		mode = "bar"
	}
	if chartMode() == mode {
		return
	}
	mu.Lock()
	cfg.Chart = mode
	saveJSON("config.json", cfg)
	mu.Unlock()
	chartT0 = time.Now()
	startAnim()
}

// chartMinutes — минуты без света и со светом за сутки. Интервалы уже слиты.
func chartMinutes(iv []Interval) (off, on int) {
	iv = mergeIv(append([]Interval(nil), iv...))
	for _, x := range iv {
		a, b := clampMin(x.A), clampMin(x.B)
		if b > a {
			off += b - a
		}
	}
	if off > 1440 {
		off = 1440
	}
	return off, 1440 - off
}

// halfOff — получасовой сектор k (0 = 00:00–00:30) попадает в отключение.
func halfOff(iv []Interval, k int) bool {
	a, b := k*30, (k+1)*30
	for _, x := range iv {
		if x.A < b && x.B > a {
			return true
		}
	}
	return false
}

func chartRowsN(n int) int {
	if n < 1 {
		return 1
	}
	if n > 6 {
		return 6
	}
	return n
}

func chartTopH() float64 {
	if tab == 1 {
		return 46
	}
	return 64
}

// chartBodyH — высота графика под вкладками (без шапки окна).
func chartBodyH(d mainData) float64 {
	switch tab {
	case 3:
		return alertBodyH()
	case 4:
		return guardBodyH()
	}
	if tab == 2 {
		return 178
	}
	if d.q == "" || !d.hasDay {
		return 264 - auY0
	}
	if chartMode() == "ring" {
		return chartRing + chartGap + chartSumH
	}
	return chartTopH() + chartGap + float64(chartRowsN(len(d.day)))*chartRowH + chartGap + chartSumH
}

// drawChartToggle — «Шкала | Коло» в области графика, со значками Lucide.
func drawChartToggle(c canvas, sk skin, x, y, w float64) {
	labels := []string{tr("Шкала"), tr("Коло")}
	ids := []string{"ch:bar", "ch:ring"}
	icons := []iconID{icChartBar, icChartRing}
	cur := "ch:" + chartMode()
	c.roundA(x, y, w, 26, 13, cBlack, 50)
	iw := (w - 6) / 2
	for i, l := range labels {
		ix := x + 3 + float64(i)*iw
		tc := sk.sub
		if ids[i] == cur {
			sk.btn(c, ix, y+3, iw, 20, false, true)
			tc = sk.text
		} else if hover == ids[i] {
			tc = sk.text
		}
		c.glyph(icons[i], ix+2, y+1, 18, 24, 12, tc)
		c.text(l, ix+18, y, iw-20, 26, 11, fSemibold, tc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		addHit(&popHits, c, ix, y, iw, 26, ids[i])
	}
}

func drawDayChart(c canvas, sk skin, x, y, w float64, d mainData, now time.Time) {
	if chartMode() == "ring" {
		drawRingChart(c, sk, x, y, w, d, now)
	} else {
		drawBarChart(c, sk, x, y, w, d, now)
	}
	drawChartSums(c, sk, x, y+chartBodyH(d)-chartSumH, w, d.day)
}

func drawBarChart(c canvas, sk skin, x, y, w float64, d mainData, now time.Time) {
	iv := d.day
	barY := y + 4
	if tab == 0 {
		barY = y + 26
		mins := now.Hour()*60 + now.Minute()
		f := float64(mins) / 1440
		pw := textW(tr("Сейчас")+" "+hhmm(mins), 10.5, fSemibold) + 16
		px0 := x + w*f - pw/2
		if px0 < x {
			px0 = x
		}
		if px0 > x+w-pw {
			px0 = x + w - pw
		}
		c.roundA(px0, y, pw, 20, 10, chartOn, 36)
		c.borderA(px0+0.5, y+0.5, pw-1, 19, 10, chartOn, 160, 1)
		c.text(tr("Сейчас")+" "+hhmm(mins), px0, y, pw, 20, 10.5, fSemibold, cWhite, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	}
	c.roundA(x, barY, w, 12, 6, chartOn, 255)
	for _, seg := range iv {
		a, b := clampMin(seg.A), clampMin(seg.B)
		if b <= a {
			continue
		}
		sx := x + w*float64(a)/1440
		sw := w * float64(b-a) / 1440
		rad := 0.0
		if a == 0 || b == 1440 {
			rad = 6
		}
		c.roundA(sx, barY, math.Max(sw, 2), 12, rad, chartOff, 255)
	}
	if tab == 0 {
		mins := now.Hour()*60 + now.Minute()
		cx := x + w*float64(mins)/1440
		c.blob(cx, barY+6, 16, 16, cWhite, 90)
		c.circle(cx, barY+6, 5.5, cWhite)
		c.circleA(cx, barY+6, 2.2, chartOn, 255)
	}
	c.text("00:00", x, barY+14, 42, 16, 10, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
	c.text("24:00", x+w-42, barY+14, 42, 16, 10, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
	// под каждым отключением — диапазон «15:00–17:30» по центру сегмента,
	// если не наезжает на 00:00 / 24:00 и на соседние подписи
	used := []float64{x + 24, x + w - 24}
	for _, seg := range iv {
		a, b := clampMin(seg.A), clampMin(seg.B)
		if b <= a {
			continue
		}
		mid := x + w*float64(a+b)/2880 // центр сегмента: (a+b)/2 / 1440
		lab := hhmm(seg.A) + "–" + hhmm(seg.B)
		lw := textW(lab, 10, fRegular)
		lx := mid - lw/2
		if lx < x {
			lx = x
		}
		if lx+lw > x+w {
			lx = x + w - lw
		}
		cen := lx + lw/2
		ok := true
		for _, u := range used {
			if math.Abs(cen-u) < lw/2+36 {
				ok = false
			}
		}
		if !ok {
			continue
		}
		used = append(used, cen)
		c.text(lab, lx, barY+14, lw, 16, 10, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	}
	ry := y + chartTopH() + chartGap
	limit := chartRowsN(len(iv))
	for i := 0; i < limit; i++ {
		yy := ry + float64(i)*chartRowH
		c.roundA(x, yy, w, chartRowH-6, 10, cWhite, 12)
		if len(iv) == 0 {
			c.text(tr("Без отключений ✓"), x+12, yy, w-24, chartRowH-6, 12, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER)
			continue
		}
		if i == limit-1 && len(iv) > limit {
			c.text(trf("ещё %d", len(iv)-limit+1), x+12, yy, w-24, chartRowH-6, 12, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)
			continue
		}
		seg := iv[i]
		left := hhmm(seg.A) + " — " + hhmm(seg.B) + " · " + tr("нет света")
		right := durText(minutes(seg.B - seg.A))
		rw := textW(right, 11, fRegular) + 4
		c.circle(x+14, yy+(chartRowH-6)/2, 3.2, chartOff)
		c.marquee(left, x+24, yy, w-36-rw, chartRowH-6, 12, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER)
		c.text(right, x+w-12-rw, yy, rw, chartRowH-6, 11, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
	}
}

func drawChartSums(c canvas, sk skin, x, y, w float64, iv []Interval) {
	off, on := chartMinutes(iv)
	gap := 8.0
	bw := (w - gap) / 2
	box := func(bx float64, tint col, title, value string, mark bool) {
		c.roundA(bx, y, bw, chartSumH-4, 14, cWhite, 14)
		c.borderA(bx+0.5, y+0.5, bw-1, chartSumH-5, 14, tint, 90, 1)
		c.circleA(bx+16, y+16, 9, tint, 50)
		if mark {
			c.bolt(bx+11, y+9, 10, tint, 255)
		} else {
			c.text("×", bx+8, y+6, 16, 20, 12, fBold, tint, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		}
		c.text(title, bx+30, y+6, bw-38, 18, 11, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		c.text(value, bx+12, y+26, bw-24, 26, 15, fBold, cWhite, DT_SINGLELINE|DT_VCENTER)
	}
	box(x, chartOn, tr("Со светом"), chartDur(on), true)
	box(x+bw+gap, chartOff, tr("Без света"), chartDur(off), false)
}

func chartDur(mins int) string {
	if mins <= 0 {
		return trf("%d мин", 0)
	}
	return durText(minutes(mins))
}
