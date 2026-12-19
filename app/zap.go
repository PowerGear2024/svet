package main

// Эффекты в духе значка-молнии: разряд при открытии окна и смене статуса,
// искры у молнии в шапке, ток по полоске, ударная волна у отметки конца,
// мерцание «гаснущей» молнии, когда света нет.
// Если в Windows выключены анимации (Параметры → Специальные возможности → Эффекты
// анимации), остаются только спокойные переходы.

import (
	"math"
	"time"
	"unsafe"
)

var (
	pGdipDrawLines       = gdiplus.NewProc("GdipDrawLines")
	pGdipSetPenLineJoin  = gdiplus.NewProc("GdipSetPenLineJoin")
	motionOn             = true
	strikeT0, alertZapT0 time.Time
	strikeSeed           uint32 = 7
	strikeVariant        int           // какой из стилей разряда сейчас играет (0..strikeKinds-1)
)

const (
	strikeDur   = 650 * time.Millisecond
	strikeKinds = 8 // классический + 7 новых
)

// au — яркость 0..255 с защитой от переполнения (uint8(260) иначе «оборачивается» в 4).
func au(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}

// refreshMotion читает настройку Windows «Эффекты анимации».
func refreshMotion() {
	var on int32 = 1
	if call(pSystemParametersInfo, 0x1042 /*SPI_GETCLIENTAREAANIMATION*/, 0, uintptr(unsafe.Pointer(&on)), 0) != 0 {
		motionOn = on != 0
	}
}

// fxNow — время для эффектов (в снимках — подменённое, чтобы кадр был воспроизводим).
func fxNow() time.Time {
	if !snapNow.IsZero() {
		return snapFx
	}
	return time.Now()
}

var snapFx time.Time

// triggerStrike — разряд молнии по окошку (открытие, смена статуса).
func triggerStrike() {
	if !motionOn {
		return
	}
	strikeT0 = time.Now()
	strikeSeed = strikeSeed*1664525 + 1013904223
	strikeVariant = (strikeVariant + 1) % strikeKinds // каждый разряд — следующий стиль
	startAnim()
}

// rnd — детерминированный «случайный» 0..1 по зерну.
func rnd(seed uint32, i int) float64 {
	x := seed ^ uint32(i)*0x9E3779B9
	x ^= x >> 16
	x *= 0x7feb352d
	x ^= x >> 15
	x *= 0x846ca68b
	x ^= x >> 16
	return float64(x%10000) / 10000
}

// zigzag — ломаная молнии от (x1,y1) к (x2,y2): n изломов с размахом amp.
func zigzag(x1, y1, x2, y2, amp float64, n int, seed uint32) []pointF {
	dx, dy := x2-x1, y2-y1
	l := math.Hypot(dx, dy)
	if l == 0 {
		l = 1
	}
	nx, ny := -dy/l, dx/l
	pts := make([]pointF, 0, n+2)
	for i := 0; i <= n+1; i++ {
		t := float64(i) / float64(n+1)
		off := 0.0
		if i > 0 && i <= n {
			off = (rnd(seed, i)*2 - 1) * amp * math.Sin(math.Pi*t)
		}
		pts = append(pts, pointF{float32(px(x1 + dx*t + nx*off)), float32(px(y1 + dy*t + ny*off))})
	}
	return pts
}

