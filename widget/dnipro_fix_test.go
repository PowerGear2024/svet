package main

import (
	"fmt"
	"testing"
	"time"
)

// Регрессия: Днепр помечает сутки киевской полуночью. Со старым .UTC() ts уезжал
// на день назад и сегодняшний график пропадал. Проверяем, что в локальной зоне
// (как у now/dayKey) сегодняшний день распознаётся.
func TestDniproKyivMidnight(t *testing.T) {
	loc := time.FixedZone("EET", 2*3600) // Киев зимой, UTC+2
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, loc)
	midnight := time.Date(2026, 12, 23, 0, 0, 0, 0, loc)
	ts := midnight.Unix()

	body := []byte(fmt.Sprintf(
		`{"fact":{"data":{"%d":{"GPV1.1":{"0":"no","1":"yes","2":"yes","3":"no"}}}}}`, ts))

	s, err := parseDnipro(body, now)
	if err != nil {
		t.Fatalf("parseDnipro вернул ошибку: %v", err)
	}
	if s.Today == nil {
		t.Fatalf("Today == nil — сегодняшний график не распознан (баг с UTC)")
	}
	if s.Today.Date != "2026-12-23" {
		t.Fatalf("Today.Date = %q, ожидалось 2026-12-23", s.Today.Date)
	}
	if _, ok := s.Today.Q["1.1"]; !ok {
		t.Fatalf("очередь 1.1 отсутствует: %v", s.Today.Q)
	}

	// И для надёжности: старое поведение (.UTC()) дало бы дату 2026-12-22
	if got := time.Unix(ts, 0).UTC().Format("2006-01-02"); got != "2026-12-22" {
		t.Fatalf("контроль: UTC-дата = %q, ожидалось 2026-12-22", got)
	}
}
