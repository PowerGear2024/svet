package main

// «Коло» — одно сплошное кольцо суток. Цвет течёт по окружности: свет — живой
// изумруд в мяту, отключение — рубин в густой багрянец, возможное отключение —
// тёплый янтарь. На стыках, в том числе через полночь, цвет перетекает плавно.
// По кольцу идёт не белая полоса, а мягкая волна яркости: +15% того же цвета.
// Ореол снаружи дышит и повторяет цвет дуги. Волна крутится только пока этот вид на экране.

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

const (
	ringMid        = 64.0
	ringThick      = 12.0
	ringLabelR     = 86.0
	ringLabelW     = 44.0
	ringLabelH     = 18.0
	ringFeather    = 22.0 // минут, на которых цвет стыка доходит от 0 до 1
	ringWaveSec    = 7.0  // полный оборот волны яркости
	ringWaveAmp    = 0.15 // гребень волны: +15% яркости своего цвета, без белого
	ringBreathSec  = 2.8  // вдох ореола
	ringStepFine   = 0.36 // градусы у стыка включено/выключено
	ringStepWave   = 1.15 // градусы под волной
	ringStepCoarse = 3.8  // градусы на ровном цвете
)

var (
	pGdipSetPenColor = gdiplus.NewProc("GdipSetPenColor")
	pGdipSetPenWidth = gdiplus.NewProc("GdipSetPenWidth")
	pGdipDrawEllipse = gdiplus.NewProc("GdipDrawEllipse")
	chartPen         uintptr
)

var ringHourLabs = [...]struct {
	hour int
	lab  string
}{
	{0, "00:00"}, {3, "03:00"}, {6, "06:00"}, {9, "09:00"},
	{12, "12:00"}, {15, "15:00"}, {18, "18:00"}, {21, "21:00"},
}

func ringCenter(x, y, w float64) (float64, float64) {
	return x + w/2, y + chartRing/2
}

// ringLabelBox — прямоугольник подписи часа (0, 3, …, 21) вокруг кольца.
func ringLabelBox(x, y, w float64, hour int) (l, t, r, b float64) {
	cx, cy := ringCenter(x, y, w)
	rad := (-90 + float64(hour)/24*360) * math.Pi / 180
	lx := cx + ringLabelR*math.Cos(rad)
	ly := cy + ringLabelR*math.Sin(rad)
	return lx - ringLabelW/2, ly - ringLabelH/2, lx + ringLabelW/2, ly + ringLabelH/2
}

// ringLabelsClear — все восемь подписей внутри полосы графика с запасом margin.
func ringLabelsClear(x, y, w, margin float64) bool {
	for _, h := range [...]int{0, 3, 6, 9, 12, 15, 18, 21} {
		l, t, r, b := ringLabelBox(x, y, w, h)
		if l < x+margin-0.2 || t < y+margin-0.2 || r > x+w-margin+0.2 || b > y+chartRing-margin+0.2 {
			return false
		}
	}
	return true
}

func ringTipBox(x, y, w float64, slot int, tw, th float64) (float64, float64, float64, float64) {
	cx, cy := ringCenter(x, y, w)
	min := float64(slot*30 + 15)
	rad := (-90 + min/1440*360) * math.Pi / 180
	const push = ringLabelR + 14
	px := cx + math.Cos(rad)*push
	py := cy + math.Sin(rad)*push
	rx, ry := px-tw/2, py-th/2
	if rx < x+4 {
		rx = x + 4
	}
	if ry < y+4 {
		ry = y + 4
	}
	if rx+tw > x+w-4 {
		rx = x + w - 4 - tw
	}
	if ry+th > y+chartRing-4 {
		ry = y + chartRing - 4 - th
	}
	return rx, ry, tw, th
}

func wrap1440(m float64) float64 {
	m = math.Mod(m, 1440)
	if m < 0 {
		m += 1440
	}
	return m
}

