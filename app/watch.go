package main

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// Монитор компьютера — тот же попап виджета (popL), а не отдельное окно.
// Кнопка «назад» и Esc возвращают график на месте, ширина остаётся шириной виджета.

const (
	watchMinH = 240.0
	watchMaxH = 500.0

	watchMargin    = 12.0
	watchHeadY     = 12.0
	watchHeadH     = 34.0
	watchTabGapY   = 8.0
	watchTabH      = 30.0
	watchBodyGap   = 10.0
	watchBannerH   = 34.0
	watchBannerGap = 8.0
	watchBottom    = 16.0

	watchNetLead  = 40.0
	watchNetRow   = 54.0
	watchNetEmpty = 28.0

	watchBootRow   = 58.0
	watchBootEmpty = 28.0

	watchPowerCard  = 146.0
	watchPowerAfter = 158.0 // карточка и зазор до заголовка журнала
	watchPowerTitle = 26.0
	watchPowerLog   = 30.0
	watchPowerNone  = 50.0

	watchOffCard = 158.0
)

var (
	watchTab      int
	watchScroll   float64
	watchScrollT  float64
	watchScrollAt time.Time

	watchTabNet   = [3]string{"Сеть", "Мережа", "Network"}
	watchTabBoot  = [3]string{"Автозапуск", "Автозапуск", "Startup"}
	watchTabPower = [3]string{"Питание", "Живлення", "Power"}
	watchBackLbl  = [3]string{"К виджету", "До віджета", "To widget"}
)

func watchPhrase(row [3]string) string {
	i := int(langN.Load())
	if i < 0 || i >= len(row) {
		i = 0
	}
	return row[i]
}

// textMeasured — ширина от GDI. На сборке без WinAPI DrawText не считает
// и оставляет прямоугольник 10000: такое значение не используем для вёрстки.
func textMeasured(w float64) bool {
	return w > 0 && w < 4000 && !math.IsNaN(w)
}

// watchChrome — шапка и вкладки, которые целиком входят в ширину виджета.
type watchChrome struct {
	backX, backW, backSize         float64
	labelX, labelW                 float64
	titleX, titleW, titleSize      float64
	tabX, tabY, tabW, tabH, tabGap float64
	tabSize, tabIcon, tabPad       float64
}

func layoutWatchChrome(W float64, back, title string, tabs [3]string, measure func(string, float64, int) float64) watchChrome {
	ch := watchChrome{backX: watchMargin, tabY: watchTabsY(), tabH: watchTabH}
	iconW, padR, gap := 22.0, 10.0, 8.0
	backSizes := []float64{12.5, 12, 11.5, 11, 10.5, 10}
	titleSizes := []float64{13, 12.5, 12, 11.5, 11, 10.5, 10}
	fitted := false
	for _, bs := range backSizes {
		bw := measure(back, bs, fSemibold)
		if !textMeasured(bw) {
			bw = 78
		}
		for _, ts := range titleSizes {
			tw := measure(title, ts, fSemibold)
			if !textMeasured(tw) {
				tw = 140
			}
			backW := iconW + bw + padR
			titleX := watchMargin + backW + gap
			avail := W - watchMargin - titleX
			if avail+0.5 < tw {
				continue
			}
			ch.backW, ch.backSize = backW, bs
			ch.labelX, ch.labelW = watchMargin+iconW, bw
			ch.titleX, ch.titleW, ch.titleSize = titleX, avail, ts
			fitted = true
			break
		}
		if fitted {
			break
		}
	}
	if !fitted {
		bs, ts := 10.0, 10.0
		bw := measure(back, bs, fSemibold)
		if !textMeasured(bw) {
			bw = 70
		}
		tw := measure(title, ts, fSemibold)
		if !textMeasured(tw) {
			tw = 120
		}
		backW := iconW + bw + padR
		titleX := watchMargin + backW + gap
		avail := W - watchMargin - titleX
		if avail < tw {
			backW = math.Max(iconW+24, W-2*watchMargin-gap-tw)
			titleX = watchMargin + backW + gap
			avail = W - watchMargin - titleX
			bw = math.Max(8, backW-iconW-padR)
		}
		ch.backW, ch.backSize = backW, bs
		ch.labelX, ch.labelW = watchMargin+iconW, bw
		ch.titleX, ch.titleW, ch.titleSize = titleX, math.Max(0, avail), ts
	}

	type tabOpt struct{ size, icon, pad, gap float64 }
	opts := []tabOpt{
		{12, 15, 6, 6},
		{11.5, 14, 5, 6},
		{11, 14, 4, 5},
		{11, 0, 5, 6},
		{10.5, 0, 4, 6},
		{10.5, 0, 4, 4},
		{10, 0, 3, 4},
	}
	chosen := opts[len(opts)-1]
	for _, o := range opts {
		inner := W - 2*watchMargin
		tabW := (inner - 2*o.gap) / 3
		ok := true
		for _, lab := range tabs {
			tw := measure(lab, o.size, fSemibold)
			if !textMeasured(tw) {
				ok = true
				break
			}
			if tw > tabRoom(tabW, o.icon, o.pad)+0.4 {
				ok = false
				break
			}
		}
		if ok {
			chosen = o
			break
		}
	}
	ch.tabGap = chosen.gap
	ch.tabW = (W - 2*watchMargin - 2*ch.tabGap) / 3
	ch.tabX = watchMargin
	ch.tabSize, ch.tabIcon, ch.tabPad = chosen.size, chosen.icon, chosen.pad
	return ch
}

