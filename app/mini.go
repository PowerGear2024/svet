package main

// Мини-виджет: маленькая плашка поверх окон с главным — сколько осталось.
// Тянется мышкой куда угодно (с прилипанием к краям), клик — открыть окошко,
// правый клик — меню значка.

import (
	"math"
	"strings"
	"time"
)

const (
	miniW = 220.0
	miniH = 58.0
)

var (
	miniHwnd uintptr
	miniL    *lwin
)

func newMini() {
	miniL = &lwin{
		hwnd: miniHwnd, draw: drawMini,
		size: func() (float64, float64) { return miniW, miniH },
		place: func(w, h int) (int, int) {
			mu.Lock()
			pos, x, y := cfg.MiniPos, cfg.MiniX, cfg.MiniY
			mu.Unlock()
			if pos {
				return clampToScreen(x, y, w, h)
			}
			wa := workArea()
			return int(wa.Right) - w - S(12), int(wa.Top) + S(12) // по умолчанию — вверху справа
		},
		radius: func() float64 { return 18 },
		noise:  func() bool { return true },
	}
}

// miniAnchor — экранный прямоугольник мини-виджета (где он сейчас или будет),
// чтобы окно и уведомления появлялись от него. ok=false, если виджет выключен.
func miniAnchor() (x, y, w, h int, ok bool) {
	if !miniOn() {
		return 0, 0, 0, 0, false
	}
	w, h = S(miniW), S(miniH)
	mu.Lock()
	pos, mx, my := cfg.MiniPos, cfg.MiniX, cfg.MiniY
	mu.Unlock()
	if pos {
		x, y = clampToScreen(mx, my, w, h)
	} else {
		wa := workArea()
		x, y = int(wa.Right)-w-S(12), int(wa.Top)+S(12) // по умолчанию — вверху справа
	}
	return x, y, w, h, true
}

// placeFromMini — координаты окна w×h так, чтобы оно «росло» от виджета:
// правый край по виджету, снизу от него, а если места нет — сверху.
func placeFromMini(w, h int) (int, int, bool) {
	ax, ay, aw, ah, ok := miniAnchor()
	if !ok {
		return 0, 0, false
	}
	wa := workAreaAt(ax+aw/2, ay+ah/2)
	x := ax + aw - w // выровнять по правому краю виджета
	y := ay + ah + S(10)
	if y+h > int(wa.Bottom)-S(4) {
		y = ay - h - S(10) // снизу не помещается — ставим сверху
	}
	cx, cy := clampToScreen(x, y, w, h)
	return cx, cy, true
}

// setMini показывает или прячет мини-виджет и запоминает выбор.
func setMini(on bool) {
	mu.Lock()
	cfg.Mini = on
	saveJSON("config.json", cfg)
	mu.Unlock()
	if on {
		miniPeek = time.Now().Add(1500 * time.Millisecond) // показать, где он, даже под окном
		miniL.show()
	} else {
		miniL.hide()
	}
}

func miniOn() bool {
	mu.Lock()
	defer mu.Unlock()
	return cfg.Mini
}

func drawMini(c canvas) {
	W, H := miniW, miniH
	now := clock()
	in := todayView(statusInfo(now), now) // до завтрашнего отключения не считаем
	P := auroraPal()
	sk := auroraSkin()
	t := animSec()

	// фон: то же сияние цвета статуса, только компактнее
	c.fill(0, 0, W, H, 0x070A12)
	c.blob(30+10*math.Sin(t*0.5), H/2, 70, 46, P[0], 170)
	c.blob(W-40+12*math.Cos(t*0.4), H/2+6*math.Sin(t*0.6), 80, 40, P[1], 120)
	bg := col(0x070A12)
	c.gradRound(0, 0, W, H, 0, 0, 0, W, 0, gstop{0, bg, 40}, gstop{0.45, bg, 150}, gstop{1, bg, 205})
	c.borderA(0.5, 0.5, W-1, H-1, 18, cWhite, 34, 1)

	// молния в кружке — живёт так же, как в шапке окна
	sc := fxMix(func(k string) col { return auroraKeyPal(k)[2] })
	cx, cy := 29.0, H/2
	ba, z := 255.0, 0.0
	switch in.key {
	case "green":
		z = boltSparks(c, cx, cy, sc, 4.5)
	case "amber":
		z = boltSparks(c, cx, cy, sc, 2.2)
	case "red":
		ba = 255 * flicker()
	}
	c.circleA(cx, cy, 17, cWhite, 20)
	c.borderA(cx-17, cy-17, 34, 34, 17, sc, uint8(90+80*fxGlow()), 1.2)
	c.blob(cx, cy, 14+6*z, 14+6*z, sc, uint8(math.Min(255, 90+120*fxGlow()+100*z)))
	c.bolt(cx-8, cy-8.5, 16, cWhite, uint8(ba))

	// текст: крупно — время, мелко — что будет
	big := in.big
	bs, bw := 16.0, fBold
	if !strings.ContainsAny(big, "0123456789") { // слова — не так грубо, как цифры
		bw = fSemibold
	}
	if textW(big, bs, bw) > W-64 {
		bs = 13
	}
	c.marquee(big, 54, 8, W-64, 24, bs, bw, sk.text, DT_SINGLELINE|DT_VCENTER)
	cap := in.caption
	switch {
	case in.off && !in.until.IsZero():
		cap = tr("включат ") + atT(in.until, now)
	case in.off: // не по графику (по ноутбуку): когда включат — неизвестно
		cap = in.caption
	case in.hasUntil:
		cap = tr("отключат ") + atT(in.until, now)
	}
	if multiPlaces() {
		cap = placeName() + " · " + cap
	}
	c.marquee(cap, 54, 30, W-64, 18, 10.5, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)

	// тонкая полоска: сколько прошло до следующего события
	if in.hasUntil && in.until.After(in.since) {
		f := math.Max(0.02, math.Min(1, float64(now.Sub(in.since))/float64(in.until.Sub(in.since))))
		x0, w := 54.0, W-70
		c.roundA(x0, H-8, w, 3, 1.5, cWhite, 26)
		c.gradRound(x0, H-8, w*f, 3, 1.5, x0, 0, x0+w*f, 0, gstop{0, P[1], 60}, gstop{1, P[0], 255})
		currentFlow(c, x0, H-9, w*f, 5, P[2])
	}
	drawLift(c, miniL, W, H, 18)
}

// miniYield — пока главное окно открыто поверх мини-виджета, виджет плавно прячется
// (оба окна «поверх всех», и Windows меняла бы их местами — виджет мигал бы),
// а когда окно закрыли — возвращается.
var miniPeek time.Time

func miniYield() {
	if miniL == nil || dragL == miniL || !miniOn() || morph.docked {
		return // виджет сейчас «стал» окошком — его покажет обратное превращение
	}
	cover := time.Now().After(miniPeek) && popL.shown && popL.vis &&
		popL.x < miniL.x+miniL.w && miniL.x < popL.x+popL.w &&
		popL.y < miniL.y+miniL.h && miniL.y < popL.y+popL.h
	switch {
	case cover && miniL.shown:
		miniL.hide()
	case !cover && !miniL.shown:
		miniL.show()
	}
}