// polyline рисует ломаную с круглыми концами и стыками.
func (c canvas) polyline(pts []pointF, width float64, cl col, a uint8) {
	if len(pts) < 2 || a == 0 {
		return
	}
	var pen uintptr
	call(pGdipCreatePen1, cl.argb(a), f32(px(width)), 2, uintptr(unsafe.Pointer(&pen)))
	call(pGdipSetPenStartCap, pen, 2)
	call(pGdipSetPenEndCap, pen, 2)
	call(pGdipSetPenLineJoin, pen, 2)
	call(pGdipDrawLines, c.g, pen, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	call(pGdipDeletePen, pen)
}

// polylineGlow рисует молнию одним пером за три прохода (широкое свечение → средний
// слой → яркое ядро), меняя толщину и цвет вместо создания нового пера на каждый слой.
// Проход со слоя с нулевой прозрачностью пропускается. a1==0 даёт двухслойную молнию.
func (c canvas) polylineGlow(pts []pointF, w0, w1, w2 float64, glow col, a0, a1, a2 uint8) {
	if len(pts) < 2 {
		return
	}
	var pen uintptr
	call(pGdipCreatePen1, glow.argb(a0), f32(px(w0)), 2, uintptr(unsafe.Pointer(&pen)))
	call(pGdipSetPenStartCap, pen, 2)
	call(pGdipSetPenEndCap, pen, 2)
	call(pGdipSetPenLineJoin, pen, 2)
	pp, n := uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts))
	if a0 > 0 {
		call(pGdipDrawLines, c.g, pen, pp, n)
	}
	if a1 > 0 {
		call(pGdipSetPenWidth, pen, f32(px(w1)))
		call(pGdipSetPenColor, pen, glow.argb(a1))
		call(pGdipDrawLines, c.g, pen, pp, n)
	}
	if a2 > 0 {
		call(pGdipSetPenWidth, pen, f32(px(w2)))
		call(pGdipSetPenColor, pen, cWhite.argb(a2))
		call(pGdipDrawLines, c.g, pen, pp, n)
	}
	call(pGdipDeletePen, pen)
}

// lightning — светящаяся молния с ответвлением; k — яркость 0..1.
func (c canvas) lightning(x1, y1, x2, y2 float64, seed uint32, glow col, k float64) {
	if k <= 0 {
		return
	}
	main := zigzag(x1, y1, x2, y2, 9, 6, seed)
	c.polylineGlow(main, 11, 5, 1.8, glow, au(55*k), au(170*k), au(255*k))
	// ответвление от середины
	m := main[len(main)/2]
	bx, by := float64(m.X)/scale, float64(m.Y)/scale
	br := zigzag(bx, by, bx+(rnd(seed, 40)-0.3)*46, by+18+rnd(seed, 41)*22, 5, 3, seed+3)
	c.polylineGlow(br, 2.4, 2.4, 1, glow, au(110*k), 0, au(200*k))
}

// drawStrike — разряд от молнии в шапке. Каждый вызов triggerStrike выбирает один из
// восьми стилей (strikeVariant); drawStrike вычисляет прогресс p и зовёт нужный стиль.
func drawStrike(c canvas, W, H float64, glow col) {
	if strikeT0.IsZero() {
		return
	}
	age := fxNow().Sub(strikeT0)
	if age < 0 || age > strikeDur {
		return
	}
	p := float64(age) / float64(strikeDur)
	strikeFX[strikeVariant%strikeKinds](c, W, H, glow, p, strikeSeed)
}

// panelFlash — лёгкая общая вспышка панели.
func panelFlash(c canvas, W, H float64, a float64) {
	if a >= 1 {
		c.roundA(0, 0, W, H, 0, cWhite, au(a))
	}
}

// headCore — свечение самой молнии в шапке (ядро разряда) с яркостью k.
func headCore(c canvas, glow col, k float64) {
	if k <= 0 {
		return
	}
	c.blob(24, 33, 26, 26, glow, au(200*k))
	c.blob(24, 33, 10, 10, cWhite, au(230*k))
}

// strikeFX — таблица стилей разряда. Индекс = strikeVariant.
var strikeFX = [strikeKinds]func(c canvas, W, H float64, glow col, p float64, seed uint32){
	fxClassic, fxDoubleFork, fxBranchTree, fxBallLightning,
	fxChain, fxCoil, fxSheet, fxBurst,
}

// 0 — классический разряд: один зигзаг с ответвлением, два импульса яркости.
func fxClassic(c canvas, W, H float64, glow col, p float64, seed uint32) {
	k := math.Pow(1-p, 1.4) * (0.78 + 0.22*math.Cos(p*math.Pi*8))
	panelFlash(c, W, H, 26*k*k)
	c.lightning(24, 40, 70+rnd(seed, 9)*60, 118, seed, glow, k)
	headCore(c, glow, k)
}

// 1 — двойная вилка: две молнии расходятся вниз из шапки.
func fxDoubleFork(c canvas, W, H float64, glow col, p float64, seed uint32) {
	k := math.Pow(1-p, 1.5) * (0.8 + 0.2*math.Cos(p*math.Pi*10))
	panelFlash(c, W, H, 30*k*k)
	c.lightning(24, 40, 44+rnd(seed, 1)*18, 120, seed, glow, k)
	c.lightning(24, 40, 94+rnd(seed, 2)*34, 110, seed+5, glow, k*0.9)
	headCore(c, glow, k)
}

