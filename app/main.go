// Свет — значок в трее с графиком отключений света (Ужгород — Закарпаттяобленерго, Харьков — Харківобленерго).
//
//   - сам загружает и разбирает график (факт + прогноз, сегодня и завтра);
//   - по клику на значок открывает маленькое окошко (Сегодня / Завтра, 24 часа, выбор очереди);
//   - за 30 минут до отключения выбранной очереди показывает всплывающее окно;
//   - следит за переходом ноутбука на батарею и сверяет с графиком (без ложных срабатываний);
//   - запускается вместе с Windows.
package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"svet/boltart"
)

const (
	WM_TRAY    = WM_APP + 1
	WM_DATA    = WM_APP + 2
	WM_KEYDOWN = 0x0100
)

var (
	pGetSystemMetrics = user32.NewProc("GetSystemMetrics")
)

type Config struct {
	Queue      string `json:"queue"`
	Warn       bool   `json:"warn"`
	WarnMin    int    `json:"warn_min"`
	Power      bool   `json:"power"`
	NoTomorrow bool   `json:"no_tomorrow_notify"`
	City       string `json:"city"`                  // uzh | kharkiv
	Lang       string `json:"lang"`                  // ru | uk | en; пусто — по языку Windows
	UsageOff   bool   `json:"usage_off"`             // не считать использование ПК (svetstat.dll)
	AlertOn    bool   `json:"alert_on"`              // модуль воздушных тревог (svetalert.dll)
	GuardOn    bool   `json:"guard_on"`              // модуль сторожа (svetguard.dll)
	ProtectOff bool   `json:"protect_off"`           // ВЫКЛ. защиту (svetprotect.dll); по умолчанию включена
	AlertToken string `json:"alert_token,omitempty"` // необязательный ключ alerts.in.ua
	Pinned     bool   `json:"pinned"`                // окно закреплено поверх остальных и не прячется при клике мимо
	// PinX, PinY — куда перетащили закреплённое окно (экранные пиксели, левый верхний угол).
	PinX   int  `json:"pin_x"`
	PinY   int  `json:"pin_y"`
	PinPos bool `json:"pin_pos"`
	// SeenTomorrow — дата графика «на завтра», о котором уже сообщили (для каждого города).
	SeenTomorrow map[string]string `json:"seen_tomorrow"`
	// Places — адреса; Active — какой показан в окне (City и Queue выше — его копия).
	Places []Place `json:"places"`
	Active int     `json:"active"`
	// Mini — мини-виджет на рабочем столе и его место.
	Mini    bool `json:"mini"`
	MiniX   int  `json:"mini_x"`
	MiniY   int  `json:"mini_y"`
	MiniPos bool `json:"mini_pos"`
	// ChargeRemind — напоминать поставить ноутбук на зарядку перед отключением.
	ChargeRemind bool `json:"charge_remind"`
	// ChargePct — напоминать, если заряд меньше этого (50, 80, 95; 0 — 80).
	ChargePct int `json:"charge_pct"`
	// Sound — звук уведомлений: off | soft | loud; Quiet — тихие часы 23:00–07:00 без звука.
	Sound string `json:"sound"`
	Quiet bool   `json:"quiet"`
	// Chart — вид графика на сегодня и завтра: bar (шкала) или ring (коло).
	Chart string `json:"chart"`
	// NoAutoUpdate — не ставить обновления автоматически (только сообщать и кнопкой).
	NoAutoUpdate bool `json:"no_auto_update"`
	// UpdNotified — о какой версии уже сообщили (чтобы не повторять).
	UpdNotified string `json:"upd_notified"`
	// MonitorOn — показывать отдельный виджет «Монітор системи» (Монітор.exe рядом с программой).
	MonitorOn bool `json:"monitor_on"`
}

type hit struct {
	r  RECT
	id string
}

var (
	mainHwnd, popHwnd, alertHwnd uintptr
	hInst                        uintptr
	scale                        = 1.0
	exePath, cfgDir              string

	mu        sync.Mutex
	cfg       = defaultConfig()
	sched     *Sched
	lastErr   string
	fetching  bool
	lastFetch time.Time
	startedAt time.Time

	trayKey    string
	trayTip    string
	popHits    []hit
	alertHits  []hit
	hover      string
	tracking   bool
	tab        int
	lastHide   time.Time
	fired      = map[string]bool{}
	prevAC     = -2
	powerOut   bool // отключение подтверждено переходом на батарею
	lastDay    string
	taskbarMsg uintptr

	alertTitle, alertBody string
	alertColor            col
	alertUntil            time.Time
)

// ---------- запуск ----------

