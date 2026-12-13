package main

import (
	"testing"
	"time"
)

func TestKyivPossible(t *testing.T) {
	body := []byte(`{"3.1":{"today":{"slots":[
		{"start":100,"end":200,"type":"Definite"},
		{"start":400,"end":500,"type":"Possible"},
		{"start":700,"end":800,"type":"Probable"}
	],"date":"2026-12-13T00:00:00+02:00","status":"ScheduleApplies"},
	"tomorrow":{"slots":[],"date":"2026-12-14T00:00:00+02:00","status":"WaitingForSchedule"}}}`)
	loc := time.FixedZone("EET", 2*3600)
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, loc)
	s, err := kyivParse(body, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Today.Q["3.1"]) != 1 || s.Today.Q["3.1"][0] != (Interval{100, 200}) {
		t.Fatalf("шкала: %v", s.Today.Q["3.1"])
	}
	if !eq(s.Today.Maybe["3.1"], []Interval{{400, 500}, {700, 800}}) {
		t.Fatalf("возможно: %v", s.Today.Maybe["3.1"])
	}
}

func TestKyivParse(t *testing.T) {
	body := []byte(`{
 "1.1":{"today":{"slots":[{"start":0,"end":210,"type":"Definite"},{"start":210,"end":510,"type":"NotPlanned"},{"start":510,"end":810,"type":"Definite"},{"start":810,"end":1440,"type":"NotPlanned"}],"date":"2026-12-13T00:00:00+02:00","status":"ScheduleApplies"},
        "tomorrow":{"slots":[],"date":"2026-12-14T00:00:00+02:00","status":"WaitingForSchedule"},"updatedOn":"2026-12-12T21:45:01+00:00"},
 "10.1":{"today":{"slots":[{"start":1320,"end":1440,"type":"Definite"}],"date":"2026-12-13T00:00:00+02:00","status":"ScheduleApplies"},
        "tomorrow":{"slots":[{"start":60,"end":120,"type":"Definite"}],"date":"2026-12-14T00:00:00+02:00","status":"ScheduleApplies"},"updatedOn":"x"}}`)
	loc := time.FixedZone("EET", 2*3600)
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, loc)
	s, err := kyivParse(body, now)
	if err != nil {
		t.Fatal(err)
	}
	if s.Today == nil || len(s.Today.Q["1.1"]) != 2 || s.Today.Q["1.1"][1] != (Interval{510, 810}) || s.Today.Q["10.1"][0] != (Interval{1320, 1440}) {
		t.Fatalf("сегодня: %+v", s.Today)
	}
	if s.Tomorrow == nil || len(s.Tomorrow.Q) != 1 || s.Tomorrow.Q["10.1"][0] != (Interval{60, 120}) {
		t.Fatalf("завтра: %+v", s.Tomorrow)
	}
	// после полуночи: «сегодня» из API уже вчерашнее, берём его «завтра»
	s, _ = kyivParse(body, now.AddDate(0, 0, 1))
	if s == nil || s.Today == nil || s.Today.Q["10.1"][0] != (Interval{60, 120}) || s.Tomorrow != nil {
		t.Fatalf("после полуночи: %+v", s)
	}
	if !queueLess("2.1", "10.1") || queueLess("10.1", "9.1") {
		t.Fatal("порядок групп")
	}
	if _, err := kyivParse([]byte(`<html>`), now); err == nil {
		t.Fatal("мусор принят за график")
	}
}
