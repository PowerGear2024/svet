package main

// Экран «Статистика»: сводка по реальным отключениям (по питанию ноутбука)
// рядом с графиком облэнерго — сколько раз выключали, сколько часов без света,
// самое долгое, сколько раз не отключили вопреки графику, по дням и последние события.

import (
	"fmt"
	"maps"
	"math"
	"sort"
	"time"
)

const statsH = 600.0

var (
	statsDays = 7
	statsT0   time.Time // открытие экрана или смена периода — для анимации
)

// statsHeight — по содержимому: карточки, график и список событий.
func statsHeight() float64 {
	g := gatherStats(statsDays, clock())
	list := 52.0
	if n := len(g.recent); n > 0 {
		list = float64(n) * 36
	}
	wa := workArea()
	return math.Min(420+list+18, math.Min(statsH, float64(wa.Bottom-wa.Top)/scale-24))
}

func openStats() {
	view, dropOpen, placesOpen = "stats", false, false
	statsT0 = time.Now()
}

// statsAgg — итоги за период.
type statsAgg struct {
	n, planned, unplanned, restored int
	total, longest                  time.Duration
	longestAt                       time.Time
	planDays, planMin               int
	skipped                         int
	days                            []statsDayAgg
	recent                          []statEvent
	hasReal                         bool
}

type statsDayAgg struct {
	t             time.Time
	plan, real    int // минут
	known, actual bool
}

type statEvent struct {
	a, b time.Time
	kind string // planned | unplanned | skipped
}

func gatherStats(days int, now time.Time) statsAgg {
	mu.Lock()
	key := histKey(cfg.City, cfg.Queue)
	mins := maps.Clone(hist[key]) // копия — см. statsFor
	outs := append([]Outage(nil), events.Outages...)
	skips := append([]Skipped(nil), events.Skipped...)
	mu.Unlock()

	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, 1-days)
	var g statsAgg
	g.days = make([]statsDayAgg, days)
	for i := range g.days {
		t := from.AddDate(0, 0, i)
		d := statsDayAgg{t: t}
		if m, ok := mins[dayKey(t)]; ok {
			d.plan, d.known = m, true
			if m > 0 {
				g.planDays++
			}
		}
		g.planMin += d.plan
		g.days[i] = d
	}
	for _, o := range outs {
		end := o.End
		if end.IsZero() {
			end = now
		}
		if o.Place != key || !end.After(from) {
			continue // чужой адрес или закончилось до начала периода
		}
		g.hasReal = true
		if !o.End.IsZero() {
			g.restored++
		}
		dur := end.Sub(maxT(o.Start, from)) // началось до периода — считаем только его часть
		g.n++
		g.total += dur
		if o.Planned {
			g.planned++
		} else {
			g.unplanned++
		}
		if dur > g.longest {
			g.longest, g.longestAt = dur, o.Start
		}
		// минуты по дням (отключение может переходить через полночь)
		for i := range g.days {
			a, b := g.days[i].t, g.days[i].t.AddDate(0, 0, 1)
			s, e := maxT(a, o.Start), minT(b, end)
			if e.After(s) {
				g.days[i].real += int(e.Sub(s).Minutes())
				g.days[i].actual = true
			}
		}
		kind := "unplanned"
		if o.Planned {
			kind = "planned"
		}
		g.recent = append(g.recent, statEvent{o.Start, o.End, kind})
	}
	for _, s := range skips {
		if s.Place != key || s.Start.Before(from) {
			continue
		}
		g.hasReal = true
		g.skipped++
		g.recent = append(g.recent, statEvent{s.Start, s.End, "skipped"})
	}
	sort.Slice(g.recent, func(i, j int) bool { return g.recent[i].a.After(g.recent[j].a) })
	if len(g.recent) > 4 {
		g.recent = g.recent[:4]
	}
	return g
}

