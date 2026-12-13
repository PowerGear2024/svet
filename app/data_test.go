package main

import (
	"testing"
	"time"
)

// Живой тест: качает график и печатает итог по очередям (go test -run Live -v).
func TestLiveFetch(t *testing.T) {
	now := time.Now()
	s, err := fetchSched("uzh", now)
	if err != nil {
		t.Skip("нет сети:", err)
	}
	if s.Today != nil {
		t.Log("Сегодня", s.Today.Date, "—", s.Today.Source)
		for _, q := range Queues {
			t.Log(q, ivText(s.Today.Q[q]))
		}
	}
	if s.Tomorrow != nil {
		t.Log("Завтра", s.Tomorrow.Date)
	} else {
		t.Log("Завтра: не опубликован")
	}
	st := statusAt(s, "4.1", now)
	t.Logf("4.1 сейчас: off=%v until=%v", st.Off, st.Until.Format("15:04"))
}

func TestCombine(t *testing.T) {
	cmds := map[string][]Interval{"4.1": {{510, 660}, {960, -1}}}
	fc := map[string][]Interval{"4.1": {{510, 660}, {960, 1080}, {1260, 1320}}, "1.1": {{1200, 1260}}}
	got := combine(cmds, 960, fc, 1000)
	if want := []Interval{{510, 660}, {960, 1080}, {1260, 1320}}; !eq(got["4.1"], want) {
		t.Fatalf("4.1: %v, ждали %v", got["4.1"], want)
	}
	if want := []Interval{{1200, 1260}}; !eq(got["1.1"], want) {
		t.Fatalf("1.1: %v, ждали %v", got["1.1"], want)
	}
}

func TestTimelineMidnight(t *testing.T) {
	now := time.Date(2026, 12, 10, 23, 10, 0, 0, time.Local)
	s := &Sched{
		Today:    &Day{Date: "2026-12-10", Q: map[string][]Interval{"1.1": {{1380, 1440}}}},
		Tomorrow: &Day{Date: "2026-12-11", Q: map[string][]Interval{"1.1": {{0, 90}}}},
	}
	st := statusAt(s, "1.1", now)
	if !st.Off || st.Until.Format("02 15:04") != "11 01:30" {
		t.Fatalf("через полночь: %+v", st)
	}
	if ok, _ := scheduledOffNear(s, "1.1", now.Add(-20*time.Minute), 15*time.Minute); !ok {
		t.Fatal("допуск 15 минут до начала не сработал")
	}
	if ok, _ := scheduledOffNear(s, "1.1", now.Add(-40*time.Minute), 15*time.Minute); ok {
		t.Fatal("ложное срабатывание за 40 минут до начала")
	}
}

func eq(a, b []Interval) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestKharkivLive(t *testing.T) {
	s, err := fetchSched("kharkiv", time.Now())
	if err != nil {
		t.Skip("нет сети:", err)
	}
	for _, d := range []*Day{s.Today, s.Tomorrow} {
		if d == nil {
			t.Log("нет дня")
			continue
		}
		t.Log("Харьков", d.Date)
		for _, q := range Queues {
			t.Log(q, ivText(d.Q[q]))
		}
	}
}