func smoother(t float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	return t * t * (3 - 2*t)
}

func ringConsider(a, b, p float64, inDepth, outDist *float64) {
	if b <= a {
		return
	}
	if p >= a && p < b {
		d := math.Min(p-a, b-p)
		if d > *inDepth {
			*inDepth = d
		}
		return
	}
	d := a - p
	if p >= b {
		d = p - b
	}
	if d < *outDist {
		*outDist = d
	}
}

// ringSigned — минуты до границы зоны: положительные внутри, отрицательные снаружи.
// Полночь кольцевая: отключение, перешагнувшее 00:00, не рвёт цвет.
func ringSigned(m float64, iv []Interval) float64 {
	if len(iv) == 0 {
		return -1000
	}
	m = wrap1440(m)
	inDepth := -1.0
	outDist := 10000.0
	headB := 0.0
	tailA := -1.0
	for _, x := range iv {
		a, b := float64(clampMin(x.A)), float64(clampMin(x.B))
		if b <= a {
			continue
		}
		if a <= 0 && b >= 1440 {
			return 1000
		}
		if a <= 0 && b > headB {
			headB = b
		}
		if b >= 1440 && (tailA < 0 || a < tailA) {
			tailA = a
		}
		ringConsider(a, b, m, &inDepth, &outDist)
		ringConsider(a, b, m+1440, &inDepth, &outDist)
		ringConsider(a, b, m-1440, &inDepth, &outDist)
		ringConsider(a-1440, b-1440, m, &inDepth, &outDist)
	}
	if headB > 0 && tailA >= 0 {
		ringConsider(tailA, headB+1440, m, &inDepth, &outDist)
		ringConsider(tailA, headB+1440, m+1440, &inDepth, &outDist)
		ringConsider(tailA-1440, headB, m, &inDepth, &outDist)
	}
	if inDepth >= 0 {
		return inDepth
	}
	if outDist > 9000 {
		return -1000
	}
	return -outDist
}

func ringMask(m float64, iv []Interval) float64 {
	if len(iv) == 0 {
		return 0
	}
	return smoother(ringSigned(m, iv)/ringFeather + 0.5)
}

func ringDelta(mins, probe float64, iv []Interval) float64 {
	if len(iv) == 0 {
		return 0
	}
	a := ringMask(mins, iv)
	return math.Abs(a-ringMask(mins+probe, iv)) + math.Abs(a-ringMask(mins-probe, iv))
}

func ringSteep(mins float64, off, maybe []Interval) bool {
	const probe = 16.0
	return ringDelta(mins, probe, off) > 0.045 || ringDelta(mins, probe, maybe) > 0.045
}

// ringCoreStep — шаг обхода кольца: мелкий на стыке цветов, средний под волной, крупный на ровном.
func ringCoreStep(deg float64, off, maybe []Interval, phase float64) float64 {
	turn := deg / 360
	mins := turn * 1440
	if ringSteep(mins, off, maybe) {
		return ringStepFine
	}
	if phase >= 0 && ringBump(turn, phase) > 0 {
		return ringStepWave
	}
	return ringStepCoarse
}

func ringBump(turn, phase float64) float64 {
	if phase < 0 {
		return 0
	}
	d := turn - phase
	d -= math.Floor(d + 0.5)
	if d < 0 {
		d = -d
	}
	const half = 0.08 // половина ширины волны, доля суток (~58°)
	if d >= half {
		return 0
	}
	u := 1 - d/half
	return u * u * (3 - 2*u)
}

func grad4(turn float64, c0, c1, c2, c3 col) col {
	turn -= math.Floor(turn)
	switch {
	case turn < 0.33:
		return mix(c0, c1, smoother(turn/0.33))
	case turn < 0.62:
		return mix(c1, c2, smoother((turn-0.33)/0.29))
	case turn < 0.84:
		return mix(c2, c3, smoother((turn-0.62)/0.22))
	default:
		return mix(c3, c0, smoother((turn-0.84)/0.16))
	}
}

