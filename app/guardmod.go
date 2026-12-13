package main

import (
	"encoding/json"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

// svetguard.dll — камера, микрофон и устройства локальной сети. API 1.

type guardSnap struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	Cam     bool   `json:"cam"`
	Mic     bool   `json:"mic"`
	Error   string `json:"error"`
	Access  []struct {
		App   string `json:"app"`
		Kind  string `json:"kind"`
		Start string `json:"start"`
		End   string `json:"end"`
		Sec   int    `json:"sec"`
	} `json:"access"`
	Devices []guardDev `json:"devices"`
}

type guardDev struct {
	IP     string `json:"ip"`
	MAC    string `json:"mac"`
	Vendor string `json:"vendor"`
	Status string `json:"status"`
}

func parseGuardSnap(b []byte) (guardSnap, error) {
	var s guardSnap
	err := json.Unmarshal(b, &s)
	return s, err
}

var (
	guardMod  uintptr
	guardLock winHandle
	guardFns  struct{ init, snap, known, hide, stop, ver uintptr }
	guardOK   bool
	guardCur  guardSnap
	guardSeen = map[string]bool{}
	guardPend string
)

func guardOn() bool {
	mu.Lock()
	defer mu.Unlock()
	return cfg.GuardOn
}

func guardLoad() {
	if guardOK || !guardOn() {
		return
	}
	path := cfgJoin("svetguard.dll")
	mod, fns, lock, errStr := openTrustedDLL(path, "svetguard.dll", []string{
		"svetguard_init", "svetguard_get_snapshot", "svetguard_mark_known",
		"svetguard_hide_device", "svetguard_shutdown", "svetguard_version",
	})
	if errStr != "" {
		modSetErr("svetguard", errStr)
		return
	}
	if v, _, _ := syscallN(fns[5]); uint32(v) != 1 {
		pFreeLibrary.Call(mod)
		closeHandle(lock)
		modSetErr("svetguard", tr("неподходящая версия модуля"))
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
		modSetErr("svetguard", tr("не удалось запустить модуль"))
		return
	}
	guardMod, guardLock = mod, lock
	guardFns.init, guardFns.snap, guardFns.known = fns[0], fns[1], fns[2]
	guardFns.hide, guardFns.stop, guardFns.ver = fns[3], fns[4], fns[5]
	guardOK = true
	modSetErr("svetguard", "")
}

func guardShutdown() bool {
	if guardFns.stop != 0 {
		syscallN(guardFns.stop)
	}
	if guardMod != 0 && !waitDLLThreads(guardMod, 2*time.Second) {
		return false
	}
	if guardLock != 0 {
		closeHandle(guardLock)
		guardLock = 0
	}
	if guardMod != 0 {
		pFreeLibrary.Call(guardMod)
		guardMod = 0
	}
	guardFns = struct{ init, snap, known, hide, stop, ver uintptr }{}
	guardOK = false
	return true
}

func guardStop() { guardShutdown() }

func guardInstall(body []byte) bool {
	path := cfgJoin("svetguard.dll")
	if guardOK && !guardShutdown() {
		return false
	}
	if swapFile(path, body) != nil {
		if guardOn() {
			guardLoad()
		}
		return false
	}
	if guardOn() {
		guardLoad()
		return guardOK
	}
	return true
}

func guardMark(mac string, known bool) {
	mac = strings.TrimSpace(mac)
	if mac == "" {
		return
	}
	fn := guardFns.hide
	if known {
		fn = guardFns.known
	}
	if fn != 0 {
		callWide(fn, mac)
	}
	guardSeen[strings.ToUpper(mac)] = true
	if strings.EqualFold(guardPend, mac) {
		guardPend = ""
	}
	if raw := readSnap(guardFns.snap); len(raw) > 0 {
		if s, err := parseGuardSnap(raw); err == nil {
			guardCur = s
		}
	}
}

func guardTick() {
	if !guardOK {
		return
	}
	raw := readSnap(guardFns.snap)
	if len(raw) == 0 {
		return
	}
	s, err := parseGuardSnap(raw)
	if err != nil {
		return
	}
	if s.Version != "" {
		modSetVer("svetguard", s.Version)
	}
	guardCur = s
	if view == "alert" {
		return // не перебиваем открытое уведомление; новое устройство покажем, когда его закроют
	}
	for _, d := range s.Devices {
		if d.Status != "new" {
			continue
		}
		key := strings.ToUpper(d.MAC)
		if guardSeen[key] {
			continue
		}
		guardSeen[key] = true
		guardPend = d.MAC
		showGuardAlert(d)
		return
	}
}

func showGuardAlert(d guardDev) {
	vendor := d.Vendor
	if vendor == "" {
		vendor = tr("Неизвестное устройство")
	}
	body := vendor + "\n" + d.IP + "  ·  " + d.MAC
	showAlert(cAmber, icShieldAlert, tr("Новое устройство в сети"), body, 3*time.Minute)
	alertActs = []alertAct{{"gd:known", tr("Это мой")}, {"gd:hide", tr("Скрыть")}}
	if popL != nil && popL.vis {
		popL.relayout()
	}
}

