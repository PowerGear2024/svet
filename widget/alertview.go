package main

// Окно тревоги: виджет сам плавно превращается в красное предупреждение (или в
// зелёный отбой), держит его 30 секунд и так же плавно возвращается обратно.
// Превращение — «волна»: круг расходится от значка.

import (
	"math"
	"time"
)

const (
	alertMorph = 900 * time.Millisecond
)

var alertHold = 30 * time.Second // сколько висит окно

const (
	cAlarm col = 0xE11D2E
	cClear col = 0x10A66A
)

type alertScreen struct {
	ev         alertEvent
	begin, end time.Time // end — начало возврата
	lay, old   layers    // old — прежнее окно, если событие пришло поверх другого
	hasOld     bool
	buf        []byte
}

var alertShow alertScreen

func (a *alertScreen) active(now time.Time) bool {
	return !a.begin.IsZero() && now.Before(a.end.Add(alertMorph))
}

func (a *alertScreen) start(ev alertEvent, now time.Time) {
	a.hasOld = a.active(now) && a.lay.ok
	if a.hasOld {
		a.old = a.lay
	}
	a.ev, a.begin, a.end, a.lay = ev, now, now.Add(alertHold), layers{}
}

// dismiss — щелчок по окну: вернуть виджет сразу.
func (a *alertScreen) dismiss(now time.Time) bool {
	if a.begin.IsZero() || now.Before(a.begin.Add(alertMorph)) || !now.Before(a.end) {
		return false
	}
	a.end = now
	return true
}

func (ev alertEvent) color() col {
	if ev.level == levelNone {
		return cClear
	}
	return cAlarm
}

func (ev alertEvent) texts() (title, hint, sub string) {
	switch ev.level {
	case levelNone:
		title, hint = "Отбой тревоги", "Опасность миновала"
		if m := int(ev.dur.Minutes()); m >= 1 {
			sub = "Длилась " + durShort(m)
		}
	case levelYellow:
		title, hint = "Угроза дронов", "Пройдите в укрытие"
	default:
		title, hint = "Воздушная тревога", "Пройдите в укрытие"
	}
	if ev.level != levelNone {
		sub = "С " + ev.since.In(time.Local).Format("15:04")
	}
	return
}

func durShort(m int) string {
	return durText(time.Duration(m) * time.Minute)
}

func alertCard(c canvas, w, h, r float64, cl col) {
	c.roundGrad(0, 0, w, h, r, lighten(cl, 0.10), darken(cl, 0.45), 255)
	c.roundA(3, 2.5, w-6, h*0.34, r-3, 0xFFFFFF, 18)
	c.borderA(0.8, 0.8, w-1.6, h-1.6, r, lighten(cl, 0.45), 255, 1.4)
}

// alertIcon — где стоит значок: из него расходятся волны.
func alertIcon(layout int, w, h float64) (x, y, r float64) {
	switch layout {
	case 3:
		return 32, h / 2, 15
	case 4:
		return w / 2, 66, 30
	}
	return 46, h/2 - 4, 25
}

func drawAlertIcon(c canvas, x, y, r float64, clear bool) {
	c.circleA(x, y, r, 0xFFFFFF, 40)
	c.circleA(x, y, r*0.8, 0xFFFFFF, 255)
	q := r * 0.46
	p := func(dx, dy float64) pointF { return pointF{float32(px(x + dx)), float32(px(y + dy))} }
	if clear { // галочка
		c.line(x-q*0.9, y+q*0.05, x-q*0.2, y+q*0.75, r*0.17, cClear, 255)
		c.line(x-q*0.2, y+q*0.75, x+q*0.95, y-q*0.65, r*0.17, cClear, 255)
		return
	}
	c.polyFill([]pointF{p(0, -q*1.15), p(q*1.2, q*0.9), p(-q*1.2, q*0.9)}, cAlarm, 255)
	c.line(x, y-q*0.4, x, y+q*0.25, r*0.1, 0xFFFFFF, 255)
	c.circleA(x, y+q*0.58, r*0.06, 0xFFFFFF, 255)
}

func drawAlertContent(c canvas, layout int, w, h float64, ev alertEvent) {
	title, hint, sub := ev.texts()
	city := cityLabel(ev.city)
	ix, iy, ir := alertIcon(layout, w, h)
	drawAlertIcon(c, ix, iy, ir, ev.level == levelNone)
	const soft col = 0xFFE4E6
	left, center := uintptr(DT_LEFT|DT_SINGLELINE), uintptr(DT_CENTER|DT_SINGLELINE)
	switch layout {
	case 3:
		c.textFit(title, 58, 8, 178, 24, 16, fBold, cText, left)
		c.textFit(city, 58, 31, 178, 16, 11, fMedium, soft, left)
		c.textFit(hint, 244, 11, w-244-20, 18, 11, fSemibold, cText, left)
		c.textFit(sub, 244, 30, w-244-20, 16, 10.5, fRegular, soft, left)
	case 4:
		c.textFit(title, 16, 106, w-32, 32, 22, fBold, cText, center)
		c.textFit(city, 16, 138, w-32, 22, 14, fSemibold, cText, center)
		c.textFit(hint, 16, 163, w-32, 20, 12.5, fMedium, soft, center)
		c.textFit(sub, 16, 184, w-32, 18, 11, fRegular, soft, center)
	default:
		x := 84.0
		c.textFit(title, x, 24, w-x-14, 28, 19, fBold, cText, left)
		c.textFit(city, x, 52, w-x-14, 20, 13, fSemibold, cText, left)
		c.textFit(hint, x, 74, w-x-14, 18, 12, fMedium, soft, left)
		c.textFit(sub, x, 94, w-x-14, 17, 11, fRegular, soft, left)
	}
}