// 2 — ветвистое дерево: главный ствол и несколько ветвей, вырастающих по ходу.
func fxBranchTree(c canvas, W, H float64, glow col, p float64, seed uint32) {
	k := math.Pow(1-p, 1.3)
	panelFlash(c, W, H, 24*k*k)
	main := zigzag(24, 40, 72+rnd(seed, 9)*40, 124, 10, 7, seed)
	c.polylineGlow(main, 11, 5, 1.8, glow, au(55*k), au(170*k), au(255*k))
	gp := ease(math.Min(1, p*2.2)) // ветви «вырастают» в начале
	for i := 0; i < 3; i++ {
		j := 2 + i*2
		if j >= len(main) {
			break
		}
		m := main[j]
		bx, by := float64(m.X)/scale, float64(m.Y)/scale
		side := 1.0
		if i%2 == 0 {
			side = -1
		}
		l := (16 + 16*rnd(seed, i+30)) * gp
		br := zigzag(bx, by, bx+side*l, by+10+rnd(seed, i+40)*16, 4, 2, seed+uint32(i)+7)
		c.polylineGlow(br, 2.2, 2.2, 0.9, glow, au(110*k), 0, au(200*k))
	}
	headCore(c, glow, k)
}

// 3 — шаровая молния: светящийся шар скользит вниз, вокруг — потрескивания.
func fxBallLightning(c canvas, W, H float64, glow col, p float64, seed uint32) {
	k := math.Sin(math.Pi * math.Min(1, p*1.05))
	panelFlash(c, W, H, 20*k*k)
	// бледный след-зигзаг, по которому идёт шар
	trail := zigzag(24, 40, 80, 120, 6, 5, seed)
	c.polyline(trail, 3, glow, au(44*k))
	// позиция шара по прямой сверху вниз
	t := ease(p)
	bx, by := 24+(80-24)*t, 40+(120-40)*t
	c.blob(bx, by, 9+5*k, 9+5*k, glow, au(220*k))
	c.blob(bx, by, 3.5, 3.5, cWhite, au(240*k))
	// короткие дуги вокруг шара
	sd := seed ^ uint32(p*40)*2654435761
	for i := 0; i < 3; i++ {
		ang := rnd(sd, i) * 2 * math.Pi
		l := 8 + 7*rnd(sd, i+5)
		arc := zigzag(bx, by, bx+l*math.Cos(ang), by+l*math.Sin(ang), 2.2, 2, sd+uint32(i))
		c.polylineGlow(arc, 1.8, 1.8, 0.7, mix(glow, cWhite, 0.4), au(150*k), 0, au(210*k))
	}
	headCore(c, glow, k*0.7)
}

// 4 — цепная молния: разряд перескакивает по узлам, они вспыхивают по очереди.
func fxChain(c canvas, W, H float64, glow col, p float64, seed uint32) {
	k := math.Pow(1-p, 1.2)
	panelFlash(c, W, H, 24*k*k)
	nodes := [][2]float64{{24, 40}, {46, 66}, {38, 92}, {64, 114}}
	adv := ease(math.Min(1, p*1.4))
	for i := 0; i < len(nodes)-1; i++ {
		if adv < float64(i)/float64(len(nodes)-1) {
			break // этот участок ещё не «добежал»
		}
		a, b := nodes[i], nodes[i+1]
		seg := zigzag(a[0], a[1], b[0], b[1], 5, 3, seed+uint32(i)*13)
		c.polylineGlow(seg, 6, 2, 0.9, glow, au(90*k), au(180*k), au(240*k))
		c.circleA(b[0], b[1], 2.4, glow, au(170*k))
		c.circleA(b[0], b[1], 1.1, cWhite, au(230*k))
	}
	headCore(c, glow, k)
}

