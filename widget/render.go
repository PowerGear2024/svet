package main

// Отрисовка виджета: 5 дизайнов шкалы × 5 компоновок, софт-рендер (GDI+).
// Плавная анимация + объём: градиенты, блики, мягкое свечение.
// Данные берём из слоя Свет (statusAt, Sched.Today.Q[очередь]).

import (
	"math"
	"time"
)

const (
	cBorder col = 0x2A3A4E
	cAmber  col = 0xF59E0B
	cText   col = 0xEAF2FF
	cMuted  col = 0x8AA0B8
	cTrack  col = 0x17222F
)

// Цвета темы (меняются в настройках) — заполняются applyTheme перед отрисовкой.
var (
	tOn  col = 0x34D399 // «свет есть» / шкала
	tOff col = 0xE11D48 // отключение
	tBg  col = 0x0E1521 // фон карточки
)

var (
	sched       *Sched  // текущее расписание (обновляется в фоне)
	pulse       float64 // 0..1 — плавная пульсация маркера «сейчас»
	notice      string  // всплывающее сообщение (проверка обновлений и т.п.)
	noticeUntil time.Time
)

func setNotice(s string) {
	notice = s
	noticeUntil = time.Now().Add(4 * time.Second)
	renderWindow()
}

type view struct {
	city, queue string
	hasData     bool
	off         bool
	hasUntil    bool
	until       time.Time
	untilClock  string
	untilDur    string
	now         float64 // минут от полуночи
	ivs         []Interval
	maybe       []Interval
	tomorrow    []Interval
}

func buildView(now time.Time) view {
	q := cfg.Queue
	v := view{city: cityLabel(cfg.City), queue: q,
		now: float64(now.Hour()*60+now.Minute()) + float64(now.Second())/60}
	st := statusAt(sched, q, now)
	v.off, v.hasUntil = st.Off, st.HasUntil
	if sched != nil && sched.Today != nil {
		v.hasData = sched.Today.Date == dayKey(now)
		v.ivs = sched.Today.Q[q]
		if sched.Today.Maybe != nil {
			v.maybe = sched.Today.Maybe[q]
		}
	}
	if sched != nil && sched.Tomorrow != nil {
		v.tomorrow = sched.Tomorrow.Q[q]
	}
	if v.hasUntil {
		v.until = st.Until
		v.untilClock = st.Until.Format("15:04")
		v.untilDur = durText(st.Until.Sub(now))
	}
	return v
}

func statusColor(v view) col {
	if !v.hasData {
		return cMuted
	}
	if v.off {
		return tOff
	}
	return tOn
}

func statusTitle(v view) string {
	if !v.hasData {
		return "Нет данных"
	}
	if v.off {
		return "Отключение"
	}
	return "Свет есть"
}

func subText(v view) string {
	if !v.hasData {
		return "Обновление…"
	}
	if v.off {
		if v.hasUntil {
			return "до " + v.untilClock + " · " + v.untilDur
		}
		return "идёт отключение"
	}
	if v.hasUntil {
		return "отключат в " + v.untilClock + " · через " + v.untilDur
	}
	return "сегодня без отключений"
}

// ---------- шкала ----------

func clMin(a int) int {
	if a < 0 {
		return 0
	}
	return a
}
func clMax(b int) int {
	if b > 1440 {
		return 1440
	}
	return b
}
func inIv(ivs []Interval, m int) bool {
	for _, iv := range ivs {
		if m >= iv.A && m < iv.B {
			return true
		}
	}
	return false
}

func drawScale(c canvas, x, y, w, h float64, v view) {
	switch cfg.Scale {
	case 2:
		scaleBars(c, x, y, w, h, v)
	case 3:
		scaleGlow(c, x, y, w, h, v)
	case 4:
		scaleDots(c, x, y, w, h, v)
	case 5:
		scaleGrid(c, x, y, w, h, v)
	default:
		scaleRibbon(c, x, y, w, h, v)
	}
	drawNow(c, x, y, w, h, v)
}

