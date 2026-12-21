package main

// Киев — весь город, ДТЕК Київські електромережі. Источник — открытый API YASNO
// (им пользуются сайт и приложение yasno.ua): графики всех групп на сегодня и завтра.
//   GET https://app.yasno.ua/api/blackout-service/public/shutdowns/regions/25/dsos/902/planned-outages
//   {"20.1": {"today": {"slots": [{"start":0,"end":210,"type":"Definite"}, …],
//             "date": "2026-12-13T00:00:00+02:00", "status": "ScheduleApplies"},
//            "tomorrow": {…, "status": "WaitingForSchedule"}, "updatedOn": "…"}, …}
// start/end — минуты от начала суток; Definite — света нет, NotPlanned — есть,
// Possible и Probable — возможно нет (на «Коле» янтарь, в «Шкалу» не попадают).

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const kyivAPI = "https://app.yasno.ua/api/blackout-service/public/shutdowns/regions/25/dsos/902/planned-outages"

type kyDay struct {
	Slots []struct {
		Start int    `json:"start"`
		End   int    `json:"end"`
		Type  string `json:"type"`
	} `json:"slots"`
	Date   string `json:"date"`
	Status string `json:"status"`
}

type kyGroup struct {
	Today    *kyDay `json:"today"`
	Tomorrow *kyDay `json:"tomorrow"`
}

// kyivQueues — группы Киева, если график ещё не загружен (потом — из самого графика).
var kyivQueues = func() []string {
	var q []string
	for i := 1; i <= 60; i++ {
		q = append(q, fmt.Sprintf("%d.1", i))
	}
	return q
}()

func fetchKyiv(now time.Time) (*Sched, error) {
	body, err := httpGet(kyivAPI, "Accept: application/json\r\n")
	if err != nil {
		return nil, err
	}
	return kyivParse(body, now)
}

func kyivParse(body []byte, now time.Time) (*Sched, error) {
	var groups map[string]kyGroup
	if err := json.Unmarshal(body, &groups); err != nil {
		return nil, parseErr{fmt.Errorf("YASNO: %v", err)}
	}
	if len(groups) == 0 {
		return nil, parseErr{fmt.Errorf("YASNO: пустой ответ")}
	}
	s := &Sched{Updated: now}
	mk := func(want string, pick func(kyGroup) *kyDay) *Day {
		d := &Day{Date: want, Q: map[string][]Interval{}, Source: "график YASNO"}
		any := false
		for name, g := range groups {
			day := pick(g)
			if day == nil || day.Status == "WaitingForSchedule" {
				continue
			}
			if t, err := time.Parse(time.RFC3339, day.Date); err == nil && dayKey(t.In(now.Location())) != want {
				continue // графики за другой день (например, вчерашний «сегодня» после полуночи)
			}
			var iv, mb []Interval
			for _, sl := range day.Slots {
				if sl.End <= sl.Start {
					continue
				}
				a, b := max(0, sl.Start), min(1440, sl.End)
				switch strings.ToLower(sl.Type) {
				case "definite":
					iv = append(iv, Interval{a, b})
				case "possible", "probable":
					mb = append(mb, Interval{a, b})
				}
			}
			d.Q[name] = mergeIv(iv)
			if len(mb) > 0 {
				if d.Maybe == nil {
					d.Maybe = map[string][]Interval{}
				}
				d.Maybe[name] = mergeIv(mb)
			}
			any = true
		}
		if !any {
			return nil
		}
		return d
	}
	today, tom := dayKey(now), dayKey(now.AddDate(0, 0, 1))
	s.Today = mk(today, func(g kyGroup) *kyDay { return g.Today })
	if s.Today == nil { // уже наступил день, который API ещё называет «завтра»
		s.Today = mk(today, func(g kyGroup) *kyDay { return g.Tomorrow })
	}
	s.Tomorrow = mk(tom, func(g kyGroup) *kyDay { return g.Tomorrow })
	if s.Today == nil && s.Tomorrow == nil {
		return nil, noDataErr{fmt.Errorf("YASNO: нет графика на сегодня")}
	}
	return s, nil
}

// queuesFor — очереди (группы) города в порядке номеров.
// Киев и Днепр имеют свой набор групп — берём их из загруженного графика.
func queuesFor(city string) []string {
	id := cityID(city)
	if id != "kyiv" && id != "dnipro" {
		return Queues
	}
	mu.Lock()
	s := scheds[id]
	var names []string
	if s != nil {
		seen := map[string]bool{}
		for _, d := range []*Day{s.Today, s.Tomorrow} {
			if d == nil {
				continue
			}
			for q := range d.Q {
				if !seen[q] {
					seen[q] = true
					names = append(names, q)
				}
			}
		}
	}
	mu.Unlock()
	if len(names) == 0 {
		if id == "dnipro" {
			return dniproQueues
		}
		return kyivQueues
	}
	sort.Slice(names, func(i, j int) bool { return queueLess(names[i], names[j]) })
	return names
}

// queueLess — «2.1» < «10.1»: сравниваем как числа.
func queueLess(a, b string) bool {
	pa, pb := strings.SplitN(a, ".", 2), strings.SplitN(b, ".", 2)
	na, _ := strconv.Atoi(pa[0])
	nb, _ := strconv.Atoi(pb[0])
	if na != nb {
		return na < nb
	}
	return a < b
}
