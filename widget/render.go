package main

// Отрисовка виджета: 5 дизайнов шкалы × 5 компоновок, софт-рендер (GDI+).
// Объём HD: градиенты, блики, мягкое свечение. Прошедшие часы на шкале темнее.

import (
	"math"
	"sort"
	"strings"
	"sync"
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
	snapNow     time.Time
	noticeMu    sync.Mutex
)

func clock() time.Time {
	if !snapNow.IsZero() {
		return snapNow
	}
	return time.Now()
}

func setNotice(s string) {
	noticeMu.Lock()
	notice = s
	noticeUntil = time.Now().Add(4 * time.Second)
	noticeMu.Unlock()
}

func currentNotice() (string, time.Time) {
	noticeMu.Lock()
	s, until := notice, noticeUntil
	noticeMu.Unlock()
	return s, until
}

func cfgCopy() wconfig {
	mu.Lock()
	c := cfg
	mu.Unlock()
	return c
}

func paintSignature(now time.Time) uint64 {
	c := cfgCopy()
	s := currentSched()
	n, until := currentNotice()
	h := uint64(now.Unix())
	h = h*16777619 ^ uint64(c.Layout) ^ uint64(c.Scale)<<8 ^ uint64(c.Theme)<<16 ^ uint64(c.Opacity)<<24
	for i := 0; i < len(c.City); i++ {
		h = h*16777619 ^ uint64(c.City[i])
	}
	for i := 0; i < len(c.Queue); i++ {
		h = h*16777619 ^ uint64(c.Queue[i])
	}
	if s != nil {
		h ^= uint64(s.Updated.UnixNano())
		if s.Today != nil {
			h ^= uint64(len(s.Today.Q[c.Queue])) << 3
		}
	}
	if n != "" && now.Before(until) {
		for i := 0; i < len(n); i++ {
			h = h*16777619 ^ uint64(n[i])
		}
	}
	pulseQ := uint64(4 + 4*math.Sin(float64(now.UnixNano())/1e9*math.Pi))
	// тик анимации: мелкий квант (4 мс), чтобы кадр отличался даже при 144 к/с —
	// тогда перерисовка идёт каждый кадр, плавно и без рывков.
	anim := uint64(now.UnixNano() / 4000000)
	return h ^ pulseQ<<40 ^ anim<<44
}

func frameChanged(now time.Time) bool {
	return paintSignature(now) != paintSig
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
	ivs   []Interval
	maybe []Interval
}

func currentSched() *Sched {
	mu.Lock()
	s := sched
	mu.Unlock()
	return s
}