func tabRoom(tabW, icon, pad float64) float64 {
	room := tabW - pad*2
	if icon > 0 {
		room -= icon + 3
	}
	return room
}

func watchTabsY() float64 { return watchHeadY + watchHeadH + watchTabGapY }

func watchShowsBanner() bool {
	return guardOn() && watchShowsUpgrade()
}

func watchBodyTop() float64 {
	y := watchTabsY() + watchTabH + watchBodyGap
	if watchShowsBanner() {
		y += watchBannerH + watchBannerGap
	}
	return y
}

// watchPaneH — высота содержимого активной вкладки, без шапки и нижнего поля.
func watchPaneH() float64 {
	if !guardOn() {
		return watchOffCard
	}
	switch watchTab {
	case 0:
		n := len(guardCur.Net)
		if n > 80 {
			n = 80
		}
		if n == 0 {
			return watchNetLead + watchNetEmpty
		}
		return watchNetLead + float64(n)*watchNetRow
	case 1:
		n := len(guardCur.Startup)
		if n > 80 {
			n = 80
		}
		if n == 0 {
			return watchBootEmpty
		}
		return float64(n) * watchBootRow
	default:
		if !guardOK || guardCur.Power == nil {
			return watchPowerNone
		}
		n := len(guardCur.PowerLog)
		if n > 16 {
			n = 16
		}
		h := watchPowerAfter + watchPowerTitle
		if n == 0 {
			return h + 24
		}
		return h + float64(n)*watchPowerLog
	}
}

// watchNaturalH — высота по содержимому, ещё без ограничения min/max.
func watchNaturalH() float64 {
	return watchBodyTop() + watchPaneH() + watchBottom
}

// watchPopupHeight — высота попапа в мониторе: по содержимому, между компактным
// минимумом и потолком, выше которого список крутится колесом.
func watchPopupHeight() float64 {
	h := watchNaturalH()
	if h < watchMinH {
		return watchMinH
	}
	if h > watchMaxH {
		return watchMaxH
	}
	return h
}

func watchScrollMax() float64 {
	viewH := watchPopupHeight() - watchBodyTop() - watchBottom
	if viewH < 1 {
		viewH = 1
	}
	max := watchPaneH() - viewH
	if max < 0 {
		return 0
	}
	return max
}

func watchNeedsScroll() bool { return watchScrollMax() > 0.5 }

// openWatch переключает уже открытый попап в монитор или показывает его в этом виде.
// Отдельного окна больше нет: место на экране — то же, что у графика.
func openWatch() {
	watchScroll, watchScrollT = 0, 0
	dropOpen = false
	placesOpen, rmArm = false, -1
	view = "watch"
	watchRefresh()
	requestGuardUpgrade()
	if popL == nil {
		return
	}
	if popL.shown {
		refreshMotion()
		popL.relayout()
		call(pSetForegroundWindow, popHwnd)
		return
	}
	growPopup(false)
}

// backToWidget возвращает график в том же окне.
func backToWidget() {
	if view != "watch" {
		return
	}
	view = "main"
	watchScroll, watchScrollT = 0, 0
	hover = ""
	if popL != nil && popL.vis {
		popL.relayout()
	}
}

// popupHidden — попап досмотрел закрытие. Монитор не остаётся включённым у спрятанного окна.
func popupHidden() {
	if view != "watch" {
		return
	}
	view = "main"
	watchScroll, watchScrollT = 0, 0
}

