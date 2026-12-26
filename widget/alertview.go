package main

// Предупреждения показывает сам виджет: плавно меняет размер и «волной» от значка
// превращается в карточку — красную (тревога), зелёную (отбой) или янтарную (скоро
// отключение), держит её 30 секунд и так же плавно возвращается обратно. Так же, на
// 15 секунд, показывает, что нового после обновления.

import (
	"math"
	"strings"
	"time"
)

const (
	alertHold            = 30 * time.Second // сколько висит карточка
	newsHold             = 15 * time.Second
	alertMorph           = 900 * time.Millisecond
	alertW, alertH, alrR = 320.0, 104.0, 24.0
	newsRow              = 20.0 // высота строки «Что нового»
)

const (
	cAlarm col = 0xE11D2E
	cClear col = 0x10A66A
	cSoon  col = 0xC26A08
)

type alertScreen struct {
	ev         alertEvent
	begin, end time.Time // end — начало возврата
	lay, old   layers    // old — прежнее окно, если событие пришло поверх другого
	hasOld     bool
	bufA, bufB []byte
}

var alertShow alertScreen

// whatsNew — что нового в этой версии. Обычно заполняется из релиз-заметок
// манифеста (setWhatsNew при загрузке конфига). Значение ниже — запасное на
// случай, когда заметок ещё нет (их сохраняет версия, с которой обновляемся).
var whatsNew = []string{
	"Выше чёткость изображения",
	"Парящая тень под карточкой",
}

// setWhatsNew разбивает текст релиз-заметок на строки-пункты (до 4). Пустой
// текст оставляет запасной список.
func setWhatsNew(note string) {
	var out []string
	for _, ln := range strings.Split(note, "\n") {
		ln = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(ln), "•-–*·"))
		ln = strings.TrimSpace(ln)
		if ln != "" {
			out = append(out, ln)
		}
	}
	if len(out) > 4 {
		out = out[:4]
	}
	if len(out) > 0 {
		whatsNew = out
	}
}

var (
	newsPending bool // только что обновились — показать, что нового
	newsAfter   time.Time
)

func (a *alertScreen) active(now time.Time) bool {
	return !a.begin.IsZero() && now.Before(a.end.Add(alertMorph))
}

func (a *alertScreen) start(ev alertEvent, now time.Time) {
	a.hasOld = a.active(now) && a.lay.ok
	if a.hasOld {
		a.old = a.lay
	}
	a.ev, a.begin, a.end, a.lay = ev, now, now.Add(ev.hold()), layers{}
	if (ev.level == levelRed || ev.level == levelYellow) && !cfgCopy().Mute {
		playSiren()
	}
}

// dismiss — щелчок по окну: вернуть виджет сразу.
func (a *alertScreen) dismiss(now time.Time) bool {
	if a.begin.IsZero() || now.Before(a.begin.Add(alertMorph)) || !now.Before(a.end) {
		return false
	}
	a.end = now
	stopSound()
	return true
}

func (ev alertEvent) hold() time.Duration {
	if ev.level == levelNews {
		return newsHold
	}
	return alertHold
}

func (ev alertEvent) size() (w, h float64) {
	if ev.level == levelNews {
		return alertW, 74 + newsRow*float64(len(whatsNew))
	}
	return alertW, alertH
}

func (ev alertEvent) color() col {
	switch ev.level {
	case levelNone:
		return cClear
	case levelOutage:
		return cSoon
	}
	return cAlarm
}