func drawNow(c canvas, x, y, w, h float64, v view) {
	if !v.hasData {
		return
	}
	nx := x + w*v.now/1440
	c.glow(nx, y+h/2, h*0.85+2.5*pulse, cText, uint8(70+90*pulse)) // плавное свечение
	c.line(nx, y-2, nx, y+h+2, 1.6, cText, 235)
	c.circleA(nx, y+h+5, 2.6+0.9*pulse, cText, 255)
}

func segGrad(c canvas, x, y, w, h float64, iv Interval, cl col) {
	x1 := x + w*float64(clMin(iv.A))/1440
	x2 := x + w*float64(clMax(iv.B))/1440
	if x2 > x1 {
		c.rectGrad(x1, y, x2-x1, h, lighten(cl, 0.18), darken(cl, 0.16), 255)
	}
}

func scaleRibbon(c canvas, x, y, w, h float64, v view) {
	if !v.hasData {
		c.roundGrad(x, y, w, h, h/2, lighten(cTrack, 0.06), darken(cTrack, 0.12), 255)
		return
	}
	c.roundGrad(x, y, w, h, h/2, lighten(tOn, 0.24), darken(tOn, 0.16), 255)
	for _, iv := range v.maybe {
		segGrad(c, x, y, w, h, iv, cAmber)
	}
	for _, iv := range v.ivs {
		segGrad(c, x, y, w, h, iv, tOff)
	}
	c.line(x+h/2, y+h*0.3, x+w-h/2, y+h*0.3, h*0.14, 0xFFFFFF, 40) // блик-сияние
}

func scaleBars(c canvas, x, y, w, h float64, v view) {
	cellW := w / 24
	for i := 0; i < 24; i++ {
		cx := x + float64(i)*cellW
		cl := tOn
		if !v.hasData {
			cl = cTrack
		} else if inIv(v.ivs, i*60+30) {
			cl = tOff
		} else if inIv(v.maybe, i*60+30) {
			cl = cAmber
		}
		c.roundGrad(cx+0.8, y, cellW-1.6, h, 2.4, lighten(cl, 0.22), darken(cl, 0.18), 255)
	}
}

func scaleGlow(c canvas, x, y, w, h float64, v view) {
	if v.hasData {
		for _, iv := range v.ivs {
			x1 := x + w*float64(clMin(iv.A))/1440
			x2 := x + w*float64(clMax(iv.B))/1440
			if x2 > x1 {
				c.roundA(x1-2.5, y-2.5, (x2-x1)+5, h+5, (h+5)/2, tOff, uint8(55+35*pulse))
			}
		}
	}
	scaleRibbon(c, x, y, w, h, v)
}

func scaleDots(c canvas, x, y, w, h float64, v view) {
	step := w / 48
	r := h / 2 * 0.74
	for i := 0; i < 48; i++ {
		cx := x + (float64(i)+0.5)*step
		cl := tOn
		if !v.hasData {
			cl = cTrack
		} else if inIv(v.ivs, i*30+15) {
			cl = tOff
		} else if inIv(v.maybe, i*30+15) {
			cl = cAmber
		}
		c.circleA(cx, y+h/2, r, cl, 255)
		c.circleA(cx-r*0.3, y+h/2-r*0.3, r*0.42, lighten(cl, 0.45), 130) // блик
	}
}

func scaleGrid(c canvas, x, y, w, h float64, v view) {
	c.roundGrad(x, y, w, h, 4, lighten(cTrack, 0.05), darken(cTrack, 0.14), 255)
	if v.hasData {
		for _, iv := range v.maybe {
			segRound(c, x, y, w, h, iv, cAmber)
		}
		for _, iv := range v.ivs {
			segRound(c, x, y, w, h, iv, tOff)
		}
	}
	for _, hh := range []int{6, 12, 18} {
		gx := x + w*float64(hh)/24
		c.line(gx, y+1, gx, y+h-1, 1, cBorder, 220)
	}
	c.borderA(x, y, w, h, 4, lighten(cBorder, 0.1), 255, 1)
}

