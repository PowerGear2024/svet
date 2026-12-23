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

var (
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

// Фон панели (0..5) хранится в cfg.PanelStyle, как 6 вариантов из макета:
// 0 неон, 1 сланец, 2 горы, 3 город, 4 гроза, 5 часы-кольцо.

func activePanelStyle() int {
	s := cfgCopy().PanelStyle
	if s < 0 || s > 5 {
		return 0
	}
	return s
}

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
	// погода выбранного города (для вида «Панель»); wxOK=false — ещё не загружена
	wxOK   bool
	wxTemp string
	wxCond string
	wxIcon string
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
	if w := currentWeather(); w.ok {
		v.wxOK = true
		v.wxTemp = wxTempStr(w)
		v.wxCond = wxText(w.code)
		v.wxIcon = wxIconName(w.code, w.day)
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

func shownStatus(v view) string { return themeStatus(v) }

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
	if !classicLook() {
		drawThemeBars(c, x, y, w, h, v)
		return
	}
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
	if !classicLook() {
		drawThemeCard(c, w, h)
		return
	}
	wv := currentWeather()
	if cfgCopy().Layout == 6 {
		drawPanelBg(c, w, h, activePanelStyle()) // 6 фонов из макета
		return
	}
	// Небольшие виджеты: тёмная подложка + неоновая кромка по погоде (без сцен/фото).
	edge := tOn
	if wv.ok {
		_, edge = wxScene(wv.code, wv.day)
	}
	c.roundA(1.2, 2.2, w-2.4, h-2.2, cardRadius, 0x000000, 70)
	c.roundGrad(0, 0, w, h, cardRadius, lighten(tBg, 0.16), darken(tBg, 0.22), 255)
	c.roundA(3, 2.5, w-6, h*0.32, cardRadius-3, 0xFFFFFF, 14)
	c.glow(w*0.5, h*0.42, w*0.55, edge, 16)
	if wv.ok {
		wxAccents(c, w, h, wv)
	}
	neonEdge(c, w, h, edge)
	c.borderA(1.8, 1.8, w-3.6, h-3.6, cardRadius-1.2, 0xFFFFFF, 16, 1)
}

// neonEdge — эффектная светящаяся полоса по краям карточки (как на макете):
// мягкое свечение со всех сторон + яркая неоновая кромка + внутренний блик.
func neonEdge(c canvas, w, h float64, cl col) {
	c.glow(w*0.5, 1, w*0.62, cl, 34)
	c.glow(w*0.5, h-1, w*0.62, cl, 34)
	c.glow(1, h*0.5, h*0.58, cl, 30)
	c.glow(w-1, h*0.5, h*0.58, cl, 30)
	c.borderA(3.0, 3.0, w-6.0, h-6.0, cardRadius-2.0, cl, 75, 3.4)
	c.borderA(0.9, 0.9, w-1.8, h-1.8, cardRadius, cl, 255, 2.1)
	c.borderA(2.0, 2.0, w-4.0, h-4.0, cardRadius-1.4, lighten(cl, 0.5), 95, 1.0)
}


// wxAccents рисует неподвижные элементы сцены под погоду (дёшево — только в
// слой содержимого, не на каждом кадре): солнце днём, луну со звёздами ночью,
// мягкие облачные/туманные полосы в пасмурно и туман.
func wxAccents(c canvas, w, h float64, wv weather) {
	clearSky := wv.code == 0 || wv.code == 1 || wv.code == 2
	switch {
	case clearSky && wv.day:
		c.glow(w*0.84, 6, 78, 0xFFC94E, 48) // тёплое солнце в углу
		c.glow(w*0.84, 6, 32, 0xFFF1C8, 70)
	case clearSky && !wv.day:
		c.glow(w*0.85, 10, 44, 0xD4DCFF, 36) // луна
		c.circleA(w*0.85, 13, 7, 0xEDF1FF, 235)
		wxStars(c, w, h)
	case wv.code == 3 || wv.code == 45 || wv.code == 48: // пасмурно / туман
		band := col(0xB4BFCC)
		c.glow(w*0.28, h*0.15, 86, band, 22)
		c.glow(w*0.68, h*0.11, 78, band, 20)
		c.glow(w*0.50, h*0.22, 70, band, 16)
	case wv.code >= 95: // гроза
		c.glow(w*0.5, 4, 130, 0x8F6BFF, 30)
	case (wv.code >= 71 && wv.code <= 77) || wv.code == 85 || wv.code == 86: // снег
		c.glow(w*0.5, 4, 120, 0xC2E2FF, 26)
	case (wv.code >= 51 && wv.code <= 67) || (wv.code >= 80 && wv.code <= 82): // дождь/гололёд
		c.glow(w*0.5, 4, 120, 0x5FA6E8, 24)
	}
}

// citySeed — детерминированный сид для процедурной сцены города (fallback, когда
// нет фото).
func citySeed(city string) uint32 {
	var s uint32 = 2166136261
	for i := 0; i < len(city); i++ {
		s = (s ^ uint32(city[i])) * 16777619
	}
	if s == 0 {
		s = 1
	}
	return s
}

// cityScene — тип фонового силуэта под выбранный город.
func cityScene(city string) string {
	switch city {
	case "uzh", "lviv", "ivano", "chernivtsi":
		return "mountains" // Карпаты
	case "kyiv", "kharkiv", "dnipro", "zaporizhzhia":
		return "skyline" // крупный город
	}
	return "hills" // равнина/холмы
}

// drawCityScene рисует силуэт сцены выбранного города внизу карточки (дальний и
// ближний план, полупрозрачно). Неподвижно, только в слой карточки — дёшево.
func drawCityScene(c canvas, w, h float64, city string, bg col, night bool) {
	switch cityScene(city) {
	case "mountains":
		drawMountains(c, w, h, bg)
	case "skyline":
		drawCitySkyline(c, w, h, city, bg, night)
	default:
		drawHills(c, w, h, bg)
	}
}

func drawMountains(c canvas, w, h float64, bg col) {
	back, front := darken(bg, 0.34), darken(bg, 0.56)
	c.polyFill([]pointF{pf(0, h), pf(0, h*0.72), pf(w*0.22, h*0.46), pf(w*0.4, h*0.64),
		pf(w*0.6, h*0.44), pf(w*0.8, h*0.62), pf(w, h*0.54), pf(w, h)}, back, 75)
	c.polyFill([]pointF{pf(0, h), pf(0, h*0.88), pf(w*0.16, h*0.58), pf(w*0.34, h*0.82),
		pf(w*0.52, h*0.54), pf(w*0.72, h*0.8), pf(w*0.9, h*0.64), pf(w, h*0.78), pf(w, h)}, front, 115)
	cap := lighten(bg, 0.55) // снежные шапки
	c.polyFill([]pointF{pf(w*0.52, h*0.54), pf(w*0.45, h*0.66), pf(w*0.59, h*0.66)}, cap, 70)
	c.polyFill([]pointF{pf(w*0.16, h*0.58), pf(w*0.09, h*0.7), pf(w*0.23, h*0.7)}, cap, 62)
	// маленькая церковь со шпилем у подножия (узнаваемо для западных городов)
	sx, sb := w*0.5, h*0.92
	c.roundA(sx-6, sb-h*0.07, 12, h*0.07+8, 1, darken(bg, 0.62), 150)
	c.polyFill([]pointF{pf(sx-7, sb-h*0.07), pf(sx+7, sb-h*0.07), pf(sx, sb-h*0.12)}, darken(bg, 0.62), 150)
	c.line(sx, sb-h*0.12, sx, sb-h*0.145, 1.3, darken(bg, 0.62), 150)
	c.line(sx-2.2, sb-h*0.137, sx+2.2, sb-h*0.137, 1.3, darken(bg, 0.62), 150)
}

func drawHills(c canvas, w, h float64, bg col) {
	back, front := darken(bg, 0.3), darken(bg, 0.52)
	c.polyFill(hillPts(w, h, h*0.62, h*0.11, 0), back, 90)
	c.polyFill(hillPts(w, h, h*0.78, h*0.095, 1), front, 128)
	// линия деревьев по переднему холму
	tc := darken(bg, 0.62)
	var s uint32 = 0x51A1C3
	rnd := func() float64 {
		s ^= s << 13
		s ^= s >> 17
		s ^= s << 5
		return float64(s%1000) / 1000
	}
	th := h * 0.085
	for i := 0; i < 9; i++ {
		tx := w * (0.05 + 0.108*float64(i) + rnd()*0.03)
		by := h*0.78 - h*0.095*math.Sin(float64(i)/9*math.Pi*2.2+1.3) + (rnd()-0.5)*h*0.02
		c.polyFill([]pointF{pf(tx-th*0.42, by), pf(tx+th*0.42, by), pf(tx, by-th)}, tc, 160)
		c.line(tx, by, tx, by+h*0.02, 1.4, tc, 160)
	}
}

// drawCitySkyline — силуэт города: разные типы зданий (высотки с уступами, дома
// с крышами, церкви с куполами, башни, телебашня, трубы), окна и подсветка ночью.
func drawCitySkyline(c canvas, w, h float64, city string, bg col, night bool) {
	var s uint32 = citySeed(city)
	rnd := func() float64 {
		s ^= s << 13
		s ^= s >> 17
		s ^= s << 5
		return float64(s%10000) / 10000
	}
	winCol, winA := lighten(bg, 0.5), uint8(22)
	if night {
		winCol, winA = 0xFFCE7A, 165
	}
	windows := func(x, y, bw, bh float64) {
		for wy := y + 5; wy < y+bh-3; wy += 6 {
			for wx := x + 3.5; wx < x+bw-3.5; wx += 5 {
				if (night && rnd() > 0.5) || (!night && rnd() > 0.72) {
					continue
				}
				c.roundA(wx, wy, 1.8, 2.6, 0.5, winCol, winA)
			}
		}
	}
	box := func(x, bw, bh float64, cl col, a uint8, win bool) {
		c.roundA(x, h-bh, bw, bh+12, 1.5, cl, a)
		if win {
			windows(x, h-bh, bw, bh)
		}
	}
	setback := func(x, bw, bh float64, cl col, a uint8, win bool) {
		cw, acc := bw, 0.0
		for i := 0; i < 3; i++ {
			sh := bh / 3
			ex := 2.0
			if i == 0 {
				ex = 12
			}
			bx := x + (bw-cw)/2
			c.roundA(bx, h-acc-sh, cw, sh+ex, 1.5, cl, a)
			if win {
				windows(bx, h-acc-sh, cw, sh)
			}
			acc += sh
			cw *= 0.74
		}
	}
	pitched := func(x, bw, bh float64, cl col, a uint8) {
		box(x, bw, bh*0.78, cl, a, true)
		top := h - bh*0.78
		c.polyFill([]pointF{pf(x-1, top), pf(x+bw+1, top), pf(x+bw/2, h-bh)}, cl, a)
	}
	twin := func(x, bw, bh float64, cl col, a uint8) {
		box(x, bw*0.42, bh, cl, a, true)
		box(x+bw*0.52, bw*0.42, bh*0.86, cl, a, true)
	}
	dome := func(cx, bw, bh float64, cl col, a uint8) {
		box(cx-bw/2, bw, bh*0.55, cl, a, true)
		dy := h - bh*0.55
		onion := func(ox, r float64) {
			c.circleA(ox, dy-r*0.2, r, cl, a)
			c.polyFill([]pointF{pf(ox-r*0.55, dy-r*0.2), pf(ox+r*0.55, dy-r*0.2), pf(ox, dy-r*1.6)}, cl, a)
			c.line(ox, dy-r*1.5, ox, dy-r*2.2, 1.2, cl, a)
			c.line(ox-r*0.35, dy-r*1.95, ox+r*0.35, dy-r*1.95, 1.2, cl, a)
		}
		onion(cx, bw*0.2)
		onion(cx-bw*0.3, bw*0.11)
		onion(cx+bw*0.3, bw*0.11)
	}
	tvtower := func(cx, hh float64, cl col, a uint8) {
		top := h - hh
		c.polyFill([]pointF{pf(cx-hh*0.055, h), pf(cx+hh*0.055, h),
			pf(cx+hh*0.012, top+hh*0.22), pf(cx-hh*0.012, top+hh*0.22)}, cl, a)
		c.circleA(cx, top+hh*0.22, hh*0.04, cl, a)
		c.line(cx, top+hh*0.22, cx, top, 1.4, cl, a)
		if night {
			c.circleA(cx, top+2, 1.7, 0xFF5B5B, 230)
		}
	}
	chimney := func(cx, bw, bh float64, cl col, a uint8) {
		c.roundA(cx-bw/2, h-bh, bw, bh+12, 1, cl, a)
		c.roundA(cx-bw/2-0.5, h-bh, bw+1, bh*0.05, 1, 0xC0392B, a) // красная полоса
	}

	back, front := darken(bg, 0.36), darken(bg, 0.6)
	x := -w * 0.03
	for x < w { // дальний план
		bw := w*0.05 + rnd()*w*0.05
		box(x, bw, h*(0.2+rnd()*0.2)*0.8, back, 72, false)
		x += bw + w*0.004
	}
	kinds := map[string][]int{
		"kharkiv": {0, 1, 0, 2}, "dnipro": {1, 7, 0, 1}, "zaporizhzhia": {0, 0, 1, 0},
	}[city]
	if kinds == nil {
		kinds = []int{0, 1, 0, 2}
	}
	x = -w * 0.03
	for x < w { // ближний план
		bw := w*0.05 + rnd()*w*0.055
		bh := h * (0.24 + rnd()*0.2)
		switch kinds[int(rnd()*float64(len(kinds)))%len(kinds)] {
		case 1:
			setback(x, bw, bh*1.12, front, 128, true)
		case 2:
			pitched(x, bw, bh*0.82, front, 128)
		case 7:
			twin(x, bw, bh*1.08, front, 128)
		default:
			box(x, bw, bh, front, 128, true)
		}
		x += bw + w*0.004
	}
	switch city { // сигнатурные ориентиры
	case "kyiv":
		dome(w*0.27, w*0.12, h*0.4, front, 150)
		tvtower(w*0.73, h*0.56, front, 150)
	case "kharkiv":
		setback(w*0.3, w*0.22, h*0.5, front, 150, true)
	case "dnipro":
		twin(w*0.48, w*0.18, h*0.58, front, 150)
	case "zaporizhzhia":
		chimney(w*0.2, w*0.05, h*0.58, front, 150)
		chimney(w*0.31, w*0.045, h*0.5, front, 150)
	}
}

// hillPts — плавная холмистая линия (crest — высота гребня от верха, amp —
// амплитуда, ph — сдвиг фазы для второго плана).
func hillPts(w, h, crest, amp float64, ph int) []pointF {
	pts := []pointF{pf(0, h)}
	const n = 28
	for i := 0; i <= n; i++ {
		x := w * float64(i) / n
		y := crest - amp*math.Sin(float64(i)/n*math.Pi*2.2+float64(ph)*1.3)
		pts = append(pts, pf(x, y))
	}
	return append(pts, pf(w, h))
}

// wxStars — несколько тусклых звёзд в верхней части (детерминированно).
func wxStars(c canvas, w, h float64) {
	var s uint32 = 0x9E3779B9
	rnd := func() float64 {
		s ^= s << 13
		s ^= s >> 17
		s ^= s << 5
		return float64(s%1000) / 1000
	}
	for i := 0; i < 15; i++ {
		x := 10 + rnd()*(w-20)
		y := 6 + rnd()*(h*0.46)
		r := 0.5 + rnd()*1.0
		a := uint8(70 + rnd()*120)
		c.circleA(x, y, r, 0xFFFFFF, a)
	}
}

// ---------- компоновки ----------

// Размеры подобраны под самое длинное содержимое («23 ч 59 мин», длинные
// названия городов); TestLayoutsDoNotOverlap не даёт сделать их слишком тесными.
func layoutSize(n int) (float64, float64) {
	switch n {
	case 2, 5:
		return 276, 144 // свечение, шкала
	case 3:
		return 470, 56 // строка (у трея) — шире под погоду справа
	case 4:
		return 292, 224 // большой со списком
	case 6:
		return 420, 416 // панель: часы, погода, отсчёт, шкала, список (≈квадрат, как макет)
	default:
		return 306, 144 // кольцо
	}
}

// Радиус скругления окна под выбранный вид (строка — «таблетка»).
func layoutRadius(n int) float64 {
	switch n {
	case 3:
		return 28
	case 6:
		return 26
	}
	return 20
}

// drawContent — всё, кроме карточки и живого фона.
func drawContent(c canvas, layout int, w, h float64, v view) {
	animIcon.ok = false // иконку заново регистрирует та раскладка, что её показывает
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
		if !classicLook() {
			layoutPanel(c, w, h, v)
			break
		}
		switch activePanelStyle() {
		case 5:
			layoutPanelRing(c, w, h, v)
		case 1:
			layoutPanelSlate(c, w, h, v)
		default:
			layoutPanel(c, w, h, v)
		}
	default:
		layoutFull(c, w, h, v)
	}
	drawNotice(c, w, h)
}

