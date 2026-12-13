package main

// Тема «Сияние» (вариант 2C): живое полярное сияние цвета статуса, плёночное зерно,
// «живая активность» — текущий отрезок с бегущей кометой и список «Дальше».

import (
	"math"
	"strings"
	"time"
)

func minutes(m int) time.Duration { return time.Duration(m) * time.Minute }

func auroraKeyPal(k string) [3]col {
	switch k {
	case "green":
		return [3]col{0x00E5A0, 0x00A3FF, 0x6DFFB0}
	case "amber":
		return [3]col{0xFFB000, 0xFF5E3A, 0xFFE066}
	case "red":
		return [3]col{0xFF2E63, 0xA020F0, 0xFF6A88}
	}
	return [3]col{0x4F6A9A, 0x3A3F8F, 0xB4C0D8}
}

// auroraPal — палитра сияния с плавным переходом при смене статуса.
func auroraPal() [3]col {
	var p [3]col
	for i := range p {
		p[i] = fxMix(func(k string) col { return auroraKeyPal(k)[i] })
	}
	return p
}

func auroraSkin() skin { return auroraSkinPal(auroraPal()) }

func auroraSkinPal(P [3]col) skin {
	return skin{
		text: cWhite, sub: 0xB9BECA, dim: 0x80879A,
		panel: func(c canvas, W, H, R float64) { auroraPanel(c, W, H, R, P) },
		card: func(c canvas, x, y, w, h, r float64) {
			c.roundA(x, y, w, h, r, cWhite, 15)
			c.borderA(x+0.5, y+0.5, w-1, h-1, r, cWhite, 28, 1)
		},
		btn: func(c canvas, x, y, w, h float64, hot, active bool) {
			a := uint8(18)
			if hot {
				a = 34
			}
			if active {
				a = 46
			}
			c.roundA(x, y, w, h, h/2, cWhite, a)
			c.borderA(x+0.5, y+0.5, w-1, h-1, h/2, cWhite, 42, 1)
		},
		menu: func(c canvas, x, y, w, h float64) {
			c.roundA(x, y+5, w, h, 16, cBlack, 110)
			c.roundA(x, y, w, h, 16, 0x0F121C, 250)
			c.borderA(x+0.5, y+0.5, w-1, h-1, 16, cWhite, 34, 1)
		},
		sel: func(c canvas, x, y, w, h float64) {
			c.roundA(x, y, w, h, 10, P[0], 72)
			c.borderA(x+0.5, y+0.5, w-1, h-1, 10, P[0], 170, 1)
		},
		selText: cWhite,
		on:      cAccent, // «включено» — всегда синий, а не цвет статуса
	}
}

func auroraPanel(c canvas, W, H, R float64, P [3]col) {
	t := animSec()
	c.lowres(W, H, func(c canvas) {
		c.fill(-10, -10, W+20, H+20, 0x070A12) // с запасом за края
		c.blob(70+40*math.Sin(t*0.52), 40+22*math.Cos(t*0.43), 160, 140, P[0], 205)
		c.blob(W-70+30*math.Cos(t*0.41), 105+26*math.Sin(t*0.37), 140, 125, P[1], 195)
		c.blob(150+45*math.Sin(t*0.29+1), 175+20*math.Cos(t*0.33), 125, 105, P[2], 115)
		bg := col(0x070A12)
		c.gradRound(-10, 0, W+20, H+10, 0, 0, 0, 0, H,
			gstop{0, bg, 0}, gstop{110 / H, bg, 80}, gstop{math.Min(0.95, 200/H), bg, 228}, gstop{1, bg, 240})
	})
	c.borderA(0.5, 0.5, W-1, H-1, R, cWhite, 30, 1)
}

const auY0 = 214.0 // начало содержимого стеклянной плашки

// auroraEnd — нижний край содержимого плашки.
func auroraEnd(d mainData) float64 { return auY0 + scheduleChrome(d) + chartBodyH(d) }

func auroraHeight(d mainData) float64 { return auroraEnd(d) + 40 }