func segRound(c canvas, x, y, w, h float64, iv Interval, cl col) {
	x1 := x + w*float64(clMin(iv.A))/1440
	x2 := x + w*float64(clMax(iv.B))/1440
	if x2 > x1 {
		c.roundGrad(x1, y+1, x2-x1, h-2, 3, lighten(cl, 0.18), darken(cl, 0.16), 255)
	}
}

func hourLabels(c canvas, x, y, w float64) {
	for _, hh := range []int{0, 6, 12, 18, 24} {
		lx := x + w*float64(hh)/24
		c.text(itoah(hh), lx-12, y, 24, 12, 8.5, fRegular, cMuted, DT_CENTER|DT_SINGLELINE)
	}
}
func itoah(h int) string {
	if h == 24 {
		return "24"
	}
	if h < 10 {
		return string(rune('0' + h))
	}
	return string(rune('0'+h/10)) + string(rune('0'+h%10))
}

// statusDot — объёмный индикатор (свечение + блик).
func statusDot(c canvas, cx, cy, r float64, cl col) {
	c.glow(cx, cy, r+2.5, cl, 90)
	c.circleA(cx, cy, r, cl, 255)
	c.circleA(cx-r*0.32, cy-r*0.32, r*0.42, lighten(cl, 0.5), 160)
}

func header(c canvas, x, y, w float64, v view) {
	statusDot(c, x+5, y+7, 4.6, statusColor(v))
	c.text(v.city, x+16, y, w-80, 16, 11.5, fSemibold, cText, DT_LEFT|DT_SINGLELINE)
	c.text("Очередь "+v.queue, x+w-150, y, 150, 16, 10.5, fMedium, cMuted, DT_RIGHT|DT_SINGLELINE)
}

// ---------- компоновки ----------

func layoutSize(n int) (float64, float64) {
	switch n {
	case 2:
		return 238, 108
	case 3:
		return 266, 122
	case 4:
		return 190, 68
	case 5:
		return 268, 124
	default:
		return 300, 154
	}
}

func drawWidget(c canvas) {
	applyTheme()
	now := time.Now()
	pulse = 0.5 + 0.5*math.Sin(float64(now.UnixNano())/1e9*math.Pi)
	v := buildView(now)
	w, h := layoutSize(cfg.Layout)

	// карточка с вертикальным градиентом + блик/тень = объём
	c.roundGrad(0, 0, w, h, cardRadius, lighten(tBg, 0.12), darken(tBg, 0.05), 255)
	c.line(cardRadius, 1.2, w-cardRadius, 1.2, 1, lighten(tBg, 0.35), 110)
	c.line(cardRadius, h-1.2, w-cardRadius, h-1.2, 1, darken(tBg, 0.4), 110)
	c.borderA(0.7, 0.7, w-1.4, h-1.4, cardRadius, lighten(cBorder, 0.08), 255, 1)

	switch cfg.Layout {
	case 2:
		layoutCompact(c, w, h, v)
	case 3:
		layoutMedium(c, w, h, v)
	case 4:
		layoutMini(c, w, h, v)
	case 5:
		layoutTiles(c, w, h, v)
	default:
		layoutFull(c, w, h, v)
	}
	drawNotice(c, w, h)
}