// ---------- общие элементы новых дизайнов ----------

func cityQueue(v view) string { return v.city + " · " + v.queue }

func shownCity(v view) string { return themeCity(v) }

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
		c.textFit(hh2(hh), lx-12, y, 24, 13, 9, fRegular, cl, DT_CENTER|DT_SINGLELINE)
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
	if !classicLook() {
		drawThemeRing(c, cx, cy, r, rw, v)
		return
	}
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
		c.textFit(r.text, x+32, ry, w-40, 28, 11, fMedium, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
	}
}

// ---------- 5 дизайнов с макетов ----------

// 1 — Кольцо: круговая шкала суток слева + статус и отсчёт справа.
// drawWxChip рисует температуру и регистрирует анимированную иконку погоды,
// выравнивая группу правым краем по rx, по вертикали — по cy. Возвращает левый
// край группы (для раскладок, что ставят что-то слева от неё). Прямоугольник
// иконки пробируется, чтобы тест ловил наложения.
func drawWxChip(c canvas, v view, rx, cy, icon, tsize float64) float64 {
	if !v.wxOK {
		return rx
	}
	tw := c.measure(v.wxTemp, tsize, fBold)
	tx := rx - tw
	c.textFit(v.wxTemp, tx, cy-tsize*0.62, tw+2, tsize+4, tsize, fBold, cText, DT_LEFT|DT_SINGLELINE)
	ix := tx - icon - 4
	setAnimIcon(v.wxIcon, ix, cy-icon/2, icon, icon)
	if probe != nil {
		probe("wxicon", ix+icon*0.14, cy-icon*0.33, icon*0.72, icon*0.66)
	}
	return ix
}

