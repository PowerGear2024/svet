package main

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestAlertCoversOnlyChosenCity(t *testing.T) {
	for _, c := range []struct {
		name, city string
		want       bool
	}{
		{"Закарпатська область", "uzh", true}, {"Ужгородський район", "uzh", true},
		{"Берегівський район", "uzh", false}, {"Львівська область", "uzh", false},
		{"м. Київ", "kyiv", true}, {"Київська область", "kyiv", false}, {"Білоцерківський район", "kyiv", false},
		{"м. Харків та Харківська територіальна громада", "kharkiv", true}, {"Харківський район", "kharkiv", true},
		{"Нікопольський район", "dnipro", false}, {"Дніпропетровська область", "dnipro", true},
		{"м. Запоріжжя та Запорізька територіальна громада", "zaporizhzhia", true},
		{"Черкаська область", "cherkasy", true}, {"Чернігівська область", "cherkasy", false},
		{"Кіровоградська область", "krop", true}, {"Чернівецька область", "chernivtsi", true},
	} {
		if got := (alertArea{name: c.name}).covers(c.city); got != c.want {
			t.Errorf("%s / %s: %v", c.name, c.city, got)
		}
	}
	for _, c := range cityCatalog {
		if cityRaion[c.ID][1] == "" {
			t.Errorf("нет названия города для тревог: %s", c.ID)
		}
	}
}

func resetAlerts(t *testing.T) {
	clear := func() {
		alertAreas, alertSeen, alertCity, alertLevel, alertQuiet, alertQueue = nil, false, "", 0, 0, nil
		alertShow = alertScreen{}
	}
	clear()
	t.Cleanup(clear)
}

func TestAlertEvents(t *testing.T) {
	resetAlerts(t)
	now := time.Now()
	take := func() *alertEvent { e := alertQueue; alertQueue = nil; return e }
	step := func(city string, a ...alertArea) *alertEvent {
		alertAreas, alertSeen = a, true
		stepAlert(city, now, true)
		return take()
	}
	uz := alertArea{"Ужгородський район", levelYellow, now.Add(-time.Hour)}
	if step("uzh") != nil {
		t.Fatal("событие без тревоги")
	}
	if e := step("uzh", uz); e == nil || e.level != levelYellow {
		t.Fatal("тревога пропущена")
	}
	if step("uzh", uz) != nil {
		t.Fatal("тревога повторилась")
	}
	uz.level = levelRed
	if e := step("uzh", uz); e == nil || e.level != levelRed {
		t.Fatal("усиление угрозы пропущено")
	}
	if step("uzh") != nil {
		t.Fatal("отбой без подтверждения")
	}
	if e := step("uzh"); e == nil || e.level != levelNone || e.dur < 59*time.Minute {
		t.Fatal("нет отбоя", e)
	}
	step("uzh", uz)
	if step("lviv", uz) != nil || step("lviv", uz) != nil {
		t.Fatal("смена города выдала чужую тревогу или отбой")
	}
	if step("uzh", uz) == nil {
		t.Fatal("вернулись в город с тревогой — окно обязано появиться")
	}
}

func TestAlertParsers(t *testing.T) {
	ok := func(a []alertArea, err error, n int) {
		t.Helper()
		if err != nil || len(a) != n {
			t.Errorf("%v %v", a, err)
		}
	}
	a, err := parseAlertsInUa([]byte(`{"alerts":[{"location_title":"Ужгородський район","alert_type":"air_raid","alert_level":"yellow","started_at":"2026-12-22T10:00:00.000Z","finished_at":null},{"location_title":"Х","alert_type":"artillery_shelling","started_at":"2026-12-22T10:00:00Z"}]}`))
	ok(a, err, 1)
	a, err = parseUaAlarm([]byte(`[{"regionId":"11","regionName":"Закарпатська область","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T07:00:00Z"},{"type":"INFO"}]}]`))
	ok(a, err, 1)
	a, err = parseTryvoha([]byte(`{"stale":false,"alerts":[]}`))
	ok(a, err, 0)
	a, err = parseUbilling([]byte(`{"states":{"Львівська область":{"alertnow":true},"Сумська область":{"alertnow":false}}}`))
	ok(a, err, 1)
	// битый, чужой или устаревший ответ — ошибка, а не «тревоги нет»
	for i, f := range []func([]byte) ([]alertArea, error){parseAlertsInUa, parseUaAlarm, parseTryvoha, parseUbilling} {
		for _, b := range []string{``, `<html>`, `{"message":"Too many requests"}`, `null`} {
			if _, err := f([]byte(b)); err == nil {
				t.Errorf("лента %d приняла %q", i, b)
			}
		}
	}
	if _, err := parseTryvoha([]byte(`{"stale":true,"alerts":[]}`)); err == nil {
		t.Error("устаревшая лента принята за отбой")
	}
}

