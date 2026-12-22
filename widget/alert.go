package main

// Воздушные тревоги выбранного города. Источники по порядку: alerts.in.ua и
// UkraineAlarm (если на этом ПК сохранены ключи — см. alertkeys.go), затем открытые
// tryvoha.online (данные CC BY 4.0) и ubilling.net.ua. Отвечает первый исправный.

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	alertFeedURL  = "https://ubilling.net.ua/aerialalerts/"
	tryvohaURL    = "https://tryvoha.online/api/v1/alerts"
	alertsInUaURL = "https://api.alerts.in.ua/v1/alerts/active.json"
	uaAlarmURL    = "https://api.ukrainealarm.com/api/v3/alerts"
)

const (
	levelNone   = iota
	levelYellow // угроза дронов
	levelRed    // тревога
	levelOutage // не тревога: скоро отключение света
	levelNews   // не тревога: что нового после обновления
)

// alertArea — территория с действующей воздушной тревогой.
type alertArea struct {
	name  string
	level int
	since time.Time
}

type alertEvent struct {
	level int // levelNone — отбой
	city  string
	since time.Time
	dur   time.Duration // сколько длилась (отбой) или сколько осталось (отключение)
	queue string
	until time.Time // начало отключения
}

var (
	alertMu    sync.Mutex
	alertAreas []alertArea
	alertSeen  bool // есть хотя бы один ответ
	alertBusy  bool
	alertCity  string // для какого города посчитано ниже
	alertLevel int
	alertSince time.Time
	alertQuiet int // сколько ответов подряд «тревоги нет»
	alertNext  time.Time
	alertQueue *alertEvent // последнее событие для окна
	alertFrom  string      // какой источник ответил последним
)

// oblastKeys — устойчивые куски названия области после foldCity.
var oblastKeys = []struct{ id, key string }{
	{"uzh", "закарпат"},
	{"kyiv", "киев"},
	{"kyiv", "киив"},
	{"kharkiv", "харьков"},
	{"kharkiv", "харкив"},
	{"lviv", "львов"},
	{"lviv", "львив"},
	{"dnipro", "днепр"},
	{"dnipro", "днипр"},
	{"poltava", "полтав"},
	{"zaporizhzhia", "запор"},
	{"ivano", "ивано"},
	{"ternopil", "терноп"},
	{"chernihiv", "черниг"},
	{"chernihiv", "чернигив"},
	{"khmelnytskyi", "хмельн"},
	{"khmelnytskyi", "хмелниц"},
	{"chernivtsi", "чернов"},
	{"chernivtsi", "чернив"},
	{"sumy", "сумс"},
	{"rivne", "ровен"},
	{"rivne", "ривнен"},
	{"zhytomyr", "житомир"},
	{"krop", "кировоград"},
	{"cherkasy", "черкас"},
	{"vinnytsia", "винниц"},
	{"vinnytsia", "винницк"},
	{"volyn", "волин"},
	{"volyn", "волын"},
	{"donetsk", "донец"},
	{"luhansk", "луган"},
	{"mykolaiv", "николаев"},
	{"mykolaiv", "миколаив"},
	{"odesa", "одес"},
	{"kherson", "херсон"},
	{"crimea", "севастопол"},
	{"crimea", "крым"},
	{"crimea", "крим"},
}

func oblastCityID(name string) string {
	f := foldCity(name)
	// Черкасская не должна совпасть с Черниговской: «черкас» проверяем после «черниг».
	for _, k := range oblastKeys {
		if strings.Contains(f, k.key) {
			return k.id
		}
	}
	return ""
}

func alertActive(v json.RawMessage) bool {
	var b bool
	if json.Unmarshal(v, &b) == nil {
		return b
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		switch foldCity(s) {
		case "active", "a", "alert", "true", "1", "yes":
			return true
		default:
			return false
		}
	}
	var o struct {
		AlertNow *bool  `json:"alertnow"`
		Active   *bool  `json:"active"`
		Status   string `json:"status"`
	}
	if json.Unmarshal(v, &o) != nil {
		return false
	}
	if o.AlertNow != nil {
		return *o.AlertNow
	}
	if o.Active != nil {
		return *o.Active
	}
	switch foldCity(o.Status) {
	case "active", "a", "alert", "true", "1", "yes":
		return true
	default:
		return false
	}
}

func parseAlertFeed(body []byte) map[string]bool {
	on := map[string]bool{}
	var root map[string]json.RawMessage
	if json.Unmarshal(body, &root) != nil {
		return on
	}
	raw := root["states"]
	if len(raw) == 0 {
		raw = body
	}
	var states map[string]json.RawMessage
	if json.Unmarshal(raw, &states) != nil {
		return on
	}
	for name, val := range states {
		id := oblastCityID(name)
		if id == "" || !alertActive(val) {
			continue
		}
		on[id] = true
	}
	return on
}

