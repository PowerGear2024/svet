package main

import (
	"math"
	"os"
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

func init() { cfg.Mute = true } // тесты молчат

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
	t.Setenv("APPDATA", t.TempDir())
	if importAlertKeys("Authorization: "+ua+"\r\nBearer "+in) != nil || loadAlertKeys() != k {
		t.Fatal("ключи не сохранились")
	}
	if b, _ := os.ReadFile(alertKeysPath()); strings.Contains(string(b), in) || strings.Contains(string(b), ua) {
		t.Fatal("на диске лежит открытый ключ")
	}
	if importAlertKeys("просто текст\nбез ключей") == nil || importAlertKeys("") == nil {
		t.Fatal("мусор принят за ключи")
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
		out = append(out, alertEvent{level: levelRed, city: c.ID, since: now}, alertEvent{level: levelYellow, city: c.ID, since: now},
			alertEvent{level: levelNone, city: c.ID, dur: 23*time.Hour + 59*time.Minute},
			alertEvent{level: levelOutage, city: c.ID, queue: "60.1", until: now, dur: 59 * time.Minute})
	}
	return out
}

func TestAlertCardDoesNotOverlap(t *testing.T) {
	gdipStart()
	defer func(s float64) { probe, scale = nil, s; fonts = map[string]uintptr{} }(scale)
	for _, sc := range []float64{1, 1.25, 1.5, 2} {
		scale, fonts = sc, map[string]uintptr{}
		ix, iy, ir := alertIcon()
		for _, ev := range append(alertCases(), alertEvent{level: levelNews}) {
			w, h := ev.size()
			bs := []box{{"icon", ix - ir, iy - ir, 2 * ir, 2 * ir}, {"bar", w * 0.12, h - 11, w * 0.76, 2}}
			probe = func(n string, x, y, w, h float64) { bs = append(bs, box{n, x, y, w, h}) }
			rasterize(getSurf(S(w), S(h)), 0, func(c canvas) { drawAlertContent(c, ev) })
			for i, a := range bs {
				if a.x < 4 || a.y < 3 || a.x+a.w > w-4 || a.y+a.h > h-3 {
					t.Fatalf("%+v за краем", a)
				}
				for _, b := range bs[i+1:] {
					if math.Min(a.x+a.w, b.x+b.w)-math.Max(a.x, b.x) > 0.5 && math.Min(a.y+a.h, b.y+b.h)-math.Max(a.y, b.y) > 0.5 {
						t.Fatalf("%q × %q", a.name, b.name)
					}
				}
			}
		}
	}
}

func setLayout(n, x, y int) rectI {
	cfg.Layout = n
	w, h := layoutSize(n)
	return rectI{x, y, S(w), S(h)}
}

// Превращение начинается и заканчивается ровно обычным виджетом на его месте,
// карточка не выходит за экран, а цвет не превышает прозрачность.
func TestAlertMorph(t *testing.T) {
	resetAlerts(t)
	gdipStart()
	defer func(c wconfig) { cfg = c }(cfg)
	wa := workArea()
	for layout := 1; layout <= 6; layout++ {
		wr := setLayout(layout, 0, 0)
		for _, pos := range [][2]int{{int(wa.Left), int(wa.Top)}, {int(wa.Right) - wr.w, int(wa.Bottom) - wr.h}} {
			wr.x, wr.y = pos[0], pos[1]
			base := &surf{w: wr.w, h: wr.h, pix: make([]byte, wr.w*wr.h*4)}
			composeFrame(base, 1)
			t0 := time.Now()
			alertShow = alertScreen{}
			alertShow.start(alertEvent{level: levelRed, city: "uzh", since: t0}, t0)
			for ms := 0; ms <= 30900; ms += 100 {
				if ms > 1200 && ms < 29800 {
					continue
				}
				s, r := alertShow.render(t0.Add(time.Duration(ms)*time.Millisecond), wr, func(s *surf) { composeFrame(s, 1) })
				if r.x < int(wa.Left) || r.y < int(wa.Top) || r.x+r.w > int(wa.Right) || r.y+r.h > int(wa.Bottom) {
					t.Fatalf("вид %d: карточка за экраном %+v", layout, r)
				}
				for i := 0; i < len(s.pix); i += 4 {
					if a := s.pix[i+3]; s.pix[i] > a || s.pix[i+1] > a || s.pix[i+2] > a {
						t.Fatalf("вид %d, %d мс: цвет ярче прозрачности", layout, ms)
					}
				}
				if ms != 0 && ms != 30900 {
					continue
				}
				bad := 0
				for y := 0; y < wr.h; y++ {
					for x := 0; x < wr.w; x++ {
						i, j := (y*wr.w+x)*4, ((y+wr.y-r.y)*r.w+x+wr.x-r.x)*4
						for c := 0; c < 4 && base.pix[i+3] == 255; c++ { // края скруглений сглаживаются чуть иначе
							if math.Abs(float64(base.pix[i+c])-float64(s.pix[j+c])) > 24 {
								bad++
							}
						}
					}
				}
				if bad > 0 {
					t.Errorf("вид %d, %d мс: скачок, отличий %d", layout, ms, bad)
				}
			}
		}
	}
	if alertShow.active(alertShow.end.Add(alertMorph)) {
		t.Error("окно не вернулось")
	}
}

