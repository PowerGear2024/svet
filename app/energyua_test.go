package main

import (
	"strings"
	"testing"
	"time"
)

const energyFixture = `<!DOCTYPE html>
<html><head><title>Черга 4.2 — Полтава</title></head>
<body>
<h1>Графік відключень світла</h1>
<span class="queue-badge">4.2</span>
<script type="application/json" id="schedulePayload">
{"today":[
  {"from":0,"to":60,"status":"green"},
  {"from":60,"to":180,"status":"red"},
  {"from":150,"to":240,"status":"yellow"},
  {"from":300,"to":360,"status":"red"},
  {"from":360,"to":390,"status":"green"}
 ],
 "tomorrow":[{"from":1200,"to":1320,"status":"red"},{"from":1320,"to":1380,"status":"RED"}],
 "tomorrowAvailable":true,
 "dates":{"today":"13.12.2026","tomorrow":"14.12.2026"},
 "isCurrentlyOff":false,"isEmergency":false}
</script>
</body></html>`

func TestParseEnergyHTML(t *testing.T) {
	p, err := parseEnergyHTML(energyFixture)
	if err != nil {
		t.Fatal(err)
	}
	// 60–180 red и 150–240 yellow сливаются; зелёный 360–390 красный не перекрывает
	want := []Interval{{60, 240}, {300, 360}}
	if !eq(p.Today, want) {
		t.Fatalf("сегодня: %v, ждали %v", p.Today, want)
	}
	if !eq(p.Tomorrow, []Interval{{1200, 1380}}) {
		t.Fatalf("завтра: %v", p.Tomorrow)
	}
	if p.TodayDate != "2026-12-13" || p.TomorrowDate != "2026-12-14" || !p.HasToday || !p.TomorrowAvailable {
		t.Fatalf("даты: %+v", p)
	}
}

func TestParseEnergyHTMLIdBeforeType(t *testing.T) {
	html := `<script id="schedulePayload" type="application/json">{"today":[{"from":10,"to":40,"status":"yellow"}],"tomorrow":[],"tomorrowAvailable":false,"dates":{"today":"01.01.2026","tomorrow":"02.01.2026"}}</script>`
	p, err := parseEnergyHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasToday || !eq(p.Today, []Interval{{10, 40}}) || p.Tomorrow != nil || p.TomorrowAvailable {
		t.Fatalf("%+v", p)
	}
}

func TestParseEnergyHTMLNoData(t *testing.T) {
	html := `<script id="schedulePayload" type="application/json">{"today":[],"tomorrow":[],"tomorrowAvailable":false,"dates":{"today":"13.12.2026","tomorrow":"14.12.2026"}}</script>`
	p, err := parseEnergyHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	if p.HasToday || p.Tomorrow != nil {
		t.Fatalf("пустой график принят за опубликованный: %+v", p)
	}
}

func TestParseEnergyHTMLMissingPayload(t *testing.T) {
	_, err := parseEnergyHTML(`<!DOCTYPE html><html><body>Just a moment...</body></html>`)
	if !isParseErr(err) {
		t.Fatalf("ждали ошибку разбора, получили %v", err)
	}
}

func TestParseEnergyHTMLBrokenJSON(t *testing.T) {
	_, err := parseEnergyHTML(`<script id="schedulePayload">{"today":</script>`)
	if !isParseErr(err) {
		t.Fatal(err)
	}
}

func TestEnergyMaybe(t *testing.T) {
	p, err := parseEnergyHTML(energyFixture)
	if err != nil {
		t.Fatal(err)
	}
	// красный 60–180 перекрывает жёлтый до 180, дальше до 240 — только «возможно»
	if !eq(p.Today, []Interval{{60, 240}, {300, 360}}) {
		t.Fatal(p.Today)
	}
	if !eq(p.TodayMaybe, []Interval{{180, 240}}) {
		t.Fatal(p.TodayMaybe)
	}
	if len(p.TomorrowMaybe) != 0 {
		t.Fatal(p.TomorrowMaybe)
	}
	off, may := energyZones([]euaSpan{{10, 40, "yellow"}})
	if !eq(off, []Interval{{10, 40}}) || !eq(may, []Interval{{10, 40}}) {
		t.Fatalf("жёлтый: %v %v", off, may)
	}
}

