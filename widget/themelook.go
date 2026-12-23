package main

import (
	"math"
	"strings"
)

// Оформление четырёх новых тем на всех видах. Классические темы сюда не заходят.

func themeCity(v view) string {
	s := cityQueue(v)
	if themeLook() == lookTechno {
		return strings.ToUpper(s)
	}
	return s
}

func themeStatus(v view) string {
	s := statusTitle(v)
	if themeLook() == lookMinimal || themeLook() == lookTechno {
		return strings.ToUpper(s)
	}
	return s
}

func themeBig(v view) string {
	if themeLook() == lookMinimal && v.hasData && v.hasUntil && !v.until.IsZero() {
		m := int(v.until.Sub(clock()).Minutes() + 0.5)
		if m < 0 {
			m = 0
		}
		return hhmm(m)
	}
	return bigValue(v)
}

func drawThemeCard(c canvas, w, h float64) {
	switch themeLook() {
	case lookGlass:
		c.roundA(1.2, 2.2, w-2.4, h-2.2, cardRadius, 0x000000, 50)
		c.roundGrad(0, 0, w, h, cardRadius, 0x5A6674, 0x2E3844, 255)
		c.roundA(2, 2, w-4, h*0.42, cardRadius-2, 0xFFFFFF, 22)
		c.borderA(1.0, 1.0, w-2.0, h-2.0, cardRadius, 0xFFFFFF, 70, 1)
		c.borderA(2.2, 2.2, w-4.4, h-4.4, cardRadius-1.2, 0xFFFFFF, 28, 1)
	case lookMinimal:
		c.roundA(0, 0, w, h, cardRadius, 0x111113, 255)
		c.borderA(0.6, 0.6, w-1.2, h-1.2, cardRadius, 0x3A3A38, 255, 1)
	case lookGradient:
		top, bot := col(0x1F6A5C), col(0x243056)
		if v := buildView(clock()); v.hasData && v.off {
			top, bot = 0x8A5A32, 0x3A2A48
		}
		c.roundGrad(0, 0, w, h, cardRadius, top, bot, 255)
		c.roundA(0, 0, w, h*0.38, cardRadius, 0xFFFFFF, 16)
		c.glow(w*0.82, h*0.12, w*0.34, 0xF2D7A2, 18)
	case lookTechno:
		c.roundA(0, 0, w, h, cardRadius, 0x0B1012, 255)
		c.borderA(0.7, 0.7, w-1.4, h-1.4, cardRadius, 0x243033, 255, 1)
		technoEdge(c, w, h)
	}
}

// technoEdge — бирюзовая кромка по левому краю: дуга заходит в верхний и
// нижний левые углы и мягко гаснет в тонкой тёмной рамке.
func technoEdge(c canvas, w, h float64) {
	r := cardRadius
	if r < 6 {
		r = 6
	}
	inset := 1.35
	rr := r - inset
	if rr < 3 {
		rr = 3
	}
	cx, cyTop, cyBot := inset+rr, inset+rr, h-inset-rr
	passes := []struct {
		width float64
		a     uint8
		cl    col
	}{
		{13.0, 26, 0x1ED8BE},
		{8.0, 48, 0x2EE6C6},
		{4.4, 92, 0x3EE0C4},
		{2.25, 220, 0x5AF0D6},
		{1.15, 240, 0xD4FFF6},
	}
	for _, p := range passes {
		// верхний левый угол: от левой стороны к верхней
		c.arc(cx, cyTop, rr, 180, 90, p.width, p.cl, p.a)
		if cyBot-cyTop > 1 {
			c.line(inset, cyTop, inset, cyBot, p.width, p.cl, p.a)
		}
		// нижний левый угол: от нижней стороны к левой
		c.arc(cx, cyBot, rr, 90, 90, p.width, p.cl, p.a)
	}
	// короткое затухание вдоль верха и низа, чтобы свечение не обрывалось
	fade := math.Min(26, w*0.12)
	for i := 0; i < 8; i++ {
		t := float64(i) / 8
		a := uint8(90 * (1 - t))
		x0 := inset + rr + fade*t
		x1 := inset + rr + fade*(t+1.0/8)
		c.line(x0, inset, x1, inset, 1.5, 0x3EE0C4, a)
		c.line(x0, h-inset, x1, h-inset, 1.5, 0x3EE0C4, a)
	}
}

func themePanelPillW(c canvas, text string) float64 {
	switch themeLook() {
	case lookGlass, lookGradient:
		return 16 + c.measure(text, 13, fSemibold) + 8
	case lookMinimal:
		return 14 + c.measure(text, 11, fSemibold) + 4
	case lookTechno:
		return technoPillW(c, themeStatusText(text))
	default:
		return panelPillW(c, text)
	}
}

func technoPillW(c canvas, text string) float64 {
	return 9*2 + c.measure(text, 11, fSemibold)
}

