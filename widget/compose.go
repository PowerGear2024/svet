package main

// Сборка кадра. Дорогая часть (карточка, текст, шкала — GDI/GDI+) рисуется
// только когда меняется содержимое, то есть примерно раз в минуту. Каждый кадр
// — это копия готовой картинки и несколько огоньков поверх пикселей.
//
// Огоньки лежат ПОЗАДИ содержимого. Чтобы не перерисовывать его, снимаем его на
// чёрном и на белом: разница даёт прозрачность каждого канала (в том числе для
// сглаживания ClearType), и свет огонька проходит ровно там, где виден фон.

import (
	"math"
	"time"
)

// contentKey — всё, от чего зависит неподвижная часть кадра.
type contentKey struct {
	minute int64
	cfg    wconfig
	s      *Sched
	notice string
	failed bool
	wait   bool // график ещё грузится
	w, h   int
	wxOK   bool // погода загружена (влияет на содержимое, когда графика нет)
	wxCond condKind
	wxTemp int
	wxDay  bool
}

type layers struct {
	key    contentKey
	ok     bool
	base   []byte // готовая картинка без огоньков (предумноженная, углы скруглены)
	card   []byte // одна карточка, без содержимого
	black  []byte // содержимое на чёрном
	trans  []byte // прозрачность содержимого по каналам
	mask   []byte // скругление углов
	lw, lh float64
	glow   col
	mark   nowMark
}

// nowMark — где стоит маркер «сейчас» (его мягкий ореол дышит поверх шкалы).
type nowMark struct {
	x, y float64
	ok   bool
}

var (
	lay     layers
	curMark nowMark
)

func currentKey(w, h int) contentKey {
	now := clock()
	n, until := currentNotice()
	if !now.Before(until) {
		n = ""
	}
	c := cfgCopy()
	c.X, c.Y, c.Opacity, c.NotifyMin, c.Copies = 0, 0, 0, 0, ""
	wx := weatherNow()
	k := contentKey{minute: now.Unix() / 60, cfg: c, s: currentSched(), notice: n,
		failed: fetchFailed(), wait: fetchPending(), w: w, h: h}
	if wx.ok && wx.fetchedCity == cityID(c.City) {
		k.wxOK, k.wxCond, k.wxTemp, k.wxDay = true, wx.cond, int(math.Floor(wx.tempC+0.5)), wx.isDay
	}
	return k
}

var (
	keyCache   contentKey
	keyCacheAt time.Time
	keyCached  bool
)

// freshKey — ключ содержимого, пересчитываемый не чаще ~раз в 200 мс: сам расчёт
// берёт несколько мьютексов (cfg, погода, график, уведомление, статус загрузки),
// а содержимое меняется в минутном масштабе. Между пересчётами отдаём прошлый
// ключ — на 60 к/с это убирает сотни лишних блокировок в секунду. В снапшоте
// (snapNow) троттлинг выключен, чтобы кадр был точным.
func freshKey(w, h int) contentKey {
	if !snapNow.IsZero() {
		return currentKey(w, h)
	}
	wall := time.Now()
	if keyCached && keyCache.w == w && keyCache.h == h && wall.Sub(keyCacheAt) < 200*time.Millisecond {
		return keyCache
	}
	keyCache, keyCacheAt, keyCached = currentKey(w, h), wall, true
	return keyCache
}

func rasterize(s *surf, fill byte, draw func(canvas)) []byte {
	for i := range s.pix {
		s.pix[i] = fill
	}
	c := newCanvas(s.dc)
	draw(c)
	c.done()
	call(pGdiFlush)
	return append([]byte(nil), s.pix...)
}

func (l *layers) rebuild(s *surf, key contentKey) {
	applyTheme()
	n := key.cfg.Layout
	w, h := layoutSize(n)
	cardRadius = layoutRadius(n)
	v := buildView(clock())
	curMark = nowMark{}
	if ws, ok := weatherShow(v); ok {
		weatherAnim.active, weatherAnim.weatherDrivers = true, weatherDrive(ws)
	} else {
		weatherAnim.active = false
	}
	fontScale = fontScaleOf(key.cfg.Scale) // крупнее только текст, окно не меняется
	l.build(s, key, w, h, func(c canvas) { drawCard(c, w, h) }, func(c canvas) { drawContent(c, n, w, h, v) })
	fontScale = 1.0
	l.mark, l.glow = curMark, statusColor(v)
}

// ssFactor — во сколько раз печатать слои крупнее для супер-сэмплинга. Печать
// идёт один раз на смену содержимого, поэтому ×2 почти бесплатно, а края и текст
// становятся заметно чётче (на 100% DPI больше нечему их сглаживать).
var ssMax = 2 // максимум супер-сэмплинга (1 — выключить)

