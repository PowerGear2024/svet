package main

// Фоны вида «Панель»: шесть вариантов с макета. Сцены рисуются процедурно
// в слой карточки, поэтому текст и шкала всегда лежат поверх фона.

import "math"

func drawPanelBg(c canvas, w, h float64, style int) {
	c.roundA(1.2, 2.2, w-2.4, h-2.2, cardRadius, 0x000000, 70)
	switch style {
	case 1: // матовый сланец
		c.roundGrad(0, 0, w, h, cardRadius, 0x2C333E, 0x1A1F27, 255)
		c.roundA(3, 2.5, w-6, h*0.28, cardRadius-3, 0xFFFFFF, 10)
		c.borderA(1.1, 1.1, w-2.2, h-2.2, cardRadius, 0x5A6574, 210, 1.3)
		c.borderA(2.4, 2.4, w-4.8, h-4.8, cardRadius-1.4, 0xFFFFFF, 18, 1)
	case 2: // горы в сумерках
		c.roundGrad(0, 0, w, h, cardRadius, 0x3A3488, 0x12102A, 255)
		mountainScene(c, w, h)
		neonEdgeSweep(c, w, h, 0x7AD7FF, 0x4FD2C8, 0x6EA8FF)
	case 3: // вечерний город
		c.roundGrad(0, 0, w, h, cardRadius, 0x2A1458, 0x120A28, 255)
		c.glow(w*0.52, h*0.28, w*0.7, 0x7A3AD0, 34)
		duskCityScene(c, w, h)
		neonEdgeSweep(c, w, h, 0xC084FF, 0x8B5CF6, 0xE0B0FF)
	case 4: // гроза
		c.roundGrad(0, 0, w, h, cardRadius, 0x102038, 0x060A14, 255)
		c.glow(w*0.78, h*0.18, w*0.42, 0x3A78C8, 28)
		c.glow(w*0.22, h*0.72, w*0.4, 0x1A3A68, 18)
		drawStormBolt(c, w, h)
		neonEdgeSweep(c, w, h, 0x5EC8FF, 0x3AA6FF, 0x9FE0FF)
	case 5: // часы-кольцо
		c.roundGrad(0, 0, w, h, cardRadius, 0x0C121C, 0x06080E, 255)
		c.glow(104, 106, 168, 0x3A78FF, 62)
		c.glow(104, 106, 142, 0x6A62FF, 44)
		c.glow(104, 106, 118, 0x2FD0FF, 34)
		neonEdgeSweep(c, w, h, 0x4AA8FF, 0x3A7CFF, 0x7AB8FF)
	default: // 0 — неон: ярче слева, синий → бирюза → зелёный
		c.roundGrad(0, 0, w, h, cardRadius, 0x0B121C, 0x05080E, 255)
		c.glow(0, 0, 110, 0x4AE0FF, 110)
		c.glow(2, h*0.22, 78, 0x2EC8FF, 78)
		c.glow(4, h*0.48, 70, 0x2AD4C8, 64)
		c.glow(6, h*0.78, 80, 0x2EE6A8, 86)
		c.glow(4, h-2, 104, 0x3AF0B4, 100)
		c.glow(w*0.38, h-1, w*0.42, 0x1AA878, 30)
		c.glow(w*0.5, h*0.5, w*0.42, 0x0E3A2A, 16)
		neonEdgeSweep(c, w, h, 0x3AD4FF, 0x2EE6A0, 0x3A8CFF)
	}
	if style != 1 {
		c.borderA(1.8, 1.8, w-3.6, h-3.6, cardRadius-1.2, 0xFFFFFF, 16, 1)
	}
}

// neonEdgeSweep — светящаяся кромка с плавным переходом цвета по контуру.
func neonEdgeSweep(c canvas, w, h float64, left, bottom, right col) {
	pts := roundRectPerimeter(1.4, 1.4, w-2.8, h-2.8, cardRadius-0.6, 72)
	n := len(pts)
	if n < 2 {
		return
	}
	for i := 0; i < n; i++ {
		a := pts[i]
		b := pts[(i+1)%n]
		t := float64(i) / float64(n)
		cl := edgeColorAt(a[0], a[1], w, h, left, bottom, right)
		bright := uint8(210)
		glowA := uint8(34)
		if a[0] < w*0.34 {
			bright = 255
			glowA = 78
		} else if a[1] > h*0.70 {
			bright = 245
			glowA = 56
		}
		c.line(a[0], a[1], b[0], b[1], 16.0, cl, glowA)
		c.line(a[0], a[1], b[0], b[1], 3.4, cl, bright)
		c.line(a[0], a[1], b[0], b[1], 1.3, lighten(cl, 0.55), 190)
		_ = t
	}
}

