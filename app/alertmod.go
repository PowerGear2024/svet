package main

import (
	"encoding/json"
	"runtime"
	"time"
	"unsafe"
)

// svetalert.dll — воздушные тревоги выбранной области. API 1.

type alertSnap struct {
	OK      bool   `json:"ok"`
	Stale   bool   `json:"stale"`
	Source  string `json:"source"`
	Region  string `json:"region"`
	Oblast  string `json:"oblast"`
	Active  bool   `json:"active"`
	Elapsed int    `json:"elapsed_sec"`
	Error   string `json:"error"`
	Version string `json:"version"`
	Today   struct {
		Count int `json:"count"`
		Total int `json:"total_sec"`
		Items []struct {
			Start string `json:"start"`
			End   string `json:"end"`
			Sec   int    `json:"sec"`
		} `json:"items"`
	} `json:"today"`
}

func parseAlertSnap(b []byte) (alertSnap, error) {
	var s alertSnap
	err := json.Unmarshal(b, &s)
	return s, err
}

var (
	alertMod    uintptr
	alertLock   winHandle
	alertFns    struct{ init, region, token, snap, stop, ver uintptr }
	alertOK     bool
	alertCur    alertSnap
	alertPrimed bool
	alertWas    bool
	alertPrevEl int
	alertCity   string
)

func alertOn() bool {
	mu.Lock()
	defer mu.Unlock()
	return cfg.AlertOn
}