func main() {
	runtime.LockOSThread()
	hardenDllSearch() // DLL — только из System32: защита от подброшенных библиотек

	if len(os.Args) > 1 && os.Args[1] == "--version" {
		os.Stdout.WriteString(appVer + "\n")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--watchdog" {
		runWatchdog() // короткоживущий сторож из задачи: поднять программу, если не запущена
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--selftest" {
		os.Exit(selfTest()) // пробный запуск перед установкой обновления
	}
	if len(os.Args) > 2 && os.Args[1] == "--snapshot" {
		call(pSetDpiCtx, ^uintptr(3))
		if d := call(pGetDpiForSystem); d > 0 {
			scale = float64(d) / 96
		}
		gdipStart()
		runSnapshot(os.Args[2], os.Args[3:])
		return
	}
	if runGuard() { // этот процесс — сторож; рабочий процесс отработал
		return
	}

	// Журнал сбоев — как можно раньше: ловить ошибки ещё при инициализации графики
	// и загрузке библиотек, а не только после полного запуска.
	cfgBase, _ := os.UserConfigDir()
	cfgDir = filepath.Join(cfgBase, "SvetUzhgorod")
	os.MkdirAll(cfgDir, 0755)
	crashLogInit()

	quitMsg = call(pRegisterWindowMessage, wptr("SvetUzhgorod.Quit"))
	_, _, e := pCreateMutex.Call(0, 0, wptr("SvetUzhgorod.SingleInstance"))
	if e == syscall.Errno(183) { // уже запущена — новая версия заменяет старую
		replaceRunning()
	}
	gdipStart()
	call(pSetDpiCtx, ^uintptr(3)) // PER_MONITOR_AWARE_V2
	if d := call(pGetDpiForSystem); d > 0 {
		scale = float64(d) / 96
	}
	telemetryStart() // контекст запуска для анализа вылетов

	exePath, _ = os.Executable()
	startOldExeCleanup()
	cleanupVersionedDLLs()
	firstRun := false
	if _, err := os.Stat(filepath.Join(cfgDir, "config.json")); os.IsNotExist(err) {
		firstRun = true
	} else if !loadJSON("config.json", &cfg) {
		// файл есть, но испорчен: не делаем вид, что это первый запуск,
		// а откладываем его в сторону (его можно восстановить вручную)
		os.Rename(filepath.Join(cfgDir, "config.json"), filepath.Join(cfgDir, "config.bad.json"))
		cfg = defaultConfig()
	}
	if cfg.WarnMin <= 0 {
		cfg.WarnMin = 30
	}
	placesInit()
	setLang(cfg.Lang)
	loadCaches()
	loadHistory()
	loadEvents()
	if firstRun {
		setAutostart(true, exePath)
		saveJSON("config.json", cfg)
	} else if autostartEnabled() {
		setAutostart(true, exePath) // программу могли перенести в другую папку
	}

	hInst = call(pGetModuleHandle, 0)
	cb := newCallback(safeWndProc)
	arrow := call(pLoadCursor, 0, 32512)
	for _, c := range []struct {
		name  string
		style uint32
	}{{"SvetMain", 0}, {"SvetPopup", 0}, {"SvetAlert", 0}, {"SvetMini", 0}} {
		wc := WNDCLASSEX{Style: c.style, WndProc: cb, Instance: hInst, Cursor: arrow, ClassName: wstr(c.name)}
		wc.Size = uint32(unsafe.Sizeof(wc))
		call(pRegisterClassEx, uintptr(unsafe.Pointer(&wc)))
	}
	mainHwnd = call(pCreateWindowEx, 0, wptr("SvetMain"), wptr("Свет"), 0, 0, 0, 0, 0, 0, 0, hInst, 0)
	popHwnd = call(pCreateWindowEx, WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_LAYERED, wptr("SvetPopup"), wptr("Свет"), WS_POPUP,
		0, 0, uintptr(S(popupWidth())), uintptr(S(popupHeight())), 0, 0, hInst, 0)
	alertHwnd = call(pCreateWindowEx, WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_NOACTIVATE|WS_EX_LAYERED, wptr("SvetAlert"), wptr("Свет"), WS_POPUP,
		0, 0, uintptr(S(alertW)), uintptr(S(alertH)), 0, 0, hInst, 0)
	miniHwnd = call(pCreateWindowEx, WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_NOACTIVATE|WS_EX_LAYERED, wptr("SvetMini"), wptr("Свет"), WS_POPUP,
		0, 0, uintptr(S(miniW)), uintptr(S(miniH)), 0, 0, hInst, 0)
	initWindows()
	taskbarMsg = call(pRegisterWindowMessage, wptr("TaskbarCreated"))

	trayUpdate(true)
	call(pSetTimer, mainHwnd, 1, 1000, 0)
	startedAt = time.Now()
	if autoStart {
		// запуск вместе с Windows: не мешаем загрузке системы — минуту работаем тише,
		// а график грузим через 8 секунд, когда обычно уже есть сеть
		call(pSetPriorityClass, ^uintptr(0), 0x4000) // BELOW_NORMAL
		time.AfterFunc(time.Minute, func() { call(pSetPriorityClass, ^uintptr(0), 0x20) })
		lastFetch = time.Now().Add(-10*time.Minute + 8*time.Second)
	} else {
		fetch()
	}
	if restarted {
		body := tr("Произошёл сбой, сторож запустил программу заново. Подробности — в crash.log.")
		if safeMode {
			body = tr("Сбой внутри Windows — включён безопасный режим без ускорений. Подробности в crash.log.")
		}
		showAlert(cAmber, icRefresh, tr("Программа перезапущена"), body, 15*time.Second)
	}
	if cfg.Mini {
		miniL.show()
	}
	usageStart() // статистика использования ПК (svetstat.dll)
	modulesStart()
	monitorSync() // виджет «Монітор системи» (Монітор.exe), если включён
	if firstRun || cfg.Pinned {
		showPopup()
	}

	var m MSG
	for call(pGetMessage, uintptr(unsafe.Pointer(&m)), 0, 0, 0) > 0 {
		call(pTranslateMessage, uintptr(unsafe.Pointer(&m)))
		call(pDispatchMessage, uintptr(unsafe.Pointer(&m)))
	}
	monitorStop() // закрыть дочерний виджет вместе с программой
}

