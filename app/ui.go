package main

// Общее для окна: статус, «кожа» (материал панелей и кнопок), настройки,
// меню очереди, уведомление, клики. Главный экран — aurora.go.

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	popupW    = 312.0
	alertW    = 344.0
	alertH    = 146.0
	settingsH = 640.0
	appVer    = "2.10"
)

const (
	cWhite  col = 0xFFFFFF
	cBlack  col = 0x000000
	cAccent col = 0x5B8DEF
	cGreen  col = 0x34D399
	cRed    col = 0xFF4D6D
	cAmber  col = 0xFFB020
)

var (
	view       = "main" // main | settings
	dropOpen   bool
	alertGlyph = icWarning
	dropX      float64 // правый край кнопки очереди — к нему прижато меню
)

// cityName — название выбранного города.
func cityName() string {
	mu.Lock()
	defer mu.Unlock()
	return cityLabel(cfg.City)
}

// animSec — время для живой анимации (в снимках — застывшее).
func animSec() float64 {
	if !snapNow.IsZero() {
		return 2.2
	}
	return float64(time.Now().UnixNano()%1e12) / 1e9
}

// pulse — плавная «пульсация» 0..1 с периодом p секунд.
func pulse(p float64) float64 { return 0.5 - 0.5*math.Cos(2*math.Pi*animSec()/p) }

func addHit(hs *[]hit, c canvas, x, y, w, h float64, id string) {
	*hs = append(*hs, hit{c.rect(x, y, w, h), id})
}

var measDC uintptr

func textW(s string, size float64, weight int) float64 {
	if s == "" {
		return 0
	}
	if measDC == 0 {
		measDC = call(pCreateCompatibleDC, 0)
	}
	if measDC == 0 {
		return 0
	}
	return canvas{dc: measDC}.measure(s, size, weight)
}

// strWidth — ширина строки. Если шрифт ещё не измерить (нет GDI), оценка с запасом,
// чтобы карточка скорее выросла, чем обрезала текст.
func strWidth(s string, size float64, weight int) float64 {
	if s == "" {
		return 0
	}
	if w := textW(s, size, weight); w > 0.5 {
		return w
	}
	return estTextW(s, size)
}

func estTextW(s string, size float64) float64 {
	w := 0.0
	for _, r := range s {
		switch {
		case r == ' ':
			w += size * 0.33
		case r > 0x7F:
			w += size * 0.68
		case r >= 'A' && r <= 'Z':
			w += size * 0.70
		case r >= '0' && r <= '9':
			w += size * 0.58
		default:
			w += size * 0.54
		}
	}
	return w
}

func ivText(iv []Interval) string {
	if len(iv) == 0 {
		return tr("без отключений")
	}
	var p []string
	for _, x := range iv {
		p = append(p, hhmm(x.A)+"–"+hhmm(x.B))
	}
	return strings.Join(p, ", ")
}