func ssFactor(w, h int) int {
	if ssMax > 1 && w > 0 && h > 0 && w*h*4 <= 9_000_000 {
		return 2
	}
	return 1
}

// downsample усредняет блоки ss×ss (box-фильтр): сглаживает ступеньки кривых и
// контуры букв. Берём только RGB — альфа кадра задаётся маской скругления.
func downsample(src []byte, bw, bh, ss int) []byte {
	dw, dh := bw/ss, bh/ss
	out := make([]byte, dw*dh*4)
	n := ss * ss
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			var b, g, r int
			base := (y*ss*bw + x*ss) * 4
			for yy := 0; yy < ss; yy++ {
				p := base + yy*bw*4
				for xx := 0; xx < ss; xx++ {
					b += int(src[p])
					g += int(src[p+1])
					r += int(src[p+2])
					p += 4
				}
			}
			d := (y*dw + x) * 4
			out[d], out[d+1], out[d+2] = byte(b/n), byte(g/n), byte(r/n)
		}
	}
	return out
}

// build снимает карточку и содержимое и собирает из них готовую картинку.
func (l *layers) build(s *surf, key contentKey, w, h float64, card, content func(canvas)) {
	dw, dh := s.w, s.h
	l.lw, l.lh = w, h
	var cardL, black, white []byte
	if ss := ssFactor(dw, dh); ss > 1 {
		bs := makeSurf(dw*ss, dh*ss) // печатаем крупнее на отдельной поверхности
		old := scale
		scale = old * float64(ss)
		cardL = rasterize(bs, 0, card)
		black = rasterize(bs, 0, content)
		white = rasterize(bs, 255, content)
		scale = old
		bs.free()
		cardL = downsample(cardL, dw*ss, dh*ss, ss)
		black = downsample(black, dw*ss, dh*ss, ss)
		white = downsample(white, dw*ss, dh*ss, ss)
	} else {
		bs := s
		if bs.dc == 0 {
			bs = getSurf(dw, dh) // рисовать надписи можно только на поверхности GDI
		}
		cardL = rasterize(bs, 0, card)
		black = rasterize(bs, 0, content)
		white = rasterize(bs, 255, content)
	}
	l.card = cardL
	l.mask = cornerCoverage(dw, dh, px(cardRadius))
	l.black, l.trans = black, white
	l.base = make([]byte, len(black))
	for i := 0; i < len(black); i += 4 {
		cov := int(l.mask[i/4])
		for k := i; k < i+3; k++ {
			t := int(white[k]) - int(black[k])
			if t < 0 {
				t = 0
			}
			l.trans[k] = byte(t)
			p := min(int(black[k])+(int(l.card[k])*t+127)/255, 255)
			l.base[k] = byte((p*cov + 127) / 255)
		}
		l.base[i+3] = byte(cov)
	}
	l.key, l.ok = key, true
}

// bayer — порядок дизеринга: гасит полосы на очень слабых градиентах.
var bayer = [16]float32{0.03, 0.53, 0.16, 0.66, 0.78, 0.28, 0.91, 0.41, 0.22, 0.72, 0.09, 0.59, 0.97, 0.47, 0.84, 0.34}

func (l *layers) blend(s *surf, sp sprite, front bool) {
	cx, cy, r := float32(px(sp.x)), float32(px(sp.y)), float32(px(sp.r))
	if r <= 0 {
		return
	}
	x0, x1 := max(0, int(cx-r)), min(s.w-1, int(cx+r)+1)
	y0, y1 := max(0, int(cy-r)), min(s.h-1, int(cy+r)+1)
	ch := [3]float32{float32(sp.cl & 255), float32(sp.cl >> 8 & 255), float32(sp.cl >> 16 & 255)}
	ir2, str := 1/(r*r), float32(sp.a)
	for y := y0; y <= y1; y++ {
		dy := float32(y) + 0.5 - cy
		for x := x0; x <= x1; x++ {
			dx := float32(x) + 0.5 - cx
			f := 1 - (dx*dx+dy*dy)*ir2
			i := y*s.w + x
			if f <= 0 || l.mask[i] == 0 {
				continue
			}
			cov := float32(l.mask[i]) / 255
			a := str * f * f
			d := bayer[(y&3)<<2|x&3]
			p := i * 4
			for k := 0; k < 3; k++ {
				var add float32
				if front {
					add = (ch[k]*cov - float32(s.pix[p+k])) * a
				} else {
					add = (ch[k] - float32(l.card[p+k])) * a * cov * float32(l.trans[p+k]) / 255
				}
				q := float32(s.pix[p+k]) + add
				if add != 0 {
					q += d
				}
				s.pix[p+k] = byte(max(0, min(q, float32(l.mask[i]))))
			}
		}
	}
}