// 5 — спираль (катушка Тесла): закрученный разряд вокруг молнии плюс ствол вниз.
func fxCoil(c canvas, W, H float64, glow col, p float64, seed uint32) {
	k := math.Pow(1-p, 1.3) * (0.8 + 0.2*math.Cos(p*math.Pi*12))
	panelFlash(c, W, H, 22*k*k)
	c.lightning(24, 40, 52, 118, seed, glow, k*0.8)
	// спираль из точек вокруг (24,33), раскручивается с p
	rot := p * math.Pi * 3
	const steps = 26
	pts := make([]pointF, 0, steps+1)
	for i := 0; i <= steps; i++ {
		a := float64(i) / steps * (2.4 * 2 * math.Pi)
		r := 5 + a*1.7
		x := 24 + r*math.Cos(a+rot)
		y := 33 + r*math.Sin(a+rot)*0.8
		pts = append(pts, pointF{float32(px(x)), float32(px(y))})
	}
	c.polylineGlow(pts, 2.4, 2.4, 1, glow, au(150*k), 0, au(210*k))
	headCore(c, glow, k)
}

// 6 — зарница (грозовая вспышка): яркая вспышка всей панели и тонкие молнии по ширине.
func fxSheet(c canvas, W, H float64, glow col, p float64, seed uint32) {
	k := math.Pow(1-p, 2.2)
	flick := 0.6 + 0.4*math.Cos(p*math.Pi*14)
	panelFlash(c, W, H, 72*k*flick)
	n := 4
	for i := 0; i < n; i++ {
		x := 30 + float64(i)/float64(n-1)*(W-60) + (rnd(seed, i)-0.5)*18
		b := zigzag(x, 8, x+(rnd(seed, i+9)-0.5)*22, 54+rnd(seed, i+18)*44, 5, 4, seed+uint32(i)*17)
		c.polylineGlow(b, 2, 2, 0.8, glow, au(70*k), 0, au(120*k))
	}
	c.lightning(24, 40, 74, 118, seed, glow, k)
	headCore(c, glow, k)
}

// 7 — электро-всплеск: лучи-искры во все стороны из шапки и короткий ствол вниз.
func fxBurst(c canvas, W, H float64, glow col, p float64, seed uint32) {
	k := math.Pow(1-p, 1.5)
	panelFlash(c, W, H, 26*k*k)
	e := ease(p)
	for i := 0; i < 8; i++ {
		ang := float64(i)/8*2*math.Pi + rnd(seed, i)*0.6
		r1 := 10 + (14+20*e)*(0.6+0.6*rnd(seed, i+8))
		x0, y0 := 24+6*math.Cos(ang), 33+6*math.Sin(ang)
		x1, y1 := 24+r1*math.Cos(ang), 33+r1*math.Sin(ang)*0.95
		ray := zigzag(x0, y0, x1, y1, 2, 2, seed+uint32(i)+3)
		c.polylineGlow(ray, 2, 2, 0.8, mix(glow, cWhite, 0.4), au(200*k*(1-0.5*e)), 0, au(230*k*(1-e)))
		c.circleA(x1, y1, 1.2, cWhite, au(200*k*(1-e)))
	}
	c.lightning(24, 40, 70, 116, seed, glow, k*0.8)
	headCore(c, glow, k)
}

// boltSparks — искры вокруг молнии в шапке: короткий «щелчок» каждые few секунд.
func boltSparks(c canvas, cx, cy float64, glow col, every float64) float64 {
	if !motionOn {
		return 0
	}
	t := animSec()
	ph := math.Mod(t, every)
	const dur = 0.5
	if ph > dur {
		return 0
	}
	f := ph / dur
	z := math.Sin(math.Pi * f)
	seed := uint32(t/every) * 2654435761
	for i := 0; i < 5; i++ {
		ang := rnd(seed, i) * 2 * math.Pi
		r0 := 7 + 3*rnd(seed, i+10)
		r1 := r0 + 4 + 14*f*(0.6+0.6*rnd(seed, i+20))
		a := uint8(230 * (1 - f))
		x0, y0 := cx+r0*math.Cos(ang), cy+r0*math.Sin(ang)
		x1, y1 := cx+r1*math.Cos(ang), cy+r1*math.Sin(ang)
		c.polyline(zigzag(x0, y0, x1, y1, 1.6, 1, seed+uint32(i)), 1.2, mix(glow, cWhite, 0.5), a)
		c.circleA(x1, y1, 1.1, cWhite, a)
	}
	return z
}

// flicker — неровное мерцание «гаснущей» лампы, 0..1 (1 — полная яркость).
func flicker() float64 {
	if !motionOn {
		return 1
	}
	t := animSec()
	n := 0.5 + 0.25*math.Sin(t*13.1) + 0.25*math.Sin(t*7.3+1.7)
	if math.Mod(t, 3.7) < 0.12 { // редкий провал
		return 0.25
	}
	return 0.55 + 0.45*n
}

