package main

import (
	"testing"
	"time"
)

// 1797638400 = 2026-12-19 00:00 UTC, 1797724800 = 2026-12-20 00:00 UTC.
const oeFixture = `{
  "regionId": "Uzhhorod",
  "lastUpdated": "2026-12-19T18:17:29.720Z",
  "fact": {
    "data": {
      "1797638400": {
        "GPV1.1": {"1":"yes","2":"yes"},
        "GPV2.1": {"15":"maybe"},
        "GPV3.1": {"17":"no","18":"no"},
        "GPV4.1": {"1":"first"},
        "GPV4.2": {"24":"second"}
      },
      "1797724800": {
        "GPV5.1": {"20":"no","21":"no"}
      }
    },
    "update": "19.12.2026 20:17",
    "today": 1797638400
  }
}`

func TestParseOE(t *testing.T) {
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.Local)
	s, err := parseOE([]byte(oeFixture), "uzh", now)
	if err != nil {
		t.Fatal(err)
	}
	if s.City != "uzh" || s.Today == nil || s.Tomorrow == nil {
		t.Fatalf("дни: %+v", s)
	}
	if s.Today.Date != "2026-12-19" || s.Tomorrow.Date != "2026-12-20" {
		t.Fatalf("даты: %s / %s", s.Today.Date, s.Tomorrow.Date)
	}
	if s.Today.Source != "график OE_OUTAGE_DATA" {
		t.Fatal(s.Today.Source)
	}
	// час N — интервал (N-1):00..N:00
	if !eq(s.Today.Q["3.1"], []Interval{{960, 1080}}) { // 16:00–18:00
		t.Fatalf("3.1: %v", s.Today.Q["3.1"])
	}
	// maybe попадает и в Q (отключение), и в Maybe
	if !eq(s.Today.Q["2.1"], []Interval{{840, 900}}) || !eq(s.Today.Maybe["2.1"], []Interval{{840, 900}}) {
		t.Fatalf("2.1: %v maybe %v", s.Today.Q["2.1"], s.Today.Maybe["2.1"])
	}
	// first — первые 30 минут часа, second — вторые
	if !eq(s.Today.Q["4.1"], []Interval{{0, 30}}) || !eq(s.Today.Q["4.2"], []Interval{{1410, 1440}}) {
		t.Fatalf("first/second: %v %v", s.Today.Q["4.1"], s.Today.Q["4.2"])
	}
	// очередь без отключений — пустой список, день считается опубликованным
	if iv, ok := s.Today.Q["1.1"]; !ok || len(iv) != 0 {
		t.Fatalf("1.1: %v ok=%v", iv, ok)
	}
	if !eq(s.Tomorrow.Q["5.1"], []Interval{{1140, 1260}}) { // 19:00–21:00
		t.Fatalf("завтра 5.1: %v", s.Tomorrow.Q["5.1"])
	}
}

func TestParseOETodayOnly(t *testing.T) {
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.Local)
	body := `{"fact":{"data":{"1797638400":{"GPV3.1":{"17":"no"}}},"today":1797638400}}`
	s, err := parseOE([]byte(body), "uzh", now)
	if err != nil || s.Today == nil || s.Tomorrow != nil {
		t.Fatalf("только сегодня: %+v %v", s, err)
	}
}

func TestParseOEMergeAndEmpty(t *testing.T) {
	// соседние часы сливаются в один отрезок
	off, _ := oeIntervals(map[string]string{"16": "no", "17": "no", "18": "no"})
	if !eq(off, []Interval{{900, 1080}}) { // 15:00–18:00
		t.Fatalf("слияние: %v", off)
	}
	// пустой график — ошибка «нет данных», а не спокойный день
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.Local)
	if _, err := parseOE([]byte(`{"fact":{"data":{}}}`), "uzh", now); err == nil {
		t.Fatal("пустой data принят")
	}
}

func TestFetchFallbackPrefersOE(t *testing.T) {
	oldOE, oldEUA := oeFetch, euaFetch
	defer func() { oeFetch, euaFetch = oldOE, oldEUA }()

	// OE ответил — energy-ua не трогаем
	oeFetch = func(city string, now time.Time) (*Sched, error) {
		return &Sched{City: cityID(city), Today: &Day{Date: "x", Q: map[string][]Interval{"1.1": {{1, 2}}}}}, nil
	}
	called := false
	euaFetch = func(string, time.Time) (*Sched, error) { called = true; return nil, errDown("не должны") }
	s, err := fetchFallback("lviv", time.Now())
	if err != nil || called || s.Today.Q["1.1"][0] != (Interval{1, 2}) {
		t.Fatalf("OE в приоритете: %v called=%v", err, called)
	}

	// OE без данных — уходим на energy-ua
	oeFetch = func(string, time.Time) (*Sched, error) { return nil, noDataErr{errDown("нет")} }
	euaFetch = func(city string, now time.Time) (*Sched, error) {
		return &Sched{City: cityID(city), Today: &Day{Date: "y", Q: map[string][]Interval{"2.2": {{3, 4}}}}}, nil
	}
	s, err = fetchFallback("lviv", time.Now())
	if err != nil || s.Today.Q["2.2"][0] != (Interval{3, 4}) {
		t.Fatalf("переход на energy-ua: %v %+v", err, s)
	}
}