// ringScale умножает каналы, не меняя оттенок. k>1 — ярче, без подмеса белого.
func ringScale(c col, k float64) col {
	if k < 0 {
		k = 0
	}
	ch := func(s uint) col {
		v := float64((c>>s)&0xff) * k
		if v > 255 {
			v = 255
		}
		return col(uint32(math.Round(v))) << s
	}
	return ch(16) | ch(8) | ch(0)
}

func ringOnColor(turn float64, dark bool) col {
	// Изумруд → яркая мята. На светлой коже тот же тон, чуть плотнее.
	c := grad4(turn, 0x10B981, 0x34D399, 0x4ADE80, 0x86EFAC)
	if !dark {
		return mix(c, 0x047857, 0.08)
	}
	return c
}

func ringOffColor(turn float64, dark bool) col {
	// Рубин / коралловый алый → густой багрянец. Канал R заметно выше G и B.
	c := grad4(turn, 0xFF3B5C, 0xFF2450, 0xF01545, 0xE11D48)
	if !dark {
		return mix(c, 0x9F1239, 0.08)
	}
	return c
}

func ringMaybeColor(turn float64, dark bool) col {
	c := grad4(turn, 0xF97316, 0xF59E0B, 0xFBBF24, 0xFDE047)
	if !dark {
		return mix(c, 0xC2410C, 0.10)
	}
	return c
}

// ringShade — цвет точки кольца. wave 0..1 поднимает яркость того же оттенка,
// без белой полосы: и свет, и отключение, и янтарь мерцают своим цветом.
func ringShade(turn, offA, mayA, wave float64, dark bool) col {
	onC := ringOnColor(turn, dark)
	offC := ringOffColor(turn, dark)
	mayC := ringMaybeColor(turn, dark)
	z := offA
	if mayA > z {
		z = mayA
	}
	outC := offC
	if z > 1e-6 {
		t := mayA / z
		if t > 1 {
			t = 1
		}
		outC = mix(offC, mayC, t)
	}
	if z < 0 {
		z = 0
	}
	if z > 1 {
		z = 1
	}
	c := mix(onC, outC, z)
	if wave <= 0 {
		return c
	}
	return ringScale(c, 1+ringWaveAmp*wave)
}

// ringPaint — цвет минуты суток. phase < 0 гасит волну яркости.
func ringPaint(min float64, off, maybe []Interval, phase float64, dark bool) col {
	turn := wrap1440(min) / 1440
	wave := 0.0
	if phase >= 0 {
		wave = ringBump(turn, phase)
	}
	return ringShade(turn, ringMask(min, off), ringMask(min, maybe), wave, dark)
}

func ringDarkSkin(sk skin) bool {
	sum := int(sk.text>>16)&0xff + int(sk.text>>8)&0xff + int(sk.text)&0xff
	return sum > 420
}

// ringWaveActive — волна крутится только на видимом «Коле» и только если анимации включены.
func ringWaveActive() bool {
	if !motionOn || chartMode() != "ring" {
		return false
	}
	if view != "main" || dropOpen || placesOpen || (tab != 0 && tab != 1) {
		return false
	}
	if popL != nil && popL.vis {
		return true
	}
	return !snapNow.IsZero()
}

func ringPhaseNow() float64 {
	if !ringWaveActive() {
		return -1
	}
	return math.Mod(animSec(), ringWaveSec) / ringWaveSec
}

func ringBreathK(active bool, sec float64) float64 {
	if !active {
		return 0.42
	}
	return 0.5 - 0.5*math.Cos(2*math.Pi*sec/ringBreathSec)
}

// ringLiveKind — 0 свет, 1 отключение, 2 возможное отключение в эту минуту.
func ringLiveKind(mins float64, off, maybe []Interval) int {
	o, y := ringMask(mins, off), ringMask(mins, maybe)
	if y > 0.4 && y+0.05 >= o {
		return 2
	}
	if o > 0.4 {
		return 1
	}
	return 0
}

