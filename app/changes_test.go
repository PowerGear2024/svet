package main

import (
	"testing"
	"time"
)

func TestSchedChanges(t *testing.T) {
	now := time.Date(2026, 12, 12, 15, 0, 0, 0, time.Local)
	day := func(iv ...Interval) *Day {
		return &Day{Date: "2026-12-12", Q: map[string][]Interval{"4.2": iv}}
	}
	mk := func(d *Day) *Sched { return &Sched{Today: d, City: "uzh"} }

	// прошедшее изменилось — молчим
	if ch := schedChanges(mk(day(Interval{360, 510}, Interval{960, 1080})), mk(day(Interval{400, 510}, Interval{960, 1080})), "4.2", now); len(ch) != 0 {
		t.Fatalf("прошедшее не должно считаться изменением: %+v", ch)
	}
	// мелкое уточнение (10 минут) — молчим
	if ch := schedChanges(mk(day(Interval{960, 1080})), mk(day(Interval{970, 1080})), "4.2", now); len(ch) != 0 {
		t.Fatalf("уточнение на 10 минут — не изменение: %+v", ch)
	}
	// перенос на час — сообщаем
	nw := mk(day(Interval{1020, 1140}))
	ch := schedChanges(mk(day(Interval{960, 1080})), nw, "4.2", now)
	if len(ch) != 1 || nw.Today.Changed["4.2"].IsZero() {
		t.Fatalf("перенос на час должен быть изменением: %+v", ch)
	}
	title, body := changeText(ch, "4.2", "Ужгород")
	if title != "График на сегодня изменён" || body != "Ужгород, очередь 4.2: было 16:00–18:00, стало 17:00–19:00" {
		t.Fatalf("текст: %q / %q", title, body)
	}
	// незакрытая команда: конец идёт за часами — не изменение
	if ch := schedChanges(mk(day(Interval{840, 900})), mk(day(Interval{840, 900})), "4.2", now); len(ch) != 0 {
		t.Fatal("одинаковые дни")
	}
	// отметка «изменено» переживает следующую загрузку без изменений
	again := mk(day(Interval{1020, 1140}))
	schedChanges(nw, again, "4.2", now.Add(10*time.Minute))
	if !again.Today.Changed["4.2"].Equal(nw.Today.Changed["4.2"]) {
		t.Fatal("отметка изменения потерялась")
	}
	// другой город — не сравниваем
	other := mk(day())
	other.City = "kharkiv"
	if ch := schedChanges(mk(day(Interval{960, 1080})), other, "4.2", now); len(ch) != 0 {
		t.Fatal("разные города не сравниваются")
	}
}

func TestPlausible(t *testing.T) {
	full := []Interval{{0, 24 * 60}}
	odd := &Day{Q: map[string][]Interval{"1.1": full, "1.2": full, "2.1": full, "2.2": full}}
	if plausible(odd) {
		t.Fatal("все очереди весь день — должно быть подозрительно")
	}
	ok := &Day{Q: map[string][]Interval{"1.1": full, "1.2": {{600, 720}}, "2.1": nil, "2.2": {{0, 240}}}}
	if !plausible(ok) {
		t.Fatal("обычный график признан странным")
	}
	if plausible(&Day{Q: map[string][]Interval{"1.1": {{720, 600}}}}) {
		t.Fatal("интервал задом наперёд должен быть подозрительным")
	}
	checkPlausible(odd)
	if !odd.Odd {
		t.Fatal("странный день не помечен")
	}
}
