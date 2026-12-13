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
	miniW = 244.0 // на 24 шире прежних 220: «Весь день» и точка питания не теснятся
	miniH = 58.0
)

var (
	miniHwnd uintptr
	miniL    *lwin
	miniHits []hit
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

// widgetRect — прямоугольник мини-виджета в экранных пикселях.
// Если виджет уже разложен — берём его текущее место (то, что на экране),
// иначе то же место, куда он встанет.
func widgetRect() (x, y, w, h int, ok bool) {
	if !miniOn() {
		return 0, 0, 0, 0, false
	}
	if miniL != nil && miniL.w > 0 && miniL.h > 0 {
		return miniL.x, miniL.y, miniL.w, miniL.h, true
	}
	return miniAnchor()
}

// anchorFromMini — левый верхний угол окна w×h, выросшего прямо из мини-виджета.
// Край, у которого стоит виджет, не сдвигается: над панелью задач совпадают нижние
// края и окно растёт вверх, у верхнего края экрана совпадают верхние и оно растёт
// вниз. Слева и справа так же. Зазора между окном и виджетом нет.
func anchorFromMini(w, h int) (int, int, bool) {
	ax, ay, aw, ah, ok := widgetRect()
	if !ok {
		return 0, 0, false
	}
	wa := workAreaAt(ax+aw/2, ay+ah/2)
	x, y := growFrom(ax, ay, aw, ah, w, h, wa)
	return x, y, true
}

// growFrom ставит окно w×h так, чтобы оно росло из прямоугольника виджета
// (ax, ay, aw, ah) внутри рабочей области wa. Сторона, где до края области
// меньше места, остаётся впритык к виджету; противоположная уезжает.
// Если окно не влезает целиком, его прижимает к рабочей области.
func growFrom(ax, ay, aw, ah, w, h int, wa RECT) (int, int) {
	var x int
	if ax-int(wa.Left) < int(wa.Right)-(ax+aw) {
		x = ax // ближе к левому краю — растём вправо, левые края совпадают
	} else {
		x = ax + aw - w // ближе к правому — растём влево, правые края совпадают
	}
	var y int
	if ay-int(wa.Top) > int(wa.Bottom)-(ay+ah) {
		y = ay + ah - h // ближе к низу (панель задач) — растём вверх
	} else {
		y = ay // ближе к верху — растём вниз
	}
	return clampToWork(x, y, w, h, wa)
}

// stickRight — у двух прямоугольников общий или более близкий правый край.
func stickRight(x1, w1, x2, w2 int) bool {
	return abs((x1+w1)-(x2+w2)) < abs(x1-x2)
}

// stickBottom — общий или более близкий нижний край.
func stickBottom(y1, h1, y2, h2 int) bool {
	return abs((y1+h1)-(y2+h2)) < abs(y1-y2)
}

// placeFromMini — координаты уведомления w×h рядом с виджетом, не поверх него:
// правый край по виджету, сразу под ним, а если снизу нет места — над ним.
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
	cx, cy := clampToWork(x, y, w, h, wa)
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
	miniMark := icZap
	if in.key == "red" {
		miniMark = icZapOff
	}
	c.mark(miniMark, cx-9, cy-9, 18, cWhite, uint8(ba))

	// текст: крупно — время, мелко — что будет
	big := in.big
	bs, bw := 16.0, fBold
	if !strings.ContainsAny(big, "0123456789") { // слова — не так грубо, как цифры
		bw = fSemibold
	}
	miniHits = nil
	chipW := 0.0
	label, cl, on := modulePill()
	dotC, dotOn := guardPowerDot()
	dotSlot := 0.0
	if dotOn {
		// только точка, без «От сети 100%»: подпись не заезжает на «Весь день»
		dotSlot = 26
		drawMiniPowerDot(c, W-16, 18, dotC)
		addHit(&miniHits, c, W-28, 6, 22, 24, "watch")
	}
	if on {
		chipW = textW(label, 10, fSemibold) + 20
		if chipW > 112 {
			chipW = 112
		}
		px := W - 8 - dotSlot - chipW
		c.roundA(px, 9, chipW, 18, 9, cl, 42)
		c.circle(px+9, 18, 3.2, cl)
		c.text(label, px+14, 9, chipW-18, 18, 10, fSemibold, cl, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	}
	textRoom := W - 64 - chipW - dotSlot
	if textRoom < 48 {
		textRoom = 48
	}
	if textW(big, bs, bw) > textRoom {
		bs = 13
	}
	c.marquee(big, 54, 8, textRoom, 24, bs, bw, sk.text, DT_SINGLELINE|DT_VCENTER)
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

// drawMiniPowerDot — маленькая светящаяся точка: зелёная от сети, янтарная от батареи.
func drawMiniPowerDot(c canvas, cx, cy float64, cl col) {
	g := 0.65 + 0.35*pulse(2.2)
	c.blob(cx, cy, 8.5, 8.5, cl, uint8(46+60*g))
	c.circleA(cx, cy, 5.2, cl, uint8(36+24*g))
	c.circle(cx, cy, 3.3, cl)
	c.circleA(cx, cy, 1.2, cWhite, 200)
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