func guardBodyH() float64 {
	na := len(guardCur.Access)
	if na < 1 {
		na = 1
	}
	if na > 4 {
		na = 4
	}
	nd := len(guardCur.Devices)
	if nd < 1 {
		nd = 1
	}
	if nd > 4 {
		nd = 4
	}
	return 78 + float64(na)*26 + 28 + float64(nd)*46
}

func drawGuardTab(c canvas, sk skin, x, y, w float64) {
	s := guardCur
	sk.card(c, x, y, w, 58, 14)
	half := w/2 - 6
	camC, micC := cGreen, cGreen
	camT, micT := tr("Камера свободна"), tr("Микрофон свободен")
	if !guardOK {
		camT, micT = moduleStatusLine("svetguard"), ""
		camC = sk.dim
	} else {
		if s.Cam {
			camC, camT = cAmber, tr("Камера занята")
		}
		if s.Mic {
			micC, micT = cAmber, tr("Микрофон занят")
		}
	}
	camI := icCameraOff
	if s.Cam {
		camI = icCamera
	}
	c.glyph(camI, x+4, y+16, 22, 26, 14, camC)
	c.text(camT, x+28, y+8, half-20, 40, 12, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	if micT != "" {
		micI := icMicOff
		if s.Mic {
			micI = icMic
		}
		c.glyph(micI, x+half+4, y+16, 22, 26, 14, micC)
		c.text(micT, x+half+28, y+8, half-24, 40, 12, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	}
	y += 66
	c.text(tr("Журнал доступа"), x+4, y, w-8, 20, 11, fSemibold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	y += 22
	acc := s.Access
	if len(acc) == 0 {
		c.text(tr("нет записей"), x+8, y, w-16, 24, 12, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
		y += 28
	} else {
		if len(acc) > 4 {
			acc = acc[len(acc)-4:]
		}
		for _, a := range acc {
			kind := tr("Камера")
			if a.Kind == "mic" {
				kind = tr("Микрофон")
			}
			end := a.End
			if end == "" {
				end = "…"
			}
			line := a.App + " · " + kind + "  " + a.Start + "–" + end
			c.text(line, x+8, y, w-16, 24, 12, fRegular, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
			y += 26
		}
	}
	y += 4
	c.text(tr("Устройства в сети"), x+4, y, w-8, 20, 11, fSemibold, sk.dim, DT_SINGLELINE|DT_VCENTER)
	y += 22
	devs := s.Devices
	if len(devs) == 0 {
		c.text(tr("нет записей"), x+8, y, w-16, 24, 12, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
		return
	}
	if len(devs) > 4 {
		devs = devs[:4]
	}
	for _, d := range devs {
		sk.card(c, x, y, w, 42, 10)
		vendor := d.Vendor
		if vendor == "" {
			vendor = tr("Неизвестное устройство")
		}
		badge := tr("свой")
		bc := cGreen
		if d.Status == "new" {
			badge, bc = tr("новый"), cAmber
		}
		c.glyph(icWifi, x+6, y+8, 18, 26, 12, sk.sub)
		c.text(vendor+"  "+d.IP, x+26, y+2, w-136, 20, 12, fSemibold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		c.text(d.MAC, x+26, y+20, w-166, 18, 10.5, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER)
		bw := textW(badge, 10, fSemibold) + 14
		c.roundA(x+w-12-bw, y+6, bw, 16, 8, bc, 40)
		c.text(badge, x+w-12-bw, y+6, bw, 16, 10, fSemibold, bc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		mine, hide := tr("Это мой"), tr("Скрыть")
		hw := textW(hide, 10.5, fSemibold) + 12
		mw := textW(mine, 10.5, fSemibold) + 12
		hx := x + w - 10 - hw
		mx := hx - 6 - mw
		if d.Status == "new" {
			c.text(mine, mx, y+20, mw, 18, 10.5, fSemibold, cAccent, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
			addHit(&popHits, c, mx, y+18, mw, 20, "gd:known:"+d.MAC)
		}
		c.text(hide, hx, y+20, hw, 18, 10.5, fSemibold, sk.sub, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		addHit(&popHits, c, hx, y+18, hw, 20, "gd:hide:"+d.MAC)
		y += 46
	}
}

// modulePill — компактный индикатор мини-виджета.
func modulePill() (text string, color col, on bool) {
	if alertOn() && alertOK && alertCur.Active && !alertCur.Stale {
		el := alertCur.Elapsed
		if el < 1 {
			el = 60
		}
		return trf("Тревога · %s", durText(time.Duration(el)*time.Second)), cRed, true
	}
	if guardOn() && guardOK && (guardCur.Cam || guardCur.Mic || guardHasNew()) {
		switch {
		case guardCur.Cam && guardCur.Mic:
			return tr("Камера"), cAmber, true
		case guardCur.Cam:
			return tr("Камера"), cAmber, true
		case guardCur.Mic:
			return tr("Микрофон"), cAmber, true
		default:
			return tr("Сеть"), cAmber, true
		}
	}
	if alertOn() && alertOK && !alertCur.Active {
		return tr("Тихо"), cGreen, true
	}
	return "", 0, false
}

func guardHasNew() bool {
	for _, d := range guardCur.Devices {
		if d.Status == "new" {
			return true
		}
	}
	return false
}
