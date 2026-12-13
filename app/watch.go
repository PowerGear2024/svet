package main

import (
	"math"
	"strconv"
	"time"
)

// Отдельное стеклянное окно монитора: сеть, автозапуск, питание.
// Открывается с виджета и возвращается туда же кнопкой или Esc.

const watchW = 500.0

var (
	watchHwnd   uintptr
	watchL      *lwin
	watchHits   []hit
	watchTab    int
	watchScroll float64
	miniHits    []hit

	watchTabNet   = [3]string{"Сеть", "Мережа", "Network"}
	watchTabBoot  = [3]string{"Автозапуск", "Автозапуск", "Startup"}
	watchTabPower = [3]string{"Питание", "Живлення", "Power"}
	watchBackLbl  = [3]string{"← К виджету", "← До віджета", "← To widget"}
)

func watchPhrase(row [3]string) string {
	i := int(langN.Load())
	if i < 0 || i >= len(row) {
		i = 0
	}
	return row[i]
}

func watchHeight() float64 {
	wa := workArea()
	full := 700.0
	limit := float64(wa.Bottom-wa.Top)/scale - 24
	if limit < 420 {
		limit = 420
	}
	if limit < full {
		return limit
	}
	return full
}

func openWatch() {
	if watchL == nil {
		return
	}
	watchScroll = 0
	if popL != nil && popL.shown {
		popL.hide()
	}
	refreshMotion()
	watchL.show()
	call(pSetForegroundWindow, watchHwnd)
}

func backToWidget() {
	if watchL != nil && (watchL.shown || watchL.vis) {
		watchL.hide()
	}
	if popL == nil {
		return
	}
	if !popL.shown {
		hover = ""
		if view == "" {
			view = "main"
		}
		refreshMotion()
		popL.show()
		call(pSetForegroundWindow, popHwnd)
	}
}

func watchRefresh() {
	if guardFns.snap != 0 {
		if raw := readSnap(guardFns.snap); len(raw) > 0 {
			if s, err := parseGuardSnap(raw); err == nil {
				guardCur = s
			}
		}
	}
	if watchL != nil && watchL.vis {
		watchL.relayout()
	}
}

func watchWheel(d float64) {
	watchScroll += d
	if watchScroll < 0 {
		watchScroll = 0
	}
	max := watchInnerH() - (watchHeight() - watchBodyY - 12)
	if max < 0 {
		max = 0
	}
	if watchScroll > max {
		watchScroll = max
	}
	if watchL != nil {
		watchL.relayout()
	}
}

func watchClick(id string) {
	switch {
	case id == "watch:back":
		backToWidget()
		return
	case id == "watch:refresh":
		watchRefresh()
	case id == "watch:tab:0" || id == "watch:tab:1" || id == "watch:tab:2":
		n := int(id[len(id)-1] - '0')
		if n != watchTab {
			watchTab, watchScroll = n, 0
		}
	default:
		return
	}
	if watchL != nil {
		watchL.relayout()
	}
}

