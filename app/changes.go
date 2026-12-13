package main

// Изменения графика: облэнерго может поменять уже опубликованный день.
// Сравниваем только то, что ещё впереди (прошедшее не интересно, а у незакрытых
// фактических команд конец «ползёт» вместе с часами), и с допуском 15 минут —
// чтобы не шуметь из-за мелких уточнений.

import (
	"time"
)

const changeTol = 15 // минут разницы, меньше которой не беспокоим

// ivFuture — интервалы, обрезанные по моменту from (минуты от начала дня).
func ivFuture(iv []Interval, from int) []Interval {
	var out []Interval
	for _, x := range iv {
		if x.B > from {
			out = append(out, Interval{max(x.A, from), x.B})
		}
	}
	return out
}

// ivDiff — сколько минут суток отличаются между двумя наборами отключений.
func ivDiff(a, b []Interval) int {
	var m [1440]int8
	for _, x := range a {
		for i := max(x.A, 0); i < min(x.B, 1440); i++ {
			m[i] |= 1
		}
	}
	for _, x := range b {
		for i := max(x.A, 0); i < min(x.B, 1440); i++ {
			m[i] |= 2
		}
	}
	n := 0
	for _, v := range m {
		if v == 1 || v == 2 {
			n++
		}
	}
	return n
}

type schedChange struct {
	day      string // «сегодня» | «завтра»
	was, now []Interval
}

// diffDay сравнивает один и тот же день в старом и новом графике для очереди q.
// Новый день получает отметку Changed (или наследует старую).
func diffDay(old, nw *Day, q string, from int, label string, now time.Time) *schedChange {
	if old == nil || nw == nil || old.Date != nw.Date || q == "" {
		return nil
	}
	if old != nw {
		for k, v := range old.Changed { // отметки прошлых изменений переживают загрузку
			if _, ok := nw.Changed[k]; !ok {
				if nw.Changed == nil {
					nw.Changed = map[string]time.Time{}
				}
				nw.Changed[k] = v
			}
		}
	}
	was, is := ivFuture(old.Q[q], from), ivFuture(nw.Q[q], from)
	if ivDiff(was, is) < changeTol {
		return nil
	}
	if nw.Changed == nil {
		nw.Changed = map[string]time.Time{}
	}
	nw.Changed[q] = now
	return &schedChange{label, was, is}
}

// schedChanges — что поменялось в графике очереди q (сегодня — только впереди).
func schedChanges(old, nw *Sched, q string, now time.Time) []schedChange {
	if old == nil || nw == nil || old.City != nw.City {
		return nil
	}
	var out []schedChange
	if c := diffDay(old.Today, nw.Today, q, now.Hour()*60+now.Minute(), "сегодня", now); c != nil {
		out = append(out, *c)
	}
	if c := diffDay(old.Tomorrow, nw.Tomorrow, q, 0, "завтра", now); c != nil {
		out = append(out, *c)
	}
	return out
}

// changeText — заголовок и текст уведомления об изменении.
func changeText(ch []schedChange, q, city string) (string, string) {
	c := ch[0]
	title := tr("График на " + c.day + " изменён") // «сегодня» / «завтра» — оба в словаре
	if len(ch) > 1 {
		title = tr("График изменён")
	}
	body := trf("%s, очередь %s", city, q)
	sep := ": "
	for _, c := range ch {
		pre := ""
		if len(ch) > 1 {
			pre = tr(c.day) + ": "
		}
		switch {
		case len(c.now) == 0:
			body += sep + trf("%sотключений больше нет (было %s)", pre, ivText(c.was))
		case len(c.was) == 0:
			body += sep + trf("%sдобавили %s", pre, ivText(c.now))
		default:
			body += sep + trf("%sбыло %s, стало %s", pre, ivText(c.was), ivText(c.now))
		}
		sep = "; "
	}
	return title, body
}

// plausible — похож ли день на настоящий график. Бывает, что облэнерго выкладывает
// заготовку или ошибку: все очереди без света круглые сутки, интервалы задом наперёд.
func plausible(d *Day) bool {
	if d == nil || len(d.Q) == 0 {
		return true // «графика нет» — это не ошибка, а отсутствие данных
	}
	allDay := 0
	for _, ivs := range d.Q {
		for _, iv := range ivs {
			if iv.A < 0 || iv.B > 24*60 || iv.A >= iv.B {
				return false
			}
		}
		if ivMinutes(ivs) >= 23*60 {
			allDay++
		}
	}
	return !(len(d.Q) >= 4 && allDay == len(d.Q))
}

// checkPlausible помечает неправдоподобный день. Прежний график не подставляем:
// аварийное отключение на весь день у всех очередей бывает и на самом деле, поэтому
// показываем то, что выложило облэнерго, но с предупреждением «проверьте на сайте».
func checkPlausible(nw *Day) {
	if nw != nil && !plausible(nw) {
		nw.Odd = true
	}
}