func S(v float64) int { return int(math.Round(v * scale)) }

func loadJSON(name string, v any) bool {
	return readJSONFile(filepath.Join(cfgDir, name), v)
}

// defaultConfig — настройки нового пользователя.
func defaultConfig() Config {
	return Config{Warn: true, WarnMin: 30, Power: true, ChargeRemind: true, Sound: "loud", Quiet: true}
}

// saveJSON пишет надёжно: сначала во временный файл, потом подменяет целиком —
// обрыв записи (выключили ноутбук, сбой) не оставит обрезанный файл.
func saveJSON(name string, v any) {
	writeJSONFile(filepath.Join(cfgDir, name), v)
}

// ---------- загрузка ----------

// ---------- главный цикл (раз в секунду) ----------

func tick() {
	now := time.Now()
	mu.Lock()
	// смена суток: «завтра» становится «сегодня»
	if d := dayKey(now); d != lastDay {
		if lastDay != "" {
			recordHistory(now.Add(-time.Minute)) // итог прошедших суток
		}
		for _, s := range scheds {
			if lastDay != "" && s != nil && s.Tomorrow != nil && s.Tomorrow.Date == d {
				s.Today, s.Tomorrow = s.Tomorrow, nil
			}
		}
		if lastDay != "" {
			defer fetch()
		}
		for k := range fired { // забываем показанные предупреждения о прошедших отключениях
			if i := strings.LastIndexByte(k, '|'); i >= 0 {
				if t, err := time.Parse(time.RFC3339, k[i+1:]); err != nil || now.Sub(t) > 24*time.Hour {
					delete(fired, k)
				}
			}
		}
		lastDay = d
	}
	since := now.Sub(lastFetch)
	retry := 2 * time.Minute
	if now.Sub(startedAt) < 3*time.Minute {
		retry = 15 * time.Second // только запустились — сеть могла ещё не подняться
	}
	needFetch := since > 10*time.Minute || (lastErr != "" && since > retry)
	mu.Unlock()
	if needFetch {
		fetch()
	}

	checkWarn(now)
	checkPower(now)
	trayUpdate(false)
	if popL.shown {
		popL.relayout()
	}
	if alertShown() && !alertUntil.IsZero() && now.After(alertUntil) {
		if alertAsk {
			askAnswer(false) // на вопрос не ответили — считаем «нет»
		} else {
			dismissAlert()
		}
	}
}

func checkWarn(now time.Time) {
	mu.Lock()
	on, mins, multi := cfg.Warn, cfg.WarnMin, len(cfg.Places) > 1
	syncPlace()
	places := append([]Place(nil), cfg.Places...)
	ss := map[string]*Sched{}
	for k, v := range scheds {
		ss[k] = v
	}
	mu.Unlock()
	if !on {
		return
	}
	for _, p := range places { // предупреждаем по всем адресам
		q, city := p.Queue, cityID(p.City)
		if q == "" {
			continue
		}
		where := cityLabel(city)
		if multi {
			where = tr(p.Name) + " · " + where
		}
		for _, b := range timeline(ss[city], q, now) {
			d := b.Start.Sub(now)
			key := city + "|" + q + "|" + b.Start.Format(time.RFC3339)
			if d > 0 && d <= time.Duration(mins)*time.Minute && !fired[key] {
				fired[key] = true
				showAlert(cAmber, icWarning, trf("Через %s отключат свет", durText(d)),
					trf("%s, очередь %s: без света %s – %s по графику. Зарядите устройства.", where, q, hmT(b.Start, now), hmT(b.End, now))+batteryNote(), 0)
			}
		}
	}
}