func watchRefresh() {
	if guardFns.snap != 0 {
		if raw := readSnap(guardFns.snap); len(raw) > 0 {
			if s, err := parseGuardSnap(raw); err == nil {
				guardCur = s
			}
		}
	}
	if view == "watch" && popL != nil && popL.vis {
		popL.relayout()
	}
}

// watchWheelBy двигает цель прокрутки. false — крутить нечего или цель не изменилась.
func watchWheelBy(d float64) bool {
	max := watchScrollMax()
	if max <= 0 {
		changed := watchScroll != 0 || watchScrollT != 0
		watchScroll, watchScrollT = 0, 0
		return changed
	}
	next := watchScrollT + d
	if next < 0 {
		next = 0
	}
	if next > max {
		next = max
	}
	if next == watchScrollT {
		return false
	}
	watchScrollT = next
	return true
}

func watchWheel(d float64) {
	if view != "watch" || !watchWheelBy(d) {
		return
	}
	if popL != nil && popL.vis {
		popL.relayout()
	}
	startAnim()
}

func watchClick(id string) {
	switch {
	case id == "watch:back":
		backToWidget()
		return
	case id == "watch:on":
		setGuardEnabled(true)
		watchScroll, watchScrollT = 0, 0
	case id == "watch:refresh":
		watchRefresh()
	case id == "watch:tab:0", id == "watch:tab:1", id == "watch:tab:2":
		n := int(id[len(id)-1] - '0')
		if n != watchTab {
			watchTab = n
			watchScroll, watchScrollT = 0, 0
		}
	default:
		return
	}
	if popL != nil && popL.vis {
		popL.relayout()
	}
}

func watchKey(vk uintptr) {
	switch vk {
	case 0x74: // F5
		watchRefresh()
	case 0x25: // ←
		if watchTab > 0 {
			watchTab--
			watchScroll, watchScrollT = 0, 0
		} else {
			return
		}
	case 0x27: // →
		if watchTab < 2 {
			watchTab++
			watchScroll, watchScrollT = 0, 0
		} else {
			return
		}
	default:
		return
	}
	if popL != nil && popL.vis {
		popL.relayout()
	}
}

func batteryBadge() (text string, color col, hot, on bool) {
	if guardOK && guardCur.Power != nil && guardCur.Power.Present {
		p := guardCur.Power
		if p.AC == "battery" {
			if p.Percent >= 0 {
				return trf("Батарея %d%%", p.Percent), cAmber, true, true
			}
			return tr("Батарея"), cAmber, true, true
		}
		if p.Percent >= 0 {
			return trf("От сети %d%%", p.Percent), cGreen, false, true
		}
		return tr("От сети"), cGreen, false, true
	}
	if batNow {
		if acNow == 0 {
			if pctNow > 0 {
				return trf("Батарея %d%%", pctNow), cAmber, true, true
			}
			return tr("Батарея"), cAmber, true, true
		}
		if pctNow > 0 {
			return trf("От сети %d%%", pctNow), cGreen, false, true
		}
	}
	return "", 0, false, false
}

// guardPowerDot — точка на мини-виджете только по данным svetguard (батарея или ИБП).
func guardPowerDot() (col, bool) {
	if !guardOK || guardCur.Power == nil || !guardCur.Power.Present {
		return 0, false
	}
	if guardCur.Power.AC == "online" {
		return cGreen, true
	}
	return cAmber, true
}

// guardWatchStale — снимок ещё без питания, сети и автозапуска (модуль старше 1.3.0).
func guardWatchStale() bool {
	s := guardCur
	v := strings.TrimSpace(s.Version)
	if v == "" {
		v = modVer("svetguard")
	}
	if v != "" {
		return verNewer("1.3.0", v)
	}
	return s.Power == nil && s.Net == nil && s.Startup == nil
}

func moduleQueued(id string) bool {
	stageMu.Lock()
	defer stageMu.Unlock()
	for _, s := range stageQ {
		if s.id == id {
			return true
		}
	}
	return false
}

func shouldUpgradeGuard() bool {
	if !guardWatchStale() {
		return false
	}
	if !guardOn() && !guardOK {
		return false
	}
	return !modBusy("svetguard") && !moduleQueued("svetguard")
}

func requestGuardUpgrade() {
	if !shouldUpgradeGuard() {
		return
	}
	modSetBusy("svetguard", true)
	guardModuleKick("svetguard")
}