func TestEnergyOffGreenOnly(t *testing.T) {
	if iv := energyOff([]euaSpan{{0, 1440, "green"}}); len(iv) != 0 {
		t.Fatal(iv)
	}
	// красный перекрывает зелёный на пересечении
	got := energyOff([]euaSpan{{0, 100, "green"}, {40, 80, "red"}})
	if !eq(got, []Interval{{40, 80}}) {
		t.Fatal(got)
	}
}

func TestCitySearch(t *testing.T) {
	if len(cityCatalog) != 17 {
		t.Fatalf("областей %d, ждали 17", len(cityCatalog))
	}
	hosts := map[string]string{}
	for _, c := range cityCatalog {
		if c.Host == "" || hosts[c.ID] != "" {
			t.Fatalf("хост %s", c.ID)
		}
		hosts[c.ID] = c.Host
	}
	if hosts["poltava"] != "energy-ua.info" || hosts["uzh"] != "zakarpat.energy-ua.info" ||
		hosts["ivano"] != "prykarpattya.energy-ua.info" || hosts["krop"] != "krop.energy-ua.info" ||
		hosts["zaporizhzhia"] != "zap.energy-ua.info" {
		t.Fatalf("%v", hosts)
	}
	// пустой запрос — весь список, выбранный порядок каталога
	if all := filteredCities("  "); len(all) != 17 || all[0].ID != "uzh" {
		t.Fatalf("пустой: %d", len(all))
	}
	// украинский, русский и английский, частичное совпадение и область
	cases := []struct{ q, id string }{
		{"ужгор", "uzh"},
		{"Закарпат", "uzh"},
		{"закарпатськ", "uzh"},
		{"київ", "kyiv"},
		{"киев", "kyiv"},
		{"kyiv", "kyiv"},
		{"харків", "kharkiv"},
		{"харьков", "kharkiv"},
		{"Khark", "kharkiv"},
		{"дніпр", "dnipro"},
		{"днепр", "dnipro"},
		{"львів", "lviv"},
		{"львов", "lviv"},
		{"полтав", "poltava"},
		{"запор", "zaporizhzhia"},
		{"запоріж", "zaporizhzhia"},
		{"івано", "ivano"},
		{"франков", "ivano"},
		{"терноп", "ternopil"},
		{"черніг", "chernihiv"},
		{"черниг", "chernihiv"},
		{"хмельн", "khmelnytskyi"},
		{"чернів", "chernivtsi"},
		{"чернов", "chernivtsi"},
		{"сум", "sumy"},
		{"рівне", "rivne"},
		{"ровно", "rivne"},
		{"житомир", "zhytomyr"},
		{"кропив", "krop"},
		{"кіровоград", "krop"},
		{"черкас", "cherkasy"},
	}
	for _, c := range cases {
		got := filteredCities(c.q)
		if len(got) == 0 || got[0].ID != c.id {
			t.Errorf("%q → %v, ждали %s", c.q, idsOf(got), c.id)
		}
	}
	if len(filteredCities("атлантида")) != 0 {
		t.Fatal("лишнее совпадение")
	}
	// «Харьков» (с мягким знаком) и «Харків» находятся с обеих клавиатур
	if foldCity("Харьков") == "" || !strings.Contains(foldCity("Харківська"), "харк") {
		t.Fatal(foldCity("Харьков"), foldCity("Харківська"))
	}
}

func idsOf(cs []cityInfo) []string {
	var s []string
	for _, c := range cs {
		s = append(s, c.ID)
	}
	return s
}

func TestCityIDKeepsKnown(t *testing.T) {
	if cityID("") != "uzh" || cityID("nope") != "uzh" || cityID("lviv") != "lviv" || cityID("kyiv") != "kyiv" {
		t.Fatal(cityID("lviv"), cityID("nope"))
	}
	if cityOblast("uzh") == "" || cityLabel("poltava") != "Полтава" {
		t.Fatal(cityOblast("uzh"), cityLabel("poltava"))
	}
}