// blendStreak рисует струйку дождя позади содержимого: мягкий отрезок с
// затуханием по расстоянию до него (как blend, но для линии, а не пятна).
func (l *layers) blendStreak(s *surf, st streak) {
	ax, ay := float32(px(st.x)), float32(px(st.y))
	bx, by := float32(px(st.x+st.dx)), float32(px(st.y+st.len))
	r := float32(px(st.w))
	if r <= 0 {
		return
	}
	x0, x1 := max(0, int(min(ax, bx)-r)), min(s.w-1, int(max(ax, bx)+r)+1)
	y0, y1 := max(0, int(min(ay, by)-r)), min(s.h-1, int(max(ay, by)+r)+1)
	ch := [3]float32{float32(st.cl & 255), float32(st.cl >> 8 & 255), float32(st.cl >> 16 & 255)}
	vx, vy := bx-ax, by-ay
	len2 := vx*vx + vy*vy
	if len2 < 1e-3 {
		len2 = 1e-3
	}
	ir2, str := 1/(r*r), float32(st.a)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			i := y*s.w + x
			if l.mask[i] == 0 {
				continue
			}
			fx, fy := float32(x)+0.5-ax, float32(y)+0.5-ay
			tt := (fx*vx + fy*vy) / len2
			if tt < 0 {
				tt = 0
			} else if tt > 1 {
				tt = 1
			}
			dx, dy := fx-tt*vx, fy-tt*vy
			f := 1 - (dx*dx+dy*dy)*ir2
			if f <= 0 {
				continue
			}
			cov := float32(l.mask[i]) / 255
			a := str * f * f
			d := bayer[(y&3)<<2|x&3]
			p := i * 4
			for k := 0; k < 3; k++ {
				add := (ch[k] - float32(l.card[p+k])) * a * cov * float32(l.trans[p+k]) / 255
				q := float32(s.pix[p+k]) + add
				if add != 0 {
					q += d
				}
				s.pix[p+k] = byte(max(0, min(q, float32(l.mask[i]))))
			}
		}
	}
}

// wash — вспышка молнии: тянет весь кадр к голубовато-белому с силой f (0..1).
func (l *layers) wash(s *surf, f float32) {
	tint := [3]float32{255, 250, 236} // BGR: синевы больше
	for i := 0; i < s.w*s.h; i++ {
		m := l.mask[i]
		if m == 0 {
			continue
		}
		cov := float32(m)
		p := i * 4
		for k := 0; k < 3; k++ {
			q := float32(s.pix[p+k]) + (tint[k]*cov/255-float32(s.pix[p+k]))*f
			s.pix[p+k] = byte(max(0, min(q, cov)))
		}
	}
}

// composeFrame собирает кадр для момента t (секунды).
// calmBg — спокойный фон: живые огоньки замирают, виджет простаивает (ниже CPU).
var calmBg bool

func composeFrame(s *surf, t float64) {
	if calmBg {
		t = 0 // огоньки и «дыхание» маркера замирают — кадр становится неподвижным
	}
	if key := freshKey(s.w, s.h); !lay.ok || lay.key != key {
		lay.rebuild(s, key)
	}
	copy(s.pix, lay.base)
	if weatherAnim.active {
		for _, sp := range weatherSprites(weatherAnim.weatherDrivers, lay.lw, lay.lh, t) {
			lay.blend(s, sp, false)
		}
		for _, st := range weatherStreaks(weatherAnim.rain, weatherAnim.wind, lay.lw, lay.lh, t) {
			lay.blendStreak(s, st) // мягкий ореол струйки
			// чёткое яркое ядро — капля читается резко (HD-вид), стоит почти ничего:
			// струйка узкая, второй проход по той же тонкой области.
			core := st
			core.w *= 0.45
			core.a = math.Min(st.a*1.3, 0.92)
			core.cl = 0xEAF4FF
			lay.blendStreak(s, core)
		}
		if weatherAnim.flash {
			if f := lightningFlash(t); f > 0 {
				lay.wash(s, float32(f*0.6))
			}
		}
	} else {
		for _, sp := range ambientSprites(lay.lw, lay.lh, t, lay.glow) {
			lay.blend(s, sp, false)
		}
	}
	if lay.mark.ok {
		p := 0.5 + 0.5*math.Sin(t*math.Pi*0.8)
		lay.blend(s, sprite{lay.mark.x, lay.mark.y, 9 + 4*p, 0.20 + 0.25*p, cText}, true)
	}
}