func ringSlotKind(slot int, off, maybe []Interval) int {
	return ringLiveKind(float64(slot*30+15), off, maybe)
}

// ringLiveColor — чистый цвет текущего состояния, без волны и без полутона стыка.
func ringLiveColor(mins float64, off, maybe []Interval, dark bool) col {
	turn := wrap1440(mins) / 1440
	switch ringLiveKind(mins, off, maybe) {
	case 2:
		return ringMaybeColor(turn, dark)
	case 1:
		return ringOffColor(turn, dark)
	default:
		return ringOnColor(turn, dark)
	}
}

func ringSlotText(slot int, off, maybe []Interval) string {
	if slot < 0 {
		slot = 0
	}
	if slot > 47 {
		slot = 47
	}
	sub := tr("Со светом")
	switch ringSlotKind(slot, off, maybe) {
	case 1:
		sub = tr("нет света")
	case 2:
		sub = tr("возможно нет")
	}
	return hhmm(slot*30) + "–" + hhmm((slot+1)*30) + "  ·  " + sub
}

func ringSlotAtPoint(x, y, w, px, py float64) (int, bool) {
	cx, cy := ringCenter(x, y, w)
	dx, dy := px-cx, py-cy
	dist := math.Hypot(dx, dy)
	outer := ringMid + ringThick/2 + 12
	inner := ringMid - ringThick/2 - 10
	if dist < inner || dist > outer {
		return 0, false
	}
	deg := math.Atan2(dy, dx) * 180 / math.Pi
	cw := math.Mod(deg+90+360, 360) // 0 — полночь, дальше по часовой
	slot := int(cw / 7.5)
	if slot < 0 {
		slot = 0
	}
	if slot > 47 {
		slot = 0
	}
	return slot, true
}

func ringChartBox(d mainData) (x, y, w float64, ok bool) {
	if chartMode() != "ring" || !chartToggleInContent(tab, d.hasDay, d.q) {
		return 0, 0, 0, false
	}
	return 30, auY0 + scheduleChrome(d), popupWidth() - 60, true
}

func ringHoverID(px, py int32) string {
	if chartMode() != "ring" || view != "main" || dropOpen || placesOpen || (tab != 0 && tab != 1) {
		return ""
	}
	d := gather(clock())
	x, y, w, ok := ringChartBox(d)
	if !ok {
		return ""
	}
	sc := scale
	if sc == 0 {
		sc = 1
	}
	slot, hit := ringSlotAtPoint(x, y, w, float64(px)/sc, float64(py)/sc)
	if !hit {
		return ""
	}
	return "rh:" + strconv.Itoa(slot)
}

func ringHoverSlot() (int, bool) {
	rest, ok := strings.CutPrefix(hover, "rh:")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 || n > 47 {
		return 0, false
	}
	return n, true
}

func ringGlowA(offA, mayA, wave, scale float64) uint8 {
	// Ореол одного порядка у всех дуг: зелёный у света, красный у отключения, янтарь у «возможно».
	base := 76.0
	if mayA > 0.45 && mayA >= offA*0.85 {
		base = 72
	} else if offA > 0.65 {
		base = 84
	}
	base += wave * 20
	a := base * scale
	if a < 0 {
		a = 0
	}
	if a > 168 {
		a = 168
	}
	return uint8(a + 0.5)
}

func (c canvas) chartPen(width float64, round bool) uintptr {
	if c.g == 0 {
		return 0
	}
	cap := uintptr(0)
	if round {
		cap = 2 // круглый торец — мягкое свечение
	}
	if chartPen == 0 {
		var p uintptr
		call(pGdipCreatePen1, uintptr(0xFFFFFFFF), f32(px(width)), 2, uintptr(unsafe.Pointer(&p)))
		if p == 0 {
			return 0
		}
		chartPen = p
	}
	call(pGdipSetPenWidth, chartPen, f32(px(width)))
	call(pGdipSetPenStartCap, chartPen, cap)
	call(pGdipSetPenEndCap, chartPen, cap)
	return chartPen
}

