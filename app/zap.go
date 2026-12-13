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
)

const strikeDur = 650 * time.Millisecond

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

// lightning — светящаяся молния с ответвлением; k — яркость 0..1.
func (c canvas) lightning(x1, y1, x2, y2 float64, seed uint32, glow col, k float64) {
	if k <= 0 {
		return
	}
	main := zigzag(x1, y1, x2, y2, 9, 6, seed)
	c.polyline(main, 11, glow, uint8(55*k))
	c.polyline(main, 5, glow, uint8(170*k))
	c.polyline(main, 1.8, cWhite, uint8(255*k))
	// ответвление от середины
	m := main[3]
	bx, by := float64(m.X)/scale, float64(m.Y)/scale
	br := zigzag(bx, by, bx+(rnd(seed, 40)-0.3)*46, by+18+rnd(seed, 41)*22, 5, 3, seed+3)
	c.polyline(br, 2.4, glow, uint8(110*k))
	c.polyline(br, 1, cWhite, uint8(200*k))
}

// drawStrike — разряд от молнии в шапке вниз к статусу и вспышка панели.
func drawStrike(c canvas, W, H float64, glow col) {
	if strikeT0.IsZero() {
		return
	}
	age := fxNow().Sub(strikeT0)
	if age < 0 || age > strikeDur {
		return
	}
	p := float64(age) / float64(strikeDur)
	// два коротких импульса яркости, как у настоящего разряда
	k := math.Pow(1-p, 1.4) * (0.78 + 0.22*math.Cos(p*math.Pi*8))
	c.roundA(0, 0, W, H, 0, cWhite, uint8(26*k*k)) // лёгкая вспышка всей панели
	c.lightning(24, 40, 70+rnd(strikeSeed, 9)*60, 118, strikeSeed, glow, k)
	c.blob(24, 33, 26, 26, glow, uint8(200*k))
	c.blob(24, 33, 10, 10, cWhite, uint8(230*k))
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