func watchKey(vk uintptr) {
	switch vk {
	case 0x1B: // Esc
		backToWidget()
	case 0x74: // F5
		watchRefresh()
	case 0x25: // ←
		if watchTab > 0 {
			watchTab--
			watchScroll = 0
			watchL.relayout()
		}
	case 0x27: // →
		if watchTab < 2 {
			watchTab++
			watchScroll = 0
			watchL.relayout()
		}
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

func watchInnerH() float64 {
	switch watchTab {
	case 0:
		n := len(guardCur.Net)
		if n < 1 {
			n = 1
		}
		if n > 80 {
			n = 80
		}
		return 40 + float64(n)*54
	case 1:
		n := len(guardCur.Startup)
		if n < 1 {
			n = 1
		}
		if n > 80 {
			n = 80
		}
		return 12 + float64(n)*58
	default:
		n := len(guardCur.PowerLog)
		if n < 1 {
			n = 1
		}
		if n > 16 {
			n = 16
		}
		return 196 + float64(n)*30
	}
}

func drawWatch(c canvas) {
	watchHits = nil
	W, H := watchW, watchHeight()
	if watchL != nil && watchL.vis {
		H = watchL.curH()
	}
	sk := curSkin()
	sk.panel(c, W, H, 24)
	back := watchPhrase(watchBackLbl)
	bw := textW(back, 13, fSemibold) + 36
	if bw > W-140 {
		bw = W - 140
	}
	hot := hover == "watch:back"
	sk.btn(c, 16, 16, bw, 36, hot, false)
	c.glyph(icBack, 18, 16, 28, 36, 16, sk.text)
	c.text(back, 42, 16, bw-48, 36, 13, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	addHit(&watchHits, c, 16, 16, bw, 36, "watch:back")
	c.text(tr("Монитор компьютера"), bw+28, 16, W-bw-44, 36, 13, fSemibold, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)

	drawProcCard(c, sk, 16, watchSparkY, W-32, watchSparkH)

	tabs := [][3]string{watchTabNet, watchTabBoot, watchTabPower}
	icons := []iconID{icRouter, icSparkles, icPower}
	gap := 8.0
	tw := (W - 32 - gap*2) / 3
	for i, row := range tabs {
		x := 16 + float64(i)*(tw+gap)
		id := "watch:tab:" + string(rune('0'+i))
		on := watchTab == i
		sk.btn(c, x, watchTabsY, tw, 32, hover == id, on)
		c.glyph(icons[i], x+6, watchTabsY, 26, 32, 14, sk.text)
		c.text(watchPhrase(row), x+30, watchTabsY, tw-36, 32, 12, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		addHit(&watchHits, c, x, watchTabsY, tw, 32, id)
	}

	top := watchBodyY
	viewH := H - top - 12
	if viewH < 40 {
		viewH = 40
	}
	maxScroll := watchInnerH() - viewH
	if maxScroll < 0 {
		maxScroll = 0
	}
	if watchScroll > maxScroll {
		watchScroll = maxScroll
	}
	if watchScroll < 0 {
		watchScroll = 0
	}
	y := top - watchScroll
	restore := c.clipIn(12, top, W-24, viewH)
	switch watchTab {
	case 0:
		drawWatchNet(c, sk, 16, y, W-32, top, top+viewH)
	case 1:
		drawWatchStartup(c, sk, 16, y, W-32, top, top+viewH)
	default:
		drawWatchPower(c, sk, 16, y, W-32, top, top+viewH)
	}
	restore()
}

func hitRow(y, h, top, bot float64) bool {
	return y+h > top && y < bot
}

func drawWatchNet(c canvas, sk skin, x, y, w, top, bot float64) {
	if hitRow(y, 32, top, bot) {
		id := "watch:refresh"
		sk.btn(c, x+w-132, y, 132, 30, hover == id, false)
		c.glyph(icRefresh, x+w-130, y, 26, 30, 13, sk.text)
		c.text(tr("Обновить список"), x+w-106, y, 100, 30, 11, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		addHit(&watchHits, c, x+w-132, y, 132, 30, id)
	}
	y += 40
	rows := guardCur.Net
	if len(rows) > 80 {
		rows = rows[:80]
	}
	if len(rows) == 0 {
		c.text(tr("Нет активных соединений"), x+8, y, w-16, 28, 13, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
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
		y += 54
	}
}

func drawWatchStartup(c canvas, sk skin, x, y, w, top, bot float64) {
	rows := guardCur.Startup
	if len(rows) > 80 {
		rows = rows[:80]
	}
	if len(rows) == 0 {
		c.text(tr("Нет элементов автозапуска"), x+8, y, w-16, 28, 13, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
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
		y += 58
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
	if hitRow(y, 150, top, bot) {
		sk.card(c, x, y, w, 146, 16)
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
		c.text(title, x+46, y+12, w-160, 28, 16, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
		pct := "—"
		if p.Percent >= 0 {
			pct = strconv.Itoa(p.Percent) + "%"
		} else if !p.Present {
			pct = tr("Заряда нет")
		}
		c.text(pct, x+w-120, y+12, 108, 28, 16, fBold, cl, DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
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
	y += 158
	c.text(tr("Переходы питания"), x+4, y, w-8, 22, 11, fSemibold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	y += 26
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
		y += 30
	}
}
