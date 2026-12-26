package main

// energy-ua.info — графики 17 областей. Сайт отдаёт готовую HTML-страницу очереди
// https://<регион>/cherga/4-2 и вкладывает данные в
// <script type="application/json" id="schedulePayload">{…}</script>.
// Времена — минуты от полуночи. status: red — света нет, yellow — возможно нет,
// green — есть. Для городов с прямым источником облэнерго energy-ua.info — запасной:
// если основной не ответил или не выложил завтра, берём его отсюда.
// У Киева (YASNO) номера групп другие, поэтому запасной график подставляется
// целиком только когда YASNO недоступен, и не смешивается с его группами.

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// cityInfo — город в списке выбора. Name и Oblast — русские строки для tr().
type cityInfo struct {
	ID     string
	Name   string
	Oblast string
	Host   string // хост energy-ua.info, без схемы
}

// cityCatalog — 17 областей energy-ua.info. Первые совпадают с тем, что уже было
// в программе (у них есть и прямой источник).
var cityCatalog = []cityInfo{
	{"uzh", "Ужгород", "Закарпатская область", "zakarpat.energy-ua.info"},
	{"kyiv", "Киев", "Киев и область", "kyiv.energy-ua.info"},
	{"kharkiv", "Харьков", "Харьковская область", "kharkiv.energy-ua.info"},
	{"lviv", "Львов", "Львовская область", "lviv.energy-ua.info"},
	{"dnipro", "Днепр", "Днепропетровская область", "dnipro.energy-ua.info"},
	{"poltava", "Полтава", "Полтавская область", "energy-ua.info"},
	{"zaporizhzhia", "Запорожье", "Запорожская область", "zap.energy-ua.info"},
	{"ivano", "Ивано-Франковск", "Ивано-Франковская область", "prykarpattya.energy-ua.info"},
	{"ternopil", "Тернополь", "Тернопольская область", "ternopil.energy-ua.info"},
	{"chernihiv", "Чернигов", "Черниговская область", "chernigiv.energy-ua.info"},
	{"khmelnytskyi", "Хмельницкий", "Хмельницкая область", "khmel.energy-ua.info"},
	{"chernivtsi", "Черновцы", "Черновицкая область", "chernivtsi.energy-ua.info"},
	{"sumy", "Сумы", "Сумская область", "sumy.energy-ua.info"},
	{"rivne", "Ровно", "Ровненская область", "rivne.energy-ua.info"},
	{"zhytomyr", "Житомир", "Житомирская область", "zhytomyr.energy-ua.info"},
	{"krop", "Кропивницкий", "Кировоградская область", "krop.energy-ua.info"},
	{"cherkasy", "Черкассы", "Черкасская область", "cherkasy.energy-ua.info"},
}

func cityID(c string) string {
	for _, info := range cityCatalog {
		if info.ID == c {
			return c
		}
	}
	return "uzh"
}

func cityInfoOf(c string) cityInfo {
	id := cityID(c)
	for _, info := range cityCatalog {
		if info.ID == id {
			return info
		}
	}
	return cityCatalog[0]
}

func cityLabel(c string) string { return tr(cityInfoOf(c).Name) }

func cityOblast(c string) string { return tr(cityInfoOf(c).Oblast) }

func energyHost(c string) string { return cityInfoOf(c).Host }