func layoutFull(c canvas, w, h float64, v view) {
	splitX := 142.0
	c.line(splitX, 16, splitX, h-16, 1, lighten(cBorder, 0.12), 110)
	drawRing(c, splitX/2+1, h/2, 45, 7, v)

	x, y := splitX+13, h/2-46
	rw := w - x - 12
	// Погода — компактно в правом верхнем углу (над строкой «город · очередь»).
	if v.wxOK {
		ix := drawWxChip(c, v, w-12, 13, 22, 15)
		rw = ix - 8 - x
	}
	c.textFit(shownCity(v), x, y, rw, 15, 11, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	statusDot(c, x+5, y+28, 4.4, statusColor(v))
	c.textFit(shownStatus(v), x+16, y+18, rw-16, 18, 12.5, fSemibold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	c.textDisplay(themeBig(v), x, y+36, w-x-12, 32, 23, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(nextEventText(v), x, y+70, w-x-12, 17, 12, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
}

// barsCard — общая сетка «Свечения» и «Шкалы»: шапка, отсчёт, шкала, часы.
func barsCard(c canvas, w float64, v view, title, status string, size float64, filled bool, hours []int) {
	_ = filled
	p := 15.0
	pw := panelPillW(c, status)
	if !classicLook() {
		pw = themePanelPillW(c, status)
		drawThemePill(c, w-p-pw, 10, status, statusColor(v))
	} else {
		panelPill(c, w-p-pw, 10, status, statusColor(v))
	}
	c.textFit(title, p, 18, w-2*p-pw-10, 16, size, fSemibold, cMuted, DT_LEFT|DT_SINGLELINE)
	bvW := w - 2*p
	if v.wxOK {
		ix := drawWxChip(c, v, w-p, 54, 28, 17) // погода справа от отсчёта
		bvW = ix - 10 - p
	}
	big, boxH, subY := 26.0, 34.0, 70.0
	if themeLook() == lookTechno {
		big, boxH, subY = 30, 36, 73
	}
	c.textDisplay(themeBig(v), p, 36, bvW, boxH, big, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(nextEventText(v), p, subY, w-2*p, 17, 12.5, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	if classicLook() {
		panelBars(c, p, 93, w-2*p, 24, v)
	} else {
		drawThemeBars(c, p, 93, w-2*p, 24, v)
	}
	hourLabelsAtS(c, p, 123, w-2*p, 10, v, hours)
}

// 2 — Свечение: крупный отсчёт, контурная плашка, полоса по часам.
func layoutCompact(c canvas, w, h float64, v view) {
	barsCard(c, w, v, strings.ToUpper(shownCity(v)), shownStatus(v), 10.5, false, []int{0, 6, 12, 18, 24})
}

// 3 — Строка: горизонтальная «таблетка» у трея.
func layoutMedium(c canvas, w, h float64, v view) {
	cy := h / 2
	statusDot(c, 28, cy, 12, statusColor(v))
	c.polyFill(boltPts(28, cy, 7), 0xFFFFFF, 255)
	c.textFit(shownStatus(v), 47, cy-17, 104, 17, 12, fSemibold, statusColor(v), DT_LEFT|DT_SINGLELINE)
	c.textFit(shownCity(v), 47, cy+1, 104, 14, 9.5, fRegular, cMuted, DT_LEFT|DT_SINGLELINE)

	barsW := 98.0
	rightPad := 18.0
	if v.wxOK {
		ix := drawWxChip(c, v, w-16, cy, 26, 15) // погода у правого края
		rightPad = w - ix + 10
	}
	barsX := w - barsW - rightPad
	bx := 158.0
	bw := barsX - 10 - bx
	c.textDisplay(themeBig(v), bx, cy-20, bw, 24, 16.5, fBold, cText, DT_LEFT|DT_SINGLELINE)
	sub := nextEventText(v)
	if v.hasUntil {
		sub = "до " + v.untilClock
		if v.nextDay {
			sub = "до завтра, " + v.untilClock
		}
	}
	c.textFit(sub, bx, cy+2, bw, 14, 10, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	if classicLook() {
		panelBars(c, barsX, cy-11, barsW, 20, v)
	} else {
		drawThemeBars(c, barsX, cy-11, barsW, 20, v)
	}
}

// 4 — Большой: шапка с плашкой, панель с отсчётом и шкалой, список интервалов.
func layoutMini(c canvas, w, h float64, v view) {
	p := 14.0
	pw := panelPillW(c, shownStatus(v))
	if !classicLook() {
		pw = themePanelPillW(c, shownStatus(v))
		drawThemePill(c, w-p-pw, 9, shownStatus(v), statusColor(v))
	} else {
		panelPill(c, w-p-pw, 9, statusTitle(v), statusColor(v))
	}
	wxPin(c, p+6, 25, 6.5, cMuted)
	c.textFit(shownCity(v), p+18, 16, w-2*p-18-pw-8, 18, 13, fMedium, cText, DT_LEFT|DT_SINGLELINE)

	py, ph := 46.0, 104.0
	c.roundA(p, py+1.4, w-2*p, ph, 14, 0x000000, 55)
	c.roundGrad(p, py, w-2*p, ph, 14, lighten(cTrack, 0.06), darken(cTrack, 0.12), 225)
	c.borderA(p+0.4, py+0.4, w-2*p-0.8, ph-0.8, 14, lighten(cBorder, 0.1), 170, 1)

	ip := p + 13
	bvW := w - 2*ip
	if v.wxOK {
		ix := drawWxChip(c, v, w-p-13, py+17, 26, 16) // погода в углу панели
		bvW = ix - 8 - ip
	}
	big := 24.0
	if themeLook() == lookTechno {
		big = 28
	}
	c.textDisplay(themeBig(v), ip, py+3, bvW, 34, big, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(nextEventText(v), ip, py+37, w-2*ip, 17, 12.5, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	if classicLook() {
		panelBars(c, ip, py+58, w-2*ip, 24, v)
	} else {
		drawThemeBars(c, ip, py+58, w-2*ip, 24, v)
	}
	hourLabelsAtS(c, ip, py+90, w-2*ip, 10, v, []int{0, 6, 12, 18, 24})

	legendRows(c, p, py+ph+8, w-2*p, v)
}

// 5 — Шкала: отсчёт + полоса по часам + залитая плашка с молнией.
func layoutTiles(c canvas, w, h float64, v view) {
	hours := []int{0, 6, 12, 16, 21, 24}
	if !classicLook() {
		hours = []int{0, 6, 12, 18, 24}
	}
	barsCard(c, w, v, shownCity(v), shownStatus(v), 11.5, true, hours)
}

// ---------- 6 — Панель: часы, дата, погода, отсчёт, шкала, список ----------

func pf(x, y float64) pointF { return pointF{float32(px(x)), float32(px(y))} }

// Значок-пин (место).
func wxPin(c canvas, cx, cy, r float64, cl col) {
	c.circleA(cx, cy-r*0.22, r*0.95, cl, 255)
	c.polyFill([]pointF{pf(cx-r*0.74, cy+r*0.08), pf(cx+r*0.74, cy+r*0.08), pf(cx, cy+r*1.2)}, cl, 255)
	c.circleA(cx, cy-r*0.22, r*0.34, darken(tBg, 0.15), 255)
}

// Значок-часы (у отсчёта).
func wxClockGlyph(c canvas, cx, cy, r float64, cl col) {
	c.ring(cx, cy, r, r*0.2, cl, 255)
	c.line(cx, cy, cx, cy-r*0.55, r*0.17, cl, 255)
	c.line(cx, cy, cx+r*0.42, cy+r*0.12, r*0.17, cl, 255)
	c.circleA(cx, cy, r*0.13, cl, 255)
}

// Значок-лампочка (в плашке статуса) — контур, как на макете.
func wxBulb(c canvas, cx, cy, r float64, cl col) {
	c.glow(cx, cy-r*0.1, r*1.15, cl, 50)
	c.ring(cx, cy-r*0.18, r*0.72, r*0.18, cl, 255)
	c.line(cx-r*0.28, cy+r*0.38, cx-r*0.22, cy+r*0.62, r*0.16, cl, 255)
	c.line(cx+r*0.28, cy+r*0.38, cx+r*0.22, cy+r*0.62, r*0.16, cl, 255)
	c.line(cx-r*0.26, cy+r*0.64, cx+r*0.26, cy+r*0.64, r*0.16, cl, 255)
	c.line(cx-r*0.18, cy+r*0.82, cx+r*0.18, cy+r*0.82, r*0.14, cl, 230)
}

// Значок-шеврон «›».
func wxChevron(c canvas, cx, cy, r float64, cl col) {
	c.line(cx-r*0.3, cy-r*0.55, cx+r*0.35, cy, r*0.2, cl, 220)
	c.line(cx+r*0.35, cy, cx-r*0.3, cy+r*0.55, r*0.2, cl, 220)
}

// Значок-список (у заголовка «Очередь отключений»).
func wxListGlyph(c canvas, cx, cy, r float64, cl col) {
	for i := -1; i <= 1; i++ {
		y := cy + float64(i)*r*0.8
		c.circleA(cx-r*0.9, y, r*0.17, cl, 255)
		c.line(cx-r*0.35, y, cx+r, y, r*0.26, cl, 220)
	}
}

// panelPill — контурная плашка статуса с лампочкой (как в макете).
func panelPillW(c canvas, text string) float64 {
	return 32 + c.measure(text, 13, fSemibold) + 16
}

func panelPill(c canvas, x, y float64, text string, cl col) float64 {
	h, pad := 30.0, 15.0
	bw := panelPillW(c, text)
	r := h / 2
	if probe != nil {
		probe("pill", x, y, bw, h)
	}
	c.glow(x+bw/2, y+h/2, bw*0.55, cl, 32)
	c.roundA(x, y+1.4, bw, h, r, 0x000000, 65)
	c.roundA(x, y, bw, h, r, darken(tBg, 0.18), 230)
	c.borderA(x+0.7, y+0.7, bw-1.4, h-1.4, r, cl, 245, 1.7)
	wxBulb(c, x+pad+3, y+h/2+0.4, 7.2, cl)
	tx := x + pad + 17
	c.text(text, tx, y, bw-(tx-x)-pad*0.5, h, 13, fSemibold, cl, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
	return bw
}

// panelLegend — компактный список ближайших интервалов (2 строки) внутри панели.
func panelLegend(c canvas, x, y, w float64, v view) {
	type row struct {
		text string
		cl   col
	}
	type prow struct {
		when, what string
		cl         col
	}
	var rows []prow
	for _, s := range upcomingSegments(v) {
		if s.off {
			rows = append(rows, prow{hhmm(s.a) + " – " + hhmm(s.b), "Отключение", tOff})
		} else if s.a < s.b {
			rows = append(rows, prow{hhmm(s.a) + " – " + hhmm(s.b), "Свет есть", tOn})
		}
	}
	if !v.hasData {
		rows = append(rows, prow{"Сегодня", "графика нет", cMuted})
	}
	tc := cMuted
	if v.tomOff {
		tc = tOff
	}
	if len(rows) < 2 {
		rows = append(rows, prow{v.tom, "", tc})
	}
	for i, r := range rows[:min(2, len(rows))] {
		ry := y + float64(i)*31
		c.roundA(x, ry+1.2, w, 27, 9, 0x000000, 50)
		c.roundGrad(x, ry, w, 27, 9, lighten(cTrack, 0.08), darken(cTrack, 0.16), 255)
		c.borderA(x+0.4, ry+0.4, w-0.8, 26.2, 9, lighten(cBorder, 0.1), 160, 1)
		statusDot(c, x+17, ry+13.5, 4.4, r.cl)
		if r.what == "" {
			c.textFit(r.when, x+31, ry, w-40, 27, 13, fMedium, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
			continue
		}
		c.textFit(r.when+"  ·  ", x+31, ry, w-40, 27, 13, fMedium, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
		tw := c.measure(r.when+"  ·  ", 13, fMedium)
		c.textFit(r.what, x+31+tw, ry, w-40-tw, 27, 13, fSemibold, r.cl, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
	}
}

// panelBars — чистые раздельные скруглённые столбики (как в макете): по часу,
// бирюза «свет» / оранжевый «отключение», с бликом и белым маркером «сейчас».
func panelBars(c canvas, x, y, w, h float64, v view) {
	if probe != nil {
		probe("bars", x, y-4, w, h+8)
	}
	const n = 24
	gap := w * 0.011
	bw := (w - gap*float64(n-1)) / float64(n)
	rad := bw * 0.42
	for i := 0; i < n; i++ {
		bx := x + float64(i)*(bw+gap)
		mid := i*60 + 30
		cl := tOn
		if !v.hasData {
			cl = cTrack
		} else if inIv(v.ivs, mid) {
			cl = tOff
		} else if inIv(v.maybe, mid) {
			cl = cAmber
		}
		if v.hasData && float64((i+1)*60) <= v.now {
			cl = darken(mix(cl, tBg, 0.12), 0.02)
		}
		c.roundA(bx, y+1.6, bw, h, rad, 0x000000, 60)
		c.roundGrad(bx, y, bw, h, rad, lighten(cl, 0.16), darken(cl, 0.14), 255)
		c.roundA(bx+bw*0.16, y+h*0.1, bw*0.68, h*0.32, rad*0.7, lighten(cl, 0.55), 95)
	}
	if v.hasData {
		nx := x + w*v.now/1440
		mw := math.Max(bw*0.95, 5.5)
		c.roundA(nx-mw/2, y-3.5, mw, h+7, mw/2, 0x000000, 80)
		c.roundA(nx-mw/2, y-3, mw, h+6, mw/2, 0xFFFFFF, 245)
		c.roundA(nx-mw/2+1, y-2.4, mw-2, h*0.5, mw/2, 0xFFFFFF, 255)
		curMark = nowMark{nx, y + h/2, true}
	}
}

// hourLabelsAtS — метки часов заданным кеглем.
func hourLabelsAtS(c canvas, x, y, w, size float64, v view, hours []int) {
	nowH := int(v.now) / 60
	for _, hh := range hours {
		lx := x + w*float64(hh)/24
		cl := cMuted
		weight := fRegular
		if themeLook() == lookMinimal {
			cl = 0xF0F0EC
			weight = fMedium
		} else if v.hasData && hh < 24 && hh < nowH {
			cl = darken(cMuted, 0.28)
		}
		c.textFit(hh2(hh), lx-14, y, 28, size+4, size, weight, cl, DT_CENTER|DT_SINGLELINE)
	}
}

// 6 — Панель: часы, дата, погода, статус, отсчёт, шкала, список. Крупно, как макет.
func layoutPanel(c canvas, w, h float64, v view) {
	now := clock()
	p := 18.0
	R := w - p

	// Часы и дата — крупные
	clk := now.Format("15:04")
	clockW := c.measureDisplay(clk, 58, fBold)
	c.textDisplay(clk, p, 8, clockW+6, 66, 58, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(ruDate(now), p, 80, clockW+90, 20, 14.5, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)

	// Погода справа
	if v.wxOK {
		dividerX := p + clockW + 22
		c.line(dividerX, 16, dividerX, 92, 1, lighten(cBorder, 0.18), 120)
		tw := c.measureDisplay(v.wxTemp, 30, fBold)
		tempX := R - tw
		const iconSize = 54.0
		iconX := tempX - iconSize - 8
		setAnimIcon(v.wxIcon, iconX, 10, iconSize, iconSize)
		c.textDisplay(v.wxTemp, tempX, 16, tw+4, 38, 30, fBold, cText, DT_LEFT|DT_SINGLELINE)
		condMaxW := R - (iconX + iconSize + 8)
		cw := math.Min(c.measure(v.wxCond, 14, fMedium), condMaxW)
		c.textFit(v.wxCond, R-cw, 54, cw, 18, 14, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	}

	// Город · очередь + плашка статуса
	ly := 106.0
	wxPin(c, p+7, ly+14, 7.5, cMuted)
	pillW := panelPillW(c, shownStatus(v))
	if !classicLook() {
		pillW = themePanelPillW(c, shownStatus(v))
	}
	pillX := R - pillW
	if classicLook() {
		panelPill(c, pillX, ly, statusTitle(v), panelAccent(v))
	} else {
		drawThemePill(c, pillX, ly, shownStatus(v), panelAccent(v))
	}
	c.textFit(shownCity(v), p+22, ly+4, pillX-10-(p+22), 20, 15, fMedium, cText, DT_LEFT|DT_SINGLELINE)

	// Отсчёт до события
	cyr := 152.0
	wxClockGlyph(c, p+13, cyr+23, 13, cAmber)
	big := 30.0
	if themeLook() == lookTechno {
		big = 34
	}
	c.textDisplay(themeBig(v), p+36, cyr, R-(p+36), 38, big, fBold, cText, DT_LEFT|DT_SINGLELINE)
	subY := cyr + 36
	if themeLook() == lookTechno {
		subY = cyr + 43
	}
	c.textFit(nextEventText(v), p+36, subY, R-(p+36), 18, 14, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)

	// Шкала по часам
	by := 228.0
	if classicLook() {
		panelBars(c, p, by, w-2*p, 34, v)
	} else {
		drawThemeBars(c, p, by, w-2*p, 34, v)
	}
	hourLabelsAtS(c, p, by+40, w-2*p, 11, v, []int{0, 6, 12, 18, 24})

	// Панель «Очередь отключений»
	panelQueue(c, w, h, 300.0, v)
}

// layoutPanelSlate — матовая карточка: отсчёт и шкала внутри отдельной панели.
func layoutPanelSlate(c canvas, w, h float64, v view) {
	now := clock()
	p := 18.0
	R := w - p

	clk := now.Format("15:04")
	clockW := c.measure(clk, 58, fBold)
	c.textFit(clk, p, 8, clockW+6, 66, 58, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(ruDate(now), p, 80, clockW+90, 20, 14.5, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)

	if v.wxOK {
		dividerX := p + clockW + 22
		c.line(dividerX, 16, dividerX, 92, 1, lighten(cBorder, 0.18), 120)
		tw := c.measure(v.wxTemp, 30, fBold)
		tempX := R - tw
		const iconSize = 54.0
		iconX := tempX - iconSize - 8
		setAnimIcon(v.wxIcon, iconX, 10, iconSize, iconSize)
		c.textFit(v.wxTemp, tempX, 16, tw+4, 38, 30, fBold, cText, DT_LEFT|DT_SINGLELINE)
		condMaxW := R - (iconX + iconSize + 8)
		cw := math.Min(c.measure(v.wxCond, 14, fMedium), condMaxW)
		c.textFit(v.wxCond, R-cw, 54, cw, 18, 14, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	}

	ly := 106.0
	wxPin(c, p+7, ly+14, 7.5, cMuted)
	pillW := panelPillW(c, statusTitle(v))
	pillX := R - pillW
	panelPill(c, pillX, ly, statusTitle(v), panelAccent(v))
	c.textFit(cityQueue(v), p+22, ly+4, pillX-10-(p+22), 20, 15, fMedium, cText, DT_LEFT|DT_SINGLELINE)

	py, ph := 148.0, 138.0
	if probe != nil {
		probe("card:inner", p, py, w-2*p, ph)
	}
	c.roundA(p, py+1.4, w-2*p, ph, 16, 0x000000, 55)
	c.roundGrad(p, py, w-2*p, ph, 16, 0x252C36, 0x1A2028, 255)
	c.borderA(p+0.5, py+0.5, w-2*p-1, ph-1, 16, 0x4A5564, 180, 1.1)

	ip := p + 14
	cyr := py + 10
	wxClockGlyph(c, ip+13, cyr+22, 13, cAmber)
	c.textFit(bigValue(v), ip+36, cyr, R-ip-36, 34, 28, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(nextEventText(v), ip+36, cyr+34, R-ip-36, 18, 13.5, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)
	panelBars(c, ip, py+78, w-2*ip, 28, v)
	hourLabelsAtS(c, ip, py+110, w-2*ip, 11, v, []int{0, 6, 12, 18, 24})

	panelQueue(c, w, h, 300.0, v)
}

// panelQueue — карточка «Очередь отключений» снизу панели.
func panelQueue(c canvas, w, h, qpY float64, v view) {
	p := 18.0
	R := w - p
	qpH := h - p - qpY
	if probe != nil {
		probe("card:queue", p, qpY, w-2*p, qpH)
	}
	fillTop, fillBot := lighten(cTrack, 0.04), darken(cTrack, 0.18)
	rim := lighten(cBorder, 0.1)
	if !classicLook() {
		fillTop, fillBot, rim = themeQueueFill()
	} else if activePanelStyle() == 3 {
		fillTop, fillBot = 0x1A1230, 0x100A20
	}
	c.roundA(p, qpY+1.4, w-2*p, qpH, 15, 0x000000, 70)
	c.roundGrad(p, qpY, w-2*p, qpH, 15, fillTop, fillBot, 255)
	if classicLook() && activePanelStyle() == 5 {
		rim = 0x4AA8FF
		c.glow(w*0.5, qpY+qpH*0.55, w*0.42, 0x3A7CFF, 22)
	}
	if classicLook() && activePanelStyle() == 3 {
		// сплошная светлая кромка: окна города не должны рвать контур
		rim = 0xD2B8FF
		c.borderA(p+0.5, qpY+0.5, w-2*p-1.0, qpH-1.0, 15, rim, 255, 1.45)
	} else {
		c.borderA(p+0.4, qpY+0.4, w-2*p-0.8, qpH-0.8, 15, rim, 210, 1.2)
	}
	wxListGlyph(c, p+19, qpY+19, 6.5, cMuted)
	c.textFit("Очередь отключений", p+38, qpY+7, w-2*p-38-28, 20, 14.5, fSemibold, cText, DT_LEFT|DT_SINGLELINE)
	wxChevron(c, R-16, qpY+19, 6.5, cMuted)
	panelLegend(c, p+11, qpY+34, w-2*p-22, v)
}

// layoutPanelRing — вариант «часы-кольцо» (фон #5): большие часы в неоновом
// кольце слева; погода, статус и отсчёт справа; ниже — шкала и список.
func layoutPanelRing(c canvas, w, h float64, v view) {
	now := clock()
	p := 18.0
	R := w - p
	cx, cy, rr := 104.0, 106.0, 98.0

	ringClock(c, cx, cy, rr)
	c.textFit(now.Format("15:04"), cx-92, cy-30, 184, 50, 40, fBold, cText, DT_CENTER|DT_SINGLELINE)
	c.textFit(ruDateShort(now), cx-88, cy+18, 176, 16, 12.5, fMedium, cMuted, DT_CENTER|DT_SINGLELINE)

	x0 := 214.0
	if v.wxOK {
		tw := c.measure(v.wxTemp, 30, fBold)
		cw := c.measure(v.wxCond, 14, fMedium)
		blockW := math.Max(tw, cw)
		const iconSz = 54.0
		iconX := R - blockW - iconSz - 10
		if iconX < x0 {
			iconX = x0
		}
		setAnimIcon(v.wxIcon, iconX, 18, iconSz, iconSz)
		if probe != nil {
			probe("wxicon", iconX+iconSz*0.14, 18+iconSz*0.14, iconSz*0.72, iconSz*0.7)
		}
		c.textFit(v.wxTemp, R-tw, 22, tw+4, 38, 30, fBold, cText, DT_LEFT|DT_SINGLELINE)
		c.textFit(v.wxCond, R-cw, 62, cw+4, 18, 14, fMedium, cMuted, DT_LEFT|DT_SINGLELINE)
	}
	wxPin(c, x0+7, 100, 7.5, cMuted)
	c.textFit(cityQueue(v), x0+22, 90, R-(x0+22), 20, 15, fMedium, cText, DT_LEFT|DT_SINGLELINE)
	panelPill(c, x0, 116, statusTitle(v), panelAccent(v))

	cyr := 156.0
	wxClockGlyph(c, x0+11, cyr+22, 13, cAmber)
	c.textFit(bigValue(v), x0+33, cyr, R-(x0+33), 36, 28, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(nextEventText(v), x0+33, cyr+34, R-(x0+33), 18, 13.5, fMedium, cAmber, DT_LEFT|DT_SINGLELINE)

	by := 214.0
	panelBars(c, p, by, w-2*p, 32, v)
	hourLabelsAtS(c, p, by+38, w-2*p, 11, v, []int{0, 6, 12, 18, 24})

	panelQueue(c, w, h, 282.0, v)
}

// ringClock — большое яркое неоновое кольцо (голубой→фиолетовый) для часов.
func ringClock(c canvas, cx, cy, r float64) {
	c.glow(cx, cy, r*1.78, 0x3A78FF, 78)
	c.glow(cx, cy, r*1.52, 0x6A5CFF, 56)
	c.glow(cx-r*0.35, cy+r*0.2, r*0.96, 0x7A5CFF, 52)
	c.glow(cx+r*0.4, cy-r*0.25, r*0.90, 0x2FD0FF, 58)
	c.circleA(cx, cy, r-8, 0x070B12, 230)
	c.arc(cx, cy, r, 130, 200, 11, 0x2FB6FF, 255)
	c.arc(cx, cy, r, -70, 200, 11, 0x9A6BF5, 255)
	c.arc(cx, cy, r, 110, 70, 11, lighten(0x2FB6FF, 0.5), 200)
	c.ring(cx, cy, r-7, 1.4, 0xFFFFFF, 28)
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