func TestWithFallback(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.Local)
	primary := &Sched{Today: &Day{Date: "2026-12-13", Q: map[string][]Interval{"1.1": {{10, 20}}}, Source: "прямой"}}
	fb := &Sched{
		Today:    &Day{Date: "2026-12-13", Q: map[string][]Interval{"2.2": {{30, 40}}}},
		Tomorrow: &Day{Date: "2026-12-14", Q: map[string][]Interval{"1.1": {{50, 60}}}},
	}
	// прямой ответил и завтра уже есть — запасной не нужен
	got, err := withFallback("uzh", primary, nil, nil, nil)
	if err != nil || got.Tomorrow != nil || got.Today.Source != "прямой" {
		t.Fatalf("прямой: %+v %v", got, err)
	}
	// завтра у прямого нет — добираем его у energy-ua.info, сегодня не трогаем
	got, err = withFallback("kharkiv", primary, nil, fb, nil)
	if err != nil || got.Today.Source != "прямой" || got.Tomorrow == nil || !eq(got.Tomorrow.Q["1.1"], []Interval{{50, 60}}) {
		t.Fatalf("добор завтра: %+v %v", got, err)
	}
	// прямой недоступен — берём energy-ua целиком
	got, err = withFallback("lviv", nil, errDown("сеть"), fb, nil)
	if err != nil || got != fb {
		t.Fatalf("замена: %v %v", got, err)
	}
	// Киев: группы YASNO не смешиваем с очередями energy-ua, даже если завтра пустое
	got, err = withFallback("kyiv", primary, nil, fb, nil)
	if err != nil || got.Tomorrow != nil || got.Today.Source != "прямой" {
		t.Fatalf("киев не должен склеиваться: %+v", got)
	}
	// Киев без YASNO — график energy-ua целиком
	got, err = withFallback("kyiv", nil, errDown("yasno"), fb, nil)
	if err != nil || got != fb {
		t.Fatal(got, err)
	}
	if _, err = withFallback("uzh", nil, errDown("a"), nil, errDown("b")); err == nil || err.Error() != "a" {
		t.Fatal(err)
	}
	_ = now
}

type errDown string

func (e errDown) Error() string { return string(e) }

func TestFetchSchedUsesFallback(t *testing.T) {
	now := time.Date(2026, 12, 13, 15, 0, 0, 0, time.Local)
	oldU := directFetch["uzh"]
	oldE := energyFetch
	defer func() {
		directFetch["uzh"] = oldU
		energyFetch = oldE
	}()
	directFetch["uzh"] = func(time.Time) (*Sched, error) { return nil, errDown("обленерго молчит") }
	energyFetch = func(city string, now time.Time) (*Sched, error) {
		if city != "uzh" {
			t.Fatalf("город %s", city)
		}
		return &Sched{Today: &Day{Date: dayKey(now), Q: map[string][]Interval{"4.2": {{60, 120}}}, Source: "график energy-ua.info"}}, nil
	}
	s, err := fetchSched("uzh", now)
	if err != nil || s.City != "uzh" || !eq(s.Today.Q["4.2"], []Interval{{60, 120}}) {
		t.Fatalf("%v %+v", err, s)
	}

	// прямой с завтрашним днём — energy-ua не зовём
	called := false
	directFetch["uzh"] = func(time.Time) (*Sched, error) {
		return &Sched{Today: &Day{Date: dayKey(now), Q: map[string][]Interval{}}, Tomorrow: &Day{Date: dayKey(now.AddDate(0, 0, 1))}}, nil
	}
	energyFetch = func(string, time.Time) (*Sched, error) {
		called = true
		return nil, errDown("не должны")
	}
	if _, err = fetchSched("uzh", now); err != nil || called {
		t.Fatalf("err=%v called=%v", err, called)
	}

	// город только с energy-ua.info
	energyFetch = func(city string, now time.Time) (*Sched, error) {
		return &Sched{Today: &Day{Date: dayKey(now), Source: "график energy-ua.info", Q: map[string][]Interval{"1.1": {{1, 2}}}}}, nil
	}
	s, err = fetchSched("lviv", now)
	if err != nil || s.City != "lviv" || s.Today.Q["1.1"][0] != (Interval{1, 2}) {
		t.Fatalf("%v %+v", err, s)
	}
}

func TestCityPickerHeightMatchesSettings(t *testing.T) {
	prev := view
	defer func() { view = prev }()
	view = "settings"
	hs := popupHeight()
	view = "cities"
	if hc := popupHeight(); hc != hs {
		t.Fatalf("высота выбора города %v, настройки %v", hc, hs)
	}
}

func TestDismissAlertRestoresSettings(t *testing.T) {
	prevView, prevBack, prevL := view, alertBack, popL
	defer func() { view, alertBack, popL = prevView, prevBack, prevL }()
	popL = nil
	view, alertBack, alertAsk = "alert", "settings", true
	dismissAlert()
	if view != "settings" || alertBack != "" || alertAsk {
		t.Fatalf("view=%s back=%s ask=%v", view, alertBack, alertAsk)
	}
	view, alertBack = "alert", ""
	dismissAlert()
	if view != "main" {
		t.Fatal(view)
	}
}