func alertLoad() {
	if alertOK || !alertOn() {
		return
	}
	path := cfgJoin("svetalert.dll")
	mod, fns, lock, errStr := openTrustedDLL(path, "svetalert.dll", []string{
		"svetalert_init", "svetalert_set_region", "svetalert_set_token",
		"svetalert_get_snapshot", "svetalert_shutdown", "svetalert_version",
	})
	if errStr != "" {
		modSetErr("svetalert", errStr)
		return
	}
	if v, _, _ := syscallN(fns[5]); uint32(v) != 1 {
		pFreeLibrary.Call(mod)
		closeHandle(lock)
		modSetErr("svetalert", tr("неподходящая версия модуля"))
		return
	}
	dir := svetDataDir()
	p, _ := utf16PtrFromString(dir)
	r, _, _ := syscallN(fns[0], uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
	if r == 0 {
		syscallN(fns[4])
		pFreeLibrary.Call(mod)
		closeHandle(lock)
		modSetErr("svetalert", tr("не удалось запустить модуль"))
		return
	}
	alertMod, alertLock = mod, lock
	alertFns.init, alertFns.region, alertFns.token = fns[0], fns[1], fns[2]
	alertFns.snap, alertFns.stop, alertFns.ver = fns[3], fns[4], fns[5]
	alertOK = true
	alertPrimed = false
	alertSetRegion(curCity())
	alertSetToken()
	modSetErr("svetalert", "")
	if v := modVer("svetalert"); v != "" {
		modSetVer("svetalert", v)
	}
}

func alertShutdown() bool {
	if alertFns.stop != 0 {
		syscallN(alertFns.stop)
	}
	if alertMod != 0 && !waitDLLThreads(alertMod, 2*time.Second) {
		return false
	}
	if alertLock != 0 {
		closeHandle(alertLock)
		alertLock = 0
	}
	if alertMod != 0 {
		pFreeLibrary.Call(alertMod)
		alertMod = 0
	}
	alertFns = struct{ init, region, token, snap, stop, ver uintptr }{}
	alertOK = false
	return true
}

func alertStop() {
	alertShutdown()
	alertPrimed = false
}

func alertInstall(body []byte) bool {
	path := cfgJoin("svetalert.dll")
	if alertOK && !alertShutdown() {
		return false
	}
	if swapFile(path, body) != nil {
		if alertOn() {
			alertLoad()
		}
		return false
	}
	if alertOn() {
		alertLoad()
		return alertOK
	}
	return true
}

func alertSetRegion(city string) {
	if alertFns.region == 0 || city == "" {
		return
	}
	callWide(alertFns.region, city)
	alertCity = city
}

func alertSetToken() {
	if alertFns.token == 0 {
		return
	}
	mu.Lock()
	tok := cfg.AlertToken
	mu.Unlock()
	callWide(alertFns.token, tok)
}

func alertTick() {
	if !alertOK {
		return
	}
	if c := curCity(); c != alertCity {
		alertSetRegion(c)
	}
	raw := readSnap(alertFns.snap)
	if len(raw) == 0 {
		return
	}
	s, err := parseAlertSnap(raw)
	if err != nil {
		return
	}
	if s.Version != "" {
		modSetVer("svetalert", s.Version)
	}
	prev := alertCur
	alertCur = s
	if s.Stale || (!s.OK && s.Error != "") {
		return
	}
	if !alertPrimed {
		alertPrimed = true
		alertWas = s.Active
		alertPrevEl = s.Elapsed
		return
	}
	name := cityOblast(s.Region)
	if name == "" {
		name = s.Oblast
	}
	switch {
	case s.Active && !alertWas:
		showAlert(cRed, icSiren, trf("Воздушная тревога · %s", name), "", 3*time.Minute)
	case !s.Active && alertWas:
		el := prev.Elapsed
		if el < 1 {
			el = alertPrevEl
		}
		if el < 1 {
			el = 60
		}
		showAlert(cGreen, icShieldCheck, trf("Отбой тревоги · длилась %s", durText(time.Duration(el)*time.Second)), name, 2*time.Minute)
	}
	alertWas = s.Active
	alertPrevEl = s.Elapsed
}

func alertBodyH() float64 {
	n := len(alertCur.Today.Items)
	if n < 1 {
		n = 1
	}
	if n > 6 {
		n = 6
	}
	return 118 + float64(n)*28
}

func drawAlertTab(c canvas, sk skin, x, y, w float64) {
	s := alertCur
	title := tr("Тихо")
	sub := tr("Сегодня спокойно")
	cl := cGreen
	if !alertOK {
		title = tr("Тревоги")
		sub = moduleStatusLine("svetalert")
		cl = sk.sub
	} else if s.Active {
		title = tr("Тревога")
		sub = trf("идёт %s", durText(time.Duration(s.Elapsed)*time.Second))
		cl = cRed
	}
	name := cityOblast(curCity())
	sk.card(c, x, y, w, 72, 14)
	mark := icShieldCheck
	if !alertOK {
		mark = icBell
	} else if s.Active {
		mark = icSiren
	}
	c.glyph(mark, x+8, y+20, 28, 32, 16, cl)
	c.text(title, x+40, y+10, w-56, 26, 16, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER)
	c.text(name, x+40, y+36, w*0.48, 22, 12, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	subC := sk.dim
	if alertOK && s.Active {
		subC = cl
	}
	c.text(sub, x+w*0.48, y+36, w*0.52-16, 22, 12, fSemibold, subC, DT_SINGLELINE|DT_VCENTER|DT_RIGHT|DT_END_ELLIPSIS)
	y += 80
	sum := tr("нет записей")
	if s.Today.Count > 0 {
		sum = trf("За сегодня: %d · %s", s.Today.Count, durText(time.Duration(s.Today.Total)*time.Second))
	}
	c.text(tr("Журнал за сегодня"), x+4, y, w*0.55, 22, 11, fSemibold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	c.text(sum, x, y, w-4, 22, 11, fRegular, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_RIGHT|DT_END_ELLIPSIS)
	y += 26
	items := s.Today.Items
	if len(items) == 0 {
		c.text(tr("нет записей"), x+8, y, w-16, 28, 12, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
		return
	}
	if len(items) > 6 {
		items = items[len(items)-6:]
	}
	sk.card(c, x, y, w, float64(len(items))*28, 12)
	for i, it := range items {
		yy := y + float64(i)*28
		end := it.End
		if end == "" {
			end = "…"
		}
		left := it.Start + "–" + end
		right := durText(time.Duration(it.Sec) * time.Second)
		if it.End == "" {
			right = tr("идёт")
		}
		if i > 0 {
			c.roundA(x+12, yy, w-24, 1, 0, cWhite, 26)
		}
		c.text(left, x+12, yy, w*0.62, 28, 12, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER)
		c.text(right, x+w*0.55, yy, w*0.4-8, 28, 11.5, fSemibold, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
	}
}

func alertSourceLine() string {
	if alertCur.Source == "" {
		return tr("Воздушные тревоги выбранной области")
	}
	return tr("Источник: ") + alertCur.Source
}