func maxT(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minT(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// durShort — «1 ч 53 мин», «40 мин», «—».
func durShort(d time.Duration) string {
	if d <= 0 {
		return "—"
	}
	return durText(d)
}

func drawStatsView(c canvas, sk skin, W, H float64) {
	now := clock()
	g := gatherStats(statsDays, now)
	P := auroraPal()
	k := animP(statsT0, 700*time.Millisecond) // счётчики «набегают», столбики растут

	// шапка
	sk.btn(c, 16, 16, 34, 34, hover == "back", false)
	c.glyph(icBack, 16, 16, 34, 34, 10.5, sk.text)
	addHit(&popHits, c, 16, 16, 34, 34, "back")
	c.text(tr("Статистика"), 60, 16, 140, 34, 14, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
	{
		w, sh := 122.0, 30.0
		sx, sy := W-16-w, 18.0
		c.roundA(sx, sy, w, sh, 15, cBlack, 46)
		for i, n := range []int{7, 30} {
			id := fmt.Sprintf("sd:%d", n)
			ix := sx + 3 + float64(i)*(w-6)/2
			tc := sk.sub
			if statsDays == n {
				sk.btn(c, ix, sy+3, (w-6)/2, sh-6, false, true)
				tc = sk.text
			} else if hover == id {
				tc = sk.text
			}
			c.text(trf("%d дн.", n), ix, sy, (w-6)/2, sh, 11, fSemibold, tc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
			addHit(&popHits, c, ix, sy, (w-6)/2, sh, id)
		}
	}

	// четыре карточки
	cw, chh := (W-32-10)/2, 76.0
	card := func(i int, glow col, title, value, sub string) {
		x := 16 + float64(i%2)*(cw+10)
		y := 62 + float64(i/2)*(chh+10)
		sk.card(c, x, y, cw, chh, 14)
		c.roundA(x+12, y, 26*k+2, 2, 1, glow, 230) // цветная метка сверху карточки
		c.circle(x+15, y+16, 3, glow)
		c.text(title, x+23, y+8, cw-24, 16, 9.5, fBold, sk.dim, DT_SINGLELINE|DT_VCENTER)
		c.marquee(value, x+12, y+24, cw-24, 30, 19, fBold, sk.text, DT_SINGLELINE|DT_VCENTER)
		c.marquee(sub, x+12, y+53, cw-20, 16, 9.5, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)
	}
	cnt := func(n int) string { return fmt.Sprint(int(math.Round(float64(n) * k))) }
	if g.hasReal {
		card(0, 0xFF2E63, tr("ОТКЛЮЧАЛИ"), cnt(g.n)+tr(" раз"), trf("по графику %d · вне %d", g.planned, g.unplanned))
		card(1, 0xA020F0, tr("БЕЗ СВЕТА"), hoursText(int(g.total.Minutes()*k)), tr("по графику ")+hoursText(g.planMin))
		lsub := "—"
		if !g.longestAt.IsZero() {
			lsub = weekDay(g.longestAt.Weekday()) + " " + g.longestAt.Format("02.01, 15:04")
		}
		card(2, 0xFFB000, tr("САМОЕ ДОЛГОЕ"), durShort(g.longest), lsub)
		card(3, 0x00E5A0, tr("НЕ ОТКЛЮЧИЛИ"), cnt(g.skipped)+tr(" раз"), tr("вопреки графику"))
	} else { // нет ноутбука или ещё не было отключений — только график
		card(0, 0xFF2E63, tr("ДНЕЙ С ОТКЛ."), cnt(g.planDays), trf("из %d по графику", knownDays(g)))
		card(1, 0xA020F0, tr("БЕЗ СВЕТА"), hoursText(int(float64(g.planMin)*k)), tr("часов по графику"))
		card(2, 0xFFB000, tr("В СРЕДНЕМ"), hoursText(g.planMin/max(1, knownDays(g))), tr("в день по графику"))
		card(3, 0x00E5A0, tr("НА САМОМ ДЕЛЕ"), "—", tr("считает ноутбук"))
	}

	// по дням: по графику (прозрачный столбик) и на самом деле (яркий внутри)
	y := 62 + 2*(chh+10) + 4
	sk.card(c, 16, y, W-32, 150, 14)
	c.text(tr("ПО ДНЯМ"), 28, y+10, 120, 16, 9.5, fBold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	lx := W - 28.0
	for _, l := range []struct {
		t string
		c col
		a uint8
	}{{tr("на самом деле"), P[0], 255}, {tr("по графику"), cWhite, 70}} {
		if !g.hasReal && l.a == 255 {
			continue // ноутбук ещё ничего не записал — только график
		}
		if !g.hasReal {
			l.c, l.a = P[0], 255
		}
		tw := textW(l.t, 9.5, fRegular)
		lx -= tw
		c.text(l.t, lx, y+10, tw+4, 16, 9.5, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)
		lx -= 14
		c.roundA(lx, y+14, 9, 9, 3, l.c, l.a)
		lx -= 12
	}
	maxM := 4 * 60
	for _, d := range g.days {
		maxM = max(maxM, d.plan*6/5, d.real*6/5) // запас сверху под подпись
	}
	bx0, bw0, bh := 28.0, W-56, 86.0
	yb := y + 30 + bh
	n := len(g.days)
	gap := 6.0
	if n > 10 {
		gap = 2
	}
	bw := (bw0 - float64(n-1)*gap) / float64(n)
	for i, d := range g.days {
		x := bx0 + float64(i)*(bw+gap)
		gi := ease(math.Max(0, math.Min(1, (float64(fxNow().Sub(statsT0))/float64(time.Millisecond)-float64(i)*(300/float64(n)))/450)))
		if statsT0.IsZero() {
			gi = 1
		}
		if d.known && d.plan > 0 {
			h := bh * float64(d.plan) / float64(maxM) * gi
			if g.hasReal {
				c.roundA(x, yb-h, bw, h, math.Min(4, bw/2), cWhite, 40)
			} else { // данных ноутбука нет — график яркий, с подписью часов
				c.gradRound(x, yb-h, bw, h, math.Min(4, bw/2), 0, yb-h, 0, yb, gstop{0, P[0], 235}, gstop{1, P[1], 200})
				if n <= 7 {
					c.text(hoursText(d.plan), x-12, yb-h-15, bw+24, 14, 9, fSemibold, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
				}
			}
		}
		if d.actual && d.real > 0 {
			h := bh * float64(d.real) / float64(maxM) * gi
			iw := math.Max(2, bw*0.55)
			c.gradRound(x+(bw-iw)/2, yb-h, iw, h, math.Min(3, iw/2), 0, yb-h, 0, yb, gstop{0, P[0], 255}, gstop{1, P[1], 230})
		}
		if !d.known && !d.actual {
			c.roundA(x+bw/2-1.5, yb-3, 3, 3, 1.5, cWhite, 40)
		}
		if n <= 7 || i%5 == 4 || i == n-1 {
			lab := weekDay(d.t.Weekday())
			if n > 7 {
				lab = d.t.Format("02")
			}
			lc := sk.dim
			if i == n-1 {
				lc = sk.text
			}
			c.text(lab, x-10, yb+3, bw+20, 15, 9.5, fSemibold, lc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		}
	}
	c.roundA(bx0, yb, bw0, 1, 0, cWhite, 30)

	// последние события
	y += 162
	c.text(tr("ПОСЛЕДНИЕ СОБЫТИЯ"), 22, y, 200, 16, 9.5, fBold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	y += 20
	if len(g.recent) == 0 {
		t := tr("Пока пусто. Реальные отключения считает ноутбук: когда он уходит на батарею и возвращается к сети.")
		c.text(t, 22, y, W-44, 52, 11, fRegular, sk.sub, DT_WORDBREAK|DT_END_ELLIPSIS)
		return
	}
	for i, e := range g.recent {
		ry := y + float64(i)*36
		dot, tag := col(0xFF3D73), tr("по графику")
		switch e.kind {
		case "unplanned":
			dot, tag = 0xFFB000, tr("вне графика")
		case "skipped":
			dot, tag = 0x00E5A0, tr("не отключили")
		}
		c.roundA(22, ry, W-44, 1, 0, cWhite, 16)
		c.blob(28, ry+18, 8, 8, dot, 140)
		c.circle(28, ry+18, 3.4, dot)
		end := tr("сейчас")
		if !e.b.IsZero() {
			end = e.b.Format("15:04")
		}
		when := weekDay(e.a.Weekday()) + " " + e.a.Format("02.01") + " · " + e.a.Format("15:04") + "–" + end
		c.marquee(when, 40, ry+2, W-150, 18, 11.5, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER)
		c.text(tag, 40, ry+18, W-150, 15, 9.5, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)
		d := "—"
		if e.kind != "skipped" {
			b := e.b
			if b.IsZero() {
				b = now
			}
			d = durText(b.Sub(e.a))
		}
		c.text(d, W-130, ry+2, 108, 33, 11, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
	}
}

func knownDays(g statsAgg) int {
	n := 0
	for _, d := range g.days {
		if d.known {
			n++
		}
	}
	return n
}
