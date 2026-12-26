package main

import (
	"fmt"
	"testing"
	"time"
)

// Критический фикс 1.4.17: parseOE переводил ts в .UTC(), а OE_OUTAGE_DATA метит
// сутки киевской полуночью → сегодняшний график десятка городов (Львов, Полтава,
// Запорожье и др.) пропадал. Проверяем, что в локальной зоне он распознаётся.
func TestParseOEKyivMidnight(t *testing.T) {
	loc := time.FixedZone("EET", 2*3600) // Киев зимой, UTC+2
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, loc)
	midnight := time.Date(2026, 12, 26, 0, 0, 0, 0, loc)
	ts := midnight.Unix()

	body := []byte(fmt.Sprintf(
		`{"fact":{"data":{"%d":{"GPV1.1":{"16":"no","17":"no","18":"yes"}}}}}`, ts))

	s, err := parseOE(body, "poltava", now)
	if err != nil {
		t.Fatalf("parseOE вернул ошибку: %v", err)
	}
	if s.Today == nil {
		t.Fatalf("Today == nil — сегодняшний график не распознан (баг с UTC)")
	}
	if s.Today.Date != "2026-12-26" {
		t.Fatalf("Today.Date = %q, ожидалось 2026-12-26", s.Today.Date)
	}
	if ivs := s.Today.Q["1.1"]; len(ivs) == 0 {
		t.Fatalf("очередь 1.1 пуста, ожидалось отключение 16:00-18:00: %v", s.Today.Q)
	}
	// Контроль: старое .UTC() дало бы вчерашнюю дату.
	if got := time.Unix(ts, 0).UTC().Format("2006-01-02"); got != "2026-12-25" {
		t.Fatalf("контроль: UTC-дата = %q, ожидалось 2026-12-25", got)
	}
}

// Снисходительный разбор OE: пустая очередь `[]` и нестроковое значение часа не
// должны ронять разбор всего региона (раньше падало parseErr — весь город пустел).
func TestParseOELenientTypes(t *testing.T) {
	loc := time.FixedZone("EET", 2*3600)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, loc)
	ts := time.Date(2026, 12, 26, 0, 0, 0, 0, loc).Unix()

	body := []byte(fmt.Sprintf(
		`{"fact":{"data":{"%d":{"GPV1.1":[],"GPV1.2":{"1":"no","2":5,"3":"yes"}}}}}`, ts))

	s, err := parseOE(body, "poltava", now)
	if err != nil {
		t.Fatalf("parseOE упал на кривых типах, а должен был пропустить их: %v", err)
	}
	if s.Today == nil {
		t.Fatalf("Today == nil — валидная очередь 1.2 потеряна")
	}
	if _, ok := s.Today.Q["1.2"]; !ok {
		t.Fatalf("очередь 1.2 отсутствует: %v", s.Today.Q)
	}
	if ivs := s.Today.Q["1.2"]; len(ivs) != 1 || ivs[0].A != 0 || ivs[0].B != 60 {
		t.Fatalf("очередь 1.2: ожидалось отключение 00:00-01:00, получено %v", ivs)
	}
}

// Пустой fact.data == [] (как у Днепра при отсутствии данных) — graceful noDataErr.
func TestParseOEEmptyArray(t *testing.T) {
	now := time.Now()
	_, err := parseOE([]byte(`{"fact":{"data":[]}}`), "poltava", now)
	if !isNoData(err) {
		t.Fatalf("ожидался noDataErr на пустом [], получено: %v", err)
	}
}

// Отмена ГПВ в Кропивницком приходит ОТДЕЛЬНЫМ постом без заголовка «На DD.MM.YYYY».
// Раньше парсер требовал этот заголовок и пропускал отмену → показывал старый
// график. Теперь дату берём из любого DD.MM.YYYY, если сработало «скасовано».
func TestKropCancellationWithoutHeader(t *testing.T) {
	text := `За розпорядженням НЕК «Укренерго» 26.12.2026 застосування графіка ` +
		`погодинних відключень (ГПВ) скасовано.`
	date, q, empty, ok := kropParse(text)
	if !ok {
		t.Fatalf("отмена не распознана (ok=false) — виджет показал бы старый график")
	}
	if !empty {
		t.Fatalf("empty=false, а отмена должна давать пустой день")
	}
	if len(q) != 0 {
		t.Fatalf("при отмене очередей быть не должно: %v", q)
	}
	if date != "2026-12-26" {
		t.Fatalf("date = %q, ожидалось 2026-12-26", date)
	}
}

// Обычный пост с графиком Кропивницкого по-прежнему разбирается.
func TestKropScheduleStillParses(t *testing.T) {
	text := "На 26.12.2026 за розпорядженням НЕК:\nЧерга 1.1: 16-18\nЧерга 2.1: 12-14"
	date, q, empty, ok := kropParse(text)
	if !ok || empty {
		t.Fatalf("график не распознан: ok=%v empty=%v", ok, empty)
	}
	if date != "2026-12-26" {
		t.Fatalf("date = %q, ожидалось 2026-12-26", date)
	}
	if _, ok := q["1.1"]; !ok {
		t.Fatalf("очередь 1.1 отсутствует: %v", q)
	}
}

// Львов/Ровно/Черновцы убраны из каталога (нет источника графика): они не должны
// быть выбираемы, а их старые id в конфиге — уводиться на дефолт (uzh).
func TestRemovedCitiesNotSelectable(t *testing.T) {
	for _, info := range cityCatalog {
		switch info.ID {
		case "lviv", "rivne", "chernivtsi":
			t.Fatalf("убранный город %q всё ещё в каталоге", info.ID)
		}
	}
	for _, id := range []string{"lviv", "rivne", "chernivtsi"} {
		if got := cityID(id); got != "uzh" {
			t.Errorf("cityID(%q) = %q, ожидалось uzh (миграция удалённого города)", id, got)
		}
	}
}

// Защита от даунгрейда и лексикографических ловушек в verNewer.
func TestVerNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"1.4.17", "1.4.16", true},  // патч выше
		{"1.4.16", "1.4.17", false}, // не откатываемся
		{"1.4.16", "1.4.16", false}, // та же версия
		{"1.4.16", "1.4.9", true},   // численно, не лексикографически (16 > 9)
		{"1.4.1", "1.4.17", false},  // старый релиз с main не «новее»
		{"1.4", "1.4.16", false},    // короче и без патча — не новее
		{"1.5.0", "1.4.17", true},   // минор выше
		{"1.4.16.0", "1.4.16", false},
	}
	for _, c := range cases {
		if got := verNewer(c.a, c.b); got != c.want {
			t.Errorf("verNewer(%q,%q) = %v, ожидалось %v", c.a, c.b, got, c.want)
		}
	}
}