// texts — заголовок и две строки карточки.
func (ev alertEvent) texts() (title, main, sub string) {
	city := cityLabel(ev.city)
	switch ev.level {
	case levelNone:
		sub = "Опасность миновала"
		if m := int(ev.dur.Minutes()); m >= 1 {
			sub = "Длилась " + durShort(m)
		}
		return "Отбой тревоги", city, sub
	case levelOutage:
		return "Скоро отключение", "в " + ev.until.Format("15:04") + " · через " + durText(ev.dur), city + " · очередь " + ev.queue
	}
	title = "Воздушная тревога"
	if ev.level == levelYellow {
		title = "Угроза дронов"
	}
	return title, city + " · с " + ev.since.In(time.Local).Format("15:04"), "Пройдите в укрытие"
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
func alertIcon() (x, y, r float64) { return 48, alertH/2 - 3, 26 }

func boltPts(cx, cy, r float64) []pointF {
	raw := [][2]float64{{0.15, -1.0}, {-0.45, 0.15}, {-0.05, 0.15}, {-0.15, 1.0}, {0.45, -0.15}, {0.05, -0.15}}
	pts := make([]pointF, len(raw))
	for i, p := range raw {
		pts[i] = pointF{float32(px(cx + p[0]*r)), float32(px(cy + p[1]*r))}
	}
	return pts
}

func drawNews(c canvas) {
	c.circleA(48, alertH/2-3, 26, tOn, 40)
	c.circleA(48, alertH/2-3, 21, tOn, 255)
	c.polyFill(boltPts(48, alertH/2-3, 14.5), 0xFFFFFF, 255)
	const tx, tw = 88.0, alertW - 88 - 16
	c.textFit("Виджет обновлён", tx, 13, tw, 25, 17, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit("Версия "+wgtVer+" · что нового", tx, 36, tw, 18, 11.5, fMedium, tOn, DT_LEFT|DT_SINGLELINE)
	for i, s := range whatsNew {
		y := 57 + newsRow*float64(i)
		c.circleA(tx+3, y+9, 2.2, tOn, 255)
		c.textFit(s, tx+13, y, tw-13, 18, 12, fRegular, cText, DT_LEFT|DT_SINGLELINE)
	}
}

func drawAlertContent(c canvas, ev alertEvent) {
	if ev.level == levelNews {
		drawNews(c)
		return
	}
	x, y, r := alertIcon()
	c.circleA(x, y, r, 0xFFFFFF, 40)
	c.circleA(x, y, r*0.8, 0xFFFFFF, 255)
	q := r * 0.46
	p := func(dx, dy float64) pointF { return pointF{float32(px(x + dx)), float32(px(y + dy))} }
	switch ev.level {
	case levelNone: // галочка
		c.line(x-q*0.9, y+q*0.05, x-q*0.2, y+q*0.75, r*0.17, cClear, 255)
		c.line(x-q*0.2, y+q*0.75, x+q*0.95, y-q*0.65, r*0.17, cClear, 255)
	case levelOutage: // молния
		c.polyFill(boltPts(x, y, r*0.56), cSoon, 255)
	default:
		c.polyFill([]pointF{p(0, -q*1.15), p(q*1.2, q*0.9), p(-q*1.2, q*0.9)}, cAlarm, 255)
		c.line(x, y-q*0.4, x, y+q*0.25, r*0.1, 0xFFFFFF, 255)
		c.circleA(x, y+q*0.58, r*0.06, 0xFFFFFF, 255)
	}
	title, main, sub := ev.texts()
	const tx, tw = 88.0, alertW - 88 - 16
	c.textFit(title, tx, 14, tw, 28, 19, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(main, tx, 42, tw, 20, 13.5, fSemibold, cText, DT_LEFT|DT_SINGLELINE)
	c.textFit(sub, tx, 64, tw, 18, 12, fMedium, lighten(ev.color(), 0.82), DT_LEFT|DT_SINGLELINE)
}

func smooth(x float64) float64 {
	x = max(0, min(1, x))
	return x * x * (3 - 2*x)
}

type rectI struct{ x, y, w, h int }

func widgetRect() rectI { return rectI{winX, winY, winW, winH} }

// alertRect — где стоит карточка: тот край виджета, что ближе к краю экрана,
// остаётся на месте, поэтому у трея она растёт вверх и влево.
func alertRect(w rectI, cw, ch float64) rectI {
	cx, cy := w.x+w.w/2, w.y+w.h/2
	wa := workAreaAt(cx, cy)
	r := rectI{w.x, w.y, S(cw), S(ch)}
	if cx > int(wa.Left+wa.Right)/2 {
		r.x = w.x + w.w - r.w
	}
	if cy > int(wa.Top+wa.Bottom)/2 {
		r.y = w.y + w.h - r.h
	}
	r.x = max(int(wa.Left), min(r.x, int(wa.Right)-r.w))
	r.y = max(int(wa.Top), min(r.y, int(wa.Bottom)-r.h))
	return r
}

func resizeBuf(b []byte, n int) []byte {
	if cap(b) < n {
		return make([]byte, n)
	}
	return b[:n]
}

// render рисует карточку или момент превращения. wr — место обычного виджета,
// under собирает его кадр. Возвращает картинку и её место на экране.
func (a *alertScreen) render(now time.Time, wr rectI, under func(*surf)) (*surf, rectI) {
	bw, bh := a.ev.size()
	br := alertRect(wr, bw, bh)
	if key := (contentKey{w: br.w, h: br.h}); !a.lay.ok || a.lay.key != key {
		applyTheme()
		cardRadius = alrR
		a.lay.glow = 0xFFD7D7
		card := func(c canvas) { alertCard(c, bw, bh, alrR, a.ev.color()) }
		if a.ev.level == levelNews { // не тревога — обычная карточка в цветах темы
			a.lay.glow = tOn
			card = func(c canvas) { drawCard(c, bw, bh) }
		}
		a.lay.build(getSurf(br.w, br.h), key, bw, bh, card, func(c canvas) { drawAlertContent(c, a.ev) })
	}
	t := now.Sub(a.begin).Seconds()
	p := t / alertMorph.Seconds() // доля карточки
	back := !now.Before(a.end)
	if back {
		p = 1 - float64(now.Sub(a.end))/float64(alertMorph)
	}
	if p >= 1 {
		s := getSurf(br.w, br.h)
		a.paint(s, &a.lay, t, now)
		return s, br
	}
	from, fl, fr, rad := &surf{w: wr.w, h: wr.h}, &lay, wr, layoutRadius(cfgCopy().Layout)
	if a.hasOld && !back {
		fl, fr, rad = &a.old, alertRect(wr, a.old.lw, a.old.lh), alrR
		if a.old.key != (contentKey{w: fr.w, h: fr.h}) { // сменился масштаб экрана
			fl, fr, rad = &lay, wr, layoutRadius(cfgCopy().Layout)
		}
		from = &surf{w: fr.w, h: fr.h}
	}
	a.bufA = resizeBuf(a.bufA, fr.w*fr.h*4)
	from.pix = a.bufA
	if fl == &lay {
		under(from)
	} else {
		a.paint(from, fl, t, now)
	}
	a.bufB = resizeBuf(a.bufB, br.w*br.h*4)
	to := &surf{w: br.w, h: br.h, pix: a.bufB}
	a.paint(to, &a.lay, t, now)
	u := rectI{x: min(fr.x, br.x), y: min(fr.y, br.y)}
	u.w, u.h = max(fr.x+fr.w, br.x+br.w)-u.x, max(fr.y+fr.h, br.y+br.h)-u.y
	s := getSurf(u.w, u.h)
	ix, iy, _ := alertIcon()
	morph(s, u, piece{from, fl, fr, px(rad)}, piece{to, &a.lay, br, px(alrR)}, max(0, p),
		float64(br.x)+px(ix), float64(br.y)+px(iy), 16)
	return s, u
}

// paint — карточка с живым фоном и полоской оставшегося времени.
func (a *alertScreen) paint(s *surf, l *layers, t float64, now time.Time) {
	copy(s.pix, l.base)
	ix, iy, ir := alertIcon()
	l.shade(s, l.glow, func(x, y float64) float64 { // круги от значка
		d := math.Hypot(x-ix, y-iy) - ir
		if d < 0 {
			return 0
		}
		f := d/64 - t*0.8
		f -= math.Floor(f)
		return 0.34 * f * f * f * math.Exp(-d/150)
	})
	// сколько ещё висит окно
	if left := a.end.Sub(now).Seconds() / a.ev.hold().Seconds(); left > 0 {
		x0, x1 := l.lw*0.12, l.lw*0.12+l.lw*0.76*min(1, left)
		l.shadeRect(s, 0xFFFFFF, x0, l.lh-11, x1, l.lh-9, 0.75)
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

// piece — готовый кадр на своём месте экрана.
type piece struct {
	s    *surf
	l    *layers
	r    rectI
	corn float64
}

// at — цвет точки экрана x, y, когда карточка растянута до прямоугольника
// cx, cy, cw, ch. Надписи стоят на месте и не искажаются, тянется только фон.
func (p *piece) at(x, y int, cx, cy, cw, ch float64, out *[3]float64) {
	l := p.l
	u := max(0, min(p.r.w-1, int((float64(x)+0.5-cx)/cw*float64(p.r.w))))
	v := max(0, min(p.r.h-1, int((float64(y)+0.5-cy)/ch*float64(p.r.h))))
	if l.mask[v*p.r.w+u] < 255 {
		u = p.r.w / 2 // скруглённый угол прежней формы — берём фон той же строки
	}
	bg := (v*p.r.w + u) * 4
	lx, ly := x-p.r.x, y-p.r.y
	if lx < 0 || ly < 0 || lx >= p.r.w || ly >= p.r.h || l.mask[ly*p.r.w+lx] < 255 {
		for c := range out {
			out[c] = float64(l.card[bg+c])
		}
		return
	}
	i := (ly*p.r.w + lx) * 4
	for c := range out { // содержимое + фон сквозь него + свет огоньков
		out[c] = float64(l.black[i+c]) + float64(l.card[bg+c])*float64(l.trans[i+c])/255 + float64(p.s.pix[i+c]) - float64(l.base[i+c])
	}
}

// morph — момент превращения a в b: форма плавно меняет размер, а новое
// содержимое открывается светящимся кругом из точки (ox, oy) в экранных
// координатах (у тревоги — значок, у настроек — центр виджета). softW —
// логическая ширина светящейся кромки (у тревоги шире, у настроек тоньше).
func morph(s *surf, u rectI, a, b piece, p float64, ox, oy float64, softW float64) {
	e := smooth(p)
	mix := func(x, y float64) float64 { return x + (y-x)*e }
	cx, cy := mix(float64(a.r.x), float64(b.r.x)), mix(float64(a.r.y), float64(b.r.y))
	cw, ch := mix(float64(a.r.w), float64(b.r.w)), mix(float64(a.r.h), float64(b.r.h))
	rad := min(mix(a.corn, b.corn), cw/2, ch/2)
	wx, wy := ox, oy
	far := math.Hypot(max(wx-cx, cx+cw-wx), max(wy-cy, cy+ch-wy))
	soft := softW * px(1) // ширина светящейся кромки
	wave := e*(far+2*soft) - soft
	var ca, cb [3]float64
	for y := 0; y < s.h; y++ {
		sy := float64(u.y+y) + 0.5
		dy := max(cy+rad-sy, sy-(cy+ch-rad), 0)
		for x := 0; x < s.w; x++ {
			i := (y*s.w + x) * 4
			sx := float64(u.x+x) + 0.5
			dx := max(cx+rad-sx, sx-(cx+cw-rad), 0)
			d := dx + dy
			if dx > 0 && dy > 0 {
				d = math.Hypot(dx, dy)
			}
			cov := max(0, min(1, rad-d+0.5))
			if cov == 0 {
				s.pix[i], s.pix[i+1], s.pix[i+2], s.pix[i+3] = 0, 0, 0, 0
				continue
			}
			k := smooth((wave-math.Hypot(sx-wx, sy-wy))/(2*soft) + 0.5)
			if k < 1 {
				a.at(u.x+x, u.y+y, cx, cy, cw, ch, &ca)
			}
			if k > 0 {
				b.at(u.x+x, u.y+y, cx, cy, cw, ch, &cb)
			}
			edge := 0.6 * 4 * k * (1 - k)
			al := math.Floor(cov*255 + 0.5)
			for c, g := range [3]float64{0.72 * 255, 0.84 * 255, 255} {
				v := ca[c]*(1-k) + cb[c]*k
				v = (v + (g-v)*edge) * cov
				s.pix[i+c] = byte(max(0, min(al, v+0.5)))
			}
			s.pix[i+3] = byte(al)
		}
	}
}

var notifiedStart time.Time // за какое отключение уже предупредили

// checkNotify предупреждает за cfg.NotifyMin минут до ближайшего отключения.
func checkNotify(now time.Time) {
	c := cfgCopy()
	if c.NotifyMin <= 0 || alertShow.active(now) { // тревога важнее: предупредим следом
		return
	}
	v := buildView(now)
	if !v.hasData || v.off || !v.hasUntil || v.until.Equal(notifiedStart) {
		return
	}
	left := v.until.Sub(now)
	if left <= 0 || left > time.Duration(c.NotifyMin)*time.Minute {
		return
	}
	notifiedStart = v.until
	alertShow.start(alertEvent{level: levelOutage, city: cityID(c.City), queue: c.Queue, until: v.until, dur: left}, now)
}