func (c canvas) penArc(pen uintptr, cx, cy, r, start, sweep float64, cl col, a uint8) {
	if pen == 0 || sweep <= 0 || a == 0 || r <= 0 || c.g == 0 {
		return
	}
	call(pGdipSetPenColor, pen, cl.argb(a))
	call(pGdipDrawArc, c.g, pen, f32(px(cx-r)), f32(px(cy-r)), f32(px(2*r)), f32(px(2*r)), f32(start), f32(sweep))
}

func (c canvas) strokeCircle(cx, cy, r, width float64, cl col, a uint8) {
	pen := c.chartPen(width, false)
	if pen == 0 {
		return
	}
	call(pGdipSetPenColor, pen, cl.argb(a))
	call(pGdipDrawEllipse, c.g, pen, f32(px(cx-r)), f32(px(cy-r)), f32(px(2*r)), f32(px(2*r)))
}

// ringSweep рисует одно кольцо. И ореол, и обод мельче на стыке цветов,
// чтобы гало не обрывалось ступенькой. Перо одно на все кадры.
func (c canvas) ringSweep(cx, cy, width, glow float64, off, maybe []Interval, phase float64, dark bool) {
	round := glow > 0
	pen := c.chartPen(width, round)
	if pen == 0 {
		return
	}
	var step float64
	for a := 0.0; a < 360; {
		step = ringCoreStep(a, off, maybe, phase)
		if glow > 0 && step < ringStepWave {
			step = ringStepWave // ореол и так мягкий, стык всё равно не прыгает через перо
		}
		if a+step > 360 {
			step = 360 - a
		}
		if step < 0.05 {
			break
		}
		mid := a + step*0.5
		turn := mid / 360
		mins := turn * 1440
		offA := ringMask(mins, off)
		mayA := ringMask(mins, maybe)
		wave := 0.0
		if phase >= 0 {
			wave = ringBump(turn, phase)
		}
		cl := ringShade(turn, offA, mayA, wave, dark)
		alpha := uint8(255)
		if glow > 0 {
			alpha = ringGlowA(offA, mayA, wave, glow)
			if alpha == 0 {
				a += step
				continue
			}
		}
		ov := step * 0.22
		if ov > 0.5 {
			ov = 0.5
		}
		if ov < 0.08 {
			ov = 0.08
		}
		c.penArc(pen, cx, cy, ringMid, -90+a, step+ov, cl, alpha)
		a += step
	}
	// Непрозрачный обод замыкаем через 00:00, иначе плоский торец оставляет шов.
	if glow == 0 {
		offA := ringMask(0, off)
		mayA := ringMask(0, maybe)
		wave := 0.0
		if phase >= 0 {
			wave = ringBump(0, phase)
		}
		cl := ringShade(0, offA, mayA, wave, dark)
		c.penArc(pen, cx, cy, ringMid, -90-0.22, 0.44, cl, 255)
	}
}

func (c canvas) ringHoverArc(cx, cy float64, slot int, cl col) {
	pen := c.chartPen(ringThick+2, true)
	if pen == 0 {
		return
	}
	a0 := float64(slot) * 7.5
	const step = 1.4
	mid := a0 + 3.75
	for a := a0 - 2.4; a < a0+7.5+2.4; a += step {
		dist := math.Abs(a + step*0.5 - mid)
		env := 1 - dist/6.4
		if env <= 0 {
			continue
		}
		env = env * env * (3 - 2*env)
		c.penArc(pen, cx, cy, ringMid, -90+a, step+0.35, ringScale(cl, 1.2), uint8(28+90*env))
	}
}