// ---------- тексты ----------

func hmT(t, now time.Time) string {
	s := t.Format("15:04")
	if dayKey(t) != dayKey(now) {
		if t.Hour() == 0 && t.Minute() == 0 && dayKey(t.Add(-time.Minute)) != dayKey(now) {
			return tr("завтра 24:00") // полночь после завтрашнего дня
		}
		if t.Hour() == 0 && t.Minute() == 0 {
			return "24:00" // сегодняшняя полночь
		}
		return tr("завтра ") + s
	}
	return s
}

func durText(d time.Duration) string {
	m := int(math.Ceil(d.Minutes()))
	if m < 1 {
		return tr("меньше минуты")
	}
	if m < 60 {
		return trf("%d мин", m)
	}
	if m%60 == 0 {
		return trf("%d ч", m/60)
	}
	return trf("%d ч %d мин", m/60, m%60)
}

// ---------- трей ----------

func trayUpdate(force bool) {
	now := time.Now()
	key := statusInfo(now).key
	tip := tipText(now)
	if !force && key == trayKey && tip == trayTip {
		return
	}
	var nid NOTIFYICONDATA
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd, nid.ID = mainHwnd, 1
	nid.Flags = NIF_MESSAGE | NIF_ICON | NIF_TIP
	nid.CallbackMessage = WM_TRAY
	if trayKey == "" {
		fxFrom, fxTo = key, key
	} else if key != fxTo {
		fxFrom, fxTo, fxT0 = fxTo, key, now // плавный переход цвета со вспышкой
		startAnim()
		if popL != nil && popL.shown {
			triggerStrike()
		}
	}
	if key == "amber" || key == "red" {
		startAnim() // «дыхание» значка
	}
	h, owned := trayIconNow(now)
	nid.Icon = h
	u, _ := utf16FromString(tip)
	copy(nid.Tip[:127], u)
	op := uintptr(NIM_MODIFY)
	if force {
		op = NIM_ADD
	}
	if call(pShellNotifyIcon, op, uintptr(unsafe.Pointer(&nid))) == 0 && op == NIM_ADD {
		call(pShellNotifyIcon, NIM_MODIFY, uintptr(unsafe.Pointer(&nid)))
	}
	trayShownIcon(h, owned)
	trayKey, trayTip = key, tip
}

// ---------- анимация значка: плавная смена цвета и «дыхание» ----------

const fxDur = 700 * time.Millisecond

var (
	fxFrom, fxTo = "gray", "gray"
	fxT0         time.Time
	trayCur      uintptr
	trayCurOwned bool
	trayFrame    time.Time
	trayStatic   = true
	fxIcons      = map[string]uintptr{}
)

func fxP() float64 {
	if !snapNow.IsZero() {
		return 1
	}
	return ease(math.Min(1, float64(time.Since(fxT0))/float64(fxDur)))
}

// fxMix — цвет статуса в теме f с учётом идущего перехода.
func fxMix(f func(string) col) col { return mix(f(fxFrom), f(fxTo), fxP()) }

// fxGlow — сила свечения: «дышит», когда скоро отключение или света нет.
func fxGlow() float64 {
	switch fxTo {
	case "amber":
		return pulse(1.6)
	case "red":
		return 0.3 + 0.7*pulse(3.2)
	}
	return 0
}

func trayCol(k string) col {
	if c, ok := stateColor[k]; ok {
		return col(c)
	}
	return col(stateColor["gray"])
}

// trayIconNow — кадр значка на сейчас; owned — кадр перехода, его надо уничтожить после замены.
func trayIconNow(now time.Time) (uintptr, bool) {
	size := int(call(pGetSystemMetrics, 49))
	if size <= 0 {
		size = 16
	}
	g := fxGlow()
	if now.Sub(fxT0) < fxDur {
		// смена статуса — «разряд»: значок вспыхивает белым и остывает в новый цвет
		fl := 0.0
		if motionOn {
			fl = math.Sin(math.Pi * float64(now.Sub(fxT0)) / float64(fxDur))
		}
		return hiconFrom(boltart.TrayFX(size, uint32(fxMix(trayCol)), math.Min(1, g*0.9+0.8*fl), math.Min(1, g*0.4+0.75*fl))), true
	}
	lvl := int(math.Round(g * 12))
	k := fmt.Sprintf("%s/%d/%d", fxTo, lvl, size)
	if h, ok := fxIcons[k]; ok {
		return h, false
	}
	gg := float64(lvl) / 12
	h := hiconFrom(boltart.TrayFX(size, uint32(trayCol(fxTo)), gg*0.9, gg*0.4))
	fxIcons[k] = h
	return h, false
}

func trayShownIcon(h uintptr, owned bool) {
	if trayCurOwned && trayCur != 0 && trayCur != h {
		call(pDestroyIcon, trayCur)
	}
	trayCur, trayCurOwned = h, owned
}

