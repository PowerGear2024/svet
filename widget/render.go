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
	sched       *Sched // текущее расписание (обновляется в фоне)
	pulse       = 0.35 // яркость неподвижного ореола; живой ореол — в compose.go
	notice      string // всплывающее сообщение (проверка обновлений и т.п.)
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

type view struct {
	city, queue string
	hasData     bool
	loading     bool   // первый ответ сети ещё не пришёл
	failed      bool   // последняя загрузка не удалась
	nextDay     bool   // событие уже завтра
	tom         string // строка про завтра для «Большого»
	tomOff      bool
	off         bool
	hasUntil    bool
	until       time.Time
	untilClock  string
	untilDur    string
	now         float64 // минут от полуночи
	ivs         []Interval
	maybe       []Interval
}

func currentSched() *Sched {
	mu.Lock()
	s := sched
	if s != nil && s.City != "" && s.City != cityID(cfg.City) {
		s = nil // график другого города показывать нельзя
	}
	mu.Unlock()
	return s
}

// dayFor — день графика на дату now. После полуночи это вчерашнее «завтра».
func dayFor(s *Sched, now time.Time) *Day {
	if s == nil {
		return nil
	}
	for _, d := range []*Day{s.Today, s.Tomorrow} {
		if d != nil && d.Date == dayKey(now) {
			return d
		}
	}
	return nil
}