// foldCity приводит строку к виду, в котором украинский и русский набор
// (и часть опечаток раскладки) ищутся одинаково: «Київ» и «киев», «ї» и «и».
func foldCity(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case 'і', 'ї', 'и', 'ы':
			b.WriteRune('и')
		case 'є', 'е', 'э', 'ё':
			b.WriteRune('е')
		case 'ґ', 'г':
			b.WriteRune('г')
		case 'ъ', 'ь', '\'', '’', '`', 'ʼ':
			// знак мягкости не различает «Харьков» и «Харків»
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// cityNames — все написания города и области (русский, украинский, английский).
func cityNames(info cityInfo) []string {
	out := []string{info.Name, info.Oblast}
	if t, ok := dict[info.Name]; ok {
		out = append(out, t[0], t[1])
	}
	if t, ok := dict[info.Oblast]; ok {
		out = append(out, t[0], t[1])
	}
	return out
}

// cityMatches — частичное совпадение запроса с городом или областью на любом языке.
func cityMatches(info cityInfo, query string) bool {
	q := foldCity(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	for _, name := range cityNames(info) {
		if strings.Contains(foldCity(name), q) {
			return true
		}
	}
	return false
}

// filteredCities — города, подходящие под строку поиска, в порядке каталога.
func filteredCities(query string) []cityInfo {
	var out []cityInfo
	for _, info := range cityCatalog {
		if cityMatches(info, query) {
			out = append(out, info)
		}
	}
	return out
}

// ---------- разбор страницы очереди ----------

var energyPayloadRe = regexp.MustCompile(`(?is)<script\b[^>]*\bid\s*=\s*["']schedulePayload["'][^>]*>(.*?)</script>`)

type euaSpan struct {
	From   float64 `json:"from"`
	To     float64 `json:"to"`
	Status string  `json:"status"`
}

type euaPayload struct {
	Today             []euaSpan `json:"today"`
	Tomorrow          []euaSpan `json:"tomorrow"`
	TomorrowAvailable bool      `json:"tomorrowAvailable"`
	Dates             struct {
		Today    string `json:"today"`
		Tomorrow string `json:"tomorrow"`
	} `json:"dates"`
	IsEmergency bool `json:"isEmergency"`
}

// energyPage — расписание одной очереди, вынутое из HTML.
type energyPage struct {
	Today             []Interval
	TodayMaybe        []Interval
	Tomorrow          []Interval
	TomorrowMaybe     []Interval
	TodayDate         string // 2006-01-02, пусто если в JSON нет даты
	TomorrowDate      string
	TomorrowAvailable bool
	HasToday          bool // ключ today был и день можно считать опубликованным
	Emergency         bool
}

func energyDate(s string) string {
	t, err := time.Parse("02.01.2006", strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02")
}

func clampMin(v int) int {
	if v < 0 {
		return 0
	}
	if v > 1440 {
		return 1440
	}
	return v
}

// energyZones — отрезки без света и отдельно «возможно нет».
// red важнее yellow, yellow важнее green: день режется по границам,
// и на каждом куске побеждает худший статус.
// yellow входит в off (предупреждения и «Шкала» по-прежнему считают это отключением)
// и дублируется в maybe — «Коло» красит такой кусок янтарём.
func energyZones(spans []euaSpan) (off, maybe []Interval) {
	type raw struct {
		a, b int
		rank int // 2 — точно нет, 1 — возможно
	}
	var raws []raw
	pts := []int{0, 1440}
	for _, s := range spans {
		a := clampMin(int(math.Round(s.From)))
		b := clampMin(int(math.Round(s.To)))
		if b < a {
			a, b = b, a
		}
		if a == b {
			continue
		}
		rank := 0
		switch strings.ToLower(strings.TrimSpace(s.Status)) {
		case "red":
			rank = 2
		case "yellow":
			rank = 1
		default:
			continue
		}
		raws = append(raws, raw{a, b, rank})
		pts = append(pts, a, b)
	}
	sort.Ints(pts)
	prev := -1
	for _, p := range pts {
		if p == prev {
			continue
		}
		if prev >= 0 && p > prev {
			rank := 0
			for _, r := range raws {
				if r.a < p && r.b > prev && r.rank > rank {
					rank = r.rank
				}
			}
			if rank >= 1 {
				off = appendMerge(off, prev, p)
			}
			if rank == 1 {
				maybe = appendMerge(maybe, prev, p)
			}
		}
		prev = p
	}
	return off, maybe
}

func appendMerge(out []Interval, a, b int) []Interval {
	if n := len(out); n > 0 && out[n-1].B == a {
		out[n-1].B = b
		return out
	}
	return append(out, Interval{a, b})
}

func energyOff(spans []euaSpan) []Interval {
	off, _ := energyZones(spans)
	return off
}

// parseEnergyHTML достаёт schedulePayload. Нет блока — ошибка разбора.
func parseEnergyHTML(html string) (energyPage, error) {
	m := energyPayloadRe.FindStringSubmatch(html)
	if m == nil {
		return energyPage{}, parseErr{fmt.Errorf("energy-ua.info: нет schedulePayload")}
	}
	var p euaPayload
	if err := json.Unmarshal([]byte(strings.TrimSpace(m[1])), &p); err != nil {
		return energyPage{}, parseErr{fmt.Errorf("energy-ua.info: %v", err)}
	}
	offT, mayT := energyZones(p.Today)
	offN, mayN := energyZones(p.Tomorrow)
	page := energyPage{
		Today:             offT,
		TodayMaybe:        mayT,
		Tomorrow:          offN,
		TomorrowMaybe:     mayN,
		TodayDate:         energyDate(p.Dates.Today),
		TomorrowDate:      energyDate(p.Dates.Tomorrow),
		TomorrowAvailable: p.TomorrowAvailable,
		Emergency:         p.IsEmergency,
	}
	// Пустой today при невыложенном завтра — «графика ещё нет», а не «свет есть весь день».
	// Явные зелёные отрезки или выложенное завтра означают, что день опубликован.
	page.HasToday = len(p.Today) > 0 || p.TomorrowAvailable || len(page.Tomorrow) > 0
	if !page.TomorrowAvailable && len(page.Tomorrow) == 0 {
		page.Tomorrow = nil
	}
	return page, nil
}

// energyFetch — запасной источник (подменяется в тестах). По умолчанию сначала
// достижимый OE_OUTAGE_DATA, затем старый energy-ua.info (см. fetchFallback).
var energyFetch = fetchFallback

func fetchEnergyUA(city string, now time.Time) (*Sched, error) {
	host := energyHost(city)
	if host == "" {
		return nil, fmt.Errorf("energy-ua.info: нет региона %s", city)
	}
	type got struct {
		q    string
		page energyPage
		err  error
	}
	out := make(chan got, len(Queues))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, q := range Queues {
		wg.Add(1)
		go func(q string) {
			defer wg.Done()
			// Разбор недоверенного HTML источника под recover: паника (сменился
			// формат страницы) не валит весь виджет, а становится ошибкой очереди.
			defer func() {
				if r := recover(); r != nil {
					out <- got{q, energyPage{}, parseErr{fmt.Errorf("energy-ua.info: разбор: %v", r)}}
				}
			}()
			sem <- struct{}{}
			defer func() { <-sem }()
			url := "https://" + host + "/cherga/" + strings.ReplaceAll(q, ".", "-")
			body, err := httpGet(url, "Accept: text/html\r\n")
			if err != nil {
				out <- got{q, energyPage{}, err}
				return
			}
			page, err := parseEnergyHTML(string(body))
			out <- got{q, page, err}
		}(q)
	}
	go func() {
		wg.Wait()
		close(out)
	}()

	todayQ := map[string][]Interval{}
	tomQ := map[string][]Interval{}
	todayM := map[string][]Interval{}
	tomM := map[string][]Interval{}
	var todayDate, tomDate string
	var netErr, parseError error
	nOK, nToday, nTom := 0, 0, 0
	emergency := false
	for g := range out {
		if g.err != nil {
			if isParseErr(g.err) {
				parseError = g.err
			} else if netErr == nil {
				netErr = g.err
			}
			continue
		}
		nOK++
		emergency = emergency || g.page.Emergency
		if g.page.TodayDate != "" {
			todayDate = g.page.TodayDate
		}
		if g.page.TomorrowDate != "" {
			tomDate = g.page.TomorrowDate
		}
		if g.page.HasToday {
			nToday++
			todayQ[g.q] = g.page.Today
			if len(g.page.TodayMaybe) > 0 {
				todayM[g.q] = g.page.TodayMaybe
			}
		}
		if g.page.TomorrowAvailable || len(g.page.Tomorrow) > 0 {
			nTom++
			tomQ[g.q] = g.page.Tomorrow
			if len(g.page.TomorrowMaybe) > 0 {
				tomM[g.q] = g.page.TomorrowMaybe
			}
		}
	}
	if nOK == 0 {
		if netErr != nil {
			return nil, netErr
		}
		if parseError != nil {
			return nil, parseError
		}
		return nil, noDataErr{fmt.Errorf("energy-ua.info: нет графика")}
	}
	if todayDate == "" {
		todayDate = dayKey(now)
	}
	if tomDate == "" {
		tomDate = dayKey(now.AddDate(0, 0, 1))
	}
	src := "график energy-ua.info"
	if emergency {
		src = "график energy-ua.info, экстренные отключения"
	}
	s := &Sched{Updated: now, City: cityID(city)}
	if nToday > 0 {
		s.Today = &Day{Date: todayDate, Q: todayQ, Source: src}
		if len(todayM) > 0 {
			s.Today.Maybe = todayM
		}
	}
	if nTom > 0 {
		s.Tomorrow = &Day{Date: tomDate, Q: tomQ, Source: src}
		if len(tomM) > 0 {
			s.Tomorrow.Maybe = tomM
		}
	}
	if s.Today == nil && s.Tomorrow == nil {
		return nil, noDataErr{fmt.Errorf("energy-ua.info: график не опубликован")}
	}
	return s, nil
}

// sameQueues — прямой источник и energy-ua.info нумеруют очереди одинаково (1.1–6.2).
// У Киева группы YASNO другие, их нельзя склеивать с очередями energy-ua.info.
func sameQueues(city string) bool {
	id := cityID(city)
	return id != "kyiv" && id != "dnipro" // у них своя нумерация групп
}

// directFetch — основной источник города. Нет записи — только energy-ua.info.
var directFetch = map[string]func(time.Time) (*Sched, error){
	"uzh":     fetchUzh,
	"kharkiv": fetchKharkiv,
	"kyiv":    fetchKyiv,
	"krop":    fetchKrop,
	"dnipro":  fetchDnipro,
}

// withFallback выбирает график: прямой источник, а если его нет или у него
// нет завтра (и очереди совпадают) — energy-ua.info.
func withFallback(city string, primary *Sched, perr error, fb *Sched, ferr error) (*Sched, error) {
	if perr == nil && primary != nil {
		// Прямой источник есть, но у него нет сегодня и/или завтра — достраиваем
		// недостающий день из запасного (при одинаковой нумерации очередей).
		if fb != nil && ferr == nil && sameQueues(city) && (primary.Today == nil || primary.Tomorrow == nil) {
			cp := *primary
			if cp.Today == nil && fb.Today != nil {
				cp.Today = fb.Today
			}
			if cp.Tomorrow == nil && fb.Tomorrow != nil {
				cp.Tomorrow = fb.Tomorrow
			}
			return &cp, nil
		}
		return primary, nil
	}
	if ferr == nil && fb != nil {
		return fb, nil
	}
	if perr != nil {
		return nil, perr
	}
	if ferr != nil {
		return nil, ferr
	}
	return nil, noDataErr{fmt.Errorf("нет графика")}
}