// 1 — Большой: шапка, крупный статус, подпись, шкала с подписями часов.
func layoutFull(c canvas, w, h float64, v view) {
	p := 16.0
	header(c, p, 14, w-2*p, v)
	c.text(statusTitle(v), p, 36, w-2*p, 26, 21, fBold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	c.text(subText(v), p, 66, w-2*p, 16, 11.5, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	drawScale(c, p, 98, w-2*p, 14, v)
	hourLabels(c, p, 120, w-2*p)
}

// 2 — Компактный: крупный отсчёт времени.
func layoutCompact(c canvas, w, h float64, v view) {
	p := 16.0
	statusDot(c, p+5, 20, 4.6, statusColor(v))
	c.text(v.city+" · "+v.queue, p+16, 13, w-2*p, 14, 10, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	big, sub := countdown(v)
	c.text(big, p, 30, w-2*p, 30, 23, fBold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	c.text(sub, p, 60, w-2*p, 14, 10.5, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	drawScale(c, p, 84, w-2*p, 8, v)
}

// 3 — Средний: статус слева + шкала.
func layoutMedium(c canvas, w, h float64, v view) {
	p := 16.0
	header(c, p, 14, w-2*p, v)
	c.text(statusTitle(v), p, 36, w-2*p, 20, 15.5, fSemibold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	c.text(subText(v), p, 56, w-2*p, 14, 10.5, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	drawScale(c, p, 82, w-2*p, 12, v)
}

// 4 — Минимал: точка + статус + время.
func layoutMini(c canvas, w, h float64, v view) {
	p := 14.0
	statusDot(c, p+5, h/2-6, 5, statusColor(v))
	c.text(statusTitle(v), p+18, 12, w-2*p, 20, 14, fSemibold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	s := v.queue
	if v.hasUntil {
		s = "до " + v.untilClock
	}
	c.text(s, p+18, 36, w-2*p, 14, 10, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
}

// 5 — Плитка: две плитки «Сейчас» и «Дальше» + тонкая шкала.
func layoutTiles(c canvas, w, h float64, v view) {
	p := 14.0
	tw := (w - 3*p) / 2
	c.roundGrad(p, 12, tw, 46, 10, lighten(cTrack, 0.05), darken(cTrack, 0.12), 255)
	c.roundGrad(2*p+tw, 12, tw, 46, 10, lighten(cTrack, 0.05), darken(cTrack, 0.12), 255)
	c.text("СЕЙЧАС", p+10, 20, tw-20, 12, 8.5, fSemibold, cMuted, DT_LEFT|DT_SINGLELINE)
	c.text(statusTitle(v), p+10, 34, tw-20, 18, 13, fBold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	nx, _ := nextTile(v)
	c.text("ДАЛЬШЕ", 2*p+tw+10, 20, tw-20, 12, 8.5, fSemibold, cMuted, DT_LEFT|DT_SINGLELINE)
	c.text(nx, 2*p+tw+10, 34, tw-20, 18, 13, fBold, cText, DT_LEFT|DT_SINGLELINE)
	drawScale(c, p, 72, w-2*p, 10, v)
}

func countdown(v view) (string, string) {
	if !v.hasData {
		return "Нет данных", "обновление…"
	}
	if !v.hasUntil {
		if v.off {
			return "Отключение", "идёт сейчас"
		}
		return "Свет есть", "сегодня без отключений"
	}
	if v.off {
		return v.untilDur, "включат в " + v.untilClock
	}
	return v.untilDur, "отключат в " + v.untilClock
}

func nextTile(v view) (string, string) {
	if !v.hasData || !v.hasUntil {
		return "—", ""
	}
	return v.untilClock, ""
}

func drawNotice(c canvas, w, h float64) {
	if notice == "" || time.Now().After(noticeUntil) {
		return
	}
	bw := c.measure(notice, 9.5, fMedium) + 22
	if bw > w-10 {
		bw = w - 10
	}
	bx := (w - bw) / 2
	by := h - 21
	c.roundA(bx, by, bw, 16, 8, darken(tBg, 0.35), 240)
	c.borderA(bx, by, bw, 16, 8, lighten(cBorder, 0.1), 210, 1)
	c.text(notice, bx, by+1, bw, 14, 9.5, fMedium, cText, DT_CENTER|DT_SINGLELINE)
}
