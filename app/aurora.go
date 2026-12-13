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

// auroraEnd — нижний край содержимого плашки.
func auroraEnd(d mainData) float64 { return scheduleContentY() + chartBodyH(d) }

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
	c.bolt(16, 25, 15, cWhite, uint8(ba))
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
	c.marquee(d.in.caption, 16, 135, W-32, 18, 12, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)

	// стеклянная плашка
	// при смене вкладки окно плавно меняет высоту — плашка едет вместе с ним
	end := auroraEnd(d) + H - auroraHeight(d)
	sk.card(c, 16, 166, W-32, end-166+8, 14)
	labels := []string{tr("Сегодня"), tr("Завтра"), tr("Неделя")}
	var tabW [3]float64
	for i, l := range labels {
		tabW[i] = textW(l, 12, fSemibold)
	}
	togLabs := [2]float64{textW(tr("Шкала"), 11, fSemibold), textW(tr("Коло"), 11, fSemibold)}
	tabs, tog, segs, contentY := scheduleChrome(W, tabW, togLabs, scheduleShowsToggle(tab))
	// подчёркивание переезжает к выбранной вкладке
	up := animP(tabT0, 260*time.Millisecond)
	textAt := func(i int) (x, w float64) { return tabs[i].X + 6, tabs[i].W - 12 }
	x0t, w0t := textAt(tabOld)
	x1t, w1t := textAt(tab)
	ux := x0t + (x1t-x0t)*up
	uw := w0t + (w1t-w0t)*up
	c.blob(ux+uw/2, schedTabY+schedTabH-6, uw/2+6, 5, P[0], 140)
	c.pill(ux, schedTabY+schedTabH-8, uw, 2, P[0])
	for i, l := range labels {
		id := "tab" + string(rune('0'+i))
		tc := col(0x8C93A6)
		if tab == i {
			tc = mix(tc, cWhite, up)
		} else if hover == id {
			tc = sk.sub
		}
		x, w := textAt(i)
		c.text(l, x, tabs[i].Y, w+4, tabs[i].H, 12, fSemibold, tc, DT_SINGLELINE|DT_VCENTER)
		addHit(&popHits, c, tabs[i].X, tabs[i].Y, tabs[i].W, tabs[i].H, id)
	}
	if scheduleShowsToggle(tab) {
		drawChartToggle(c, sk, tog, segs)
	}

	x0, xw := 30.0, W-60
	msg := func(y float64, t string, ok bool) {
		tc := sk.sub
		if ok {
			tc = sk.text
		}
		c.marquee(t, x0, y, xw, 34, 12.5, fRegular, tc, DT_SINGLELINE|DT_VCENTER)
	}

	// содержимое вкладки: обрезаем по плашке (окно может ещё расти) и проявляем
	clipY := contentY - 7
	clipH := end + 8 - 1 - clipY
	if clipH < 1 {
		clipH = 1
	}
	c.clip(17, clipY, W-34, clipH)
	y := contentY
	switch {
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
			c.roundA(17, clipY, W-34, clipH, 0, 0x13161F, uint8(220*(1-k)))
		}
	}
	fade(tabT0, 340*time.Millisecond)
	fade(chartT0, 260*time.Millisecond)
	c.unclip()

	// откуда данные (и когда облэнерго последний раз меняло этот день)
	src := trSrc(d.src)
	srcCol := sk.dim
	switch {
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
	c.marquee(src, 22, end+14, W-44, 18, 10, fRegular, srcCol, DT_SINGLELINE|DT_VCENTER)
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
