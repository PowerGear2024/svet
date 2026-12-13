package main

// Сутки на главном экране: «Шкала» — полоса 00:00–24:00, «Коло» — кольцо из 48 получасов.
// Режим один и тот же в меню и в настройках, хранится в config.json.

import (
	"math"
	"time"
)

const (
	chartOn   = col(0x34D399) // есть свет
	chartOff  = col(0x5A6480) // нет света
	chartRowH = 34.0
	chartSumH = 64.0
	chartGap  = 8.0
	chartRing = 208.0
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

// frect — прямоугольник в логических координатах (те же, что у addHit).
type frect struct{ X, Y, W, H float64 }

func (r frect) empty() bool { return r.W <= 0 || r.H <= 0 }

func (r frect) overlaps(o frect) bool {
	if r.empty() || o.empty() {
		return false
	}
	return r.X < o.X+o.W && o.X < r.X+r.W && r.Y < o.Y+o.H && o.Y < r.Y+r.H
}

const (
	schedTabY   = 174.0
	schedTabH   = 26.0
	schedTabGap = 18.0
	schedInset  = 28.0
	schedTogGap = 8.0 // воздух между вкладками и «Шкала | Коло»
	schedTogH   = 26.0
	schedBelow  = 12.0 // воздух между переключателем и графиком
)

// scheduleShowsToggle — «Шкала | Коло» есть на «Сегодня» и «Завтра», на «Неделе» его нет.
func scheduleShowsToggle(dayTab int) bool { return dayTab != 2 }

func toggleWidth(labelW [2]float64) float64 {
	seg := 64.0
	for _, w := range labelW {
		if w+22 > seg {
			seg = w + 22
		}
	}
	return seg*2 + 6
}

func toggleSegments(tog frect) [2]frect {
	iw := (tog.W - 6) / 2
	if iw < 1 {
		iw = 1
	}
	return [2]frect{
		{tog.X + 3, tog.Y, iw, tog.H},
		{tog.X + 3 + iw, tog.Y, iw, tog.H},
	}
}

// scheduleChrome раскладывает вкладки дня и переключатель графика.
// Вкладки — верхняя строка плашки, «Шкала | Коло» — отдельная строка ниже
// (только Сегодня/Завтра). Координаты не зависят от DPI: и текст, и зоны кликов
// живут в логических пикселях, на экран их одинаково умножает scale.
// contentY — начало графика; его же прибавляет auroraHeight, поэтому плавная
// высота окна совпадает с тем, что нарисовано.
func scheduleChrome(W float64, tabW [3]float64, togLabelW [2]float64, showToggle bool) (tabs [3]frect, tog frect, segs [2]frect, contentY float64) {
	gap := schedTabGap
	sum := tabW[0] + tabW[1] + tabW[2]
	if avail := W - 2*schedInset - sum; avail < gap*2 {
		gap = avail / 2
	}
	if gap < 12 { // по 6 px по бокам текста: зоны нажатия соседних вкладок не пересекаются
		gap = 12
	}
	x := schedInset
	for i := 0; i < 3; i++ {
		tabs[i] = frect{X: x - 6, Y: schedTabY, W: tabW[i] + 12, H: schedTabH}
		x += tabW[i] + gap
	}
	bottom := schedTabY + schedTabH
	if showToggle {
		tw := toggleWidth(togLabelW)
		maxW := W - 2*schedInset
		if maxW < 80 {
			maxW = 80
		}
		if tw > maxW {
			tw = maxW
		}
		tog = frect{X: math.Round((W - tw) / 2), Y: bottom + schedTogGap, W: tw, H: schedTogH}
		segs = toggleSegments(tog)
		bottom = tog.Y + tog.H
	}
	contentY = bottom + schedBelow
	return
}

// scheduleContentY — верх графика для текущей вкладки (без измерения текста:
// строка переключателя либо есть целиком, либо её нет).
func scheduleContentY() float64 {
	_, _, _, y := scheduleChrome(popupW, [3]float64{}, [2]float64{}, scheduleShowsToggle(tab))
	return y
}

func chartTopH() float64 {
	if tab == 1 {
		return 46
	}
	return 64
}

const chartEmptyH = 50.0 // пустой день: одна строка сообщения

// chartBodyH — высота графика под шапкой плашки (вкладки и «Шкала | Коло» сюда не входят).
func chartBodyH(d mainData) float64 {
	if tab == 2 {
		return 178
	}
	if d.q == "" || !d.hasDay {
		return chartEmptyH
	}
	if chartMode() == "ring" {
		return chartRing + chartGap + chartSumH
	}
	return chartTopH() + chartGap + float64(chartRowsN(len(d.day)))*chartRowH + chartGap + chartSumH
}

// drawChartToggle — «Шкала | Коло» на своей строке. Зоны кликов — segs из scheduleChrome.
func drawChartToggle(c canvas, sk skin, tog frect, segs [2]frect) {
	labels := []string{tr("Шкала"), tr("Коло")}
	ids := []string{"ch:bar", "ch:ring"}
	cur := "ch:" + chartMode()
	c.roundA(tog.X, tog.Y, tog.W, tog.H, tog.H/2, cBlack, 50)
	for i, l := range labels {
		r := segs[i]
		tc := sk.sub
		if ids[i] == cur {
			sk.btn(c, r.X, r.Y+3, r.W, r.H-6, false, true)
			tc = sk.text
		} else if hover == ids[i] {
			tc = sk.text
		}
		c.text(l, r.X, r.Y, r.W, r.H, 11, fSemibold, tc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		addHit(&popHits, c, r.X, r.Y, r.W, r.H, ids[i])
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
	// подписи границ отключений, если не наезжают на 00:00 / 24:00 и друг на друга
	used := []float64{x + 28, x + w - 28}
	for _, seg := range iv {
		for _, m := range []int{seg.A, seg.B} {
			if m <= 0 || m >= 1440 {
				continue
			}
			lx := x + w*float64(m)/1440
			ok := true
			for _, u := range used {
				if math.Abs(lx-u) < 46 {
					ok = false
				}
			}
			if !ok {
				continue
			}
			used = append(used, lx)
			c.text(hhmm(m), lx-22, barY+14, 44, 16, 10, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		}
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

func drawRingChart(c canvas, sk skin, x, y, w float64, d mainData, now time.Time) {
	cx, cy := x+w/2, y+102
	const mid, thick = 74.0, 12.0
	// Сначала свет, потом отключения поверх: иначе соседний зелёный сектор
	// закрывает тёмный. Зазор ~1.4° — сектора читаются по отдельности.
	drawHalf := func(off bool) {
		for k := 0; k < 48; k++ {
			if halfOff(d.day, k) != off {
				continue
			}
			cl := chartOn
			if off {
				cl = chartOff
			}
			start := -90 + float64(k)*7.5 + 0.7
			c.arc(cx, cy, mid, start, 6.1, thick, cl, 255)
		}
	}
	drawHalf(false)
	drawHalf(true)
	if tab == 0 {
		mins := now.Hour()*60 + now.Minute()
		ang := (-90 + float64(mins)/1440*360) * math.Pi / 180
		mx := cx + mid*math.Cos(ang)
		my := cy + mid*math.Sin(ang)
		c.blob(mx, my, 18, 18, chartOn, 110)
		c.circle(mx, my, 6, cWhite)
		c.circleA(mx, my, 2.4, chartOn, 255)
	}
	// часовые подписи снаружи кольца
	for _, h := range []int{0, 3, 6, 9, 12, 15, 18, 21} {
		ang := (-90 + float64(h)/24*360) * math.Pi / 180
		lx := cx + 96*math.Cos(ang)
		ly := cy + 96*math.Sin(ang)
		lab := hhmm(h * 60)
		if h == 0 {
			lab = "00:00"
		}
		c.text(lab, lx-22, ly-8, 44, 16, 10, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	}
	c.bolt(cx-7, cy-28, 14, chartOn, 255)
	title := tr("Сегодня")
	if tab == 1 {
		title = tr("Завтра")
	}
	c.text(title, cx-70, cy-10, 140, 20, 13, fSemibold, cWhite, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	if tab == 0 {
		c.text(tr("Сейчас")+" "+now.Format("15:04"), cx-70, cy+10, 140, 18, 11, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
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