// currentFlow — бегущие сгустки тока по заполненной части полоски.
func currentFlow(c canvas, x, y, w, h float64, cl col) {
	if !motionOn || w < 24 {
		return
	}
	t := animSec()
	for k := 0; k < 2; k++ {
		f := math.Mod(t*0.45+float64(k)*0.5, 1)
		cx := x + 6 + (w-12)*f
		a := uint8(170 * math.Sin(math.Pi*f))
		c.blob(cx, y+h/2, 16, h*0.7, cl, a)
		c.blob(cx, y+h/2, 6, h*0.35, cWhite, a)
	}
}

// crackle — потрескивающие дуги у кометы на полоске.
func crackle(c canvas, cx, cy float64, cl col) {
	if !motionOn {
		return
	}
	seed := uint32(animSec()*11) * 747796405
	for i := 0; i < 2; i++ {
		ang := -math.Pi/2 + (rnd(seed, i)*2-1)*1.2 + float64(i)*math.Pi
		l := 9 + 7*rnd(seed, i+5)
		pts := zigzag(cx, cy, cx+l*math.Cos(ang), cy+l*math.Sin(ang), 2.5, 2, seed+uint32(i))
		c.polyline(pts, 2.2, cl, 90)
		c.polyline(pts, 0.9, cWhite, 210)
	}
}

// shockwave — расходящееся кольцо от отметки (раз в period секунд).
func shockwave(c canvas, cx, cy, r0 float64, cl col, period float64) {
	if !motionOn {
		return
	}
	f := math.Mod(animSec(), period) / 1.1
	if f > 1 {
		return
	}
	r := r0 + 14*ease(f)
	c.borderA(cx-r, cy-r, 2*r, 2*r, r, cl, uint8(150*(1-f)), 1.6)
}

// ---------- переключатели и вкладки ----------

var (
	togT   = map[string]time.Time{} // когда щёлкнули переключатель
	tabT0  time.Time
	tabOld int
)

// switchTab меняет вкладку с плавным переездом подчёркивания.
func switchTab(t int) {
	if t == tab {
		return
	}
	tabOld, tab, tabT0 = tab, t, time.Now()
}

// animP — прогресс 0..1 короткой анимации, начатой в t0.
func animP(t0 time.Time, d time.Duration) float64 {
	if t0.IsZero() {
		return 1
	}
	return ease(math.Min(1, float64(fxNow().Sub(t0))/float64(d)))
}

// boltSparksAt — короткий веер искр из точки; p — прогресс 0..1.
func boltSparksAt(c canvas, cx, cy float64, cl col, p float64) {
	for i := 0; i < 6; i++ {
		ang := float64(i)/6*2*math.Pi + 0.4
		r0, r1 := 9+8*p, 12+16*p
		a := uint8(220 * (1 - p))
		c.polyline(zigzag(cx+r0*math.Cos(ang), cy+r0*math.Sin(ang), cx+r1*math.Cos(ang), cy+r1*math.Sin(ang), 1.2, 1, uint32(i)+99),
			1.2, mix(cl, cWhite, 0.5), a)
	}
}

// marquee — бегущая строка: если текст не влезает, он плавно уезжает влево по кругу
// с паузой в начале; если влезает или анимации выключены — обычный текст с «…».
func (c canvas) marquee(s string, x, y, w, h, size float64, f int, color col, flags uintptr) {
	tw := textW(s, size, f)
	if tw <= w || !motionOn {
		c.text(s, x, y, w, h, size, f, color, flags|DT_END_ELLIPSIS)
		return
	}
	const gap, pause = 48.0, 1.6
	speed := marqueeSpeed() / scale // логических единиц в секунду
	loop := tw + gap
	hz := float64(refreshHz())
	t := math.Mod(math.Round(animSec()*hz)/hz, pause+loop/speed) // время, выровненное по кадрам монитора
	off := math.Floor(math.Max(0, t-pause)*speed*scale) / scale  // целые экранные пиксели
	restore := c.clipIn(x, y, w, h)
	c.text(s, x-off, y, tw+4, h, size, f, color, DT_SINGLELINE|DT_VCENTER)
	c.text(s, x-off+loop, y, tw+4, h, size, f, color, DT_SINGLELINE|DT_VCENTER)
	restore()
}