func drawThemePill(c canvas, x, y float64, text string, cl col) float64 {
	text = themeStatusText(text)
	switch themeLook() {
	case lookGlass, lookGradient:
		bw := themePanelPillW(c, text)
		if probe != nil {
			probe("pill", x, y, bw, 26)
		}
		statusDot(c, x+6, y+13, 3.4, cl)
		c.text(text, x+14, y, bw-14, 26, 13, fSemibold, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
		return bw
	case lookMinimal:
		bw := themePanelPillW(c, text)
		if probe != nil {
			probe("pill", x, y, bw, 22)
		}
		c.circleA(x+4, y+11, 2.3, cl, 255)
		c.text(text, x+12, y, bw-12, 22, 11, fSemibold, cMuted, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
		return bw
	case lookTechno:
		h, pad := 24.0, 9.0
		bw := technoPillW(c, text)
		if probe != nil {
			probe("pill", x, y, bw, h)
		}
		c.glow(x+bw/2, y+h/2, bw*0.46, cl, 42)
		c.roundA(x, y, bw, h, h/2, 0x0B1012, 235)
		c.borderA(x-0.8, y-0.8, bw+1.6, h+1.6, h/2+0.8, cl, 58, 2.6)
		c.borderA(x+0.55, y+0.55, bw-1.1, h-1.1, h/2, cl, 245, 1.25)
		c.text(text, x+pad, y, bw-pad*2, h, 11, fSemibold, cl, DT_CENTER|DT_SINGLELINE|DT_VCENTER)
		return bw
	}
	return panelPill(c, x, y, text, cl)
}

func themeStatusText(text string) string {
	if themeLook() == lookMinimal || themeLook() == lookTechno {
		return strings.ToUpper(text)
	}
	return text
}

func drawThemeBars(c canvas, x, y, w, h float64, v view) {
	if probe != nil {
		probe("bars", x, y-4, w, h+10)
	}
	switch themeLook() {
	case lookMinimal:
		drawRuler(c, x, y, w, h, v)
	case lookTechno:
		drawLED(c, x, y, w, h, v)
	case lookGlass:
		drawCapsuleBar(c, x, y, w, h, v, 0xB7E4C7, 0xF0B7A4, false)
	default:
		drawCapsuleBar(c, x, y, w, h, v, 0xB7F0D4, 0xF0C98A, true)
	}
}

func hourTone(v view, hour int) col {
	if !v.hasData {
		return cTrack
	}
	mid := hour*60 + 30
	if inIv(v.ivs, mid) {
		return tOff
	}
	if inIv(v.maybe, mid) {
		return cAmber
	}
	return tOn
}

func drawCapsuleBar(c canvas, x, y, w, h float64, v view, left, right col, knob bool) {
	c.roundA(x, y, w, h, h/2, 0x000000, 40)
	c.roundA(x, y, w, h, h/2, mix(left, right, 0.5), 255)
	for i := 0; i < int(w); i++ {
		t := float64(i) / math.Max(1, w-1)
		cl := mix(left, right, t)
		// внутри капсулы линия короче у скруглённых торцов
		dx := float64(i)
		inset := 1.0
		if dx < h/2 {
			inset = h/2 - math.Sqrt(math.Max(0, (h/2)*(h/2)-(h/2-dx)*(h/2-dx)))
		} else if dx > w-h/2 {
			edge := w - dx
			inset = h/2 - math.Sqrt(math.Max(0, (h/2)*(h/2)-(h/2-edge)*(h/2-edge)))
		}
		c.line(x+dx, y+inset, x+dx, y+h-inset, 1.3, cl, 255)
	}
	c.borderA(x+0.4, y+0.4, w-0.8, h-0.8, h/2, 0xFFFFFF, 46, 1)
	if !v.hasData {
		return
	}
	nx := x + w*v.now/1440
	curMark = nowMark{nx, y + h/2, true}
	if knob {
		c.circleA(nx, y+h/2, 6.2, 0xFFFFFF, 255)
		c.circleA(nx, y+h/2, 2.6, mix(left, right, v.now/1440), 255)
		return
	}
	c.line(nx, y-3, nx, y+h+3, 1.6, 0xFFFFFF, 245)
}

func drawRuler(c canvas, x, y, w, h float64, v view) {
	base := y + h*0.62
	c.line(x, base, x+w, base, 1.2, 0xD8D8D4, 230)
	for i := 0; i <= 24; i++ {
		tx := x + w*float64(i)/24
		th := 6.0
		if i%6 == 0 {
			th = 11
		}
		cl := col(0x8A8A86)
		if v.hasData && i < 24 {
			cl = hourTone(v, i)
			if cl == tOff {
				th += 3
			}
		}
		c.line(tx, base-th, tx, base, 1.6, cl, 245)
	}
	if v.hasData {
		nx := x + w*v.now/1440
		c.line(nx, y, nx, y+h, 1.6, 0xE0A23A, 255)
		curMark = nowMark{nx, y + h/2, true}
	}
}

func drawLED(c canvas, x, y, w, h float64, v view) {
	const n = 24
	gap := math.Max(0.75, w*0.0048)
	bw := (w - gap*float64(n-1)) / float64(n)
	bh := h * 0.70
	if bh < 11 {
		bh = h * 0.74
	}
	by := y + (h-bh)/2
	// скруглённый кирпич, не капсула: радиус заметно меньше половины ширины
	rad := math.Min(bw*0.28, bh*0.22)
	if rad < 1.4 {
		rad = 1.4
	}
	tone := func(i int) col {
		cl := hourTone(v, i)
		if cl == tOn {
			cl = 0x2AF6D6
		} else if cl == tOff {
			cl = 0xFF9E2E
		}
		if v.hasData && float64((i+1)*60) <= v.now {
			cl = darken(cl, 0.10)
		}
		return cl
	}
	// мягкое свечение группы одинаковых сегментов
	if v.hasData {
		i := 0
		for i < n {
			cl := tone(i)
			j := i + 1
			for j < n && tone(j) == cl {
				j++
			}
			x0 := x + float64(i)*(bw+gap)
			x1 := x + float64(j-1)*(bw+gap) + bw
			c.roundA(x0-3.0, by-3.2, x1-x0+6.0, bh+6.4, rad+3.0, cl, 52)
			c.roundA(x0-1.4, by-1.6, x1-x0+2.8, bh+3.2, rad+1.5, cl, 38)
			i = j
		}
	}
	for i := 0; i < n; i++ {
		bx := x + float64(i)*(bw+gap)
		cl := tone(i)
		c.roundA(bx, by, bw, bh, rad, cl, 255)
	}
	if v.hasData {
		nx := x + w*v.now/1440
		c.glow(nx, by+bh*0.42, 8.2, 0xFFFFFF, 86)
		c.line(nx, by-5.0, nx, by+bh+2.4, 2.05, 0xFFFFFF, 255)
		c.circleA(nx, by+bh+5.0, 2.85, 0xFFFFFF, 255)
		c.circleA(nx, by+bh+5.0, 1.35, 0xFFFFFF, 255)
		curMark = nowMark{nx, by + bh/2, true}
	}
}

func drawThemeRing(c canvas, cx, cy, r, rw float64, v view) {
	if themeLook() == lookTechno {
		const n = 48
		for i := 0; i < n; i++ {
			a0 := -90 + float64(i)*360/float64(n)
			cl := tOn
			mid := i * 1440 / n
			if !v.hasData {
				cl = cTrack
			} else if inIv(v.ivs, mid) {
				cl = tOff
			}
			c.arc(cx, cy, r, a0+1.2, 360/float64(n)-2.4, rw, cl, 255)
		}
		if v.hasData {
			ang := (-90 + v.now/1440*360) * math.Pi / 180
			mx, my := cx+r*math.Cos(ang), cy+r*math.Sin(ang)
			curMark = nowMark{mx, my, true}
			c.circleA(mx, my, 3.1, 0xFFFFFF, 255)
		}
		c.textDisplay(clock().Format("15:04"), cx-r+8, cy-14, (r-8)*2, 28, 20, fBold, cText, DT_CENTER|DT_SINGLELINE)
		return
	}
	track := col(0xFFFFFF)
	if themeLook() == lookMinimal {
		track = 0x2A2A28
	}
	c.ring(cx, cy, r, rw*0.72, track, 70)
	if v.hasData {
		c.arc(cx, cy, r, -90, 360, rw*0.72, tOn, 230)
		for _, iv := range v.ivs {
			a := -90 + float64(clMin(iv.A))/1440*360
			sw := float64(clMax(iv.B)-clMin(iv.A)) / 1440 * 360
			c.arc(cx, cy, r, a, sw, rw*0.72, tOff, 240)
		}
		ang := (-90 + v.now/1440*360) * math.Pi / 180
		mx, my := cx+r*math.Cos(ang), cy+r*math.Sin(ang)
		curMark = nowMark{mx, my, true}
		c.circleA(mx, my, 3.4, 0xFFFFFF, 255)
	}
	if themeLook() == lookMinimal || themeLook() == lookGlass || themeLook() == lookGradient {
		c.textDisplay(clock().Format("15:04"), cx-r+6, cy-12, (r-6)*2, 26, 18, fBold, cText, DT_CENTER|DT_SINGLELINE)
		return
	}
	c.polyFill(boltPts(cx, cy, 14), cText, 255)
}

func themeQueueFill() (col, col, col) {
	switch themeLook() {
	case lookGlass:
		return 0x4A5564, 0x343E4C, 0xFFFFFF
	case lookMinimal:
		return 0x161616, 0x121212, 0x3A3A38
	case lookGradient:
		return 0x1C4A46, 0x1A3048, 0xFFFFFF
	case lookTechno:
		return 0x101618, 0x0C1214, 0x2A3C3E
	}
	return lighten(cTrack, 0.04), darken(cTrack, 0.18), lighten(cBorder, 0.1)
}