func TestAlertKeysSealed(t *testing.T) {
	ua, in := "0123abcd:"+strings.Repeat("ab", 16), strings.Repeat("0f", 23)
	k := parseAlertKeys("Ключ: " + ua + "\nAuthorization: Bearer " + in + "\n?token=" + in)
	if k.UaAlarm != ua || k.AlertsInUa != in {
		t.Fatal("ключи не найдены в файле")
	}
	enc, err := dpapi(pProtectData, []byte(in))
	if err != nil || strings.Contains(string(enc), in) {
		t.Fatal("не зашифровано", err)
	}
	if dec, err := dpapi(pUnprotectData, enc); err != nil || string(dec) != in {
		t.Fatal("не расшифровано", err)
	}
}

func alertCases() []alertEvent {
	now := time.Now()
	var out []alertEvent
	for _, c := range cityCatalog {
		out = append(out, alertEvent{levelRed, c.ID, now, 0}, alertEvent{levelYellow, c.ID, now, 0},
			alertEvent{levelNone, c.ID, now, 23*time.Hour + 59*time.Minute})
	}
	return out
}

func TestAlertScreenDoesNotOverlap(t *testing.T) {
	gdipStart()
	defer func(s float64) { probe, scale = nil, s; fonts = map[string]uintptr{} }(scale)
	for _, sc := range []float64{1, 1.5} {
		scale, fonts = sc, map[string]uintptr{}
		for layout := 1; layout <= 5; layout++ {
			w, h := layoutSize(layout)
			ix, iy, ir := alertIcon(layout, w, h)
			for _, ev := range alertCases() {
				bs := []box{{"icon", ix - ir, iy - ir, 2 * ir, 2 * ir}, {"bar", w * 0.12, h - 10, w * 0.76, 2}}
				if layout == 3 {
					bs[1].y = h - 6
				}
				probe = func(n string, x, y, w, h float64) { bs = append(bs, box{n, x, y, w, h}) }
				rasterize(getSurf(S(w), S(h)), 0, func(c canvas) { drawAlertContent(c, layout, w, h, ev) })
				for i, a := range bs {
					if a.x < 4 || a.y < 3 || a.x+a.w > w-4 || a.y+a.h > h-3 {
						t.Fatalf("вид %d: %+v за краем", layout, a)
					}
					for _, b := range bs[i+1:] {
						if math.Min(a.x+a.w, b.x+b.w)-math.Max(a.x, b.x) > 0.5 && math.Min(a.y+a.h, b.y+b.h)-math.Max(a.y, b.y) > 0.5 {
							t.Fatalf("вид %d: %q × %q", layout, a.name, b.name)
						}
					}
				}
			}
		}
	}
}

// Превращение начинается ровно с обычного виджета и заканчивается окном тревоги,
// а цвет нигде не превышает прозрачность (иначе Windows рисует мусор).
func TestAlertMorph(t *testing.T) {
	resetAlerts(t)
	gdipStart()
	w, h := layoutSize(cfg.Layout)
	s := getSurf(S(w), S(h))
	t0 := time.Now()
	alertShow = alertScreen{}
	alertShow.start(alertEvent{level: levelRed, city: "uzh", since: t0}, t0)
	under := func() { composeWidget(s, 1) }
	under()
	base := append([]byte(nil), s.pix...)
	worst := 0
	alertShow.frame(s, t0, under)
	for i := range base {
		worst = max(worst, int(math.Abs(float64(base[i])-float64(s.pix[i]))))
	}
	if worst > 2 {
		t.Errorf("скачок в начале на %d", worst)
	}
	for ms := 0; ms <= 31000; ms += 150 {
		if ms > 2000 && ms < 29000 {
			continue
		}
		alertShow.frame(s, t0.Add(time.Duration(ms)*time.Millisecond), under)
		for i := 0; i < len(s.pix); i += 4 {
			if a := s.pix[i+3]; s.pix[i] > a || s.pix[i+1] > a || s.pix[i+2] > a {
				t.Fatalf("%d мс: цвет ярче прозрачности", ms)
			}
		}
	}
	if alertShow.active(t0.Add(alertHold + alertMorph)) {
		t.Error("окно не вернулось")
	}
}

func BenchmarkAlert(b *testing.B) {
	gdipStart()
	setupDPI()
	defer func() { alertShow = alertScreen{} }()
	w, h := layoutSize(4) // самый большой вид
	cfg.Layout = 4
	s := getSurf(S(w), S(h))
	{
		for _, at := range []time.Duration{alertMorph / 2, 5 * time.Second} {
			b.Run(at.String(), func(b *testing.B) {
				t0 := time.Now()
				alertShow = alertScreen{}
				alertShow.start(alertEvent{level: levelRed, city: "uzh", since: t0}, t0)
				for i := 0; i < b.N; i++ {
					alertShow.frame(s, t0.Add(at), func() { composeWidget(s, 1) })
				}
			})
		}
	}
}
