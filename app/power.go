package main

// Настоящее состояние света по ноутбуку: питание от сети или от батареи.
//   - по графику свет выключен, а ноутбук от сети — показываем «Свет есть, не отключили»;
//   - по графику свет есть, а ноутбук ушёл на батарею — спрашиваем: «Свет отключили?»;
//   - реальные отключения и «не отключили по графику» пишутся в общую статистику (events.json).
// Всё это работает только на ноутбуке и при включённом «Следить за питанием».

import (
	"time"
)

var (
	acNow   = -1      // 1 — от сети, 0 — от батареи, -1 — неизвестно
	batNow  bool      // есть батарея
	pctNow  int       // заряд, %
	askFrom time.Time // когда ноутбук ушёл на батарею вне графика (ждём ответа)
)

// Outage — реальное отключение, замеченное по ноутбуку.
type Outage struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end,omitempty"` // пусто — ещё идёт
	Planned bool      `json:"planned"`       // совпало с графиком
	Place   string    `json:"place"`         // «город|очередь»
}

// Skipped — по графику должны были отключить, а свет был (ноутбук всё время от сети).
type Skipped struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Place string    `json:"place"`
}

type eventLog struct {
	Outages []Outage  `json:"outages"`
	Skipped []Skipped `json:"skipped"`
}

var events eventLog // под mu

func loadEvents() {
	mu.Lock()
	defer mu.Unlock()
	loadJSON("events.json", &events)
}

// saveEvents — под mu; храним полгода.
func saveEvents() {
	old := time.Now().AddDate(0, -6, 0)
	o := events.Outages[:0]
	for _, e := range events.Outages {
		if e.Start.After(old) {
			o = append(o, e)
		}
	}
	events.Outages = o
	s := events.Skipped[:0]
	for _, e := range events.Skipped {
		if e.Start.After(old) {
			s = append(s, e)
		}
	}
	events.Skipped = s
	saveJSON("events.json", events)
}

// curOutage — идущее реальное отключение или nil (под mu).
func curOutage() *Outage {
	if n := len(events.Outages); n > 0 && events.Outages[n-1].End.IsZero() {
		return &events.Outages[n-1]
	}
	return nil
}

// powerTrusted — можно сверять свет с питанием ноутбука (под mu).
func powerTrusted() bool { return cfg.Power && batNow && acNow >= 0 }

// lightOverride — что показывает ноутбук поверх графика (под mu):
// skip — по графику отключение, но свет есть; out — внеплановое отключение (подтверждено).
func lightOverride(st Status) (skip bool, out *Outage) {
	if !powerTrusted() {
		return false, nil
	}
	if o := curOutage(); o != nil && acNow == 0 {
		return false, o
	}
	return st.Off && acNow == 1, nil
}

func startOutage(at time.Time, planned bool) {
	mu.Lock()
	defer mu.Unlock()
	if curOutage() != nil {
		return
	}
	events.Outages = append(events.Outages, Outage{Start: at, Planned: planned, Place: histKey(cfg.City, cfg.Queue)})
	saveEvents()
}

// endOutage — свет вернулся; длительность прошедшего отключения.
func endOutage(at time.Time) (time.Duration, bool) {
	mu.Lock()
	defer mu.Unlock()
	o := curOutage()
	if o == nil {
		return 0, false
	}
	o.End = at
	saveEvents()
	return at.Sub(o.Start), true
}

// checkPower: переход ноутбука на батарею по графику — отключение (пишем сами);
// вне графика — спрашиваем; возврат сети — конец отключения.
func checkPower(now time.Time) {
	ac, hasBat, pct := powerStatus()
	mu.Lock()
	acNow, batNow, pctNow = ac, hasBat, pct
	q, on, s := cfg.Queue, cfg.Power, sched
	mu.Unlock()
	if !on || !hasBat || ac < 0 || q == "" {
		prevAC = ac
		return
	}
	if prevAC < 0 { // первый замер после запуска: переходов ещё не было
		if s == nil {
			return // ждём график — без него не понять, по графику ли батарея
		}
		mu.Lock()
		open := curOutage() != nil
		mu.Unlock()
		switch {
		case ac == 0 && !open: // запустились уже на батарее — как будто только что ушли на неё
			prevAC = 1
		case ac == 1 && open: // отключение тянется с прошлого запуска, а свет уже есть
			prevAC = 0
		default:
			prevAC = ac
		}
	}
	if prevAC == 1 && ac == 0 {
		if ok, b := scheduledOffNear(s, q, now, 15*time.Minute); ok {
			startOutage(now, true)
			showAlert(cRed, icZapOff, tr("Свет отключили (по графику)"),
				trf("Ноутбук на батарее (%d%%). Очередь %s: свет вернут %s по графику.", pct, q, atT(b.End, now)), 0)
		} else {
			askFrom = now
			showAsk(cAmber, icZapOff, tr("Ноутбук перешёл на батарею"),
				trf("По графику свет должен быть. Это отключение? Заряд %d%%.", pct))
		}
	}
	if prevAC == 0 && ac == 1 {
		askFrom = time.Time{}
		if alertAsk && alertShown() {
			dismissAlert()
		}
		if d, ok := endOutage(now); ok {
			showAlert(cGreen, icZap, tr("Свет появился"), tr("Света не было ")+durText(d)+tr(". Ноутбук снова питается от сети."), 2*time.Minute)
		}
	}
	prevAC = ac
	watchSkipped(now)
	checkCharge(now)
}