func traySetIcon(now time.Time) {
	var nid NOTIFYICONDATA
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd, nid.ID = mainHwnd, 1
	nid.Flags = NIF_ICON
	h, owned := trayIconNow(now)
	nid.Icon = h
	call(pShellNotifyIcon, NIM_MODIFY, uintptr(unsafe.Pointer(&nid)))
	trayShownIcon(h, owned)
}

// trayAnimTick — кадр анимации значка; true — анимация продолжается.
func trayAnimTick(now time.Time) bool {
	crossing := now.Sub(fxT0) < fxDur
	pulsing := fxTo == "amber" || fxTo == "red"
	if !crossing && !pulsing {
		if !trayStatic {
			traySetIcon(now)
			trayStatic = true
		}
		return false
	}
	trayStatic = false
	every := 80 * time.Millisecond
	if crossing {
		every = 16 * time.Millisecond
	}
	if now.Sub(trayFrame) >= every {
		traySetIcon(now)
		trayFrame = now
	}
	return true
}

func trayRemove() {
	var nid NOTIFYICONDATA
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd, nid.ID = mainHwnd, 1
	call(pShellNotifyIcon, NIM_DELETE, uintptr(unsafe.Pointer(&nid)))
}

func trayMenu() {
	m := call(pCreatePopupMenu)
	call(pAppendMenu, m, 0, 1, wptr(tr("Открыть")))
	call(pAppendMenu, m, 0, 5, wptr(tr("Монитор компьютера")))
	call(pAppendMenu, m, 0, 2, wptr(tr("Обновить график")))
	mf := uintptr(0)
	if miniOn() {
		mf = 0x8 // MF_CHECKED
	}
	call(pAppendMenu, m, mf, 4, wptr(tr("Мини-виджет")))
	call(pAppendMenu, m, 0x800, 0, 0) // разделитель
	call(pAppendMenu, m, 0, 3, wptr(tr("Выход")))
	var pt POINT
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWindow, mainHwnd)
	cmd := call(pTrackPopupMenu, m, 0x100|0x2, uintptr(pt.X), uintptr(pt.Y), 0, mainHwnd, 0)
	call(pPostMessage, mainHwnd, 0, 0, 0)
	call(pDestroyMenu, m)
	trayCommand(cmd)
}

func trayCommand(cmd uintptr) {
	switch cmd {
	case 1:
		showPopup()
	case 2:
		fetch()
	case 3:
		quit()
	case 4:
		setMini(!miniOn())
	case 5:
		openWatch()
	}
}

func quit() {
	if crashFile != nil { // одна строка: кто и когда закрыл программу
		fmt.Fprintf(crashFile, "%s %s выход из программы (%s)\n", time.Now().Format(time.RFC3339), appVer, lastClick)
	}
	trayRemove()
	usageStop() // сохранить статистику ПК
	call(pPostQuitMessage, 0)
}

// ---------- окна ----------

func workArea() RECT {
	var r RECT
	call(pSystemParametersInfo, 0x30, 0, uintptr(unsafe.Pointer(&r)), 0) // SPI_GETWORKAREA
	return r
}

func initWindows() {
	newMini()
	popL = &lwin{
		hwnd: popHwnd, activate: true, draw: drawPopup,
		size: func() (float64, float64) { return popupWidth(), popupHeight() },
		place: func(w, h int) (int, int) {
			mu.Lock()
			pin, px, py := cfg.Pinned && cfg.PinPos, cfg.PinX, cfg.PinY
			mu.Unlock()
			if pin { // закреплённое окно стоит там, куда его перетащили
				return clampToScreen(px, py, w, h)
			}
			if x, y, ok := anchorFromMini(w, h); ok { // растём из виджета, не отрываясь от его края
				return x, y
			}
			wa := workArea()
			return int(wa.Right) - w - S(12), max(int(wa.Bottom)-h-S(12), int(wa.Top)+S(4)) // верх не уходит за край экрана
		},
		radius: func() float64 { return 24 },
		noise:  func() bool { return true },
	}
	alertL = &lwin{
		hwnd: alertHwnd, draw: drawAlert,
		size: func() (float64, float64) { return alertW, alertH },
		place: func(w, h int) (int, int) {
			if popL.shown { // окно открыто — уведомление над ним, не перекрывая
				wa := workArea()
				x := popL.x + popL.w - w
				return clampToScreen(x, max(popL.y-h-S(10), int(wa.Top)+S(4)), w, h)
			}
			if x, y, ok := placeFromMini(w, h); ok { // уведомление появляется от виджета
				return x, y
			}
			wa := workArea()
			return int(wa.Right) - w - S(12), max(int(wa.Bottom)-h-S(12), int(wa.Top)+S(4))
		},
		radius: func() float64 { return 22 },
		noise:  func() bool { return true },
	}
}

