package main

// «Світло · Віджет» — лёгкая версия Свет на рабочем столе.
// Софт-рендер GDI+ (без GPU — как решили, стабильнее на гибридной графике).
// Данные берём из слоя Свет. Перерисовка раз в 0.5 с (часы/анимация),
// загрузка расписания — раз в 5 минут в фоне. Правый клик — настройки.

import (
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const className = "SvetWidgetWnd"

var (
	dragging       bool
	dragDX, dragDY int
	lastFetch      time.Time
	lastUpd        time.Time
	lastAlert      time.Time
	lastNotify     time.Time
	lastCursorTick time.Time
	fetching       bool
	fetchOK        bool
	fetchFails     int
	paintSig       uint64
)

// startupBackground — операции, которые не должны задерживать показ окна
// (запускаются в отдельной горутине сразу после создания окна).
func startupBackground() {
	defer func() { _ = recover() }()
	os.Remove(selfExe() + ".old") // хвост прошлого обновления
	machineID()                   // создать/восстановить локальную метку ПК
	if autostartEnabled() {       // поправить путь автозапуска, если exe перенесли
		autostartSet(true, selfExe())
	}
}

func main() {
	runtime.LockOSThread()
	setupDPI()

	if len(os.Args) > 1 && os.Args[1] == "--version" {
		os.Stdout.WriteString(wgtVer + "\n")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--snapshot" {
		dir := "snap"
		if len(os.Args) > 2 {
			dir = os.Args[2]
		}
		gdipStart()
		runSnapshot(dir)
		return
	}
	relaunch := len(os.Args) > 1 && os.Args[1] == "--relaunch"
	if !claimInstance(relaunch) {
		return
	}

	gdipStart()
	loadConfig()

	resizeDims()
	screenW := int(call(pGetSystemMetrics, SM_CXSCREEN))
	if cfg.X >= 0 && cfg.Y >= 0 {
		winX, winY = cfg.X, cfg.Y
	} else {
		winX, winY = screenW-winW-S(18), S(22)
	}
	winX, winY = clampPos(winX, winY)
	if cfg.X >= 0 && cfg.Y >= 0 && (cfg.X != winX || cfg.Y != winY) {
		cfg.X, cfg.Y = winX, winY
		saveConfig()
	}

	hinst := call(pGetModuleHandle, 0)
	refreshBoltCursor()
	cursor := currentBoltCursor()
	if cursor == 0 {
		cursor = call(pLoadCursor, 0, 32512)
	}
	wc := WNDCLASSEX{
		Size:      uint32(unsafe.Sizeof(WNDCLASSEX{})),
		WndProc:   syscall.NewCallback(wndProc),
		Instance:  hinst,
		Cursor:    cursor,
		ClassName: utf16(className),
	}
	call(pRegisterClassEx, uintptr(unsafe.Pointer(&wc)))

	winHwnd = call(pCreateWindowEx,
		WS_EX_LAYERED|WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_NOACTIVATE,
		wptr(className), wptr("Світло · Віджет"), WS_POPUP,
		uintptr(winX), uintptr(winY), 10, 10, 0, 0, hinst, 0)
	if winHwnd == 0 {
		return
	}

	createToast(hinst)
	renderWindow()
	call(pShowWindow, winHwnd, SW_SHOWNOACTIVATE)
	call(pSetWindowPos, winHwnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOSIZE|SWP_NOMOVE|SWP_NOACTIVATE|SWP_SHOWWINDOW)
	initFrameRate()                // цель — частота монитора (максимум на мощных)
	call(pTimeBeginPeriod, 1)      // точный таймер для плавных 60+ к/с
	defer call(pTimeEndPeriod, 1)

	lastUpd = time.Now()
	lastAlert = lastUpd
	lastFetch = lastUpd
	// Тяжёлые/сетевые операции — в фоне, чтобы окно появлялось мгновенно
	// даже на слабых ПК (ничего из этого не задерживает запуск).
	go refresh()
	go pollAlerts()
	go checkUpdate(false)
	go startupBackground()

	// Покадровый цикл: сами задаём темп (WinAPI-таймер не умеет <15 мс).
	// Между кадрами спим в MsgWaitForMultipleObjects — просыпаемся по сообщению
	// или к следующему кадру, поэтому нет холостой загрузки CPU.
	var msg MSG
	for {
		for call(pPeekMessage, uintptr(unsafe.Pointer(&msg)), 0, 0, 0, PM_REMOVE) != 0 {
			if msg.Message == WM_QUIT {
				return
			}
			call(pTranslateMessage, uintptr(unsafe.Pointer(&msg)))
			call(pDispatchMessage, uintptr(unsafe.Pointer(&msg)))
		}
		now := time.Now()
		housekeep(now)
		if dragging || frameChanged(now) {
			t0 := time.Now()
			renderWindow()
			noteFrameCost(time.Since(t0))
		}
		waitMs := frameInterval().Milliseconds() - time.Since(now).Milliseconds()
		if waitMs < 1 {
			waitMs = 1
		}
		if waitMs > 100 {
			waitMs = 100
		}
		call(pMsgWaitForMult, 0, 0, 0, uintptr(waitMs), QS_ALLINPUT)
	}
}

// ---------- частота кадров ----------

var (
	frameTargetMs float64 // базовый интервал по частоте монитора
	renderEMA     float64 // скользящее среднее времени кадра, мс
)

// initFrameRate: целимся в частоту монитора (максимум на мощных ПК),
// но не ниже 60 и не выше 144 к/с.
func initFrameRate() {
	hz := displayHz()
	if hz < 60 {
		hz = 60
	}
	if hz > 144 {
		hz = 144
	}
	frameTargetMs = 1000.0 / float64(hz)
}

func displayHz() int {
	hdc := call(pGetDC, 0)
	if hdc == 0 {
		return 60
	}
	hz := int(call(pGetDeviceCaps, hdc, VREFRESH))
	call(pReleaseDC, 0, hdc)
	if hz < 60 { // 0/1 = «аппаратный по умолчанию»
		return 60
	}
	return hz
}

func noteFrameCost(d time.Duration) {
	ms := float64(d.Microseconds()) / 1000.0
	if renderEMA == 0 {
		renderEMA = ms
	} else {
		renderEMA = renderEMA*0.9 + ms*0.1
	}
}

// frameInterval: на мощных ПК = частота монитора; на слабых автоматически
// разрежаем (не планируем кадр чаще, чем реально успеваем его нарисовать),
// чтобы не грузить систему. Нижняя граница темпа — ~20 к/с.
func frameInterval() time.Duration {
	ms := frameTargetMs
	if renderEMA*1.3 > ms {
		ms = renderEMA * 1.3
	}
	if ms > 50 {
		ms = 50
	}
	return time.Duration(ms * float64(time.Millisecond))
}

func housekeep(now time.Time) {
	if now.Sub(lastCursorTick) >= 30*time.Millisecond {
		lastCursorTick = now
		tickBoltCursor()
	}
	if now.Sub(lastNotify) >= time.Second {
		lastNotify = now
		checkNotify(now)
	}
	if !toastUntil.IsZero() && now.After(toastUntil) {
		hideToast()
	}
	if takeAlertToast() {
		showAlertToast()
	}
	if time.Since(lastAlert) > 45*time.Second {
		lastAlert = time.Now()
		go pollAlerts()
	}
	if fetchDue() {
		go refresh() // проверка графиков каждые 30 минут
	}
	if time.Since(lastUpd) > time.Hour { // тихая проверка обновлений раз в час
		lastUpd = time.Now()
		go checkUpdate(false)
	}
}

func resizeDims() {
	w, h := layoutSize(cfg.Layout)
	winW, winH = S(w), S(h)
}

func resizeWindow() {
	resizeDims()
	winX, winY = clampPos(winX, winY) // новый размер не должен уйти за край
	cfg.X, cfg.Y = winX, winY
	saveConfig()
	renderWindow()
}

type monitorInfo struct {
	Size          uint32
	Monitor, Work RECT
	Flags         uint32
}

func workArea() RECT {
	var r RECT
	call(pSysParamInfo, 0x30, 0, uintptr(unsafe.Pointer(&r)), 0) // SPI_GETWORKAREA
	return r
}

// workAreaAt — рабочая область монитора без панели задач.
func workAreaAt(x, y int) RECT {
	pt := uint64(uint32(int32(x))) | uint64(uint32(int32(y)))<<32
	m := call(pMonitorFromPoint, uintptr(pt), 2) // MONITOR_DEFAULTTONEAREST
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if m == 0 || call(pGetMonitorInfo, m, uintptr(unsafe.Pointer(&mi))) == 0 {
		return workArea()
	}
	return mi.Work
}

// clampPos держит окно в рабочей области: на панель задач не заезжает
// ни при запуске, ни при перетаскивании, ни при смене размера.
func clampPos(x, y int) (int, int) {
	wa := workAreaAt(x+winW/2, y+winH/2)
	if wa.Right <= wa.Left || wa.Bottom <= wa.Top {
		return x, y
	}
	if x > int(wa.Right)-winW {
		x = int(wa.Right) - winW
	}
	if y > int(wa.Bottom)-winH {
		y = int(wa.Bottom) - winH
	}
	if x < int(wa.Left) {
		x = int(wa.Left)
	}
	if y < int(wa.Top) {
		y = int(wa.Top)
	}
	return x, y
}

func refresh() {
	mu.Lock()
	if fetching {
		mu.Unlock()
		return
	}
	fetching = true
	city := cfg.City
	mu.Unlock()
	s, err := fetchSched(city, time.Now())
	mu.Lock()
	ok := err == nil && s != nil
	if ok {
		sched = s
		if s.City == "kyiv" || s.City == "dnipro" {
			scheds[s.City] = s
		}
	}
	fetching = false
	fetchOK = ok
	if ok {
		fetchFails = 0
	} else {
		fetchFails++
	}
	lastFetch = time.Now()
	mu.Unlock()
}

func fetchDue() bool {
	mu.Lock()
	defer mu.Unlock()
	if fetching || lastFetch.IsZero() {
		return false
	}
	return time.Since(lastFetch) > fetchWaitLocked()
}

// fetchWaitLocked — пауза до следующей попытки. При успехе — 30 минут.
// При неудачах пауза растёт (2,4,8,16,30 мин) и упирается в 30 — чтобы при
// недоступном источнике не долбить сеть и не грузить систему.
func fetchWaitLocked() time.Duration {
	if fetchOK {
		return 30 * time.Minute
	}
	d := time.Duration(1<<min(fetchFails, 5)) * time.Minute
	if d > 30*time.Minute {
		d = 30 * time.Minute
	}
	return d
}

func cursorPos() (int, int) {
	var p POINT
	call(pGetCursorPos, uintptr(unsafe.Pointer(&p)))
	return int(p.X), int(p.Y)
}

func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_LBUTTONDN:
		cx, cy := cursorPos()
		dragging, dragDX, dragDY = true, cx-winX, cy-winY
		call(pSetCapture, hwnd)
		return 0
	case WM_MOUSEMOVE:
		if dragging {
			cx, cy := cursorPos()
			winX, winY = clampPos(cx-dragDX, cy-dragDY)
			renderWindow()
		}
		return 0
	case WM_LBUTTONUP:
		if dragging {
			dragging = false
			call(pReleaseCapture)
			cfg.X, cfg.Y = winX, winY
			saveConfig()
		}
		return 0
	case WM_RBUTTONUP:
		showMenu(hwnd)
		return 0
	case WM_COMMAND:
		onCommand(int(wParam & 0xffff))
		return 0
	case WM_SETCURSOR:
		applyBoltCursor()
		return 1
	case WM_DESTROY, WM_CLOSE:
		freeBoltCursor()
		if instMutex != 0 {
			call(pCloseHandle, instMutex)
			instMutex = 0
		}
		call(pPostQuitMessage, 0)
		return 0
	}
	return call(pDefWindowProc, hwnd, uintptr(msg), wParam, lParam)
}