// cityRaion — как район и сам город называются в лентах тревог.
var cityRaion = map[string][2]string{
	"uzh": {"Ужгородський район", "м. Ужгород"}, "kyiv": {"", "м. Київ"},
	"kharkiv": {"Харківський район", "м. Харків"}, "lviv": {"Львівський район", "м. Львів"},
	"dnipro": {"Дніпровський район", "м. Дніпро"}, "poltava": {"Полтавський район", "м. Полтава"},
	"zaporizhzhia": {"Запорізький район", "м. Запоріжжя"}, "ivano": {"Івано-Франківський район", "м. Івано-Франківськ"},
	"ternopil": {"Тернопільський район", "м. Тернопіль"}, "chernihiv": {"Чернігівський район", "м. Чернігів"},
	"khmelnytskyi": {"Хмельницький район", "м. Хмельницький"}, "chernivtsi": {"Чернівецький район", "м. Чернівці"},
	"sumy": {"Сумський район", "м. Суми"}, "rivne": {"Рівненський район", "м. Рівне"},
	"zhytomyr": {"Житомирський район", "м. Житомир"}, "krop": {"Кропивницький район", "м. Кропивницький"},
	"cherkasy": {"Черкаський район", "м. Черкаси"},
}

// covers — касается ли тревога на этой территории города: вся область, его район
// или сам город. Киев — отдельная территория, тревога в области к нему не относится.
func (a alertArea) covers(city string) bool {
	r := cityRaion[city]
	name := strings.TrimSpace(a.name)
	switch {
	case r[0] != "" && name == r[0]:
		return true
	case r[1] != "" && (name == r[1] || strings.HasPrefix(name, r[1]+" ") || name == strings.TrimPrefix(r[1], "м. ")):
		return true
	case strings.HasSuffix(name, " область"):
		return city != "kyiv" && oblastCityID(name) == city
	}
	return false
}

// levelFor — самый высокий уровень тревоги в городе и её начало.
func levelFor(areas []alertArea, city string) (int, time.Time) {
	lvl, since := levelNone, time.Time{}
	for _, a := range areas {
		if !a.covers(city) {
			continue
		}
		lvl = max(lvl, a.level)
		if !a.since.IsZero() && (since.IsZero() || a.since.Before(since)) {
			since = a.since
		}
	}
	return lvl, since
}

func levelOf(s string) int {
	if s == "yellow" {
		return levelYellow
	}
	return levelRed // неизвестный уровень — считаем тревогой
}

var errAlertFeed = errors.New("лента тревог не разобрана")

func parseAlertsInUa(body []byte) ([]alertArea, error) {
	var d struct {
		Alerts *[]struct {
			Title string     `json:"location_title"`
			Type  string     `json:"alert_type"`
			Level string     `json:"alert_level"`
			Start time.Time  `json:"started_at"`
			End   *time.Time `json:"finished_at"`
		} `json:"alerts"`
	}
	if json.Unmarshal(body, &d) != nil || d.Alerts == nil {
		return nil, errAlertFeed
	}
	var out []alertArea
	for _, a := range *d.Alerts {
		if a.Type == "air_raid" && a.End == nil {
			out = append(out, alertArea{a.Title, levelOf(a.Level), a.Start})
		}
	}
	return out, nil
}

func parseUaAlarm(body []byte) ([]alertArea, error) {
	var d []struct {
		Name   string `json:"regionName"`
		Active []struct {
			Type string    `json:"type"`
			Last time.Time `json:"lastUpdate"`
		} `json:"activeAlerts"`
	}
	if json.Unmarshal(body, &d) != nil || d == nil {
		return nil, errAlertFeed
	}
	var out []alertArea
	for _, r := range d {
		for _, a := range r.Active {
			if a.Type == "AIR" {
				out = append(out, alertArea{r.Name, levelRed, a.Last})
			}
		}
	}
	return out, nil
}

func parseTryvoha(body []byte) ([]alertArea, error) {
	var d struct {
		Stale  bool `json:"stale"`
		Alerts *[]struct {
			Name  string    `json:"name_uk"`
			Level string    `json:"level"`
			Start time.Time `json:"started_at"`
		} `json:"alerts"`
	}
	if json.Unmarshal(body, &d) != nil || d.Alerts == nil || d.Stale { // устаревшая лента — не отбой
		return nil, errAlertFeed
	}
	var out []alertArea
	for _, a := range *d.Alerts {
		out = append(out, alertArea{a.Name, levelOf(a.Level), a.Start})
	}
	return out, nil
}