func showPopup() {
	hover = ""
	if view != "alert" {
		tab, tabOld, view, dropOpen = 0, 0, "main", false
		placesOpen, rmArm = false, -1 // меню адресов всегда закрыто при открытии
	} else {
		dropOpen = false
		placesOpen, rmArm = false, -1
	}
	refreshMotion()
	popL.show()
	if view != "alert" {
		triggerStrike() // окошко «зажигается» разрядом
	}
	call(pSetForegroundWindow, popHwnd)
}

func hidePopup() {
	if popL != nil && popL.shown {
		popL.hide()
		lastHide = time.Now()
	}
}

// showAlert разворачивает само окно виджета в уведомление (тот же якорь, что у меню).
// Если меню уже открыто — оно плавно меняет высоту и после закрытия вернётся назад.
func showAlert(color col, glyph iconID, title, body string, autoHide time.Duration) {
	alertColor, alertGlyph, alertTitle, alertBody = color, glyph, title, body
	alertUntil = time.Time{}
	if autoHide > 0 {
		alertUntil = time.Now().Add(autoHide)
	}
	alertAsk = false
	alertBadge = ""
	alertActs = nil
	refreshMotion()
	if motionOn {
		alertZapT0 = time.Now()
	}
	playSound()
	if popL == nil {
		view = "alert"
		return
	}
	if popL.shown && view != "alert" {
		alertBack = view
	}
	if !popL.shown {
		alertBack = ""
	}
	view = "alert"
	dropOpen, placesOpen = false, false
	if !popL.shown && canMorph() {
		openFromMini()
		return
	}
	if !popL.shown {
		showPopup()
		return
	}
	popL.relayout()
}

func wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch {
	case hwnd == mainHwnd:
		switch msg {
		case WM_FRAME:
			onFrame()
			return 0
		case WM_TIMER:
			if wp == animTimer { // только в безопасном режиме
				animTick()
				return 0
			}
			tick()
			updTick(time.Now())
			return 0
		case WM_DATA:
			trayUpdate(false)
			if popL.shown {
				popL.relayout()
			}
			if miniL != nil && miniL.vis {
				miniL.render()
			}
			mu.Lock()
			noTom, title, body, tom := cfg.NoTomorrow, pendTitle, pendBody, tomorrowText(tomCity)
			mu.Unlock()
			switch {
			case wp&dataChanged != 0: // важнее всего — облэнерго поменяло график
				showAlert(cAccent, icCalendar, title, body, 30*time.Minute)
			case wp&dataTomorrow != 0 && !noTom:
				showAlert(cAccent, icCalendar, tr("Опубликован график на завтра"), tom, 10*time.Minute)
			}
			return 0
		case WM_TRAY:
			switch lp & 0xFFFF {
			case WM_LBUTTONUP:
				if popL.shown {
					hidePopup()
				} else if time.Since(lastHide) > 400*time.Millisecond {
					showPopup()
				}
			case WM_RBUTTONUP:
				trayMenu()
			}
			return 0
		case WM_POWERBROADCAST:
			switch wp {
			case 4: // PBT_APMSUSPEND — уходим в сон: всё сохранить
				mu.Lock()
				saveCaches()
				saveEvents()
				mu.Unlock()
				usageFlush()
			case 7, 0x12: // проснулись (PBT_APMRESUMESUSPEND, PBT_APMRESUMEAUTOMATIC)
				onResume()
			}
			checkPower(time.Now())
			return 1
		}
		if msg == quitMsg && quitMsg != 0 { // запускается новая версия
			quit()
			return 0
		}
		if msg == taskbarMsg && taskbarMsg != 0 { // проводник перезапустился
			trayUpdate(true)
			return 0
		}
	case hwnd == popHwnd || hwnd == alertHwnd || hwnd == miniHwnd:
		switch msg {
		case 0x0084: // WM_NCHITTEST — пустая полоса над плашкой не перехватывает клики
			if hwnd == miniHwnd && miniL != nil {
				sy := int(int16(lp >> 16))
				if top := miniL.inkTop(); top > 0 && sy < miniL.y+top {
					return ^uintptr(0) // HTTRANSPARENT
				}
			}
		case WM_ERASEBKGND:
			return 1
		case WM_PAINT:
			var ps PAINTSTRUCT
			call(pBeginPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
			call(pEndPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
			return 0
		case WM_KEYDOWN:
			if hwnd == popHwnd {
				key(wp)
			}
			return 0
		case WM_ACTIVATE:
			if hwnd == popHwnd && wp&0xFFFF == 0 && !isPinned() {
				hidePopup()
			}
			return 0
		case 0x020A: // WM_MOUSEWHEEL — прокрутка настроек, городов и монитора
			if hwnd == popHwnd && view == "watch" {
				watchWheel(-float64(int16(wp>>16)) / 120 * 48)
			}
			if hwnd == popHwnd && view == "settings" {
				scrollSettings(-float64(int16(wp>>16)) / 120 * 66)
			}
			if hwnd == popHwnd && view == "cities" {
				scrollCities(-float64(int16(wp>>16)) / 120 * 48)
			}
			return 0
		case 0x0102: // WM_CHAR — набор в поиске города
			if hwnd == popHwnd && view == "cities" {
				cityType(rune(wp))
				popL.relayout()
			}
			return 0
		case WM_RBUTTONUP:
			if hwnd == miniHwnd {
				trayMenu()
			}
			return 0
		case WM_LBUTTONDOWN:
			switch {
			case hwnd == miniHwnd: // мини-виджет тянется за любое место
				dragBegin(miniL)
			case hwnd == popHwnd && isPinned() && hitAt(hwnd, lp) == "":
				dragBegin(popL)
			}
			return 0
		case WM_MOUSEMOVE:
			if dragging {
				dragMove()
				return 0
			}
			if !tracking {
				t := TRACKMOUSEEVENT{Flags: 2, Track: hwnd}
				t.Size = uint32(unsafe.Sizeof(t))
				call(pTrackMouseEvent, uintptr(unsafe.Pointer(&t)))
				tracking = true
			}
			id := hitAt(hwnd, lp)
			if id == "" && hwnd == popHwnd {
				id = ringHoverID(int32(int16(lp&0xFFFF)), int32(int16((lp>>16)&0xFFFF)))
			}
			if id != hover {
				hover = id
				redraw(hwnd)
			}
			return 0
		case WM_MOUSELEAVE:
			tracking = false
			if hover != "" {
				hover = ""
				redraw(hwnd)
			}
			return 0
		case WM_SETCURSOR:
			c := uintptr(32512)
			if hover != "" && hover != "dropclose" && hover != "dropbody" && !strings.HasPrefix(hover, "rh:") { // рука — только над тем, что нажимается
				c = 32649 // рука
			} else if hwnd == miniHwnd || hwnd == popHwnd && (dragging || isPinned() && view == "main" && !dropOpen && !placesOpen) {
				c = 32646 // «перемещение»: закреплённое окно можно тянуть
			}
			call(pSetCursor, call(pLoadCursor, 0, c))
			return 1
		case WM_LBUTTONUP:
			if dragEnd() {
				return 0
			}
			if hwnd == miniHwnd { // клик по мини-виджету — открыть или закрыть окошко
				if hitAt(hwnd, lp) == "watch" {
					openWatch()
					return 0
				}
				if popL.shown {
					hidePopup()
				} else if time.Since(lastHide) > 400*time.Millisecond {
					openFromMini() // виджет плавно вырастает в окошко
				}
				return 0
			}
			click(hwnd, hitAt(hwnd, lp))
			return 0
		case WM_CLOSE:
			if hwnd == popHwnd || view == "alert" {
				if view == "alert" {
					dismissAlert()
				} else {
					hidePopup()
				}
			} else {
				alertL.hide()
			}
			return 0
		}
	}
	return call(pDefWindowProc, hwnd, msg, wp, lp)
}

func hitAt(hwnd, lp uintptr) string {
	x, y := int32(int16(lp&0xFFFF)), int32(int16((lp>>16)&0xFFFF))
	hs := popHits
	switch hwnd {
	case alertHwnd:
		hs = alertHits
	case miniHwnd:
		hs = miniHits
	}
	for _, h := range hs {
		if x >= h.r.Left && x < h.r.Right && y >= h.r.Top && y < h.r.Bottom {
			return h.id
		}
	}
	return ""
}

// ---------- значки ----------

// stateColor — цвета значка в трее по статусу.
var stateColor = map[string]uint32{"green": 0x22C55E, "red": 0xEF4444, "amber": 0xF59E0B, "gray": 0x9CA3AF}

// hiconFrom делает HICON из картинки с альфа-каналом.
func hiconFrom(img *image.NRGBA) uintptr {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	bmi := BITMAPINFOHEADER{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits *byte
	hbm := call(pCreateDIBSection, 0, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == nil {
		if hbm != 0 {
			call(pDeleteObject, hbm)
		}
		return 0
	}
	dst := unsafe.Slice(bits, w*h*4)
	for i := 0; i < w*h; i++ {
		dst[i*4+0] = img.Pix[i*4+2]
		dst[i*4+1] = img.Pix[i*4+1]
		dst[i*4+2] = img.Pix[i*4+0]
		dst[i*4+3] = img.Pix[i*4+3]
	}
	mask := call(pCreateBitmap, uintptr(w), uintptr(h), 1, 1, 0)
	ii := ICONINFO{FIcon: 1, HbmMask: mask, HbmColor: hbm}
	hi := call(pCreateIconIndirect, uintptr(unsafe.Pointer(&ii)))
	call(pDeleteObject, hbm)
	call(pDeleteObject, mask)
	return hi
}

// ---------- замена запущенной копии ----------

var (
	pFindWindow                = user32.NewProc("FindWindowW")
	pGetWindowThreadProcessId  = user32.NewProc("GetWindowThreadProcessId")
	pEnumWindows               = user32.NewProc("EnumWindows")
	pIsHungAppWindow           = user32.NewProc("IsHungAppWindow")
	pOpenProcess               = kernel32.NewProc("OpenProcess")
	pTerminateProcess          = kernel32.NewProc("TerminateProcess")
	pQueryFullProcessImageName = kernel32.NewProc("QueryFullProcessImageNameW")
	pCloseHandle               = kernel32.NewProc("CloseHandle")
	quitMsg                    uintptr
)

// replaceRunning: просим уже запущенную копию закрыться (она уберёт свой значок),
// а если это старая версия, которая так не умеет, — завершаем её.
func replaceRunning() {
	old := call(pFindWindow, wptr("SvetMain"), 0)
	if old == 0 {
		return
	}
	var pid uint32
	call(pGetWindowThreadProcessId, old, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == uint32(os.Getpid()) || !sameExe(pid) {
		return // чужое окно с тем же именем класса — не трогаем
	}
	call(pPostMessage, old, quitMsg, 0, 0)
	for i := 0; i < 25; i++ {
		time.Sleep(100 * time.Millisecond)
		if call(pFindWindow, wptr("SvetMain"), 0) == 0 {
			return
		}
	}
	if hp := call(pOpenProcess, 0x0001 /*PROCESS_TERMINATE*/, 0, uintptr(pid)); hp != 0 {
		call(pTerminateProcess, hp, 0)
		call(pCloseHandle, hp)
	}
	for i := 0; i < 20 && call(pFindWindow, wptr("SvetMain"), 0) != 0; i++ {
		time.Sleep(100 * time.Millisecond)
	}
}

// tipText — подсказка при наведении на значок: сначала главное — сколько осталось.
// tipText — подсказка значка: выбранный адрес и коротко остальные (до 127 знаков).
func tipText(now time.Time) string {
	t := tipMain(now)
	mu.Lock()
	places, act := append([]Place(nil), cfg.Places...), cfg.Active
	mu.Unlock()
	for i, p := range places {
		if i == act {
			continue
		}
		st, _ := placeStatus(p, now)
		if l := "\n" + tr(p.Name) + ": " + st; len([]rune(t+l)) <= 127 {
			t += l
		}
	}
	return t
}

func tipMain(now time.Time) string {
	mu.Lock()
	q, s, errS := cfg.Queue, sched, lastErr
	mu.Unlock()
	switch {
	case q == "":
		return tr("Выберите очередь — нажмите на значок")
	case s == nil && errS != "":
		return tr("Нет данных графика\n") + errS
	case s == nil:
		return tr("Загружаю график…")
	}
	tail := "\n" + cityName() + tr(" · очередь ") + q
	if multiPlaces() {
		tail = "\n" + placeName() + " · " + cityName() + " · " + q
	}
	if in := statusInfo(now); in.skip || in.off && in.until.IsZero() { // по ноутбуку, а не по графику
		return in.label + "\n" + in.caption + tail
	}
	st := statusAt(s, q, now)
	switch {
	case !st.Known:
		return tr("Графика на сегодня нет") + tail
	case st.Off:
		return trf("Света нет · включат через %s (%s)%s", durText(st.Until.Sub(now)), atT(st.Until, now), tail)
	case st.HasUntil:
		return trf("Отключение через %s (%s)%s", durText(st.Until.Sub(now)), atT(st.Until, now), tail)
	}
	return tr("Свет есть · отключений больше нет") + tail
}

// sameExe — процесс pid — это наша программа (по имени файла, см. ниже).
func sameExe(pid uint32) bool {
	hp := call(pOpenProcess, 0x1000 /*PROCESS_QUERY_LIMITED_INFORMATION*/, 0, uintptr(pid))
	if hp == 0 {
		return false
	}
	defer call(pCloseHandle, hp)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if call(pQueryFullProcessImageName, hp, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))) == 0 {
		return false
	}
	me, err := os.Executable()
	if err != nil {
		return false
	}
	other := strings.ToLower(filepath.Base(utf16ToString(buf[:n])))
	if strings.EqualFold(other, filepath.Base(me)) {
		return true
	}
	// наши имена: «Свет.exe», «Свет (1).exe» после скачивания, прежнее «SvetUzhgorod.exe»
	// и «Свет.exe~», когда файл подменили новой версией прямо во время работы
	return strings.HasPrefix(other, "свет") || strings.HasPrefix(other, "svet")
}