// ---------- «не отключили по графику» ----------

var obs struct {
	start, end time.Time // наблюдаемый блок графика
	seen       time.Duration
	last       time.Time
	sawBattery bool
}

// watchSkipped следит за отключениями по графику: если весь блок ноутбук был от сети —
// значит, свет не отключали.
func watchSkipped(now time.Time) {
	mu.Lock()
	q, s, place := cfg.Queue, sched, histKey(cfg.City, cfg.Queue)
	ac := acNow
	mu.Unlock()
	var cur *Block
	for _, b := range timeline(s, q, now) {
		if !now.Before(b.Start) && now.Before(b.End) {
			b := b
			cur = &b
		}
	}
	// блок закончился — подводим итог
	if !obs.start.IsZero() && (cur == nil || !cur.Start.Equal(obs.start)) {
		if !obs.sawBattery && obs.seen >= obs.end.Sub(obs.start)*8/10 {
			mu.Lock()
			events.Skipped = append(events.Skipped, Skipped{obs.start, obs.end, place})
			saveEvents()
			mu.Unlock()
		}
		obs.start = time.Time{}
	}
	if cur == nil {
		return
	}
	if obs.start.IsZero() {
		obs.start, obs.end, obs.seen, obs.sawBattery, obs.last = cur.Start, cur.End, 0, false, now
	}
	if d := now.Sub(obs.last); d > 0 && d < 10*time.Second {
		obs.seen += d // считаем только время, когда программа работала
	}
	obs.last = now
	if ac == 0 {
		obs.sawBattery = true
	}
}

// ---------- напоминание зарядить ноутбук ----------

// checkCharge: ноутбук не на зарядке и заряжен меньше порога из настроек, а до отключения меньше часа.
func checkCharge(now time.Time) {
	mu.Lock()
	on, q, s, ac, pct, lim := cfg.ChargeRemind, cfg.Queue, sched, acNow, pctNow, chargeLimit()
	mu.Unlock()
	if !on || ac != 0 || pct >= lim || q == "" || alertAsk && alertShown() { // не перебиваем открытый вопрос
		return
	}
	if st := statusAt(s, q, now); st.Off {
		return
	}
	for _, b := range timeline(s, q, now) {
		d := b.Start.Sub(now)
		key := "charge|" + b.Start.Format(time.RFC3339)
		if d > 0 && d <= time.Hour && !fired[key] {
			fired[key] = true
			showAlert(cAmber, icBattery, tr("Поставьте ноутбук на зарядку"),
				trf("Заряд %d%%, а через %s отключат свет (%s).", pct, durText(d), hmT(b.Start, now)), 20*time.Minute)
		}
		break
	}
}

// batteryNote — «Ноутбук: 45%» для текста предупреждения (если есть батарея).
func batteryNote() string {
	mu.Lock()
	defer mu.Unlock()
	if !batNow || pctNow <= 0 {
		return ""
	}
	if acNow == 1 {
		return trf(" Ноутбук заряжается: %d%%.", pctNow)
	}
	return trf(" Ноутбук: %d%%.", pctNow)
}

// ---------- звук и тихие часы ----------

// quietNow — сейчас тихие часы (23:00–07:00).
func quietNow(now time.Time) bool { return now.Hour() >= 23 || now.Hour() < 7 }

func playSound() {
	mu.Lock()
	snd, quiet := cfg.Sound, cfg.Quiet
	mu.Unlock()
	if snd == "off" || quiet && quietNow(time.Now()) {
		return
	}
	t := uintptr(0x30) // громкий: «восклицание»
	if snd == "soft" {
		t = 0x40 // мягкий: «сведения»
	}
	call(pMessageBeep, t)
}

// ---------- вопрос «Свет отключили?» ----------

var alertAsk bool // в окне-уведомлении две кнопки: «Да, света нет» и «Нет»

func showAsk(color col, glyph iconID, title, body string) {
	showAlert(color, glyph, title, body, 30*time.Minute)
	alertAsk = true
	if popL != nil && popL.vis {
		popL.render()
	}
}

// askAnswer — ответ на вопрос о переходе на батарею.
func askAnswer(yes bool) {
	if yes && !askFrom.IsZero() {
		startOutage(askFrom, false)
		trayUpdate(false)
		if popL.shown {
			popL.relayout()
		}
	}
	askFrom = time.Time{}
	alertAsk = false
	dismissAlert()
}

// chargeLimit — порог заряда для напоминания (под mu).
func chargeLimit() int {
	if cfg.ChargePct <= 0 || cfg.ChargePct > 100 {
		return 80
	}
	return cfg.ChargePct
}

// ---------- сон и гибернация ----------

var lastResume time.Time

// onResume — ноутбук проснулся: график мог устареть, а за время сна могли
// отключить или включить свет. Обновляем сразу и сверяем питание (checkPower
// сравнит состояние до сна и после и запишет отключение в статистику).
func onResume() {
	if time.Since(lastResume) < 5*time.Second { // Windows шлёт оба сообщения подряд
		return
	}
	lastResume = time.Now()
	mu.Lock()
	lastFetch = time.Time{}
	startedAt = time.Now() // первые минуты — частые попытки, пока поднимается Wi-Fi
	mu.Unlock()
	obs.last = time.Time{} // время сна не считаем «светом по графику»
	refreshMotion()
	fetch()
	trayUpdate(true)
}
