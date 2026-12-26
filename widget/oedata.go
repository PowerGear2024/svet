package main

// OE_OUTAGE_DATA — достижимый запасной источник графиков облэнерго.
// Репозиторий yaroslav2901/OE_OUTAGE_DATA на GitHub: парсеры проекта кладут
// JSON по регионам и обновляют каждые ~5 минут, раздаёт их raw.githubusercontent.com
// — без Cloudflare, в отличие от energy-ua.info, который теперь закрыт
// JS-челленджем и обычному запросу недоступен. Берём OE, когда у города нет
// своего прямого источника или прямой не выложил день.
//
// Формат файла региона:
//   fact.data[<unix-начало-суток, UTC>][ "GPV<черга>" ][ "<час 1..24>" ] = yes|no|maybe|first|second
// Час N — интервал (N-1):00..N:00 по Киеву. yes — свет есть, no — нет,
// maybe — возможно нет, first/second — нет первые/вторые 30 минут часа.
// Завтра появляется, когда облэнерго публикует его: в fact.data добавляется
// второй ключ даты.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const oeBase = "https://raw.githubusercontent.com/yaroslav2901/OE_OUTAGE_DATA/main/data/"

// oeRegion — имя файла региона в data/. Пусто — у города нет файла в OE_OUTAGE_DATA.
func oeRegion(city string) string {
	switch cityID(city) {
	case "uzh":
		return "Zakarpattiaoblenerho"
	case "kharkiv":
		return "Kharkivoblenerho"
	case "lviv":
		return "Lvivoblenerho"
	case "poltava":
		return "Poltavaoblenergo"
	case "zaporizhzhia":
		return "Zaporizhzhiaoblenergo"
	case "ivano":
		return "Prykarpattiaoblenerho"
	case "ternopil":
		return "Ternopiloblenerho"
	case "chernihiv":
		return "Chernihivoblenergo"
	case "khmelnytskyi":
		return "Khmelnytskoblenerho"
	case "rivne":
		return "Rivneoblenergo"
	case "zhytomyr":
		return "Zhytomyroblenergo"
	case "cherkasy":
		return "Cherkasyoblenergo"
	}
	return ""
}

type oeFile struct {
	RegionID string `json:"regionId"`
	Fact     struct {
		Data   oeData `json:"data"`
		Update string `json:"update"`
		Today  int64  `json:"today"`
	} `json:"fact"`
}

// oeData — карта (unix-начало-суток → очереди → часы). Источник местами присылает
// пустые уровни как JSON-массив `[]` (так PHP json_encode([]) кодирует пустой
// объект) или нежданный тип в одной очереди/часе. Разбираем снисходительно: `[]`,
// null и любой нечитаемый узел считаем «данных нет» и пропускаем, а не роняем
// разбор всего региона — иначе одна кривая очередь обнуляла бы весь город.
type oeData map[string]map[string]map[string]string

func (d *oeData) UnmarshalJSON(b []byte) error {
	top := oeObj(b)
	if top == nil {
		*d = nil
		return nil
	}
	out := map[string]map[string]map[string]string{}
	for ts, raw := range top {
		if qs := oeQueuesObj(raw); len(qs) > 0 {
			out[ts] = qs
		}
	}
	*d = out
	return nil
}

// oeObj разбирает JSON-объект в карту сырых значений; nil, если это не объект
// (пустой `[]`, null, число, строка) либо разбор не удался.
func oeObj(b []byte) map[string]json.RawMessage {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '{' {
		return nil
	}
	m := map[string]json.RawMessage{}
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

// oeQueuesObj: очереди → часы, пропуская нечитаемые очереди.
func oeQueuesObj(raw json.RawMessage) map[string]map[string]string {
	obj := oeObj(raw)
	if obj == nil {
		return nil
	}
	out := map[string]map[string]string{}
	for gpv, qraw := range obj {
		if hrs := oeHoursObj(qraw); len(hrs) > 0 {
			out[gpv] = hrs
		}
	}
	return out
}

// oeHoursObj: час → пометка, пропуская нестроковые значения.
func oeHoursObj(raw json.RawMessage) map[string]string {
	obj := oeObj(raw)
	if obj == nil {
		return nil
	}
	out := map[string]string{}
	for h, vraw := range obj {
		var s string
		if json.Unmarshal(vraw, &s) == nil {
			out[h] = s
		}
	}
	return out
}

// oeIntervals переводит почасовые пометки одной черги в отрезки «нет света»
// и отдельно «возможно нет».
func oeIntervals(hours map[string]string) (off, maybe []Interval) {
	for hs, v := range hours {
		h, err := strconv.Atoi(hs)
		if err != nil || h < 1 || h > 24 {
			continue
		}
		base := (h - 1) * 60
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "no":
			off = append(off, Interval{base, base + 60})
		case "maybe":
			off = append(off, Interval{base, base + 60})
			maybe = append(maybe, Interval{base, base + 60})
		case "first":
			off = append(off, Interval{base, base + 30})
		case "second":
			off = append(off, Interval{base + 30, base + 60})
		}
	}
	return mergeIv(off), mergeIv(maybe)
}