func edgeColorAt(x, y, w, h float64, left, bottom, right col) col {
	// слева — left, снизу — bottom, справа/сверху — right
	lx := 1 - math.Min(1, x/(w*0.55))
	by := math.Max(0, (y-h*0.45)/(h*0.55))
	cl := mix(right, left, lx)
	return mix(cl, bottom, by*0.85)
}

func roundRectPerimeter(x, y, w, h, r float64, n int) [][2]float64 {
	if r*2 > h {
		r = h / 2
	}
	if r*2 > w {
		r = w / 2
	}
	// длина сторон + дуг, точки равномерно
	straight := 2*(w-2*r) + 2*(h-2*r)
	arcs := 2 * math.Pi * r
	total := straight + arcs
	if total <= 0 || n < 8 {
		return nil
	}
	out := make([][2]float64, 0, n)
	for i := 0; i < n; i++ {
		d := total * float64(i) / float64(n)
		out = append(out, pointOnRoundRect(x, y, w, h, r, d))
	}
	return out
}

func pointOnRoundRect(x, y, w, h, r, d float64) [2]float64 {
	top := w - 2*r
	right := h - 2*r
	arc := math.Pi * r / 2
	switch {
	case d < top:
		return [2]float64{x + r + d, y}
	case d < top+arc:
		a := -math.Pi/2 + (d-top)/r
		return [2]float64{x + w - r + r*math.Cos(a), y + r + r*math.Sin(a)}
	case d < top+arc+right:
		return [2]float64{x + w, y + r + (d - top - arc)}
	case d < top+2*arc+right:
		a := 0 + (d-top-arc-right)/r
		return [2]float64{x + w - r + r*math.Cos(a), y + h - r + r*math.Sin(a)}
	case d < top+2*arc+right+top:
		return [2]float64{x + w - r - (d - top - 2*arc - right), y + h}
	case d < top+3*arc+right+top:
		a := math.Pi/2 + (d-top-2*arc-right-top)/r
		return [2]float64{x + r + r*math.Cos(a), y + h - r + r*math.Sin(a)}
	case d < top+3*arc+2*right+top:
		return [2]float64{x, y + h - r - (d - top - 3*arc - right - top)}
	default:
		a := math.Pi + (d-top-3*arc-2*right-top)/r
		return [2]float64{x + r + r*math.Cos(a), y + r + r*math.Sin(a)}
	}
}

