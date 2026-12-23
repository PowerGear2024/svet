package main

// Днепр (Дніпро та область) — АТ «ДТЕК Дніпровські електромережі».
// Своего достижимого облэнерго-API нет; energy-ua.info закрыт Cloudflare, а в
// OE_OUTAGE_DATA региона нет. Берём готовый JSON открытого проекта cr1ma/dnipro-outages
// на raw.githubusercontent (как OE_OUTAGE_DATA): та же схема fact.data[ts][группа][час].
// Группы Днепра — 1.1 … 18.1 (с префиксом GPV), значения yes/no/first/second.

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const dniproURL = "https://raw.githubusercontent.com/cr1ma/dnipro-outages/main/data/dnipro.json"

func fetchDnipro(now time.Time) (*Sched, error) {
	body, err := httpGet(dniproURL, "Accept: application/json\r\n")
	if err != nil {
		return nil, err
	}
	return parseDnipro(body, now)
}

// dniproQueue — группа вида N.1 / N.2, N = 1..24 (у Днепра сейчас 1.1 … 18.1).
func dniproQueue(name string) bool {
	p := strings.SplitN(name, ".", 2)
	if len(p) != 2 {
		return false
	}
	n, err := strconv.Atoi(p[0])
	return err == nil && n >= 1 && n <= 24 && (p[1] == "1" || p[1] == "2")
}

// dniproQueues — список групп по умолчанию, пока график не загружен.
var dniproQueues = func() []string {
	q := make([]string, 0, 18)
	for i := 1; i <= 18; i++ {
		q = append(q, fmt.Sprintf("%d.1", i))
	}
	return q
}()

func parseDnipro(body []byte, now time.Time) (*Sched, error) {
	var f oeFile
	if err := json.Unmarshal(body, &f); err != nil {
		return nil, parseErr{fmt.Errorf("Dnipro: %v", err)}
	}
	today := dayKey(now)
	tom := dayKey(now.AddDate(0, 0, 1))
	mk := func(queues map[string]map[string]string, date string) *Day {
		q := map[string][]Interval{}
		maybe := map[string][]Interval{}
		for gpv, hours := range queues {
			name := strings.TrimPrefix(gpv, "GPV")
			if !dniproQueue(name) {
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
		d := &Day{Date: date, Q: q, Source: "график ДТЕК Дніпро"}
		if len(maybe) > 0 {
			d.Maybe = maybe
		}
		return d
	}
	var todayDay, tomDay *Day
	for ts, queues := range f.Fact.Data {
		n, err := strconv.ParseInt(ts, 10, 64)
		if err != nil {
			continue
		}
		// Днепр помечает сутки киевской полуночью (в отличие от OE — полночь UTC),
		// поэтому дату берём в локальной зоне now, как и dayKey, иначе ts уедет на
		// день назад и сегодняшний график не совпадёт («график не опубликован»).
		date := time.Unix(n, 0).In(now.Location()).Format("2006-01-02")
		switch date {
		case today:
			todayDay = mk(queues, date)
		case tom:
			tomDay = mk(queues, date)
		}
	}
	if todayDay == nil && tomDay == nil {
		return nil, noDataErr{fmt.Errorf("Dnipro: график не опубликован")}
	}
	return &Sched{Updated: now, City: "dnipro", Today: todayDay, Tomorrow: tomDay}, nil
}