func TestNewsShownOnceAfterUpdate(t *testing.T) {
	resetAlerts(t)
	defer func(c wconfig) { cfg, newsPending = c, false }(cfg)
	t.Setenv("APPDATA", t.TempDir())
	loadConfig()
	if newsPending {
		t.Fatal("первая установка — не обновление")
	}
	cfg.SeenVer = "1.3.0"
	saveConfig()
	loadConfig()
	if !newsPending || cfg.SeenVer != wgtVer {
		t.Fatal("после обновления не рассказали, что нового")
	}
	alertCity = cfgCity()
	now := time.Now().Add(time.Minute)
	alertNext = now.Add(time.Hour)
	tickAlerts(now)
	if alertShow.ev.level != levelNews || alertShow.end.Sub(alertShow.begin) != newsHold {
		t.Fatal("карточка не показана")
	}
	// тревога важнее новостей и плавно их сменяет
	alertShow.start(alertEvent{level: levelRed, city: "uzh"}, now.Add(3*time.Second))
	saveConfig()
	loadConfig()
	if newsPending {
		t.Fatal("рассказали дважды")
	}
	gdipStart()
	for _, s := range whatsNew {
		c := newCanvas(getSurf(100, 100).dc)
		if w := c.measure(s, 12, fRegular); w > alertW-88-16-13 {
			t.Errorf("строка не помещается: %q", s)
		}
		c.done()
	}
}

func TestOutageNoticeWaitsForAlert(t *testing.T) {
	resetAlerts(t)
	now := time.Date(2026, 12, 22, 19, 45, 0, 0, time.Local)
	withState(t, "kharkiv", "4.2", &Sched{City: "kharkiv", Today: &Day{Date: dayKey(now), Q: map[string][]Interval{"4.2": {{1200, 1320}}}}})
	cfg.NotifyMin, notifiedStart = 30, time.Time{}
	alertShow.start(alertEvent{level: levelRed, city: "kharkiv"}, now)
	checkNotify(now)
	if alertShow.ev.level != levelRed {
		t.Fatal("предупреждение перебило тревогу")
	}
	later := now.Add(alertHold + alertMorph + time.Second)
	checkNotify(later)
	if alertShow.ev.level != levelOutage || !alertShow.active(later) {
		t.Fatal("предупреждение об отключении потерялось")
	}
	was := alertShow.begin
	checkNotify(later.Add(time.Minute))
	if alertShow.begin != was {
		t.Fatal("предупредили дважды")
	}
}

// Тревоги не зависят от графика: для города без расписания (на экране — погода)
// воздушная тревога обязана сработать и отрисоваться поверх погоды.
func TestAlertWorksWithoutSchedule(t *testing.T) {
	resetAlerts(t)
	gdipStart()
	defer func(c wconfig) { cfg = c }(cfg)
	now := time.Date(2026, 12, 22, 14, 0, 0, 0, time.Local)
	snapNow = now
	t.Cleanup(func() { snapNow = time.Time{} })

	// Город без источника графика → экран погоды (ни тревога, ни отбой здесь ни при чём).
	withState(t, "uzh", "4.2", nil)
	mu.Lock()
	of, on, ff := fetchOK, fetchNoData, fetchFails
	fetchOK, fetchNoData, fetchFails = false, true, 0
	mu.Unlock()
	t.Cleanup(func() { mu.Lock(); fetchOK, fetchNoData, fetchFails = of, on, ff; mu.Unlock() })
	savedWx := weatherNow()
	t.Cleanup(func() { wMu.Lock(); curWeather = savedWx; wMu.Unlock() }) // не протекать в другие тесты
	wMu.Lock()
	curWeather = weatherState{ok: true, fetchedCity: "uzh", at: now, tempC: 5,
		cond: condClear, isDay: true, sunriseMin: 8 * 60, sunsetMin: 16 * 60}
	wMu.Unlock()

	if v := buildView(now); v.hasData {
		t.Fatalf("ожидался экран без графика: %+v", v)
	}
	if _, ok := weatherShow(buildView(now)); !ok {
		t.Fatal("для города без графика должна показываться погода")
	}

	// Прилетает воздушная тревога по области города.
	alertCity = "uzh"
	alertAreas, alertSeen = []alertArea{{"Ужгородський район", levelRed, now.Add(-time.Minute)}}, true
	stepAlert("uzh", now, true)
	alertNext = now.Add(time.Hour) // не опрашивать сеть в тесте
	tickAlerts(now)
	if alertShow.ev.level != levelRed || !alertShow.active(now) {
		t.Fatal("тревога не сработала при отсутствии графика (экран погоды)")
	}

	// Морф тревоги рисуется поверх экрана погоды.
	wr := setLayout(1, 100, 100)
	s, r := alertShow.render(now.Add(alertMorph/2), wr, func(s *surf) { composeFrame(s, 1) })
	if s == nil || r.w == 0 || r.h == 0 {
		t.Fatal("тревога не отрисовалась поверх погоды")
	}
}

func BenchmarkAlert(b *testing.B) {
	gdipStart()
	setupDPI()
	defer func(c wconfig) { alertShow, cfg = alertScreen{}, c }(cfg)
	wr := setLayout(4, 100, 100) // самый большой вид
	for _, at := range []time.Duration{alertMorph / 2, 5 * time.Second} {
		b.Run(at.String(), func(b *testing.B) {
			t0 := time.Now()
			alertShow = alertScreen{}
			alertShow.start(alertEvent{level: levelRed, city: "uzh", since: t0}, t0)
			for i := 0; i < b.N; i++ {
				alertShow.render(t0.Add(at), wr, func(s *surf) { composeFrame(s, 1) })
			}
		})
	}
}