func hhmm(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// durS — длительность в минутах тем же форматом, что и в заголовке («1 ч 20 мин»).
func durS(m int) string { return durText(minutes(m)) }

// atT — «в 13:30» или «завтра в 13:30».
func atT(t, now time.Time) string {
	if dayKey(t) != dayKey(now) {
		if t.Hour() == 0 && t.Minute() == 0 && dayKey(t.Add(-time.Minute)) == dayKey(now) {
			return tr("в 24:00")
		}
		return tr("завтра в ") + t.Format("15:04")
	}
	return tr("в ") + t.Format("15:04")
}

// ---------- статус ----------

type stInfo struct {
	key, label, big, caption string
	since, until             time.Time
	hasUntil, off            bool
	skip                     bool // по графику отключение, а ноутбук от сети — свет есть
}

type mainData struct {
	in      stInfo
	q       string
	day     []Interval
	hasDay  bool
	upd     string
	src     string    // откуда график этого дня
	past    bool      // сегодня уже были отключения (скрыты)
	changed time.Time // облэнерго поменяло этот день для очереди
	odd     bool      // график выглядит странно
	nextDay bool      // на «Сегодня» показаны завтрашние отключения (сегодня их больше нет)
}

// todayView — если сегодня отключений больше нет, не считаем время до завтрашнего:
// крупно «Без отключений · до конца дня» (окно на «Сегодня», мини-виджет).
func todayView(in stInfo, now time.Time) stInfo {
	if u := in.until; in.hasUntil && !in.off && !in.skip &&
		dayKey(u) != dayKey(now) && dayKey(u.Add(-time.Minute)) != dayKey(now) {
		in.big, in.caption, in.hasUntil = tr("Без отключений"), tr("до конца дня"), false
	}
	return in
}

func statusInfo(now time.Time) stInfo {
	mu.Lock()
	q, s, errS, wm := cfg.Queue, sched, lastErr, cfg.WarnMin
	mu.Unlock()
	i := stInfo{key: "gray"}
	st := statusAt(s, q, now)
	// ноутбук знает правду лучше графика
	mu.Lock()
	skip, out := lightOverride(st)
	var outFrom time.Time
	if out != nil {
		outFrom = out.Start
	}
	mu.Unlock()
	switch {
	case q != "" && out != nil && !st.Off: // свет пропал не по графику (или дольше графика)
		i.key, i.label, i.off = "red", tr("Света нет · по ноутбуку"), true
		i.big = durText(now.Sub(outFrom))
		i.caption = tr("без света с ") + outFrom.Format("15:04") + tr(" · не по графику")
	case q != "" && skip && s != nil: // по графику должны были отключить, а свет есть
		i.key, i.label, i.skip = "green", tr("Свет есть · вопреки графику"), true
		i.big = tr("Не отключили")
		i.caption = tr("по графику до ") + hmT(st.Until, now) + tr(" · ноутбук от сети")
	case q == "":
		i.label, i.big, i.caption = tr("Не настроено"), tr("Выберите очередь"), tr("меню с номером очереди — вверху")
	case s == nil && errS != "":
		i.label, i.big, i.caption = tr("Нет связи"), tr("Нет данных"), errS
	case s == nil:
		i.label, i.big, i.caption = tr("Загрузка"), tr("Загружаю…"), tr("сайт облэнерго")
	case !st.Known:
		i.label, i.big, i.caption = tr("Нет графика"), tr("Графика нет"), tr("облэнерго ещё не опубликовало")
	case st.Off:
		i.key, i.label, i.off, i.hasUntil = "red", tr("Света нет"), true, true
		i.until = st.Until
		i.big, i.caption = durText(st.Until.Sub(now)), tr("до включения ")+atT(st.Until, now)
		for _, b := range timeline(s, q, now) {
			if !now.Before(b.Start) && now.Before(b.End) {
				i.since = b.Start
			}
		}
	case st.HasUntil:
		i.key, i.label, i.hasUntil = "green", tr("Свет есть"), true
		if st.Until.Sub(now) <= time.Duration(wm)*time.Minute {
			i.key, i.label = "amber", tr("Скоро отключение")
		}
		i.until = st.Until
		i.big, i.caption = durText(st.Until.Sub(now)), tr("до отключения ")+atT(st.Until, now)
		i.since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		for _, b := range timeline(s, q, now) {
			if !b.End.After(now) {
				i.since = b.End
			}
		}
	default:
		i.key, i.label, i.big, i.caption = "green", tr("Свет есть"), tr("Весь день"), tr("отключений больше нет")
	}
	return i
}

func gather(now time.Time) mainData {
	d := mainData{in: statusInfo(now)}
	if tab == 0 { // «Сегодня» — только про сегодня: отсчёт до завтра живёт на «Завтра»
		d.in = todayView(d.in, now)
	}
	mu.Lock()
	q, s := cfg.Queue, sched
	mu.Unlock()
	d.q = q
	if s != nil {
		d.upd = s.Updated.Format("15:04")
		var dd *Day
		if tab == 0 && s.Today != nil && s.Today.Date == dayKey(now) {
			dd = s.Today
		}
		if tab == 1 && s.Tomorrow != nil && s.Tomorrow.Date == dayKey(now.AddDate(0, 0, 1)) {
			dd = s.Tomorrow
		}
		if dd != nil {
			d.src = dd.Source
			d.changed = dd.Changed[q]
			d.odd = dd.Odd
			if q != "" {
				d.day, d.hasDay = mergeIv(append([]Interval(nil), dd.Q[q]...)), true
				if tab == 0 { // для подписи «больше отключений нет», шкала показывает сутки целиком
					nm := now.Hour()*60 + now.Minute()
					left := 0
					for _, iv := range d.day {
						if iv.B > nm {
							left++
						}
					}
					d.past = left == 0 && len(d.day) > 0
				}
			}
		}
	}
	return d
}

// emptyText — что показать, когда отключений в списке нет.
func emptyText(d mainData) (string, bool) {
	switch {
	case d.q == "":
		return tr("Очередь не выбрана"), false
	case !d.hasDay && tab == 1:
		return tr("График на завтра ещё не опубликован"), false
	case !d.hasDay:
		return tr("Графика на сегодня пока нет"), false
	}
	if tab == 0 && d.past {
		return tr("Больше отключений сегодня нет ✓"), true
	}
	return tr("Без отключений ✓"), true
}

// ---------- «кожа»: материал панелей и кнопок ----------

type skin struct {
	text, sub, dim col
	panel          func(c canvas, W, H, R float64)
	card           func(c canvas, x, y, w, h, r float64)
	btn            func(c canvas, x, y, w, h float64, hot, active bool)
	menu           func(c canvas, x, y, w, h float64)
	sel            func(c canvas, x, y, w, h float64)
	selText        col
	on             col
}

func curSkin() skin { return auroraSkin() }

// ---------- верхняя часть: шапка с меню очереди и настройками ----------

// header рисует кнопку очереди и шестерёнку; возвращает левый край кнопки очереди.
func header(c canvas, sk skin, W float64, q string, y, bh float64) float64 {
	ql := q
	if q == "" {
		ql = tr("Очередь")
	}
	qw := textW(ql, 12.5, fSemibold) + 48
	gx := W - 16 - bh
	qx := gx - 8 - qw
	if isPinned() { // значок-кнопка «закреплено» между очередью и настройками
		px := gx - 8 - bh
		qx = px - 8 - qw
		p := animP(pinT0, 380*time.Millisecond)
		dy := -10 * (1 - p) // булавка «втыкается» сверху
		if p < 1 && motionOn {
			c.blob(px+bh/2, y+bh/2, bh, bh, cAccent, uint8(200*(1-p)))
			boltSparksAt(c, px+bh/2, y+bh/2, cAccent, p)
		}
		c.roundA(px, y, bh, bh, bh/2, cAccent, 70)
		c.borderA(px+0.5, y+0.5, bh-1, bh-1, bh/2, cAccent, 200, 1)
		if hover == "pin" {
			c.roundA(px, y, bh, bh, bh/2, cWhite, 30)
		}
		c.glyph(icPinned, px, y+dy, bh, bh, 11, cWhite)
		addHit(&popHits, c, px, y, bh, bh, "pin")
	}
	sk.btn(c, qx, y, qw, bh, hover == "drop", dropOpen)
	c.text(ql, qx+15, y, qw-32, bh, 12.5, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
	c.glyph(icChevron, qx+qw-28, y, 16, bh, 7.5, sk.sub)
	addHit(&popHits, c, qx, y, qw, bh, "drop")
	dropX = qx + qw
	sk.btn(c, gx, y, bh, bh, hover == "settings", false)
	c.glyph(icSettings, gx, y, bh, bh, 11.5, sk.text)
	addHit(&popHits, c, gx, y, bh, bh, "settings")
	return qx
}

// ---------- главный экран ----------

func popupHeight() float64 {
	if view == "alert" {
		return noticeHeight()
	}
	if view == "settings" || view == "cities" {
		return settingsHeight()
	}
	if view == "stats" {
		return statsHeight()
	}
	if view == "usage" {
		return usageHeight()
	}
	d := gather(clock())
	h := auroraHeight(d)
	if placesOpen { // окно вырастает под меню адресов
		h = math.Max(h, 56+placesMenuH()+30)
	}
	if dropOpen { // и под меню города и очереди
		h = math.Max(h, 56+dropH()+20)
	}
	return h
}

func drawPopup(c canvas) {
	popHits = nil
	W, H := popupW, popupHeight()
	if popL != nil && popL.vis {
		H = popL.curH() // высота в середине плавного изменения
	} else if snapH > 0 {
		H = snapH
	}
	sk := curSkin()
	sk.panel(c, W, H, 24)
	if view == "alert" {
		drawNotice(c, W, H, &popHits)
		return
	}
	if view == "cities" {
		drawCities(c, sk, W, H)
		return
	}
	if view == "settings" {
		drawSettings(c, sk, W, H)
		return
	}
	if view == "stats" {
		drawStatsView(c, sk, W, H)
		return
	}
	if view == "usage" {
		drawUsageView(c, sk, W, H)
		return
	}
	d := gather(clock())
	drawAuroraMain(c, sk, W, H, d)
	drawStrike(c, W, H, auroraPal()[2])
	if dropOpen {
		drawDropdown(c, sk, d.q, W, H)
	}
	if placesOpen {
		drawPlaces(c, sk, W, H)
	}
	drawLift(c, popL, W, H, 24)
}

// ---------- меню очереди ----------

const dropW = 222.0

// dropH — высота меню города и очереди (у Киева групп больше).
func dropH() float64 {
	mu.Lock()
	city := cityID(cfg.City)
	mu.Unlock()
	n := len(queuesFor(city))
	if n > 12 {
		return 34 + 38 + 18 + float64((n+4)/5)*26 + 10
	}
	return 34 + 38 + float64((n+1)/2)*30 + 10
}

func drawDropdown(c canvas, sk skin, q string, W, H float64) {
	mu.Lock()
	city := cityID(cfg.City)
	mu.Unlock()
	qs := queuesFor(city)
	w, cols, itemH := dropW, 2, 30.0
	if len(qs) > 12 { // Киев: много групп — сеткой помельче
		cols, itemH = 5, 26
	}
	itemW := (w - 18 - float64(cols-1)*4) / float64(cols)
	h := dropH()
	dp := animP(dropT0, 200*time.Millisecond)
	x, y := math.Min(dropX, W-12)-w, 56.0-8*(1-dp) // меню выезжает из-под кнопки
	popHits = nil                                  // пока меню открыто, активны только его пункты
	sk.menu(c, x, y, w, h)
	c.text(tr("Город и очередь"), x+14, y+8, w-28, 22, 10.5, fSemibold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	// город — одна кнопка: полный список открывается отдельным экраном
	cx, cy := x+9, y+34.0
	cw := w - 18
	sk.btn(c, cx, cy, cw, 30, hover == "citypick", false)
	c.marquee(cityLabel(city), cx+12, cy, cw-36, 30, 11.5, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
	c.glyph(icChevron, cx+cw-26, cy, 18, 30, 8, sk.sub)
	addHit(&popHits, c, cx, cy, cw, 30, "citypick")
	if len(qs) > 12 {
		c.text(tr("Группа — по адресу на yasno.ua"), x+14, y+34+34, w-28, 16, 9, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	}
	top := y + 34 + 38
	if len(qs) > 12 {
		top += 18
	}
	for i, qq := range qs {
		ix := x + 9 + float64(i%cols)*(itemW+4)
		iy := top + float64(i/cols)*itemH
		id := "q:" + qq
		tc := sk.text
		if qq == q {
			sk.sel(c, ix, iy+2, itemW, itemH-4)
			tc = sk.selText
		} else if hover == id {
			sk.btn(c, ix, iy+2, itemW, itemH-4, true, false)
		}
		fs := 12.0
		if cols > 2 {
			fs = 11
		}
		c.text(qq, ix, iy, itemW, itemH, fs, fSemibold, tc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		addHit(&popHits, c, ix, iy, itemW, itemH, id)
	}
	addHit(&popHits, c, x, y, w, h, "dropbody")
	addHit(&popHits, c, 0, 0, W, H, "dropclose")
}

// ---------- настройки ----------

// settingsContentH — высота всех разделов настроек (3 раздела, 20 строк).
const settingsContentH = 3*(22+12) + 20*44.0

// settingsHeight — сколько влезает: не выше settingsH и экрана; остальное прокручивается.
func settingsHeight() float64 {
	wa := workArea()
	full := 62 + settingsContentH + 36
	return math.Min(full, math.Min(settingsH, float64(wa.Bottom-wa.Top)/scale-24))
}

var (
	setScroll, setScrollT float64 // прокрутка настроек: текущая (плавная) и цель
	setScrollAt           time.Time

	cityFrom                string // куда вернуться из выбора города: settings | main
	cityQuery               string // строка поиска
	cityScroll, cityScrollT float64
	cityScrollAt            time.Time
)

// scrollSettings — колесо мыши или стрелки.
func scrollSettings(d float64) {
	setScrollT += d
	startAnim()
}

func drawSettings(c canvas, sk skin, W, H float64) {
	mu.Lock()
	warn, wmin, pw, noTom, th, pinned := cfg.Warn, cfg.WarnMin, cfg.Power, cfg.NoTomorrow, cityID(cfg.City), cfg.Pinned
	mini, charge, snd, quiet := cfg.Mini, cfg.ChargeRemind, cfg.Sound, cfg.Quiet
	cpct := chargeLimit()
	if snd == "" {
		snd = "loud"
	}
	upd := ""
	if sched != nil {
		upd = sched.Updated.Format("15:04")
	}
	busy := fetching
	mu.Unlock()

	sk.btn(c, 16, 16, 34, 34, hover == "back", false)
	c.glyph(icBack, 16, 16, 34, 34, 10.5, sk.text)
	addHit(&popHits, c, 16, 16, 34, 34, "back")
	c.text(tr("Настройки"), 60, 16, 200, 34, 14, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)

	const rh = 44.0
	x0, cw := 16.0, W-32
	// прокрутка: плавно догоняем цель, не выходя за края
	viewTop, viewH := 58.0, H-58-48
	maxS := math.Max(0, settingsContentH+4-viewH)
	setScrollT = math.Max(0, math.Min(setScrollT, maxS))
	if dt := time.Since(setScrollAt).Seconds(); dt < 0.2 && motionOn {
		setScroll += (setScrollT - setScroll) * (1 - math.Exp(-dt*16))
	} else {
		setScroll = setScrollT
	}
	if math.Abs(setScroll-setScrollT) < 0.3 {
		setScroll = setScrollT
	}
	setScrollAt = time.Now()
	c.clip(0, viewTop, W, viewH)
	n0 := len(popHits)
	y := 62.0 - setScroll
	section := func(t string, rows int) float64 {
		c.text(t, x0+6, y, 200, 20, 10.5, fSemibold, sk.dim, DT_SINGLELINE|DT_VCENTER)
		y += 22
		top := y
		sk.card(c, x0, y, cw, rh*float64(rows), 16)
		for i := 1; i < rows; i++ {
			c.roundA(x0+14, y+rh*float64(i), cw-28, 1, 0, cWhite, 30)
		}
		y += rh*float64(rows) + 12
		return top
	}
	label := func(ry float64, t, sub string) {
		if sub == "" {
			c.text(t, x0+14, ry, cw-90, rh, 12, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER)
			return
		}
		c.text(t, x0+14, ry+5, cw-90, 18, 12, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER)
		c.marquee(sub, x0+14, ry+22, cw-70, 16, 10.5, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
	}
	toggle := func(ry float64, id string, on bool) {
		tx, ty := x0+cw-14-40, ry+(rh-22)/2
		// ручка переезжает, подложка наливается цветом; при включении — искра
		p := animP(togT[id], 220*time.Millisecond)
		f := p
		if !on {
			f = 1 - p
		}
		c.roundA(tx, ty, 40, 22, 11, cWhite, 46)
		c.borderA(tx+0.5, ty+0.5, 39, 21, 10.5, cWhite, uint8(70*(1-f)), 1)
		c.roundA(tx, ty, 40, 22, 11, sk.on, uint8(255*f))
		kx := tx + 11 + 18*f
		if on && p < 1 && motionOn {
			c.blob(kx, ty+11, 16, 16, sk.on, uint8(220*(1-p)))
			boltSparksAt(c, kx, ty+11, sk.on, p)
		}
		c.circleA(kx, ty+12, 8.5, cBlack, uint8(50*f))
		c.circleA(kx, ty+11, 8.5-0.5*(1-f), cWhite, uint8(210+45*f))
		if hover == id {
			c.roundA(x0+2, ry+2, cw-4, rh-4, 12, cWhite, 14)
		}
		addHit(&popHits, c, x0, ry, cw, rh, id)
	}
	segmented := func(ry, w float64, labels, ids []string, cur string) {
		sx, sy, sh := x0+cw-12-w, ry+(rh-30)/2, 30.0
		c.roundA(sx, sy, w, sh, 15, cBlack, 46)
		iw := (w - 6) / float64(len(labels))
		for i, l := range labels {
			ix := sx + 3 + float64(i)*iw
			tc := sk.sub
			if ids[i] == cur {
				sk.btn(c, ix, sy+3, iw, sh-6, false, true)
				tc = sk.text
			} else if hover == ids[i] {
				tc = sk.text
			}
			c.text(l, ix, sy, iw, sh, 11.5, fSemibold, tc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
			addHit(&popHits, c, ix, sy, iw, sh, ids[i])
		}
	}

	r := section(tr("Адрес"), 3)
	label(r, tr("Название"), "")
	{ // кнопка-название: щелчок — следующее название из списка
		nm := placeName() + "  ↻"
		bw := math.Min(textW(nm, 11.5, fSemibold)+28, cw-120) // не наезжаем на подпись «Название»
		bx, by := x0+cw-12-bw, r+(rh-30)/2
		sk.btn(c, bx, by, bw, 30, hover == "plname", false)
		c.text(nm, bx, by, bw, 30, 11.5, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_CENTER|DT_END_ELLIPSIS)
		addHit(&popHits, c, x0, r, cw, rh, "plname")
	}
	r += rh
	{ // город — строка как «Название»: область слева, выбранный город таблеткой справа
		nm := cityLabel(th)
		bw := math.Min(textW(nm, 11.5, fSemibold)+36, cw-130)
		if bw < 72 {
			bw = 72
		}
		c.text(tr("Город"), x0+14, r+5, cw-bw-28, 18, 12, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		c.marquee(cityOblast(th), x0+14, r+22, cw-bw-28, 16, 10.5, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
		bx, by := x0+cw-12-bw, r+(rh-30)/2
		sk.btn(c, bx, by, bw, 30, hover == "citypick", false)
		c.text(nm, bx+8, by, bw-28, 30, 11.5, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		c.glyph(icChevron, bx+bw-22, by, 16, 30, 8, sk.sub)
		addHit(&popHits, c, x0, r, cw, rh, "citypick")
	}
	r += rh
	c.marquee(tr("Отображение графика"), x0+14, r, cw-168, rh, 12, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER)
	segmented(r, 148, []string{tr("Шкала"), tr("Коло")}, []string{"ch:bar", "ch:ring"}, "ch:"+chartMode())

	r = section(tr("Уведомления"), 8)
	label(r, tr("Предупреждать об отключении"), tr("Окно со звуком заранее"))
	toggle(r, "sw:warn", warn)
	label(r+rh, tr("За сколько минут"), "")
	segmented(r+rh, 120, []string{"15", "30", "60"}, []string{"wm:15", "wm:30", "wm:60"}, fmt.Sprintf("wm:%d", wmin))
	label(r+2*rh, tr("Новый график и изменения"), tr("График на завтра и переносы отключений"))
	toggle(r+2*rh, "sw:tom", !noTom)
	label(r+3*rh, tr("Следить за питанием"), tr("Сверять уход на батарею с графиком"))
	toggle(r+3*rh, "sw:power", pw)
	label(r+4*rh, tr("Напомнить зарядить ноутбук"), tr("За час до отключения"))
	toggle(r+4*rh, "sw:charge", charge)
	label(r+5*rh, tr("Если заряд ниже"), "")
	segmented(r+5*rh, 138, []string{"50%", "80%", "95%"}, []string{"cp:50", "cp:80", "cp:95"}, fmt.Sprintf("cp:%d", cpct))
	label(r+6*rh, tr("Звук"), "")
	segmented(r+6*rh, 204, []string{tr("Нет"), tr("Мягкий"), tr("Громкий")}, []string{"snd:off", "snd:soft", "snd:loud"}, "snd:"+snd)
	label(r+7*rh, tr("Тихие часы"), tr("С 23:00 до 07:00 — без звука"))
	toggle(r+7*rh, "sw:quiet", quiet)

	r = section(tr("Система"), 9)
	label(r, tr("Язык"), "")
	segmented(r, 168, []string{"Рус", "Укр", "Eng"}, []string{"lang:ru", "lang:uk", "lang:en"}, "lang:"+curLang())
	r += rh
	label(r, tr("Закрепить поверх окон"), tr("Окно не прячется при клике мимо"))
	toggle(r, "sw:pin", pinned)
	r += rh
	label(r, tr("Мини-виджет"), tr("Плашка с отсчётом поверх окон"))
	toggle(r, "sw:mini", mini)
	r += rh
	label(r, tr("Запускать вместе с Windows"), "")
	toggle(r, "sw:auto", autoOn)
	r += rh
	label(r, tr("Использование ПК"), tr("Программы, игры и сайты"))
	toggle(r, "sw:usage", usageOn())
	r += rh
	{ // кнопка: экран статистики ПК
		label(r, tr("Статистика ПК"), tr("Графики по часам и дням"))
		bw := textW(tr("Открыть"), 11.5, fSemibold) + 34
		bx, by := x0+cw-12-bw, r+(rh-30)/2
		sk.btn(c, bx, by, bw, 30, hover == "usage", false)
		c.text(tr("Открыть")+" ›", bx, by, bw, 30, 11.5, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		addHit(&popHits, c, x0, r, cw, rh, "usage")
	}
	sub := tr("Обновлено в ") + upd
	if upd == "" {
		sub = tr("Нет данных")
	}
	if busy {
		sub = tr("Обновляю…")
	}
	label(r+rh, tr("Обновить график"), sub)
	bx := x0 + cw - 14 - 32
	sk.btn(c, bx, r+rh+(rh-32)/2, 32, 32, hover == "refresh", false)
	c.glyph(icRefresh, bx, r+rh+(rh-32)/2, 32, 32, 10.5, sk.text)
	addHit(&popHits, c, x0, r+rh, cw, rh, "refresh")

	label(r+2*rh, tr("Обновлять автоматически"), tr("Новые версии ставятся ночью сами"))
	toggle(r+2*rh, "sw:autoupd", !cfg.NoAutoUpdate)
	{ // обновление программы: состояние и кнопка
		usub, ubtn, uid := updStatus()
		label(r+3*rh, tr("Обновление программы"), usub)
		if ubtn != "" {
			ubw := textW(ubtn, 11.5, fSemibold) + 24
			ubx, uby := x0+cw-12-ubw, r+3*rh+(rh-30)/2
			sk.btn(c, ubx, uby, ubw, 30, hover == uid, false)
			c.text(ubtn, ubx, uby, ubw, 30, 11.5, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
			if uid != "" {
				addHit(&popHits, c, ubx, uby, ubw, 30, uid)
			}
		}
	}
	c.unclip()
	// то, что прокручено за край, не нажимается
	keep := popHits[:n0]
	for _, h := range popHits[n0:] {
		if cy := float64(h.r.Top+h.r.Bottom) / 2; cy >= px(viewTop) && cy <= px(viewTop+viewH) {
			keep = append(keep, h)
		}
	}
	popHits = keep
	if maxS > 0 { // полоска прокрутки
		th := viewH * viewH / (settingsContentH + 4)
		ty := viewTop + (viewH-th)*setScroll/maxS
		c.roundA(W-7, ty, 3, th, 1.5, cWhite, 70)
	}

	fy := H - 34
	ec := sk.sub
	if hover == "exit" {
		ec = 0xFF8FA3
	}
	et := tr("Выйти из программы")
	if time.Since(exitArm) < 4*time.Second {
		et, ec = tr("Нажмите ещё раз — предупреждений не будет"), 0xFF8FA3
	}
	ew := textW(et, 11.5, fRegular)
	c.text(et, x0+6, fy, ew+4, 22, 11.5, fRegular, ec, DT_SINGLELINE|DT_VCENTER)
	addHit(&popHits, c, x0, fy-4, ew+12, 30, "exit")
	if time.Since(exitArm) >= 4*time.Second {
		c.text(tr("версия ")+appVer, W/2, fy, W/2-22, 22, 10.5, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
	}
}

// ---------- выбор города ----------

const cityRowH = 52.0

func scrollCities(d float64) {
	cityScrollT += d
	startAnim()
}

func openCities() {
	if view != "cities" {
		cityFrom = view
	}
	if cityFrom == "" || cityFrom == "cities" || cityFrom == "alert" {
		cityFrom = "settings"
	}
	cityQuery = ""
	cityScroll, cityScrollT = 0, 0
	view = "cities"
	dropOpen, placesOpen = false, false
}

func closeCities() {
	if cityFrom == "" {
		cityFrom = "settings"
	}
	view = cityFrom
	cityQuery = ""
	cityScroll, cityScrollT = 0, 0
}

// drawCities — экран «Выбор города»: поиск и список областей в том же окне, что и настройки.
func drawCities(c canvas, sk skin, W, H float64) {
	mu.Lock()
	cur := cityID(cfg.City)
	mu.Unlock()
	list := filteredCities(cityQuery)

	sk.btn(c, 16, 16, 34, 34, hover == "back", false)
	c.glyph(icBack, 16, 16, 34, 34, 10.5, sk.text)
	addHit(&popHits, c, 16, 16, 34, 34, "back")
	c.text(tr("Выбор города"), 60, 16, W-76, 34, 14, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)

	sx, sy, sh, sw := 16.0, 60.0, 40.0, W-32
	c.roundA(sx, sy, sw, sh, 14, cBlack, 40)
	c.borderA(sx+0.5, sy+0.5, sw-1, sh-1, 13.5, cWhite, 40, 1)
	c.glyph(icSearch, sx+4, sy, 32, sh, 11, sk.dim)
	ph := cityQuery
	pc := sk.text
	if ph == "" {
		ph, pc = tr("Поиск города или области…"), sk.dim
	}
	c.text(ph, sx+36, sy, sw-48, sh, 12, fRegular, pc, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	if cityQuery != "" && pulse(1.2) > 0.45 {
		tw := textW(cityQuery, 12, fRegular)
		if tw > sw-52 {
			tw = sw - 52
		}
		c.roundA(sx+36+tw+1, sy+12, 1.5, 16, 0.5, sk.text, 200)
	}
	addHit(&popHits, c, sx, sy, sw, sh, "citysearch")

	viewTop := sy + sh + 10
	viewH := H - viewTop - 36
	contentH := float64(len(list)) * cityRowH
	if len(list) == 0 {
		contentH = 44
	}
	maxS := math.Max(0, contentH-viewH)
	cityScrollT = math.Max(0, math.Min(cityScrollT, maxS))
	if dt := time.Since(cityScrollAt).Seconds(); dt < 0.2 && motionOn {
		cityScroll += (cityScrollT - cityScroll) * (1 - math.Exp(-dt*16))
	} else {
		cityScroll = cityScrollT
	}
	if math.Abs(cityScroll-cityScrollT) < 0.3 {
		cityScroll = cityScrollT
	}
	cityScrollAt = time.Now()

	c.clip(0, viewTop, W, viewH)
	n0 := len(popHits)
	cardX, cardW := 16.0, W-32
	if len(list) == 0 {
		c.text(tr("Ничего не найдено"), cardX+8, viewTop+8-cityScroll, cardW-16, 28, 12, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
	} else {
		sk.card(c, cardX, viewTop-cityScroll, cardW, contentH, 16)
		for i, info := range list {
			ry := viewTop - cityScroll + float64(i)*cityRowH
			id := "pick:" + info.ID
			if i > 0 {
				c.roundA(cardX+14, ry, cardW-28, 1, 0, cWhite, 26)
			}
			if info.ID == cur {
				c.roundA(cardX+6, ry+6, cardW-12, cityRowH-10, 12, cGreen, 36)
				c.glyph(icCheck, cardX+cardW-36, ry, 28, cityRowH, 11, cGreen)
			} else if hover == id {
				c.roundA(cardX+6, ry+4, cardW-12, cityRowH-8, 12, cWhite, 16)
			}
			c.text(tr(info.Name), cardX+16, ry+6, cardW-58, 22, 13, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
			c.text(tr(info.Oblast), cardX+16, ry+26, cardW-58, 18, 10.5, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
			addHit(&popHits, c, cardX, ry, cardW, cityRowH, id)
		}
	}
	c.unclip()
	keep := popHits[:n0]
	for _, h := range popHits[n0:] {
		if cy := float64(h.r.Top+h.r.Bottom) / 2; cy >= px(viewTop) && cy <= px(viewTop+viewH) {
			keep = append(keep, h)
		}
	}
	popHits = keep
	if maxS > 0 {
		th := math.Max(24, viewH*viewH/contentH)
		ty := viewTop + (viewH-th)*cityScroll/maxS
		c.roundA(W-7, ty, 3, th, 1.5, cWhite, 70)
	}
	foot := trf("%d областей · energy-ua.info", len(cityCatalog))
	c.text(foot, 16, H-30, W-32, 20, 10.5, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
}

// ---------- окно-предупреждение ----------

// drawAlert — прежний отдельный кадр (снимки). Живые уведомления рисуются в окне виджета.
func drawAlert(c canvas) {
	alertHits = nil
	drawNotice(c, alertW, alertH, &alertHits)
}

const (
	noticeTitleY    = 38.0
	noticeTitleH    = 24.0
	noticeBtnH      = 32.0
	noticeBtnBottom = 14.0
	noticeGapBtn    = 16.0 // воздух между текстом и кнопкой «Понятно»
	noticeLineH     = 18.0
	noticeTextX     = 46.0
	noticeRight     = 16.0
	noticeMaxH      = 560.0
)

type noticeLayout struct {
	H       float64
	badgeY  []float64
	badgeH  []float64
	bodyY   float64
	lineY   []float64
	lineH   []float64
	buttonY float64
	bullets bool
	textW   float64
}

// wrapLines — сколько строк займёт текст шириной width.
func wrapLines(s string, width, size float64, weight int) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if width <= 1 {
		return 1
	}
	lines := 1
	w := 0.0
	space := strWidth(" ", size, weight)
	for _, word := range strings.Fields(s) {
		ww := strWidth(word, size, weight)
		if ww > width {
			if w > 0 {
				lines++
			}
			extra := int(math.Ceil(ww / width))
			if extra < 1 {
				extra = 1
			}
			lines += extra - 1
			w = math.Mod(ww, width)
			if w == 0 {
				w = width
			}
			continue
		}
		if w > 0 && w+space+ww > width {
			lines++
			w = ww
			continue
		}
		if w == 0 {
			w = ww
		} else {
			w += space + ww
		}
	}
	return lines
}

// layoutNotice считает высоту карточки по бейджам и строкам: кнопка сразу под текстом,
// без пустой «дыры» и без обрезки.
func layoutNotice(W float64, badges, lines []string, paragraph string) noticeLayout {
	var n noticeLayout
	n.textW = W - noticeTextX - noticeRight
	if n.textW < 40 {
		n.textW = 40
	}
	y := noticeTitleY + noticeTitleH + 6
	for _, b := range badges {
		b = strings.TrimSpace(b)
		if b == "" {
			continue
		}
		h := 22.0
		if wrapLines(b, n.textW-16, 11, fSemibold) > 1 {
			h = 36
		}
		n.badgeY = append(n.badgeY, y)
		n.badgeH = append(n.badgeH, h)
		y += h + 6
	}
	n.bodyY = y
	var blocks []string
	if len(lines) > 0 {
		n.bullets = true
		blocks = lines
	} else if strings.TrimSpace(paragraph) != "" {
		blocks = []string{paragraph}
	}
	for _, ln := range blocks {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		width := n.textW
		if n.bullets {
			width -= strWidth("• ", 11, fRegular)
			if width < 40 {
				width = 40
			}
		}
		rows := wrapLines(ln, width, 11, fRegular)
		if rows < 1 {
			rows = 1
		}
		h := noticeLineH * float64(rows)
		n.lineY = append(n.lineY, y)
		n.lineH = append(n.lineH, h)
		y += h + 4
	}
	if len(n.lineY) > 0 {
		y -= 4
	}
	n.buttonY = y + noticeGapBtn
	n.H = n.buttonY + noticeBtnH + noticeBtnBottom
	return n
}

func noticeContent() (badges, lines []string, paragraph string) {
	badges = alertBadges
	lines = alertLines
	if len(lines) == 0 {
		paragraph = strings.ReplaceAll(alertBody, " – ", "\u00a0–\u00a0")
	}
	return
}

// noticeHeight — высота окна-уведомления по фактическому тексту.
func noticeHeight() float64 {
	b, lines, para := noticeContent()
	h := layoutNotice(popupW, b, lines, para).H
	if h > noticeMaxH {
		h = noticeMaxH
	}
	wa := workArea()
	if wa.Bottom > wa.Top && scale > 0 {
		if maxH := float64(wa.Bottom-wa.Top)/scale - 24; maxH > 160 && h > maxH {
			h = maxH
		}
	}
	return h
}

func drawNotice(c canvas, W, H float64, hits *[]hit) {
	sk := auroraSkinPal([3]col{alertColor, mix(alertColor, 0x5B21F0, 0.55), mix(alertColor, cWhite, 0.35)})
	sk.panel(c, W, H, 22)
	// при появлении — разряд от молнии к значку и встряска значка
	zp := animP(alertZapT0, 600*time.Millisecond)
	shake := 0.0
	if zp < 1 {
		c.lightning(22, 22, 27, 46, 11, alertColor, 1-zp)
		c.blob(22, 19, 18, 18, alertColor, uint8(200*(1-zp)))
		shake = math.Sin(zp*40) * 3 * (1 - zp)
	}
	z := boltSparks(c, 22.5, 19.5, alertColor, 3.4)
	c.blob(22.5, 19.5, 6+8*z, 6+8*z, cWhite, uint8(150*z))
	c.bolt(16, 13, 13, alertColor, 255)
	c.text(tr("Свет · ")+cityName(), 36, 8, 160, 24, 10.5, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)
	sk.btn(c, W-12-26, 8, 26, 26, hover == "x", false)
	c.glyph(icClose, W-12-26, 8, 26, 26, 8, sk.text)
	c.blob(28+shake, 50, 16, 16, alertColor, 110)
	c.glyph(alertGlyph, 16+shake, 38, 24, 24, 12, alertColor)
	c.marquee(alertTitle, noticeTextX, noticeTitleY, W-noticeTextX-noticeRight, noticeTitleH, 13.5, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)

	badges, lines, para := noticeContent()
	m := layoutNotice(W, badges, lines, para)
	var shownBadges []string
	for _, b := range badges {
		if strings.TrimSpace(b) != "" {
			shownBadges = append(shownBadges, strings.TrimSpace(b))
		}
	}
	for i := range m.badgeY {
		if i >= len(shownBadges) {
			break
		}
		b := shownBadges[i]
		y, h := m.badgeY[i], m.badgeH[i]
		tw := strWidth(b, 11, fSemibold)
		bw := math.Min(m.textW, tw+16)
		flags := uintptr(DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS)
		if h > 22 {
			bw = m.textW
			flags = DT_WORDBREAK | DT_END_ELLIPSIS
		}
		c.roundA(noticeTextX, y, bw, h, 8, alertColor, 56)
		c.borderA(noticeTextX+0.5, y+0.5, bw-1, h-1, 8, alertColor, 160, 1)
		c.text(b, noticeTextX+8, y, bw-16, h, 11, fSemibold, cWhite, flags)
	}
	// пока окно меняет высоту, кнопка едет с нижним краем; в покое совпадает с расчётом
	by := m.buttonY
	if H > 0 && math.Abs(H-m.H) > 1 {
		by = H - noticeBtnBottom - noticeBtnH
	}
	limit := by - noticeGapBtn
	if m.bullets {
		for i, ln := range lines {
			if i >= len(m.lineY) || m.lineY[i] >= limit {
				break
			}
			h := m.lineH[i]
			if m.lineY[i]+h > limit {
				h = limit - m.lineY[i]
			}
			c.text("•  "+strings.TrimSpace(ln), noticeTextX, m.lineY[i], m.textW, h, 11, fRegular, sk.sub, DT_WORDBREAK|DT_END_ELLIPSIS)
		}
	} else if strings.TrimSpace(para) != "" && m.bodyY < limit {
		h := limit - m.bodyY
		if len(m.lineH) > 0 && m.lineH[0] < h {
			h = m.lineH[0]
		}
		c.text(para, noticeTextX, m.bodyY, m.textW, h, 11, fRegular, sk.sub, DT_WORDBREAK|DT_END_ELLIPSIS)
	}
	bw, bh := 92.0, noticeBtnH
	bx := W - 16 - bw
	if alertAsk { // вопрос: «Да, света нет» / «Нет, это я»
		yw := 128.0
		yx := W - 16 - yw
		sk.btn(c, yx, by, yw, bh, hover == "yes", true)
		c.text(tr("Да, света нет"), yx, by, yw, bh, 12, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		addHit(hits, c, yx, by, yw, bh, "yes")
		nx := yx - 8 - 104
		sk.btn(c, nx, by, 104, bh, hover == "no", false)
		c.text(tr("Нет, это я"), nx, by, 104, bh, 12, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		addHit(hits, c, nx, by, 104, bh, "no")
	} else {
		sk.btn(c, bx, by, bw, bh, hover == "ok", true)
		c.text(tr("Понятно"), bx, by, bw, bh, 12, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		addHit(hits, c, bx, by, bw, bh, "ok")
	}
	addHit(hits, c, W-12-26, 8, 26, 26, "x")
	addHit(hits, c, 0, 0, W, H, "open") // клик по тексту — открыть график
}

// ---------- клики ----------

func click(hwnd uintptr, id string) {
	lastClick = id
	if hwnd == alertHwnd || view == "alert" && (id == "yes" || id == "no" || id == "ok" || id == "x" || id == "open") {
		switch id {
		case "yes":
			askAnswer(true)
		case "no":
			askAnswer(false)
		case "ok", "x":
			if alertAsk {
				askAnswer(false)
			} else {
				dismissAlert()
			}
		case "open":
			if alertAsk {
				return // сначала ответьте на вопрос
			}
			openAlertSchedule()
		}
		return
	}
	save := func(f func()) {
		mu.Lock()
		f()
		saveJSON("config.json", cfg)
		mu.Unlock()
	}
	if strings.HasPrefix(id, "sw:") {
		togT[id] = time.Now() // для анимации переключателя
	}
	if placeClick(id) {
		return
	}
	switch {
	case strings.HasPrefix(id, "q:"):
		save(func() {
			cfg.Queue = id[2:]
			syncPlace()
		})
		dropOpen = false
		trayUpdate(false)
	case id == "drop":
		toggleDrop()
	case id == "dropclose":
		dropOpen = false
	case id == "settings":
		openSettings()
		placesOpen = false
	case id == "plname": // следующее свободное название адреса
		save(func() {
			if cfg.Active >= 0 && cfg.Active < len(cfg.Places) {
				cfg.Places[cfg.Active].Name = freeName(cfg.Places[cfg.Active].Name)
			}
		})
		trayUpdate(false)
	case strings.HasPrefix(id, "lang:"):
		save(func() { cfg.Lang = id[5:] })
		setLang(id[5:])
		trayUpdate(false)
		if miniL != nil && miniL.vis {
			miniL.render()
		}
	case id == "usage":
		openUsage()
	case id == "uback":
		view = "settings"
	case strings.HasPrefix(id, "ud:"):
		if n, err := strconv.Atoi(id[3:]); err == nil && n != usageDays {
			usageDays, usageT0 = n, time.Now()
			startAnim()
		}
	case id == "sw:usage":
		on := !usageOn()
		save(func() { cfg.UsageOff = !on })
		if on {
			usageStart()
		} else {
			usageStop()
		}
	case id == "sw:charge":
		save(func() { cfg.ChargeRemind = !cfg.ChargeRemind })
	case id == "sw:quiet":
		save(func() { cfg.Quiet = !cfg.Quiet })
	case strings.HasPrefix(id, "snd:"):
		save(func() { cfg.Sound = id[4:] })
		playSound() // послушать выбранный звук
	case id == "sw:mini":
		setMini(!miniOn())
	case id == "back":
		if view == "cities" {
			closeCities()
			break
		}
		view = "main"
	case id == "citypick":
		openCities()
	case strings.HasPrefix(id, "pick:"):
		applyCity(id[5:])
	case id == "stats":
		openStats()
	case strings.HasPrefix(id, "sd:"):
		if n, err := strconv.Atoi(id[3:]); err == nil && n != statsDays {
			statsDays, statsT0 = n, time.Now()
			startAnim()
		}
	case strings.HasPrefix(id, "cp:"):
		save(func() { cfg.ChargePct, _ = strconv.Atoi(id[3:]) })
	case id == "ch:bar" || id == "ch:ring":
		setChart(id[3:])
	case id == "tab0":
		switchTab(0)
	case id == "tab1":
		switchTab(1)
	case id == "tab2":
		switchTab(2)
	case id == "refresh":
		fetch()
	case strings.HasPrefix(id, "city:"):
		applyCity(id[5:])
	case id == "sw:warn":
		save(func() { cfg.Warn = !cfg.Warn })
	case id == "sw:tom":
		save(func() { cfg.NoTomorrow = !cfg.NoTomorrow })
	case id == "sw:pin" || id == "pin":
		save(func() { cfg.Pinned = !cfg.Pinned })
		if isPinned() {
			pinT0 = time.Now()
		}
	case id == "sw:power":
		save(func() { cfg.Power = !cfg.Power })
	case id == "sw:autoupd":
		save(func() { cfg.NoAutoUpdate = !cfg.NoAutoUpdate })
	case id == "upd:check":
		updNext = time.Now()
		updCheck()
	case id == "upd:now":
		updApply()
	case id == "sw:auto":
		setAutostart(!autostartEnabled(), exePath)
		autoOn = autostartEnabled()
	case strings.HasPrefix(id, "wm:"):
		var m int
		fmt.Sscan(id[3:], &m)
		save(func() { cfg.WarnMin = m })
		trayUpdate(false)
	case id == "exit":
		if time.Since(exitArm) < 4*time.Second { // второе нажатие подтверждает выход
			quit()
			return
		}
		exitArm = time.Now()
	default:
		return
	}
	popL.relayout()
}

// escape: закрыть меню → назад из города или уведомления → из настроек → спрятать окошко.
func escape() {
	switch {
	case dropOpen:
		dropOpen = false
	case placesOpen:
		placesOpen, rmArm = false, -1
	case view == "cities" && cityQuery != "":
		cityQuery = ""
		cityScroll, cityScrollT = 0, 0
	case view == "cities":
		closeCities()
	case view == "alert":
		if alertAsk {
			askAnswer(false)
		} else {
			dismissAlert()
		}
		return
	case view != "main":
		view = "main"
	default:
		hidePopup()
		return
	}
	popL.relayout()
}

// key — клавиатура в окошке: Esc назад/закрыть, ←/→ и Tab — вкладки,
// Q — меню очереди, S — настройки, P — закрепить, F5 — обновить, Enter — закрыть предупреждение.
func key(vk uintptr) {
	switch {
	case vk == 0x1B:
		escape()
		return
	case vk == 0x74: // F5
		fetch()
	case vk == 0x0D && view == "alert":
		if alertAsk {
			askAnswer(false) // Enter на вопросе — как «Нет»
		} else {
			dismissAlert()
		}
		return
	case view == "cities" && vk == 0x0D:
		if list := filteredCities(cityQuery); len(list) > 0 {
			applyCity(list[0].ID)
		}
	case view == "cities" && (vk == 0x28 || vk == 0x22):
		scrollCities(cityRowH)
	case view == "cities" && (vk == 0x26 || vk == 0x21):
		scrollCities(-cityRowH)
	case view == "settings" && (vk == 0x28 || vk == 0x22): // ↓ PgDn
		scrollSettings(88)
	case view == "settings" && (vk == 0x26 || vk == 0x21): // ↑ PgUp
		scrollSettings(-88)
	case view != "main":
		return
	case vk == 0x27 || vk == 0x09: // → Tab
		switchTab((tab + 1) % 3)
		dropOpen = false
	case vk == 0x25: // ←
		switchTab((tab + 2) % 3)
		dropOpen = false
	case vk == 0x51: // Q — меню очереди
		toggleDrop()
	case vk == 0x50: // P — закрепить
		click(popHwnd, "pin")
		return
	case vk == 0x53: // S — настройки
		openSettings()
	default:
		return
	}
	popL.relayout()
}

var (
	autoOn  bool      // автозапуск включён (читается из реестра при открытии настроек, а не в каждом кадре)
	exitArm time.Time // первое нажатие «Выйти»
	dropT0  time.Time // меню очереди открыто
)

func openSettings() {
	view, dropOpen, exitArm = "settings", false, time.Time{}
	setScroll, setScrollT = 0, 0
	autoOn = autostartEnabled()
}

// applyCity переключает адрес на город и, если открыт список, возвращает назад.
func applyCity(id string) {
	id = cityID(id)
	mu.Lock()
	changed := cityID(cfg.City) != id
	if changed {
		cfg.City, cfg.Queue = id, ""
		syncPlace()
		sched, lastErr = scheds[cfg.City], ""
		saveJSON("config.json", cfg)
	}
	mu.Unlock()
	if changed {
		trayUpdate(false)
		fetch()
	}
	if view == "cities" {
		closeCities()
	}
}

func cityBackspace() {
	rs := []rune(cityQuery)
	if len(rs) == 0 {
		return
	}
	cityQuery = string(rs[:len(rs)-1])
	cityScroll, cityScrollT = 0, 0
}

// cityType — символ в строку поиска. Backspace приходит и как WM_CHAR.
func cityType(r rune) {
	if r == 8 {
		cityBackspace()
		return
	}
	if r < 32 || r == 127 || (r >= 0xD800 && r <= 0xDFFF) {
		return
	}
	if len([]rune(cityQuery)) >= 48 {
		return
	}
	cityQuery += string(r)
	cityScroll, cityScrollT = 0, 0
}

// alertShown — уведомление открыто внутри окна виджета.
func alertShown() bool {
	return view == "alert" && popL != nil && popL.shown
}

// alertBack — экран, который был открыт, когда пришло уведомление.
// Пусто — окно выросло из виджета и после закрытия свернётся обратно.
var alertBack string

// dismissAlert закрывает уведомление: назад на прежний экран или плавно в виджет.
func dismissAlert() {
	back := alertBack
	alertBack = ""
	alertAsk = false
	alertUntil = time.Time{}
	if popL == nil || !popL.shown {
		if back != "" {
			view = back
		} else {
			view = "main"
		}
		return
	}
	if back != "" {
		view = back
		popL.relayout()
		return
	}
	// view остаётся "alert", пока окно сворачивается в виджет — кадр морфа рисует уведомление
	hidePopup()
}

// openAlertSchedule — щелчок по тексту уведомления открывает график в этом же окне.
func openAlertSchedule() {
	alertBack = ""
	alertAsk = false
	alertUntil = time.Time{}
	view = "main"
	if popL != nil && popL.vis {
		popL.relayout()
	}
}

func toggleDrop() {
	dropOpen = !dropOpen
	if dropOpen {
		dropT0 = time.Now()
	}
}

var pinT0 time.Time // окно только что закрепили — для анимации булавки

func isPinned() bool {
	mu.Lock()
	defer mu.Unlock()
	return cfg.Pinned
}

// ---------- адреса ----------

var (
	placesOpen bool
	placesT0   time.Time
	rmArm      = -1 // адрес, который просят удалить (второй щелчок подтверждает)
)

const plRowH = 46.0

func placesMenuH() float64 {
	mu.Lock()
	n := len(cfg.Places)
	mu.Unlock()
	h := 34 + float64(n)*plRowH + 8
	if n < maxPlaces {
		h += 38
	}
	return h
}

// drawPlaces — меню адресов под заголовком: статус каждого, добавить, удалить.
func drawPlaces(c canvas, sk skin, W, H float64) {
	mu.Lock()
	places, act := append([]Place(nil), cfg.Places...), cfg.Active
	mu.Unlock()
	now := clock()
	w, h := W-32, placesMenuH()
	dp := animP(placesT0, 200*time.Millisecond)
	x, y := 16.0, 56.0-8*(1-dp)
	popHits = nil
	sk.menu(c, x, y, w, h)
	c.text(tr("Адреса"), x+14, y+8, w-28, 22, 10.5, fSemibold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	ry := y + 34
	for i, p := range places {
		id := fmt.Sprintf("pl:%d", i)
		if i == act {
			sk.sel(c, x+8, ry+2, w-16, plRowH-4)
		} else if hover == id {
			sk.btn(c, x+8, ry+2, w-16, plRowH-4, true, false)
		}
		st, key := placeStatus(p, now)
		dot := auroraKeyPal(key)[0]
		c.blob(x+24, ry+plRowH/2, 8, 8, dot, 140)
		c.circle(x+24, ry+plRowH/2, 3.6, dot)
		q := p.Queue
		if q == "" {
			q = tr("очередь?")
		}
		c.marquee(tr(p.Name), x+38, ry+5, w-100, 20, 12.5, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
		c.marquee(cityLabel(p.City)+" · "+q+" · "+st, x+38, ry+23, w-80, 17, 10, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)
		addHit(&popHits, c, x+8, ry+2, w-50, plRowH-4, id)
		if len(places) > 1 { // удалить: первый щелчок — спросить, второй — удалить
			rid := fmt.Sprintf("prm:%d", i)
			bx := x + w - 40
			if rmArm == i {
				c.roundA(bx, ry+9, 28, 28, 14, 0xFF3D73, 200)
			} else if hover == rid {
				c.roundA(bx, ry+9, 28, 28, 14, cWhite, 34)
			}
			c.glyph(icClose, bx, ry+9, 28, 28, 7.5, sk.text)
			addHit(&popHits, c, bx, ry+9, 28, 28, rid)
		}
		ry += plRowH
	}
	if len(places) < maxPlaces {
		if hover == "pladd" {
			sk.btn(c, x+8, ry+4, w-16, 32, true, false)
		}
		c.text(tr("+  Добавить адрес"), x+8, ry+4, w-16, 32, 12, fSemibold, mix(cAccent, cWhite, 0.3), DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		addHit(&popHits, c, x+8, ry+4, w-16, 32, "pladd")
	}
	if rmArm >= 0 {
		c.text(tr("Нажмите × ещё раз, чтобы удалить адрес"), x, y+h+4, w, 18, 10, fRegular, 0xFF8FA3, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	}
	addHit(&popHits, c, x, y, w, h, "dropbody")
	addHit(&popHits, c, 0, 0, W, H, "placesclose")
}

// placeClick — действия меню адресов; true — щелчок обработан.
func placeClick(id string) bool {
	var i int
	switch {
	case id == "places":
		placesOpen, dropOpen, rmArm = !placesOpen, false, -1
		placesT0 = time.Now()
	case id == "placesclose":
		placesOpen, rmArm = false, -1
	case id == "pladd":
		mu.Lock()
		addPlace()
		saveJSON("config.json", cfg)
		mu.Unlock()
		placesOpen, rmArm = false, -1
		toggleDrop() // сразу выбрать очередь нового адреса
		trayUpdate(false)
	case strings.HasPrefix(id, "pl:"):
		fmt.Sscanf(id, "pl:%d", &i)
		mu.Lock()
		activatePlace(i)
		saveJSON("config.json", cfg)
		need := sched == nil
		mu.Unlock()
		placesOpen, rmArm = false, -1
		triggerStrike()
		trayUpdate(false)
		if need {
			fetch()
		}
	case strings.HasPrefix(id, "prm:"):
		fmt.Sscanf(id, "prm:%d", &i)
		if rmArm != i {
			rmArm = i
			break
		}
		mu.Lock()
		removePlace(i)
		saveJSON("config.json", cfg)
		mu.Unlock()
		rmArm = -1
		trayUpdate(false)
	default:
		return false
	}
	popL.relayout()
	return true
}