func buildView(now time.Time) view {
	c := cfgCopy()
	q := c.Queue
	v := view{city: cityLabel(c.City), queue: q,
		now: float64(now.Hour()*60+now.Minute()) + float64(now.Second())/60}
	sched := currentSched()
	st := statusAt(sched, q, now)
	v.off, v.hasUntil = st.Off, st.HasUntil
	if sched != nil && sched.Today != nil {
		v.hasData = sched.Today.Date == dayKey(now)
		v.ivs = sched.Today.Q[q]
		if sched.Today.Maybe != nil {
			v.maybe = sched.Today.Maybe[q]
		}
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

func fadePast(cl col) col {
	return darken(mix(cl, tBg, 0.50), 0.10)
}

func hourPast(v view, hour int) bool {
	return v.hasData && float64((hour+1)*60) <= v.now
}

func slotPast(v view, slot int) bool {
	return v.hasData && float64((slot+1)*30) <= v.now
}

func hourColor(v view, hour int) col {
	if !v.hasData {
		return cTrack
	}
	cl := tOn
	mid := hour*60 + 30
	if inIv(v.ivs, mid) {
		cl = tOff
	} else if inIv(v.maybe, mid) {
		cl = cAmber
	}
	if hourPast(v, hour) {
		return fadePast(cl)
	}
	return cl
}

func drawScale(c canvas, x, y, w, h float64, v view) {
	switch cfgCopy().Scale {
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
	c.glow(nx, y+h/2, h*0.72+2.2*pulse, cText, uint8(55+70*pulse))
	c.line(nx, y-1.5, nx, y+h+1.5, 1.7, cText, 240)
	c.circleA(nx, y+h+4.6, 2.4+0.8*pulse, cText, 255)
	c.circleA(nx-0.6, y+h+4.0, 1.0, 0xFFFFFF, 180)
}

func dimPastRibbon(c canvas, x, y, w, h float64, v view) {
	if !v.hasData || v.now <= 0 {
		return
	}
	pw := w * v.now / 1440
	if pw < 1 {
		return
	}
	c.clip(x, y-1, pw, h+2)
	c.roundA(x, y, w, h, h/2, tBg, 118)
	c.roundA(x, y, w, h, h/2, 0x000000, 36)
	c.unclip()
}

func segGrad(c canvas, x, y, w, h float64, iv Interval, cl col) {
	x1 := x + w*float64(clMin(iv.A))/1440
	x2 := x + w*float64(clMax(iv.B))/1440
	if x2 > x1 {
		c.rectGrad(x1, y, x2-x1, h, lighten(cl, 0.22), darken(cl, 0.20), 255)
	}
}

func scaleRibbon(c canvas, x, y, w, h float64, v view) {
	if !v.hasData {
		c.roundGrad(x, y, w, h, h/2, lighten(cTrack, 0.08), darken(cTrack, 0.16), 255)
		c.borderA(x+0.4, y+0.4, w-0.8, h-0.8, h/2, lighten(cBorder, 0.12), 180, 1)
		return
	}
	c.roundA(x, y+1.4, w, h, h/2, 0x000000, 70)
	c.roundGrad(x, y, w, h, h/2, lighten(tOn, 0.30), darken(tOn, 0.22), 255)
	for _, iv := range v.maybe {
		segGrad(c, x, y, w, h, iv, cAmber)
	}
	for _, iv := range v.ivs {
		segGrad(c, x, y, w, h, iv, tOff)
	}
	c.line(x+h/2, y+h*0.28, x+w-h/2, y+h*0.28, h*0.16, 0xFFFFFF, 55)
	c.borderA(x+0.4, y+0.4, w-0.8, h-0.8, h/2, lighten(tOn, 0.35), 70, 1)
	dimPastRibbon(c, x, y, w, h, v)
}

func drawCapsule(c canvas, x, y, w, h float64, cl col, past, live bool) {
	r := w / 2
	if r*2 > h {
		r = h / 2
	}
	c.roundA(x, y+1.3, w, h, r, 0x000000, 78)
	top, bot := lighten(cl, 0.34), darken(cl, 0.24)
	hi := uint8(78)
	if past {
		top, bot = lighten(cl, 0.12), darken(cl, 0.28)
		hi = 28
	}
	if live {
		c.roundA(x-1.4, y-1.4, w+2.8, h+2.8, r+1.4, cl, uint8(40+30*pulse))
	}
	c.roundGrad(x, y, w, h, r, top, bot, 255)
	c.borderA(x+0.35, y+0.35, w-0.7, h-0.7, r, lighten(cl, 0.42), 95, 0.9)
	c.roundA(x+w*0.22, y+h*0.08, w*0.38, h*0.26, w*0.19, 0xFFFFFF, hi)
}

func scaleBars(c canvas, x, y, w, h float64, v view) {
	cellW := w / 24
	gap := math.Max(1.3, cellW*0.18)
	bw := cellW - gap
	nowH := int(v.now) / 60
	for i := 0; i < 24; i++ {
		cx := x + float64(i)*cellW + gap/2
		cl := hourColor(v, i)
		live := v.hasData && i == nowH
		drawCapsule(c, cx, y, bw, h, cl, hourPast(v, i), live)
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
	r := h / 2 * 0.78
	nowS := int(v.now) / 30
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
		past := slotPast(v, i)
		if past {
			cl = fadePast(cl)
		}
		c.circleA(cx, y+h/2+0.8, r, 0x000000, 70)
		if v.hasData && i == nowS {
			c.glow(cx, y+h/2, r+2.4, cl, uint8(70+40*pulse))
		}
		c.circleA(cx, y+h/2, r, darken(cl, 0.18), 255)
		c.circleA(cx, y+h/2-r*0.12, r*0.86, cl, 255)
		hi := uint8(150)
		if past {
			hi = 55
		}
		c.circleA(cx-r*0.28, y+h/2-r*0.30, r*0.38, lighten(cl, 0.50), hi)
	}
}

func scaleGrid(c canvas, x, y, w, h float64, v view) {
	c.roundA(x, y+1.2, w, h, 5, 0x000000, 60)
	c.roundGrad(x, y, w, h, 5, lighten(cTrack, 0.08), darken(cTrack, 0.18), 255)
	if v.hasData {
		for _, iv := range v.maybe {
			segRound(c, x, y, w, h, iv, cAmber)
		}
		for _, iv := range v.ivs {
			segRound(c, x, y, w, h, iv, tOff)
		}
	}
	c.line(x+4, y+h*0.28, x+w-4, y+h*0.28, 1.1, 0xFFFFFF, 36)
	for _, hh := range []int{6, 12, 18} {
		gx := x + w*float64(hh)/24
		c.line(gx, y+1.5, gx, y+h-1.5, 1, cBorder, 220)
	}
	c.borderA(x+0.4, y+0.4, w-0.8, h-0.8, 5, lighten(cBorder, 0.14), 255, 1)
	dimPastRibbon(c, x, y, w, h, v)
}

func segRound(c canvas, x, y, w, h float64, iv Interval, cl col) {
	x1 := x + w*float64(clMin(iv.A))/1440
	x2 := x + w*float64(clMax(iv.B))/1440
	if x2 > x1 {
		c.roundGrad(x1, y+1, x2-x1, h-2, 3, lighten(cl, 0.22), darken(cl, 0.20), 255)
	}
}

func hourLabels(c canvas, x, y, w float64, v view) {
	nowH := int(v.now) / 60
	for _, hh := range []int{0, 6, 12, 18, 24} {
		lx := x + w*float64(hh)/24
		cl := cMuted
		if v.hasData && hh < 24 && hh < nowH {
			cl = darken(cMuted, 0.28)
		}
		c.text(itoah(hh), lx-12, y, 24, 12, 8.5, fRegular, cl, DT_CENTER|DT_SINGLELINE)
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
	c.glow(cx, cy, r+3.2, cl, 110)
	c.circleA(cx, cy+0.6, r, 0x000000, 70)
	c.circleA(cx, cy, r, darken(cl, 0.16), 255)
	c.circleA(cx, cy-r*0.08, r*0.86, cl, 255)
	c.circleA(cx-r*0.32, cy-r*0.32, r*0.42, lighten(cl, 0.55), 175)
}

func header(c canvas, x, y, w float64, v view) {
	statusDot(c, x+6, y+8, 5.0, statusColor(v))
	c.text(v.city, x+18, y, w-96, 16, 12, fSemibold, cText, DT_LEFT|DT_SINGLELINE)
	pill := "Очередь " + v.queue
	pw := c.measure(pill, 10, fMedium) + 16
	px0 := x + w - pw
	c.roundGrad(px0, y+0.5, pw, 16, 8, lighten(cTrack, 0.10), darken(cTrack, 0.10), 230)
	c.borderA(px0+0.4, y+0.9, pw-0.8, 15.2, 8, lighten(cBorder, 0.12), 200, 1)
	c.text(pill, px0, y, pw, 16, 10, fMedium, cMuted, DT_CENTER|DT_SINGLELINE|DT_VCENTER)
}

func drawCard(c canvas, w, h float64) {
	c.roundA(1.2, 2.2, w-2.4, h-2.2, cardRadius, 0x000000, 70)
	c.roundGrad(0, 0, w, h, cardRadius, lighten(tBg, 0.18), darken(tBg, 0.10), 255)
	c.roundA(3, 2.5, w-6, h*0.34, cardRadius-3, 0xFFFFFF, 16)
	c.glow(w*0.22, 10, 46, tOn, 28)
	c.line(cardRadius, 1.4, w-cardRadius, 1.4, 1.2, lighten(tBg, 0.42), 130)
	c.line(cardRadius, h-1.4, w-cardRadius, h-1.4, 1.1, darken(tBg, 0.45), 120)
	c.borderA(0.7, 0.7, w-1.4, h-1.4, cardRadius, lighten(cBorder, 0.14), 255, 1.15)
	c.borderA(1.8, 1.8, w-3.6, h-3.6, cardRadius-1.2, 0xFFFFFF, 22, 1)
}

func titleGlow(c canvas, x, y float64, v view) {
	c.glow(x+46, y+12, 34, statusColor(v), uint8(38+18*pulse))
}

// ---------- компоновки ----------

func layoutSize(n int) (float64, float64) {
	switch n {
	case 2:
		return 298, 166 // свечение-полоса
	case 3:
		return 410, 68 // строка (у трея)
	case 4:
		return 320, 244 // большой со списком
	case 5:
		return 326, 166 // шкала
	default:
		return 338, 172 // кольцо
	}
}

// Радиус скругления окна под выбранный вид (строка — «таблетка»).
func layoutRadius(n int) float64 {
	if n == 3 {
		return 37
	}
	return 20
}

func drawWidget(c canvas) {
	cfg := cfgCopy()
	applyTheme()
	now := clock()
	if !snapNow.IsZero() {
		pulse = 0.72
	} else {
		pulse = 0.5 + 0.5*math.Sin(float64(now.UnixNano())/1e9*math.Pi)
	}
	v := buildView(now)
	w, h := layoutSize(cfg.Layout)
	drawCard(c, w, h)
	drawAmbient(c, w, h, v) // живой фон позади содержимого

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

// ---------- общие элементы новых дизайнов ----------

func cityQueue(v view) string { return v.city + " · " + v.queue }

// Крупное значение в центре карточки: отсчёт до события или статус.
func bigValue(v view) string {
	if !v.hasData {
		return "Нет данных"
	}
	if !v.hasUntil {
		if v.off {
			return "Отключение"
		}
		return "Свет есть"
	}
	return v.untilDur
}

// Подпись под крупным значением: когда следующее событие.
func nextEventText(v view) string {
	if !v.hasData {
		return "обновление графика…"
	}
	if !v.hasUntil {
		if v.off {
			return "идёт отключение"
		}
		return "сегодня без отключений"
	}
	if v.off {
		return "Включение в " + v.untilClock
	}
	return "Отключение в " + v.untilClock
}

func hh2(h int) string {
	if h >= 24 {
		return "24"
	}
	return string(rune('0'+h/10)) + string(rune('0'+h%10))
}

// Подписи часов в заданных точках (двузначные: 00, 06, 12 …).
func hourLabelsAt(c canvas, x, y, w float64, v view, hours []int) {
	nowH := int(v.now) / 60
	for _, hh := range hours {
		lx := x + w*float64(hh)/24
		cl := cMuted
		if v.hasData && hh < 24 && hh < nowH {
			cl = darken(cMuted, 0.28)
		}
		c.text(hh2(hh), lx-12, y, 24, 12, 8.5, fRegular, cl, DT_CENTER|DT_SINGLELINE)
	}
}

func pillWidth(c canvas, text string, bolt bool) float64 {
	bw := 26.0 + c.measure(text, 10.5, fSemibold)
	if bolt {
		bw += 15
	}
	return bw
}

// statusPill — плашка статуса: заливка (filled) или контур, с молнией по желанию.
func statusPill(c canvas, x, y float64, text string, cl col, filled, bolt bool) float64 {
	h := 26.0
	pad := 13.0
	bw := pillWidth(c, text, bolt)
	r := h / 2
	if filled {
		c.roundA(x, y+1.4, bw, h, r, 0x000000, 70)
		c.roundGrad(x, y, bw, h, r, lighten(cl, 0.28), darken(cl, 0.18), 255)
		c.borderA(x+0.4, y+0.4, bw-0.8, h-0.8, r, lighten(cl, 0.5), 120, 1)
	} else {
		c.glow(x+bw/2, y+h/2, bw*0.48, cl, 20)
		c.roundA(x, y, bw, h, r, darken(tBg, 0.12), 170)
		c.borderA(x+0.6, y+0.6, bw-1.2, h-1.2, r, cl, 240, 1.4)
	}
	tc := col(0xFFFFFF)
	if !filled {
		tc = cl
	}
	tx := x + pad
	if bolt {
		c.polyFill(boltPts(x+pad+2, y+h/2, 6.5), tc, 255)
		tx += 15
	}
	c.text(text, tx, y, bw-(tx-x)-pad*0.5, h, 10.5, fSemibold, tc, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
	return bw
}

func drawBars(c canvas, x, y, w, h float64, v view) {
	scaleBars(c, x, y, w, h, v)
	drawNow(c, x, y, w, h, v)
}

// Кольцо суток: дуга «свет/отключение», маркер «сейчас», молния по центру.
func drawRing(c canvas, cx, cy, r, rw float64, v view) {
	c.ring(cx, cy, r, rw, cTrack, 255)
	if v.hasData {
		c.arc(cx, cy, r, -90, 360, rw, tOn, 255)
		for _, iv := range v.maybe {
			a := -90 + float64(clMin(iv.A))/1440*360
			sw := float64(clMax(iv.B)-clMin(iv.A)) / 1440 * 360
			c.arc(cx, cy, r, a, sw, rw, cAmber, 255)
		}
		for _, iv := range v.ivs {
			a := -90 + float64(clMin(iv.A))/1440*360
			sw := float64(clMax(iv.B)-clMin(iv.A)) / 1440 * 360
			c.arc(cx, cy, r, a, sw, rw, tOff, 255)
		}
		ang := (-90 + v.now/1440*360) * math.Pi / 180
		mx, my := cx+r*math.Cos(ang), cy+r*math.Sin(ang)
		c.glow(mx, my, rw*0.9+2*pulse, cText, uint8(80+70*pulse))
		c.circleA(mx, my, rw*0.42, darken(cText, 0.1), 255)
		c.circleA(mx-rw*0.1, my-rw*0.1, rw*0.24, 0xFFFFFF, 220)
	} else {
		c.arc(cx, cy, r, -90, 360, rw, cTrack, 255)
	}
	c.glow(cx, cy, 15, statusColor(v), 55)
	c.polyFill(boltPts(cx, cy, 14), cText, 255)
	for _, l := range []struct {
		h      int
		dx, dy float64
	}{{0, 0, -1}, {6, 1, 0}, {12, 0, 1}, {18, -1, 0}} {
		lx := cx + l.dx*(r+15)
		ly := cy + l.dy*(r+15)
		c.text(hh2(l.h), lx-12, ly-7, 24, 14, 9, fRegular, cMuted, DT_CENTER|DT_SINGLELINE)
	}
}

type seg struct {
	a, b int
	off  bool
}

func sortedIvs(ivs []Interval) []Interval {
	out := append([]Interval(nil), ivs...)
	sort.Slice(out, func(i, j int) bool { return out[i].A < out[j].A })
	return out
}

// upcomingSegments — ближайшие отрезки суток от «сейчас» (отключение и свет после).
func upcomingSegments(v view) []seg {
	if !v.hasData {
		return nil
	}
	nowM := int(v.now)
	ivs := sortedIvs(v.ivs)
	for _, iv := range ivs {
		if iv.B <= nowM {
			continue
		}
		a := iv.A
		if a < nowM {
			a = nowM
		}
		onTo := 1440
		for _, j := range ivs {
			if j.A >= iv.B {
				onTo = j.A
				break
			}
		}
		return []seg{{a, iv.B, true}, {iv.B, onTo, false}}
	}
	return []seg{{nowM, 1440, false}}
}

func legendRows(c canvas, x, y, w float64, v view) {
	segs := upcomingSegments(v)
	for i := 0; i < 2 && i < len(segs); i++ {
		s := segs[i]
		ry := y + float64(i)*32
		c.roundA(x, ry+1, w, 28, 9, 0x000000, 45)
		c.roundGrad(x, ry, w, 28, 9, lighten(cTrack, 0.08), darken(cTrack, 0.12), 255)
		c.borderA(x+0.4, ry+0.4, w-0.8, 27.2, 9, lighten(cBorder, 0.1), 180, 1)
		dc, label := tOn, "Свет есть"
		if s.off {
			dc, label = tOff, "Отключение"
		}
		statusDot(c, x+18, ry+14, 4.2, dc)
		txt := hhmm(s.a) + "–" + hhmm(s.b) + "  ·  " + label
		c.text(txt, x+32, ry, w-40, 28, 11, fMedium, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
	}
}

// ---------- 5 дизайнов с макетов ----------

// 1 — Кольцо: круговая шкала суток слева + статус и отсчёт справа.
func layoutFull(c canvas, w, h float64, v view) {
	splitX := w * 0.46
	c.line(splitX, 14, splitX, h-14, 1, lighten(cBorder, 0.12), 110)
	rr := math.Min(splitX-34, h-44) / 2
	if rr < 24 {
		rr = 24
	}
	drawRing(c, splitX/2+2, h/2, rr, math.Max(6, rr*0.14), v)

	rx := splitX + 18
	rw := w - rx - 14
	c.text(cityQueue(v), rx, 24, rw, 14, 11, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	statusDot(c, rx+5, 50, 4.6, statusColor(v))
	c.text(statusTitle(v), rx+16, 42, rw-16, 18, 12.5, fSemibold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	titleGlow(c, rx, 66, v)
	c.text(bigValue(v), rx, 64, rw, 32, 23, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.text(nextEventText(v), rx, 100, rw, 16, 12, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
}

// 2 — Свечение: крупный отсчёт, контурная плашка, полоса-свечение по часам.
func layoutCompact(c canvas, w, h float64, v view) {
	p := 18.0
	c.text(strings.ToUpper(cityQueue(v)), p, 16, w-140, 14, 10, fSemibold, cMuted, DT_LEFT|DT_SINGLELINE)
	st := strings.ToUpper(statusTitle(v))
	pw := pillWidth(c, st, false)
	statusPill(c, w-p-pw, 12, st, statusColor(v), false, false)
	titleGlow(c, p, 42, v)
	c.text(bigValue(v), p, 38, w-2*p, 36, 26, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.text(nextEventText(v), p, 76, w-2*p, 16, 12.5, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	drawBars(c, p, 102, w-2*p, 24, v)
	hourLabelsAt(c, p, 132, w-2*p, v, []int{0, 6, 12, 16, 20, 24})
}

// 3 — Строка: горизонтальная «таблетка» у трея.
func layoutMedium(c canvas, w, h float64, v view) {
	cy := h / 2
	statusDot(c, 32, cy, 13, statusColor(v))
	c.polyFill(boltPts(32, cy, 7.5), 0xFFFFFF, 255)
	c.text(statusTitle(v), 53, cy-14, 120, 16, 12, fSemibold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	c.text(cityQueue(v), 53, cy+2, 120, 14, 9.5, fRegular, cMuted, DT_LEFT|DT_SINGLELINE)

	bx := 176.0
	c.text(bigValue(v), bx, cy-15, 104, 24, 17, fBold, cText, DT_LEFT|DT_SINGLELINE)
	if v.hasUntil {
		c.text("до "+v.untilClock, bx, cy+6, 104, 14, 10, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	}
	barsW := 112.0
	drawBars(c, w-barsW-18, cy-10, barsW, 20, v)
}

// 4 — Большой: шапка с плашкой, панель с отсчётом и шкалой, список интервалов.
func layoutMini(c canvas, w, h float64, v view) {
	p := 16.0
	statusDot(c, p+5, 23, 4.6, statusColor(v))
	c.text(cityQueue(v), p+16, 15, w-160, 16, 12, fMedium, cText, DT_LEFT|DT_SINGLELINE)
	pw := pillWidth(c, statusTitle(v), false)
	statusPill(c, w-p-pw, 10, statusTitle(v), statusColor(v), true, false)

	py, ph := 40.0, 108.0
	c.roundA(p, py+1.4, w-2*p, ph, 14, 0x000000, 55)
	c.roundGrad(p, py, w-2*p, ph, 14, lighten(cTrack, 0.06), darken(cTrack, 0.12), 255)
	c.borderA(p+0.4, py+0.4, w-2*p-0.8, ph-0.8, 14, lighten(cBorder, 0.1), 170, 1)

	ip := p + 15
	titleGlow(c, ip, py+20, v)
	c.text(bigValue(v), ip, py+12, w-2*ip, 34, 24, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.text(nextEventText(v), ip, py+46, w-2*ip, 16, 12, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	drawBars(c, ip, py+66, w-2*ip, 24, v)
	hourLabelsAt(c, ip, py+94, w-2*ip, v, []int{0, 6, 12, 18, 24})

	legendRows(c, p, py+ph+10, w-2*p, v)
}

// 5 — Шкала: отсчёт + округлая полоса по часам + зелёная плашка с молнией.
func layoutTiles(c canvas, w, h float64, v view) {
	p := 18.0
	c.text(cityQueue(v), p, 16, w-150, 16, 11.5, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	pw := pillWidth(c, statusTitle(v), true)
	statusPill(c, w-p-pw, 11, statusTitle(v), statusColor(v), true, true)
	titleGlow(c, p, 42, v)
	c.text(bigValue(v), p, 38, w-2*p, 34, 25, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.text(nextEventText(v), p, 74, w-2*p, 16, 12, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	drawBars(c, p, 100, w-2*p, 24, v)
	hourLabelsAt(c, p, 130, w-2*p, v, []int{0, 6, 12, 16, 21, 24})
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

func drawNotice(c canvas, w, h float64) {
	notice, noticeUntil := currentNotice()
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