func drawAuroraMain(c canvas, sk skin, W, H float64, d mainData) {
	now := clock()
	P := auroraPal()
	gl := fxGlow()
	sc := fxMix(func(k string) col { return auroraKeyPal(k)[2] })

	// шапка: заголовок не заходит под кнопку очереди
	qx := header(c, sk, W, d.q, 17, 32)
	// молния в шапке живёт по статусу: искрит, когда свет есть, чаще — перед отключением,
	// мерцает как гаснущая лампа, когда света нет
	ba, z := 255.0, 0.0
	switch d.in.key {
	case "green":
		z = boltSparks(c, 23.5, 32.5, sc, 4.5)
	case "amber":
		z = boltSparks(c, 23.5, 32.5, sc, 2.2)
	case "red":
		ba = 255 * flicker()
	}
	c.blob(23, 33, 14+6*z, 14+6*z, sc, uint8(math.Min(255, (70+120*gl)*ba/255+100*z)))
	if z > 0 {
		c.blob(23.5, 32.5, 8, 8, cWhite, uint8(160*z))
	}
	markID := icZap
	if d.in.key == "red" {
		markID = icZapOff
	}
	c.mark(markID, 14, 23, 18, cWhite, uint8(ba))
	// заголовок — кнопка адресов: «Свет · Ужгород» или «Дом · Ужгород» и стрелка вниз
	title := tr("Свет · ") + cityName()
	if multiPlaces() {
		title = placeName() + " · " + cityName()
	}
	if textW(title, 13, fBold) > qx-62 {
		title = cityName()
		if multiPlaces() {
			title = placeName()
		}
	}
	tw0 := math.Min(textW(title, 13, fBold), qx-62)
	if hover == "places" || placesOpen {
		c.roundA(10, 19, tw0+52, 28, 14, cWhite, 22)
	}
	c.text(title, 38, 17, tw0+4, 32, 13, fBold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	c.glyph(icChevron, 38+tw0+4, 17, 16, 32, 7, sk.sub)
	addHit(&popHits, c, 10, 19, tw0+52, 28, "places")

	// статус и таймер
	c.marquee(strings.ToUpper(d.in.label), 16, 64, W-32, 18, 11.5, fBold, P[2], DT_SINGLELINE|DT_VCENTER)
	// цифры отсчёта — крупно и жирно; слова («Без відключень», «Весь день») — спокойнее
	bs, bw := 42.0, fBold
	if !strings.ContainsAny(d.in.big, "0123456789") {
		bs, bw = 29, fSemibold
	}
	tw := textW(d.in.big, bs, bw)
	if tw > W-32 {
		bs = math.Min(bs, 31) * (W - 32) / tw
		tw = textW(d.in.big, bs, bw)
	}
	c.blob(16+tw/2, 110, tw/2+34, 34, P[0], uint8(60+30*pulse(3.2)))
	c.text(d.in.big, 16, 82, W-32, 54, bs, bw, sk.text, DT_SINGLELINE|DT_VCENTER)
	capW := W - 32
	if text, cl, hot, on := batteryBadge(); on {
		bw := math.Min(156, textW(text, 11, fSemibold)+30)
		bx := W - 16 - bw
		a := uint8(42)
		if hot {
			a = 96
		}
		c.roundA(bx, 133, bw, 22, 11, cl, a)
		if hot {
			c.borderA(bx+0.5, 133.5, bw-1, 21, 11, cl, 210, 1.3)
		}
		icon := icPower
		if hot {
			icon = icBattery
		}
		c.glyph(icon, bx+2, 133, 20, 22, 13, cl)
		c.text(text, bx+22, 133, bw-28, 22, 11, fSemibold, cl, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		addHit(&popHits, c, bx, 131, bw, 26, "watch")
		if bx-22 > 40 {
			capW = bx - 22
		}
	}
	c.marquee(d.in.caption, 16, 135, capW, 18, 12, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)

	// стеклянная плашка
	// при смене вкладки окно плавно меняет высоту — плашка едет вместе с ним
	end := auroraEnd(d) + H - auroraHeight(d)
	sk.card(c, 16, 166, W-32, end-166+8, 14)
	drawMainTabs(c, sk, W)

	x0, xw := 30.0, W-60
	msg := func(y float64, t string, ok bool) {
		tc := sk.sub
		if ok {
			tc = sk.text
		}
		c.marquee(t, x0, y, xw, 34, 12.5, fRegular, tc, DT_SINGLELINE|DT_VCENTER)
	}

	// содержимое вкладки: обрезаем по плашке (окно может ещё расти) и проявляем
	c.clip(17, 207, W-34, end+8-1-207)
	y := auY0
	if scheduleChrome(d) > 0 {
		tx, tw := chartToggleBox(x0, xw)
		drawChartToggle(c, sk, tx, y, tw)
		y += scheduleChrome(d)
	}
	switch {
	case tab == 3:
		drawAlertTab(c, sk, x0, y, xw)
	case tab == 4:
		drawGuardTab(c, sk, x0, y, xw)
	case tab == 2:
		drawStats(c, sk, P, x0, xw, y, now)
	case d.q == "" || !d.hasDay:
		t, ok := emptyText(d)
		msg(y, t, ok)
	default:
		drawDayChart(c, sk, x0, y, xw, d, now)
	}

	fade := func(t0 time.Time, dur time.Duration) {
		if k := animP(t0, dur); k < 1 {
			c.roundA(17, 207, W-34, end+8-1-207, 0, 0x13161F, uint8(220*(1-k)))
		}
	}
	fade(tabT0, 340*time.Millisecond)
	fade(chartT0, 260*time.Millisecond)
	c.unclip()

	// откуда данные (и когда облэнерго последний раз меняло этот день)
	src := trSrc(d.src)
	srcCol := sk.dim
	srcW := W - 44
	switch {
	case tab == 3:
		src = alertSourceLine()
	case tab == 4:
		src = tr("Сторож следит только на этом компьютере")
	case tab == 2:
		src = tr("По графику облэнерго, очередь ") + d.q
		if curCity() == "kyiv" {
			src = tr("По графику YASNO, группа ") + d.q
		}
		if curCity() == "krop" {
			src = tr("По графику облэнерго, очередь ") + d.q
		}
	case d.q == "" && curCity() == "kyiv":
		src = tr("Группа — по адресу на yasno.ua")
	case d.q == "":
		src = tr("Номер очереди — в счёте за свет или на сайте облэнерго")
	case src != "" && d.upd != "":
		src += " · " + d.upd
		if textW(tr("Источник: ")+src, 10, fRegular) <= W-44 {
			src = tr("Источник: ") + src
		}
		if !d.changed.IsZero() {
			src, srcCol = tr("Изменён в ")+d.changed.Format("15:04")+" · "+trSrc(d.src), mix(cAccent, cWhite, 0.25)
		}
		if d.odd {
			src, srcCol = tr("⚠ Весь день без света у всех очередей? Проверьте на сайте"), cAmber
		}
	}
	c.marquee(src, 22, end+14, srcW, 18, 10, fRegular, srcCol, DT_SINGLELINE|DT_VCENTER)
}

// shortAt — «18:00» или «завтра 18:00».
func shortAt(t, now time.Time) string {
	if dayKey(t) != dayKey(now) {
		return tr("завтра ") + t.Format("15:04")
	}
	return t.Format("15:04")
}

// curCity — выбранный город.
func curCity() string {
	mu.Lock()
	defer mu.Unlock()
	return cityID(cfg.City)
}