func watchShowsUpgrade() bool {
	if !guardWatchStale() {
		return false
	}
	return guardOn() || guardOK || modBusy("svetguard") || moduleQueued("svetguard")
}

func watchChaseScroll(viewH float64) {
	max := watchPaneH() - viewH
	if max < 0 {
		max = 0
	}
	if watchScrollT < 0 {
		watchScrollT = 0
	}
	if watchScrollT > max {
		watchScrollT = max
	}
	if dt := time.Since(watchScrollAt).Seconds(); dt < 0.2 && motionOn {
		watchScroll += (watchScrollT - watchScroll) * (1 - math.Exp(-dt*16))
	} else {
		watchScroll = watchScrollT
	}
	if math.Abs(watchScroll-watchScrollT) < 0.3 {
		watchScroll = watchScrollT
	}
	if watchScroll < 0 {
		watchScroll = 0
	}
	if watchScroll > max {
		watchScroll = max
	}
	watchScrollAt = time.Now()
}

func drawWatch(c canvas, sk skin, W, H float64) {
	back := watchPhrase(watchBackLbl)
	title := tr("Монитор компьютера")
	tabs := [3]string{watchPhrase(watchTabNet), watchPhrase(watchTabBoot), watchPhrase(watchTabPower)}
	ch := layoutWatchChrome(W, back, title, tabs, textW)

	hot := hover == "watch:back"
	sk.btn(c, ch.backX, watchHeadY, ch.backW, watchHeadH, hot, false)
	c.glyph(icBack, ch.backX, watchHeadY, 22, watchHeadH, 15, sk.text)
	c.text(back, ch.labelX, watchHeadY, ch.labelW, watchHeadH, ch.backSize, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
	addHit(&popHits, c, ch.backX, watchHeadY, ch.backW, watchHeadH, "watch:back")
	c.text(title, ch.titleX, watchHeadY, ch.titleW, watchHeadH, ch.titleSize, fSemibold, sk.sub, DT_SINGLELINE|DT_VCENTER)

	icons := []iconID{icRouter, icSparkles, icPower}
	for i, lab := range tabs {
		x := ch.tabX + float64(i)*(ch.tabW+ch.tabGap)
		id := "watch:tab:" + string(rune('0'+i))
		sk.btn(c, x, ch.tabY, ch.tabW, ch.tabH, hover == id, watchTab == i)
		if ch.tabIcon > 0 {
			c.glyph(icons[i], x+ch.tabPad-1, ch.tabY, ch.tabIcon+2, ch.tabH, ch.tabIcon-1, sk.text)
			c.text(lab, x+ch.tabPad+ch.tabIcon+2, ch.tabY, ch.tabW-ch.tabPad*2-ch.tabIcon-2, ch.tabH, ch.tabSize, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
		} else {
			c.text(lab, x+ch.tabPad, ch.tabY, ch.tabW-ch.tabPad*2, ch.tabH, ch.tabSize, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		}
		addHit(&popHits, c, x, ch.tabY, ch.tabW, ch.tabH, id)
	}

	top := watchTabsY() + watchTabH + watchBodyGap
	if watchShowsBanner() {
		msg := tr("Обновляю модуль Сторож…")
		c.roundA(watchMargin, top, W-2*watchMargin, watchBannerH, 12, cWhite, 18)
		c.glyph(icRefresh, watchMargin+6, top, 26, watchBannerH, 13, cAccent)
		c.text(msg, watchMargin+34, top, W-2*watchMargin-46, watchBannerH, 12, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
		top += watchBannerH + watchBannerGap
	}
	viewH := H - top - watchBottom
	if viewH < 1 {
		viewH = 1
	}
	watchChaseScroll(viewH)
	y := top - watchScroll
	restore := c.clipIn(watchMargin-4, top, W-(watchMargin-4)*2, viewH)
	if !guardOn() {
		drawWatchGuardOff(c, sk, watchMargin, y, W-2*watchMargin)
	} else {
		switch watchTab {
		case 0:
			drawWatchNet(c, sk, watchMargin, y, W-2*watchMargin, top, top+viewH)
		case 1:
			drawWatchStartup(c, sk, watchMargin, y, W-2*watchMargin, top, top+viewH)
		default:
			drawWatchPower(c, sk, watchMargin, y, W-2*watchMargin, top, top+viewH)
		}
	}
	restore()
}

func drawWatchGuardOff(c canvas, sk skin, x, y, w float64) {
	h := watchOffCard
	sk.card(c, x, y, w, h, 16)
	c.borderA(x+0.5, y+0.5, w-1, h-1, 16, cAmber, 110, 1.2)
	c.glyph(icShieldAlert, x+14, y+12, 26, 28, 16, cAmber)
	c.text(tr("Сторож выключен"), x+44, y+12, w-58, 28, 14, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
	c.text(tr("Включите Сторожа, чтобы отслеживать сеть, автозапуск и питание."), x+16, y+46, w-32, 50, 12.5, fRegular, sk.sub, DT_WORDBREAK)

	id := "watch:on"
	bx, by, bw, bh := x+14, y+h-14-36, w-28, 36.0
	c.roundA(bx, by, bw, bh, bh/2, cAccent, 235)
	c.borderA(bx+0.5, by+0.5, bw-1, bh-1, bh/2, cWhite, 70, 1)
	if hover == id {
		c.roundA(bx, by, bw, bh, bh/2, cWhite, 36)
	}
	label := tr("Включить Сторожа")
	size := 13.0
	for size > 10.5 {
		tw := textW(label, size, fSemibold)
		if !textMeasured(tw) || tw <= bw-56 {
			break
		}
		size -= 0.5
	}
	tw := textW(label, size, fSemibold)
	if !textMeasured(tw) {
		tw = math.Min(bw-56, 150)
	}
	group := 22 + 8 + tw
	gx := bx + (bw-group)/2
	if gx < bx+8 {
		gx = bx + 8
	}
	c.glyph(icShield, gx, by, 22, bh, 14, cWhite)
	c.text(label, gx+26, by, tw+4, bh, size, fSemibold, cWhite, DT_SINGLELINE|DT_VCENTER)
	addHit(&popHits, c, bx, by, bw, bh, id)
}

func hitRow(y, h, top, bot float64) bool {
	return y+h > top && y < bot
}

func drawWatchNet(c canvas, sk skin, x, y, w, top, bot float64) {
	label := tr("Обновить список")
	tw := textW(label, 11, fSemibold)
	if !textMeasured(tw) {
		tw = 100
	}
	bw := tw + 34
	if bw > w {
		bw = w
	}
	if hitRow(y, 32, top, bot) {
		id := "watch:refresh"
		sk.btn(c, x+w-bw, y, bw, 30, hover == id, false)
		c.glyph(icRefresh, x+w-bw+2, y, 26, 30, 13, sk.text)
		c.text(label, x+w-bw+26, y, bw-32, 30, 11, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
		addHit(&popHits, c, x+w-bw, y, bw, 30, id)
	}
	y += watchNetLead
	rows := guardCur.Net
	if len(rows) > 80 {
		rows = rows[:80]
	}
	if len(rows) == 0 {
		c.text(tr("Нет активных соединений"), x+8, y, w-16, watchNetEmpty, 13, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
		return
	}
	for _, n := range rows {
		if hitRow(y, 50, top, bot) {
			sk.card(c, x, y, w, 48, 12)
			name := n.Process
			if name == "" {
				name = tr("неизвестно")
			}
			state := n.State
			st := tr("Подключено")
			cl := cGreen
			if state == "LISTEN" {
				st, cl = tr("Слушает"), cAccent
			}
			c.text(name, x+12, y+4, w-120, 20, 13, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
			c.text(st, x+w-110, y+4, 98, 20, 11, fSemibold, cl, DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
			local := n.LocalAddr
			if n.LocalPort > 0 {
				local += ":" + strconv.Itoa(n.LocalPort)
			}
			remote := n.RemoteAddr
			if n.RemotePort > 0 {
				remote += ":" + strconv.Itoa(n.RemotePort)
			}
			line := n.Proto + "  " + local
			if remote != "" && remote != ":" {
				line += "  →  " + remote
			}
			c.text(line, x+12, y+24, w-24, 18, 11, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		}
		y += watchNetRow
	}
}

func drawWatchStartup(c canvas, sk skin, x, y, w, top, bot float64) {
	rows := guardCur.Startup
	if len(rows) > 80 {
		rows = rows[:80]
	}
	if len(rows) == 0 {
		c.text(tr("Нет элементов автозапуска"), x+8, y, w-16, watchBootEmpty, 13, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
		return
	}
	for _, it := range rows {
		if hitRow(y, 54, top, bot) {
			sk.card(c, x, y, w, 52, 12)
			if it.IsNew {
				c.borderA(x+0.5, y+0.5, w-1, 51, 12, cAmber, 180, 1.4)
			}
			src := startupSourceLabel(it.Source)
			c.text(it.Name, x+12, y+4, w-130, 22, 13, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
			if it.IsNew {
				badge := tr("новый")
				bw := textW(badge, 10, fSemibold) + 14
				c.roundA(x+w-12-bw, y+8, bw, 16, 8, cAmber, 48)
				c.text(badge, x+w-12-bw, y+8, bw, 16, 10, fSemibold, cAmber, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
			} else {
				c.text(src, x+w-120, y+6, 108, 18, 10.5, fSemibold, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_RIGHT|DT_END_ELLIPSIS)
			}
			cmd := it.Command
			if cmd == "" {
				cmd = src
			}
			c.text(cmd, x+12, y+26, w-24, 18, 11, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		}
		y += watchBootRow
	}
}

func startupSourceLabel(s string) string {
	switch s {
	case "hkcu_run", "hklm_run":
		return "Run"
	case "hkcu_runonce":
		return "RunOnce"
	case "folder":
		return tr("Папка автозагрузки")
	case "task":
		return tr("Планировщик")
	default:
		return s
	}
}

func drawWatchPower(c canvas, sk skin, x, y, w, top, bot float64) {
	p := guardCur.Power
	if !guardOK || p == nil {
		c.text(tr("Нет данных о питании"), x+8, y, w-16, 28, 13, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
		c.text(moduleStatusLine("svetguard"), x+8, y+28, w-16, 22, 11, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		return
	}
	if hitRow(y, watchPowerCard, top, bot) {
		sk.card(c, x, y, w, watchPowerCard, 16)
		title := tr("Питание неизвестно")
		cl := sk.sub
		icon := icPower
		switch p.AC {
		case "online":
			title, cl, icon = tr("От сети"), cGreen, icPower
		case "battery":
			title, cl, icon = tr("От батареи"), cAmber, icBattery
		}
		c.glyph(icon, x+12, y+14, 28, 28, 18, cl)
		c.text(title, x+46, y+12, w-130, 28, 15, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		pct := "—"
		if p.Percent >= 0 {
			pct = strconv.Itoa(p.Percent) + "%"
		} else if !p.Present {
			pct = tr("Заряда нет")
		}
		c.text(pct, x+w-78, y+12, 66, 28, 15, fBold, cl, DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
		bar := 0.0
		if p.Percent > 0 {
			bar = float64(p.Percent) / 100
		}
		if bar > 1 {
			bar = 1
		}
		c.roundA(x+16, y+56, w-32, 10, 5, cWhite, 28)
		if bar > 0 {
			c.roundA(x+16, y+56, math.Max(10, (w-32)*bar), 10, 5, cl, 230)
		}
		life := tr("Осталось неизвестно")
		if p.LifeSec > 0 {
			life = trf("Осталось %s", durText(time.Duration(p.LifeSec)*time.Second))
		} else if p.AC == "online" {
			life = tr("От сети")
		}
		c.text(life, x+16, y+74, w-32, 22, 12, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		extra := ""
		if p.Charging {
			extra = tr("Заряжается")
		}
		if p.Saver {
			if extra != "" {
				extra += " · "
			}
			extra += tr("Экономия заряда")
		}
		if extra != "" {
			c.text(extra, x+16, y+98, w-32, 22, 12, fSemibold, cl, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		}
	}
	y += watchPowerAfter
	c.text(tr("Переходы питания"), x+4, y, w-8, 22, 11, fSemibold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	y += watchPowerTitle
	log := guardCur.PowerLog
	if len(log) == 0 {
		c.text(tr("нет записей"), x+8, y, w-16, 24, 12, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
		return
	}
	if len(log) > 16 {
		log = log[len(log)-16:]
	}
	for i := len(log) - 1; i >= 0; i-- {
		ev := log[i]
		if hitRow(y, 28, top, bot) {
			when := time.Unix(ev.TS, 0).Local().Format("15:04:05")
			what := ev.Kind
			switch ev.Kind {
			case "battery":
				what = tr("Переход на батарею")
			case "online":
				what = tr("Питание от сети")
			}
			c.text(when, x+8, y, 78, 26, 12, fSemibold, sk.sub, DT_SINGLELINE|DT_VCENTER)
			c.text(what, x+90, y, w-98, 26, 12, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		}
		y += watchPowerLog
	}
}