func (c canvas) ringTrack(cx, cy float64, dark bool) {
	outer, groove := col(0x0C1018), col(0x1C2433)
	if !dark {
		outer, groove = 0xC9D2E3, 0xF4F7FB
	}
	c.strokeCircle(cx, cy, ringMid, ringThick+6.4, outer, 255)
	c.strokeCircle(cx, cy, ringMid, ringThick+3.1, groove, 255)
}

func (c canvas) ringNowDot(cx, cy float64, off, maybe []Interval, phase float64, dark bool, now time.Time) {
	mins := float64(now.Hour()*60 + now.Minute())
	rad := (-90 + mins/1440*360) * math.Pi / 180
	mx := cx + ringMid*math.Cos(rad)
	my := cy + ringMid*math.Sin(rad)
	cl := ringLiveColor(mins, off, maybe, dark)
	k := 0.35 + 0.65*ringBreathK(phase >= 0, animSec())
	c.blob(mx, my, 16+10*k, 16+10*k, cl, uint8(80+110*k))
	c.circle(mx, my, 6.2, ringScale(cl, 1.35))
	c.circleA(mx, my, 2.8, cl, 255)
}

func (c canvas) ringTip(sk skin, x, y, w float64, slot int, off, maybe []Interval, dark bool) {
	line := ringSlotText(slot, off, maybe)
	tw := textW(line, 10.5, fSemibold) + 18
	if tw < 88 {
		tw = 88
	}
	th := 22.0
	rx, ry, rw, rh := ringTipBox(x, y, w, slot, tw, th)
	bg := col(0x121722)
	if !dark {
		bg = 0xF4F7FB
	}
	border := ringPaint(float64(slot*30+15), off, maybe, -1, dark)
	c.roundA(rx, ry+1.5, rw, rh, 11, cBlack, 55)
	c.roundA(rx, ry, rw, rh, 11, bg, 242)
	c.borderA(rx+0.5, ry+0.5, rw-1, rh-1, 11, border, 180, 1)
	c.text(line, rx+6, ry, rw-12, th, 10.5, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
}

func drawRingChart(c canvas, sk skin, x, y, w float64, d mainData, now time.Time) {
	cx, cy := ringCenter(x, y, w)
	dark := ringDarkSkin(sk)
	phase := ringPhaseNow()
	off, maybe := d.day, d.maybe

	glowK := 1.0
	if phase >= 0 {
		glowK = 0.86 + 0.14*ringBreathK(true, animSec())
	}
	c.ringSweep(cx, cy, ringThick+16, 0.48*glowK, off, maybe, phase, dark)
	c.ringSweep(cx, cy, ringThick+7, 0.86*glowK, off, maybe, phase, dark)
	c.ringTrack(cx, cy, dark)
	c.ringSweep(cx, cy, ringThick, 0, off, maybe, phase, dark)
	liveMin := float64(now.Hour()*60 + now.Minute())
	if slot, ok := ringHoverSlot(); ok {
		c.ringHoverArc(cx, cy, slot, ringLiveColor(float64(slot*30+15), off, maybe, dark))
	}
	if tab == 0 {
		c.ringNowDot(cx, cy, off, maybe, phase, dark, now)
	}
	for _, h := range ringHourLabs {
		l, tp, r, b := ringLabelBox(x, y, w, h.hour)
		c.text(h.lab, l, tp, r-l, b-tp, 10, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	}
	c.bolt(cx-7, cy-28, 14, ringLiveColor(liveMin, off, maybe, dark), 255)
	title := tr("Сегодня")
	if tab == 1 {
		title = tr("Завтра")
	}
	c.text(title, cx-70, cy-10, 140, 20, 13, fSemibold, cWhite, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	if tab == 0 {
		c.text(tr("Сейчас")+" "+now.Format("15:04"), cx-70, cy+10, 140, 18, 11, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	}
	if slot, ok := ringHoverSlot(); ok {
		c.ringTip(sk, x, y, w, slot, off, maybe, dark)
	}
}
