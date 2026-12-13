package main

// Статистика: сколько часов в день не было света по графику — по каждому адресу.
// Пишется сама из загруженных графиков; хранится 90 дней в history.json.

import (
	"maps"
	"math"
	"strconv"
	"strings"
	"time"
)

// hist: «город|очередь» → дата → минут без света по графику (под mu).
var hist = map[string]map[string]int{}

func histKey(city, q string) string { return cityID(city) + "|" + q }

func loadHistory() {
	mu.Lock()
	defer mu.Unlock()
	loadJSON("history.json", &hist)
	if hist == nil {
		hist = map[string]map[string]int{}
	}
}

func ivMinutes(iv []Interval) int {
	n := 0
	for _, x := range iv {
		n += x.B - x.A
	}
	return n
}

// recordHistory записывает минуты без света за день now по всем адресам (под mu).
func recordHistory(now time.Time) {
	day := dayKey(now)
	changed := false
	for _, p := range cfg.Places {
		s := scheds[cityID(p.City)]
		if p.Queue == "" || s == nil || s.Today == nil || s.Today.Date != day {
			continue
		}
		k := histKey(p.City, p.Queue)
		if hist[k] == nil {
			hist[k] = map[string]int{}
		}
		if m := ivMinutes(s.Today.Q[p.Queue]); hist[k][day] != m || !hasDay(hist[k], day) {
			hist[k][day], changed = m, true
		}
	}
	if !changed {
		return
	}
	old := dayKey(now.AddDate(0, 0, -90))
	for _, days := range hist {
		for d := range days {
			if d < old {
				delete(days, d)
			}
		}
	}
	saveJSON("history.json", hist)
}

func hasDay(m map[string]int, d string) bool { _, ok := m[d]; return ok }

// statDay — день статистики: дата и минуты без света (known — данные есть).
type statDay struct {
	t     time.Time
	min   int
	known bool
}

// statsFor — последние n дней по выбранному адресу, последний — сегодня.
func statsFor(n int, now time.Time) []statDay {
	mu.Lock()
	days := maps.Clone(hist[histKey(cfg.City, cfg.Queue)]) // копия: обновление графика пишет в историю из другого потока
	mu.Unlock()
	out := make([]statDay, n)
	for i := range out {
		t := now.AddDate(0, 0, i-n+1)
		m, ok := days[dayKey(t)]
		out[i] = statDay{t, m, ok}
	}
	return out
}

// statSum — сумма минут и число дней с данными.
func statSum(sd []statDay) (int, int) {
	sum, n := 0, 0
	for _, d := range sd {
		if d.known {
			sum += d.min
			n++
		}
	}
	return sum, n
}

// hoursText — «4 ч», «4,5 ч», «40 мин».
func hoursText(m int) string {
	if m < 60 {
		return strconv.Itoa(m) + tr(" мин")
	}
	h := float64(m) / 60
	if math.Abs(h-math.Round(h)) < 0.05 {
		return strconv.Itoa(int(math.Round(h))) + tr(" ч")
	}
	return strings.Replace(strconv.FormatFloat(h, 'f', 1, 64), ".", decSep(), 1) + tr(" ч")
}

// drawStats — вкладка «Неделя»: столбики часов без света за 7 дней и итоги.
func drawStats(c canvas, sk skin, P [3]col, x0, xw, y float64, now time.Time) {
	sd := statsFor(7, now)
	sum, n := statSum(sd)
	month, mn := statSum(statsFor(30, now))
	maxM := 6 * 60
	for _, d := range sd {
		maxM = max(maxM, d.min)
	}
	const ch = 92.0 // высота области столбиков
	gap := 8.0
	bw := (xw - 6*gap) / 7
	yb := y + 18 + ch // линия основания
	c.roundA(x0, yb, xw, 1, 0, cWhite, 30)
	for i, d := range sd {
		bx := x0 + float64(i)*(bw+gap)
		today := i == len(sd)-1
		// столбики вырастают по очереди при открытии вкладки
		g := 1.0
		if !tabT0.IsZero() {
			g = ease(math.Max(0, math.Min(1, (float64(fxNow().Sub(tabT0))/float64(time.Millisecond)-float64(i)*45)/420)))
		}
		lc := sk.dim
		if today {
			lc = sk.text
		}
		c.text(weekDay(d.t.Weekday()), bx-4, yb+4, bw+8, 16, 10, fSemibold, lc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		if !d.known {
			c.roundA(bx+bw/2-6, yb-4, 12, 3, 1.5, cWhite, 40) // данных нет
			continue
		}
		h := math.Max(4, ch*float64(d.min)/float64(maxM)) * g
		if d.min == 0 {
			c.roundA(bx, yb-4, bw, 4, 2, 0x00E5A0, 200) // весь день со светом
			continue
		}
		a := uint8(170)
		if today {
			a = 255
			c.blob(bx+bw/2, yb-h/2, bw, h/2+10, P[0], uint8(90*g))
		}
		c.gradRound(bx, yb-h, bw, h, math.Min(6, bw/2), 0, yb-h, 0, yb, gstop{0, P[0], a}, gstop{1, P[1], a})
		if g > 0.6 {
			c.text(hoursText(d.min), bx-8, yb-h-17, bw+16, 15, 9.5, fSemibold, lc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		}
	}
	ty := yb + 28
	if n == 0 {
		statsLink(c, sk, x0+xw, ty+22)
		c.marquee(tr("Статистика появится, когда загрузится график"), x0, ty, xw, 20, 12, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)
		return
	}
	statsLink(c, sk, x0+xw, ty)
	c.marquee(tr("За неделю: ")+hoursText(sum), x0, ty, xw-118, 20, 12.5, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
	line := tr("в среднем ") + hoursText(sum/n) + tr(" в день")
	if mn > n {
		line += tr(" · за месяц ") + hoursText(month)
	}
	c.marquee(line, x0, ty+20, xw, 18, 10.5, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER)
}

// statsLink — кнопка «Вся статистика ›» справа от итога недели.
func statsLink(c canvas, sk skin, right, y float64) {
	t := tr("Вся статистика ›")
	w := textW(t, 11, fSemibold) + 20
	x := right - w
	sk.btn(c, x, y-3, w, 26, hover == "stats", hover == "stats")
	c.text(t, x, y-3, w, 26, 11, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	addHit(&popHits, c, x, y-3, w, 26, "stats")
}