func buildView(now time.Time) view {
	c := cfgCopy()
	q := c.Queue
	v := view{city: cityLabel(c.City), queue: q,
		now: float64(now.Hour()*60+now.Minute()) + float64(now.Second())/60}
	sched := currentSched()
	st := statusAt(sched, q, now)
	v.off, v.hasUntil = st.Off, st.HasUntil
	if d := dayFor(sched, now); d != nil {
		ivs, listed := d.Q[q]
		// у Киева и Днепра свои группы: нет группы в графике — нет и данных,
		// «Свет есть» в этом случае было бы выдумкой
		v.hasData = listed || sameQueues(c.City)
		v.ivs, v.maybe = ivs, d.Maybe[q]
	}
	v.failed, v.loading = fetchFailed(), fetchPending()
	v.tom = "Завтра  ·  графика ещё нет"
	if d := dayFor(sched, now.AddDate(0, 0, 1)); d != nil {
		if ivs, listed := d.Q[q]; len(ivs) > 0 {
			iv := sortedIvs(ivs)[0]
			v.tom, v.tomOff = "Завтра "+hhmm(iv.A)+"–"+hhmm(iv.B)+"  ·  Отключение", true
		} else if listed || sameQueues(c.City) {
			v.tom = "Завтра  ·  без отключений"
		}
	}
	if !v.hasData {
		v.off, v.hasUntil = false, false
	}
	if v.hasUntil {
		v.until = st.Until
		v.untilClock = st.Until.Format("15:04")
		v.nextDay = dayKey(st.Until) != dayKey(now)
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
		if v.loading {
			return "Загрузка"
		}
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
	curMark = nowMark{nx, y + h/2, true}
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

// ---------- компоновки ----------

// Размеры подобраны под самое длинное содержимое («23 ч 59 мин», длинные
// названия городов); TestLayoutsDoNotOverlap не даёт сделать их слишком тесными.
func layoutSize(n int) (float64, float64) {
	switch n {
	case 2, 5:
		return 276, 144 // свечение, шкала
	case 3:
		return 372, 56 // строка (у трея)
	case 4:
		return 292, 224 // большой со списком
	case 6:
		return 192, 64 // компактный: статус-точка + крупный отсчёт
	default:
		return 306, 144 // кольцо
	}
}

// Радиус скругления окна под выбранный вид (строка — «таблетка»).
func layoutRadius(n int) float64 {
	if n == 3 {
		return 28
	}
	return 20
}

// drawContent — всё, кроме карточки и живого фона.
func drawContent(c canvas, layout int, w, h float64, v view) {
	if ws, ok := weatherShow(v); ok {
		note := ""
		if v.failed {
			note = "график недоступен"
		}
		drawWeatherContent(c, w, h, ws, note)
		drawNotice(c, w, h)
		return
	}
	switch layout {
	case 2:
		layoutCompact(c, w, h, v)
	case 3:
		layoutMedium(c, w, h, v)
	case 4:
		layoutMini(c, w, h, v)
	case 5:
		layoutTiles(c, w, h, v)
	case 6:
		layoutBadge(c, w, h, v)
	default:
		layoutFull(c, w, h, v)
	}
	drawNotice(c, w, h)
}

// ---------- общие элементы новых дизайнов ----------

func cityQueue(v view) string { return v.city + " · " + v.queue }

// Крупное значение в центре карточки: отсчёт до события или статус.
func bigValue(v view) string {
	switch {
	case !v.hasData && v.failed:
		return "Нет связи"
	case !v.hasData && v.loading:
		return "Загружаю…"
	case !v.hasData:
		return "Нет графика"
	case v.hasUntil:
		return v.untilDur
	}
	return "Не отключат"
}

// Подпись под крупным значением: когда следующее событие.
func nextEventText(v view) string {
	switch {
	case !v.hasData && v.failed:
		return "повторю автоматически"
	case !v.hasData && v.loading:
		return "график отключений"
	case !v.hasData:
		return "ещё не опубликован"
	case !v.hasUntil:
		return "до конца суток"
	}
	verb, day := "Отключение ", ""
	if v.off {
		verb = "Включение "
	}
	if v.nextDay {
		day = "завтра "
	}
	return verb + day + "в " + v.untilClock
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
		c.textFit(hh2(hh), lx-13, y, 26, 14, 10.5, fRegular, cl, DT_CENTER|DT_SINGLELINE)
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
	if probe != nil {
		probe("pill", x, y, bw, h)
	}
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
	if probe != nil {
		probe("bars", x, y, w, h+7)
	}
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
		curMark = nowMark{mx, my, true}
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
		lx := cx + l.dx*(r+14)
		ly := cy + l.dy*(r+12)
		c.text(hh2(l.h), lx-13, ly-7, 26, 14, 10.5, fRegular, cMuted, DT_CENTER|DT_SINGLELINE)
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
	type row struct {
		text string
		cl   col
	}
	var rows []row
	for _, s := range upcomingSegments(v) {
		if s.off {
			rows = append(rows, row{hhmm(s.a) + "–" + hhmm(s.b) + "  ·  Отключение", tOff})
		} else if s.a < s.b {
			rows = append(rows, row{hhmm(s.a) + "–" + hhmm(s.b) + "  ·  Свет есть", tOn})
		}
	}
	if !v.hasData {
		rows = append(rows, row{"Сегодня  ·  графика нет", cMuted})
	}
	tc := cMuted
	if v.tomOff {
		tc = tOff
	}
	rows = append(rows, row{v.tom, tc}) // вечером вторую строку занимает завтра
	for i, r := range rows[:min(2, len(rows))] {
		ry := y + float64(i)*31
		c.roundA(x, ry+1, w, 28, 9, 0x000000, 45)
		c.roundGrad(x, ry, w, 28, 9, lighten(cTrack, 0.08), darken(cTrack, 0.12), 255)
		c.borderA(x+0.4, ry+0.4, w-0.8, 27.2, 9, lighten(cBorder, 0.1), 180, 1)
		statusDot(c, x+18, ry+14, 4.2, r.cl)
		c.textFit(r.text, x+32, ry, w-40, 28, 12.5, fMedium, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
	}
}

// ---------- 5 дизайнов с макетов ----------

// 1 — Кольцо: круговая шкала суток слева + статус и отсчёт справа.
func layoutFull(c canvas, w, h float64, v view) {
	splitX := 142.0
	c.line(splitX, 16, splitX, h-16, 1, lighten(cBorder, 0.12), 110)
	drawRing(c, splitX/2+1, h/2, 45, 7, v)

	x, y := splitX+13, h/2-46
	rw := w - x - 12
	c.textFit(cityQueue(v), x, y, rw, 16, 12.5, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	statusDot(c, x+5, y+28, 4.4, statusColor(v))
	c.textFit(statusTitle(v), x+16, y+17, rw-16, 19, 14, fSemibold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	c.textFit(bigValue(v), x, y+36, rw, 32, 23, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(nextEventText(v), x, y+70, rw, 18, 13.5, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
}

// barsCard — общая сетка «Свечения» и «Шкалы»: шапка, отсчёт, шкала, часы.
func barsCard(c canvas, w float64, v view, title, status string, size float64, filled bool, hours []int) {
	p := 15.0
	pw := pillWidth(c, status, filled)
	statusPill(c, w-p-pw, 11, status, statusColor(v), filled, filled)
	c.textFit(title, p, 15, w-2*p-pw-8, 17, size+1.5, fSemibold, cMuted, DT_LEFT|DT_SINGLELINE)
	c.textFit(bigValue(v), p, 35, w-2*p, 34, 25, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(nextEventText(v), p, 69, w-2*p, 18, 13.5, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	drawBars(c, p, 92, w-2*p, 22, v)
	hourLabelsAt(c, p, 122, w-2*p, v, hours)
}

// 2 — Свечение: крупный отсчёт, контурная плашка, полоса по часам.
func layoutCompact(c canvas, w, h float64, v view) {
	barsCard(c, w, v, strings.ToUpper(cityQueue(v)), strings.ToUpper(statusTitle(v)), 10, false, []int{0, 6, 12, 18, 24})
}

// 3 — Строка: горизонтальная «таблетка» у трея.
func layoutMedium(c canvas, w, h float64, v view) {
	cy := h / 2
	statusDot(c, 28, cy, 12, statusColor(v))
	c.polyFill(boltPts(28, cy, 7), 0xFFFFFF, 255)
	c.textFit(statusTitle(v), 47, cy-18, 106, 18, 13, fSemibold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	c.textFit(cityQueue(v), 47, cy+2, 106, 15, 11, fRegular, cMuted, DT_LEFT|DT_SINGLELINE)

	barsW := 84.0
	bx := 158.0
	bw := w - 18 - barsW - 10 - bx // поле отсчёта +14px за счёт баров (bx не трогаем — левее налезает текст города)
	c.textFit(bigValue(v), bx, cy-20, bw, 24, 16.5, fBold, cText, DT_LEFT|DT_SINGLELINE)
	sub := nextEventText(v)
	if v.hasUntil {
		sub = "до " + v.untilClock
		if v.nextDay {
			sub = "до завтра, " + v.untilClock
		}
	}
	c.textFit(sub, bx, cy+2, bw, 15, 11.5, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	drawBars(c, w-barsW-18, cy-11, barsW, 19, v)
}

// 4 — Большой: шапка с плашкой, панель с отсчётом и шкалой, список интервалов.
func layoutMini(c canvas, w, h float64, v view) {
	p := 14.0
	pw := pillWidth(c, statusTitle(v), false)
	statusPill(c, w-p-pw, 10, statusTitle(v), statusColor(v), true, false)
	statusDot(c, p+5, 23, 4.4, statusColor(v))
	c.textFit(cityQueue(v), p+16, 14, w-2*p-16-pw-8, 17, 13, fMedium, cText, DT_LEFT|DT_SINGLELINE)

	py, ph := 43.0, 106.0
	c.roundA(p, py+1.4, w-2*p, ph, 14, 0x000000, 55)
	c.roundGrad(p, py, w-2*p, ph, 14, lighten(cTrack, 0.06), darken(cTrack, 0.12), 225)
	c.borderA(p+0.4, py+0.4, w-2*p-0.8, ph-0.8, 14, lighten(cBorder, 0.1), 170, 1)

	ip := p + 13
	c.textFit(bigValue(v), ip, py+4, w-2*ip, 32, 23, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(nextEventText(v), ip, py+35, w-2*ip, 18, 13.5, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	drawBars(c, ip, py+58, w-2*ip, 22, v)
	hourLabelsAt(c, ip, py+88, w-2*ip, v, []int{0, 6, 12, 18, 24})

	legendRows(c, p, py+ph+7, w-2*p, v)
}

// 5 — Шкала: отсчёт + полоса по часам + залитая плашка с молнией.
func layoutTiles(c canvas, w, h float64, v view) {
	barsCard(c, w, v, cityQueue(v), statusTitle(v), 11.5, true, []int{0, 6, 12, 18, 24})
}

// 6 — Компактный: самый маленький вид — статус-точка с молнией и крупный отсчёт
// до ближайшей смены. Цвет точки = статус, текст подстраивается (textFit).
func layoutBadge(c canvas, w, h float64, v view) {
	cy := h / 2
	r := 15.0
	dx := 14 + r
	statusDot(c, dx, cy, r, statusColor(v))
	c.polyFill(boltPts(dx, cy, r*0.58), 0xFFFFFF, 255)
	tx := dx + r + 12
	c.textFit(bigValue(v), tx, 0, w-tx-12, h, 20, fBold, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
}

func drawNotice(c canvas, w, h float64) {
	notice, noticeUntil := currentNotice()
	if notice == "" || time.Now().After(noticeUntil) {
		return
	}
	bw := c.measure(notice, 10.5, fMedium) + 24
	if bw > w-10 {
		bw = w - 10
	}
	bx := (w - bw) / 2
	by := h - 22
	c.roundA(bx, by, bw, 17, 8, darken(tBg, 0.35), 240)
	c.borderA(bx, by, bw, 17, 8, lighten(cBorder, 0.1), 210, 1)
	c.text(notice, bx, by+1, bw, 15, 10.5, fMedium, cText, DT_CENTER|DT_SINGLELINE)
}