// isQueue — name это одна из очередей 1.1–6.2.
func isQueue(name string) bool {
	for _, q := range Queues {
		if q == name {
			return true
		}
	}
	return false
}

// oeDay собирает день из блока очередей. nil, если ни одной валидной черги.
func oeDay(date string, queues map[string]map[string]string) *Day {
	q := map[string][]Interval{}
	maybe := map[string][]Interval{}
	for gpv, hours := range queues {
		name := strings.TrimPrefix(gpv, "GPV")
		if !isQueue(name) {
			continue
		}
		off, may := oeIntervals(hours)
		q[name] = off
		if len(may) > 0 {
			maybe[name] = may
		}
	}
	if len(q) == 0 {
		return nil
	}
	d := &Day{Date: date, Q: q, Source: "график OE_OUTAGE_DATA"}
	if len(maybe) > 0 {
		d.Maybe = maybe
	}
	return d
}

// oeFetch подменяется в тестах.
var oeFetch = fetchOE

func fetchOE(city string, now time.Time) (*Sched, error) {
	region := oeRegion(city)
	if region == "" {
		return nil, fmt.Errorf("OE_OUTAGE_DATA: нет региона %s", city)
	}
	body, err := httpGet(oeBase+region+".json", "Accept: application/json\r\n")
	if err != nil {
		return nil, err
	}
	return parseOE(body, city, now)
}

// parseOE разбирает JSON региона и раскладывает дни на сегодня/завтра.
func parseOE(body []byte, city string, now time.Time) (*Sched, error) {
	var f oeFile
	if err := json.Unmarshal(body, &f); err != nil {
		return nil, parseErr{fmt.Errorf("OE_OUTAGE_DATA: %v", err)}
	}
	today := dayKey(now)
	tom := dayKey(now.AddDate(0, 0, 1))
	var todayDay, tomDay *Day
	for ts, queues := range f.Fact.Data {
		n, err := strconv.ParseInt(ts, 10, 64)
		if err != nil {
			continue
		}
		// OE_OUTAGE_DATA метит сутки КИЕВСКОЙ полуночью (ts обычно 22:00 UTC пред.
		// дня), часть файлов — полночью UTC. Дату берём в локальной зоне now, как и
		// dayKey: при .UTC() киевская полночь уезжала на день назад и сегодняшний
		// график не совпадал → «график не опубликован» у десятка городов. Тот же
		// фикс, что уже сделан в dnipro.go.
		date := time.Unix(n, 0).In(now.Location()).Format("2006-01-02")
		switch date {
		case today:
			todayDay = oeDay(date, queues)
		case tom:
			tomDay = oeDay(date, queues)
		}
	}
	if todayDay == nil && tomDay == nil {
		return nil, noDataErr{fmt.Errorf("OE_OUTAGE_DATA: график не опубликован")}
	}
	return &Sched{Updated: now, City: cityID(city), Today: todayDay, Tomorrow: tomDay}, nil
}

// euaFetch — старый источник energy-ua.info (подменяется в тестах).
var euaFetch = fetchEnergyUA

// fetchFallback — запасной источник: сначала достижимый OE_OUTAGE_DATA,
// затем, если у него нет данных, старый energy-ua.info (сейчас обычно за Cloudflare).
func fetchFallback(city string, now time.Time) (*Sched, error) {
	if s, err := oeFetch(city, now); err == nil && s != nil {
		return s, nil
	}
	return euaFetch(city, now)
}
