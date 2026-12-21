package main

// Воздушные тревоги областей. Источник без ключа — короткая лента ubilling,
// та же, что запасной канал модуля тревог в «Свете».

import (
	"encoding/json"
	"strings"
	"sync"
)

const alertFeedURL = "https://ubilling.net.ua/aerialalerts/"

var (
	alertMu      sync.Mutex
	alertOn      = map[string]bool{}
	alertSeen    bool
	alertWasOn   bool
	alertCity    string // для какого города посчитан alertWasOn
	alertFetch   bool
	pendingToast bool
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

func cityAlert(id string) bool {
	alertMu.Lock()
	defer alertMu.Unlock()
	return alertOn[id]
}

func pollAlerts() {
	alertMu.Lock()
	if alertFetch {
		alertMu.Unlock()
		return
	}
	alertFetch = true
	alertMu.Unlock()
	defer func() {
		alertMu.Lock()
		alertFetch = false
		alertMu.Unlock()
	}()
	body, err := httpGet(alertFeedURL, "Accept: application/json\r\n")
	if err != nil || !strings.Contains(string(body), `"states"`) || !json.Valid(body) { // битый ответ — не отбой
		return
	}
	on := parseAlertFeed(body)
	mu.Lock()
	city := cfg.City
	mu.Unlock()
	alertMu.Lock()
	prev := alertWasOn
	alertOn = on
	nowOn := on[city]
	if alertSeen && nowOn && !prev && alertCity == city {
		pendingToast = true
	}
	alertWasOn, alertCity = nowOn, city
	alertSeen = true
	alertMu.Unlock()
}

func takeAlertToast() bool {
	alertMu.Lock()
	defer alertMu.Unlock()
	if !pendingToast {
		return false
	}
	pendingToast = false
	return true
}

func showAlertToast() {
	c := cfgCopy()
	name := cityOblast(c.City)
	showToast("Воздушная тревога", name, cityLabel(c.City)+" · очередь "+c.Queue)
	setNotice("Тревога · " + cityLabel(c.City))
}

// warnRegionAlert — предупреждение в момент выбора города или очереди.
func warnRegionAlert() {
	if !cityAlert(cfgCopy().City) {
		return
	}
	showAlertToast()
}