func smooth(x float64) float64 {
	x = max(0, min(1, x))
	return x * x * (3 - 2*x)
}

// frame рисует окно тревоги поверх обычного кадра. under собирает обычный виджет.
func (a *alertScreen) frame(s *surf, now time.Time, under func()) {
	layout := cfgCopy().Layout
	key := contentKey{w: s.w, h: s.h, cfg: wconfig{Layout: layout, Scale: cfgCopy().Scale}}
	if !a.lay.ok || a.lay.key != key {
		w, h := layoutSize(layout)
		cardRadius = layoutRadius(layout)
		a.lay.build(s, key, w, h, func(c canvas) { alertCard(c, w, h, cardRadius, a.ev.color()) },
			func(c canvas) { drawAlertContent(c, layout, w, h, a.ev) })
		if a.hasOld && a.old.key != key {
			a.hasOld = false
		}
	}
	t := now.Sub(a.begin).Seconds()
	p := 1.0 // доля окна тревоги
	back := !now.Before(a.end)
	if back {
		p = 1 - float64(now.Sub(a.end))/float64(alertMorph)
	} else if t < alertMorph.Seconds() {
		p = t / alertMorph.Seconds()
	}
	if p >= 1 {
		a.paint(s, &a.lay, t, now)
		return
	}
	if a.hasOld && !back {
		a.paint(s, &a.old, t, now)
	} else {
		under()
	}
	from := append(a.buf[:0], s.pix...)
	a.buf = from
	a.paint(s, &a.lay, t, now)
	ix, iy, _ := alertIcon(layout, a.lay.lw, a.lay.lh)
	morph(s, from, max(0, p), px(ix), px(iy))
}

// paint — окно тревоги с живым фоном и полоской оставшегося времени.
func (a *alertScreen) paint(s *surf, l *layers, t float64, now time.Time) {
	copy(s.pix, l.base)
	ix, iy, ir := alertIcon(l.key.cfg.Layout, l.lw, l.lh)
	const glow col = 0xFFD7D7
	l.shade(s, glow, func(x, y float64) float64 { // круги от значка
		d := math.Hypot(x-ix, y-iy) - ir
		if d < 0 {
			return 0
		}
		f := d/64 - t*0.8
		f -= math.Floor(f)
		return 0.34 * f * f * f * math.Exp(-d/150)
	})
	// сколько ещё висит окно
	if left := a.end.Sub(now).Seconds() / alertHold.Seconds(); left > 0 {
		x0, x1 := l.lw*0.12, l.lw*0.12+l.lw*0.76*min(1, left)
		y1 := l.lh - 8.0
		if l.key.cfg.Layout == 3 {
			y1 = l.lh - 4
		}
		l.shadeRect(s, 0xFFFFFF, x0, y1-2, x1, y1, 0.75)
	}
}

func (l *layers) shade(s *surf, cl col, f func(x, y float64) float64) {
	l.shadePix(s, cl, 0, 0, s.w, s.h, f)
}

func (l *layers) shadeRect(s *surf, cl col, x0, y0, x1, y1, a float64) {
	l.shadePix(s, cl, max(0, int(px(x0))), max(0, int(px(y0))), min(s.w, int(px(x1))), min(s.h, int(px(y1))),
		func(_, _ float64) float64 { return a })
}

// shadePix добавляет свет позади содержимого; f — сила 0..1 в точке (логические единицы).
func (l *layers) shadePix(s *surf, cl col, x0, y0, x1, y1 int, f func(x, y float64) float64) {
	ch := [3]float32{float32(cl & 255), float32(cl >> 8 & 255), float32(cl >> 16 & 255)}
	k := 1 / px(1)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			i := y*s.w + x
			if l.mask[i] == 0 {
				continue
			}
			a := float32(f((float64(x)+0.5)*k, (float64(y)+0.5)*k))
			if a <= 0 {
				continue
			}
			cov, d, p := float32(l.mask[i])/255, bayer[(y&3)<<2|x&3], i*4
			for c := 0; c < 3; c++ {
				q := float32(s.pix[p+c]) + (ch[c]-float32(l.card[p+c]))*a*cov*float32(l.trans[p+c])/255 + d
				s.pix[p+c] = byte(max(0, min(q, float32(l.mask[i]))))
			}
		}
	}
}

// morph открывает новый кадр (в s.pix) поверх прежнего from кругом от точки ix, iy.
func morph(s *surf, from []byte, p, ix, iy float64) {
	w, h := float64(s.w), float64(s.h)
	soft := 16 * px(1) // ширина светящейся кромки
	far := math.Hypot(max(ix, w-ix), max(iy, h-iy))
	r := smooth(p)*(far+2*soft) - soft
	for y := 0; y < s.h; y++ {
		for x := 0; x < s.w; x++ {
			i := (y*s.w + x) * 4
			k := smooth((r-math.Hypot(float64(x)+0.5-ix, float64(y)+0.5-iy))/(2*soft) + 0.5)
			if k >= 1 {
				continue
			}
			if k <= 0 {
				copy(s.pix[i:i+4], from[i:i+4])
				continue
			}
			for c := 0; c < 4; c++ {
				s.pix[i+c] = byte(float64(from[i+c])*(1-k) + float64(s.pix[i+c])*k + 0.5)
			}
			al, edge := float64(s.pix[i+3]), 4*k*(1-k)
			for c, g := range [3]float64{0.72, 0.84, 1} {
				v := float64(s.pix[i+c])
				s.pix[i+c] = byte(max(0, min(al, v+(al*g-v)*0.6*edge)))
			}
		}
	}
}