// mountainScene — ночной фиолетово-синий пейзаж: небо, дальние хребты,
// тёмные горы и ели у нижнего края. Середина карточки затемнена, чтобы
// подписи и шкала оставались читаемыми.
func mountainScene(c canvas, w, h float64) {
	// сумеречное небо: розово-сиреневое сверху, синее к горизонту
	c.rectGrad(0, 0, w, h*0.46, 0xE0A0C4, 0x3A3A88, 175)
	c.glow(w*0.16, h*0.07, w*0.48, 0x8A70D8, 32)
	c.glow(w*0.84, h*0.05, w*0.46, 0xF4A8CC, 58)
	c.glow(w*0.52, h*0.14, w*0.70, 0x6A78C8, 20)
	c.glow(w*0.30, h*0.10, 58, 0xF6E0F4, 22)
	c.glow(w*0.68, h*0.08, 48, 0xF8D4EA, 20)

	ridge := func(pts [][2]float64, cl col, a uint8) {
		poly := make([]pointF, 0, len(pts)+2)
		poly = append(poly, pf(0, h))
		for _, p := range pts {
			poly = append(poly, pf(p[0]*w, p[1]*h))
		}
		poly = append(poly, pf(w, h))
		c.polyFill(poly, cl, a)
	}
	ridge([][2]float64{
		{0, 0.355}, {0.05, 0.338}, {0.11, 0.348}, {0.17, 0.318}, {0.22, 0.332}, {0.28, 0.342},
		{0.34, 0.312}, {0.39, 0.328}, {0.46, 0.346}, {0.52, 0.322}, {0.58, 0.336}, {0.64, 0.308},
		{0.71, 0.330}, {0.77, 0.318}, {0.84, 0.340}, {0.91, 0.324}, {1, 0.336},
	}, 0x6A5AA8, 168)
	ridge([][2]float64{
		{0, 0.428}, {0.06, 0.408}, {0.12, 0.422}, {0.19, 0.396}, {0.26, 0.418}, {0.33, 0.402},
		{0.40, 0.424}, {0.47, 0.392}, {0.54, 0.414}, {0.61, 0.400}, {0.68, 0.422}, {0.76, 0.394},
		{0.83, 0.416}, {0.90, 0.402}, {1, 0.418},
	}, 0x3A3278, 205)
	ridge([][2]float64{
		{0, 0.498}, {0.07, 0.478}, {0.14, 0.492}, {0.21, 0.468}, {0.29, 0.488}, {0.36, 0.472},
		{0.44, 0.494}, {0.52, 0.470}, {0.60, 0.490}, {0.68, 0.474}, {0.76, 0.492}, {0.84, 0.476},
		{0.92, 0.490}, {1, 0.480},
	}, 0x221C48, 222)
	c.glow(w*0.5, h*0.40, w*0.55, 0x8A78C8, 16)

	pine := func(tx, base, th float64, cl col, a uint8) {
		c.polyFill([]pointF{pf(tx-th*0.36, base), pf(tx+th*0.36, base), pf(tx, base-th*0.58)}, cl, a)
		c.polyFill([]pointF{pf(tx-th*0.28, base-th*0.26), pf(tx+th*0.28, base-th*0.26), pf(tx, base-th*0.92)}, cl, a)
		c.polyFill([]pointF{pf(tx-th*0.18, base-th*0.52), pf(tx+th*0.18, base-th*0.52), pf(tx, base-th*1.22)}, cl, a)
	}
	for i := 0; i <= 40; i++ {
		tx := w * float64(i) / 40
		th := h * (0.055 + 0.03*math.Abs(math.Sin(float64(i)*1.17+0.4)))
		pine(tx, h*0.58, th, 0x161228, 220)
	}
	for i := 0; i <= 28; i++ {
		tx := w * (float64(i)+0.35) / 28
		th := h * (0.07 + 0.035*math.Abs(math.Sin(float64(i)*0.91+1.3)))
		pine(tx, h*0.66, th, 0x0A0814, 240)
	}
	c.polyFill([]pointF{pf(0, h*0.64), pf(w, h*0.64), pf(w, h), pf(0, h)}, 0x070510, 140)

	// вуаль на полосе подписей и шкалы: пейзаж остаётся фоном, текст читается
	c.roundA(0, h*0.24, w, h*0.22, 0, 0x120E28, 52)
	c.roundA(0, h*0.50, w, h*0.20, 0, 0x080614, 150)
}