func parseUbilling(body []byte) ([]alertArea, error) {
	var d struct {
		States map[string]json.RawMessage `json:"states"`
	}
	if json.Unmarshal(body, &d) != nil || len(d.States) == 0 {
		return nil, errAlertFeed
	}
	var out []alertArea
	for name, v := range d.States {
		if alertActive(v) {
			out = append(out, alertArea{name: name, level: levelRed})
		}
	}
	return out, nil
}

type alertSource struct {
	name, url, headers string
	parse              func([]byte) ([]alertArea, error)
}

func alertSources() []alertSource {
	const accept = "Accept: application/json\r\n"
	var out []alertSource
	k := loadAlertKeys()
	if k.AlertsInUa != "" {
		out = append(out, alertSource{"alerts.in.ua", alertsInUaURL, accept + "Authorization: Bearer " + k.AlertsInUa + "\r\n", parseAlertsInUa})
	}
	if k.UaAlarm != "" {
		out = append(out, alertSource{"ukrainealarm", uaAlarmURL, accept + "Authorization: " + k.UaAlarm + "\r\n", parseUaAlarm})
	}
	return append(out, alertSource{"tryvoha.online", tryvohaURL, accept, parseTryvoha},
		alertSource{"ubilling", alertFeedURL, accept, parseUbilling})
}

// pollAlerts опрашивает источники по очереди до первого исправного ответа.
func pollAlerts() {
	alertMu.Lock()
	if alertBusy {
		alertMu.Unlock()
		return
	}
	alertBusy = true
	alertMu.Unlock()
	defer func() {
		_ = recover()
		alertMu.Lock()
		alertBusy = false
		alertMu.Unlock()
	}()
	for _, src := range alertSources() {
		body, err := httpGet(src.url, src.headers)
		if err != nil {
			continue
		}
		areas, err := src.parse(body)
		if err != nil {
			continue
		}
		alertMu.Lock()
		alertAreas, alertSeen, alertFrom = areas, true, src.name
		stepAlert(cfgCity(), time.Now(), true)
		alertMu.Unlock()
		return
	}
}

// alertSourceName — чем виджет пользуется сейчас, для меню.
func alertSourceName() string {
	alertMu.Lock()
	defer alertMu.Unlock()
	switch alertFrom {
	case "":
		return "нет связи"
	case "tryvoha.online":
		return "tryvoha.online (CC BY 4.0)" // указание источника — условие лицензии
	case "alerts.in.ua", "ukrainealarm":
		return alertFrom + " (мой ключ)"
	}
	return alertFrom
}

func cfgCity() string {
	mu.Lock()
	defer mu.Unlock()
	return cityID(cfg.City)
}

// stepAlert сравнивает последние данные с прежним состоянием города и ставит
// событие в очередь окна (под alertMu). fresh — пришёл новый ответ сети.
func stepAlert(city string, now time.Time, fresh bool) {
	if !alertSeen {
		return
	}
	if city != alertCity { // другой город — его тревога считается с нуля, без «отбоя» прежней
		alertCity, alertLevel, alertSince, alertQuiet = city, levelNone, time.Time{}, 0
		alertQueue = nil
	}
	lvl, since := levelFor(alertAreas, city)
	if lvl > levelNone {
		alertQuiet = 0
		if since.IsZero() || since.After(now) {
			since = now
		}
		if alertLevel == levelNone {
			alertSince = since
		}
		if lvl > alertLevel {
			alertQueue = &alertEvent{level: lvl, city: city, since: alertSince}
		}
		alertLevel = lvl
		return
	}
	if alertLevel == levelNone || !fresh {
		return
	}
	// отбой подтверждаем вторым ответом: ложный отбой опаснее задержки в 10 секунд
	if alertQuiet++; alertQuiet < 2 {
		alertNext = now.Add(10 * time.Second)
		return
	}
	alertQueue = &alertEvent{level: levelNone, city: city, since: alertSince, dur: now.Sub(alertSince)}
	alertLevel, alertQuiet = levelNone, 0
}

// tickAlerts — из цикла окна: город могли сменить, пора ли опрашивать, есть ли событие.
func tickAlerts(now time.Time) {
	city := cfgCity()
	alertMu.Lock()
	if city != alertCity {
		stepAlert(city, now, false)
	}
	due := now.After(alertNext)
	if due {
		alertNext = now.Add(30 * time.Second)
	}
	ev := alertQueue
	alertQueue = nil
	alertMu.Unlock()
	if due {
		go pollAlerts()
	}
	if ev != nil {
		alertShow.start(*ev, now)
	} else if newsPending && now.After(newsAfter) && !alertShow.active(now) {
		newsPending = false
		alertShow.start(alertEvent{level: levelNews}, now)
	}
}