// duskCityScene — стилизованный вечерний силуэт: башни, купол, тёплые окна.
func duskCityScene(c canvas, w, h float64) {
	c.glow(w*0.78, h*0.38, 130, 0xB060F0, 48)
	c.glow(w*0.08, h*0.18, 70, 0x8A40E0, 36)
	c.glow(w*0.30, h*0.62, 90, 0x6A30B0, 22)
	c.roundA(0, h*0.28, w, h*0.30, 0, 0x5A2898, 28)
	back, front := col(0x3E2870), col(0x160E2C)
	win := col(0xFFD27A)

	drawTower := func(x, bw, bh float64, cl col, a uint8, windows bool) {
		c.roundA(x, h-bh, bw, bh+10, 1.4, cl, a)
		if !windows {
			return
		}
		for wy := h - bh + 6; wy < h-8; wy += 7 {
			for wx := x + 3.2; wx < x+bw-3.2; wx += 5.4 {
				if int(wx*3+wy*5)%7 < 3 {
					continue
				}
				c.roundA(wx, wy, 1.7, 2.4, 0.4, win, 190)
			}
		}
	}
	spire := func(x, base, bh float64, cl col) {
		c.roundA(x-5, h-bh, 10, bh+8, 1, cl, 240)
		c.polyFill([]pointF{pf(x-7, h-bh), pf(x+7, h-bh), pf(x, h-bh-h*0.08)}, cl, 245)
		c.line(x, h-bh-h*0.08, x, h-bh-h*0.12, 1.3, cl, 245)
		_ = base
	}

	x := -8.0
	hs := []float64{0.28, 0.36, 0.24, 0.40, 0.30, 0.44, 0.26, 0.38, 0.32, 0.42, 0.25, 0.34}
	for i, bh := range hs {
		bw := w * (0.07 + 0.015*float64(i%3))
		drawTower(x, bw, h*bh, back, 150, true)
		x += bw + 3
	}

	drawTower(w*0.02, w*0.10, h*0.34, front, 230, true)
	drawTower(w*0.13, w*0.08, h*0.44, front, 235, true)
	drawTower(w*0.66, w*0.09, h*0.48, front, 240, true)
	drawTower(w*0.76, w*0.10, h*0.58, front, 245, true)
	drawTower(w*0.88, w*0.11, h*0.44, front, 240, true)
	spire(w*0.72, h, h*0.64, front)
	spire(w*0.93, h, h*0.56, front)

	// центральный объём с куполом
	cx := w * 0.56
	c.roundA(cx-w*0.09, h-h*0.38, w*0.18, h*0.38+8, 2, front, 240)
	c.circleA(cx, h-h*0.38, w*0.055, front, 245)
	c.polyFill([]pointF{pf(cx-w*0.03, h-h*0.38), pf(cx+w*0.03, h-h*0.38), pf(cx, h-h*0.48)}, front, 245)
	c.line(cx, h-h*0.48, cx, h-h*0.54, 1.4, front, 245)
	c.line(cx-3.2, h-h*0.525, cx+3.2, h-h*0.525, 1.3, front, 245)
	for wy := h - h*0.36; wy < h-10; wy += 7 {
		for wx := cx - w*0.07; wx < cx+w*0.07; wx += 6 {
			if int(wx+wy)%5 == 0 {
				continue
			}
			c.roundA(wx, wy, 1.8, 2.5, 0.4, win, 215)
		}
	}

	// затемнение слева и полосы шкалы, чтобы текст, столбики и подписи читались
	c.roundA(0, h*0.20, w*0.62, h*0.32, 0, 0x10081E, 78)
	c.roundA(0, h*0.48, w, h*0.22, 0, 0x0C0818, 188)
	// низ под карточкой очереди: окна не должны рябить по её кромке
	c.roundA(0, h*0.70, w, h*0.30, 0, 0x0A0616, 150)
}

// drawStormBolt — ветвистая молния вдоль правого края, вне шкалы и списка.
func drawStormBolt(c canvas, w, h float64) {
	cl := col(0xD8F6FF)
	// только правая кромка: погода, шкала и список остаются свободными
	x0 := w - 7
	main := [][2]float64{
		{w - 10, h * 0.02},
		{w - 4, h * 0.07},
		{x0 - 1, h * 0.13},
		{w - 3, h * 0.19},
		{x0 - 2, h * 0.26},
		{w - 3, h * 0.33},
		{x0 - 1, h * 0.40},
		{w - 4, h * 0.47},
		{x0, h * 0.53},
	}
	branch := [][2]float64{
		{x0 - 1, h * 0.26},
		{w - 2, h * 0.30},
		{x0, h * 0.34},
	}
	branch2 := [][2]float64{
		{w - 4, h * 0.16},
		{w - 2, h * 0.21},
		{x0, h * 0.24},
	}
	branch3 := [][2]float64{
		{x0, h * 0.40},
		{w - 2, h * 0.44},
		{x0, h * 0.48},
	}
	strokeBolt(c, main, cl)
	strokeBolt(c, branch, cl)
	strokeBolt(c, branch2, cl)
	strokeBolt(c, branch3, cl)
	c.glow(w-6, h*0.16, 16, 0x8ADCFF, 50)
	c.glow(w-5, h*0.04, 12, 0xD8F6FF, 40)
	c.glow(w-5, h*0.40, 12, 0x7AD4FF, 28)
}

func strokeBolt(c canvas, pts [][2]float64, cl col) {
	for i := 0; i < len(pts)-1; i++ {
		c.line(pts[i][0], pts[i][1], pts[i+1][0], pts[i+1][1], 9.0, cl, 62)
		c.line(pts[i][0], pts[i][1], pts[i+1][0], pts[i+1][1], 3.4, cl, 245)
		c.line(pts[i][0], pts[i][1], pts[i+1][0], pts[i+1][1], 1.35, 0xFFFFFF, 230)
	}
}

// panelAccent — цвет плашки статуса под фон панели.
func panelAccent(v view) col {
	if !v.hasData || v.off {
		return statusColor(v)
	}
	if activePanelStyle() == 3 {
		return 0xC084FF
	}
	return statusColor(v)
}
