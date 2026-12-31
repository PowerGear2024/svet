package main

// «Світло · Віджет» — лёгкая версия Свет на рабочем столе.
// Софт-рендер GDI+ (без GPU — как решили, стабильнее на гибридной графике).
// Данные берём из слоя Свет. Кадры — в такт монитору, график — раз в 30 минут
// в фоне. Правый клик — настройки.

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"sync/atomic"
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
	lastNotify     time.Time
	lastCursorTick time.Time
	fetching       bool
	fetchOK        bool
	fetchNoData    bool // источник ответил, но графика на сегодня нет (не обрыв связи)
	fetchFails     int
	lastFetchDay   string
	autoOn         atomic.Bool // автозагрузка включена (опрос schtasks медленный)
)

// startupBackground — операции, которые не должны задерживать показ окна
// (запускаются в отдельной горутине сразу после создания окна).
func startupBackground() {
	defer func() { _ = recover() }()
	os.Remove(selfExe() + ".old") // хвост прошлого обновления
	machineID()                   // создать/восстановить локальную метку ПК
	if autostartEnabled() {       // поправить путь автозапуска, если exe перенесли
		autoOn.Store(true)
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
	if len(os.Args) > 1 && os.Args[1] == "--selftest" {
		os.Exit(selfTest()) // проверка боеготовности перед заменой exe (см. swapSelf)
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
	if len(os.Args) > 1 && os.Args[1] == "--wsnap" {
		dir := "wsnap"
		if len(os.Args) > 2 {
			dir = os.Args[2]
		}
		gdipStart()
		runWeatherSnap(dir)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--msnap" {
		dir := "msnap"
		if len(os.Args) > 2 {
			dir = os.Args[2]
		}
		setupDPI()
		gdipStart()
		loadConfig()
		uiFace = fontFace(cfg.Font)
		runMorphSnap(dir)
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "--import-alert-keys" {
		msg := "Ключи тревог сохранены и зашифрованы для этой учётной записи Windows."
		if err := importAlertKeys(os.Args[2]); err != nil {
			msg = "Не удалось сохранить ключи: " + err.Error()
		}
		call(pMessageBox, 0, wptr(msg), wptr("Світло · Віджет"), mbTopmost|mbSetForeground)
		return
	}
	relaunch := len(os.Args) > 1 && os.Args[1] == "--relaunch"
	if !claimInstance(relaunch) {
		return
	}

	gdipStart()
	loadConfig()
	uiFace = fontFace(cfg.Font)
	newsAfter = time.Now().Add(4 * time.Second)
	if newsPending {
		saveConfig() // рассказываем один раз, даже если виджет сразу закроют
	}

	resizeDims()
	screenW := int(call(pGetSystemMetrics, SM_CXSCREEN))
	if cfg.hasPos() {
		winX, winY = cfg.X, cfg.Y
	} else {
		winX, winY = screenW-winW-S(18), S(22)
	}
	winX, winY = clampPos(winX, winY)
	if cfg.hasPos() && (cfg.X != winX || cfg.Y != winY) {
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

	renderWindow()
	call(pShowWindow, winHwnd, SW_SHOWNOACTIVATE)
	call(pSetWindowPos, winHwnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOSIZE|SWP_NOMOVE|SWP_NOACTIVATE|SWP_SHOWWINDOW)
	createShadow(hinst)      // парящая тень — отдельное окно позади виджета
	syncShadow(time.Now())
	initFrameRate() // цель — частота монитора (максимум на мощных)

	lastUpd = time.Now()
	lastFetch = lastUpd
	// Тяжёлые/сетевые операции — в фоне, чтобы окно появлялось мгновенно
	// даже на слабых ПК (ничего из этого не задерживает запуск).
	go refresh()
	go checkUpdate(false)
	go startupBackground()
	go searchCopiesOnce()

	// Покадровый цикл: кадр — ожидание обновления экрана — следующий кадр.
	var msg MSG
	for {
		for call(pPeekMessage, uintptr(unsafe.Pointer(&msg)), 0, 0, 0, PM_REMOVE) != 0 {
			if msg.Message == WM_QUIT {
				return
			}
			call(pTranslateMessage, uintptr(unsafe.Pointer(&msg)))
			call(pDispatchMessage, uintptr(unsafe.Pointer(&msg)))
		}
		frameOnce()
	}
}

// frameOnce — одна итерация кадра под recover: паника в housekeep/renderWindow/
// composeFrame (напр. индексация на неожиданном макете или чужих данных) не валит
// процесс — кадр пропускается, виджет живёт дальше.
func frameOnce() {
	defer func() { _ = recover() }()
	start := time.Now()
	housekeep(start)
	if settings.anim {
		animTick() // морфинг открытия/закрытия настроек — в такт монитору, плавно
	}
	t0 := time.Now()
	renderWindow()
	noteFrameCost(time.Since(t0))
	switch {
	case settings.anim:
		waitFrame(start) // морфинг настроек — плавно, в такт монитору
	case widgetHidden || (calmBg && !widgetBusy(start)):
		idleWait() // настройки открыты и статичны, либо спокойный фон в простое — спим
	case widgetBusy(start):
		waitFrame(start) // перетаскивание/курсор/тревога/уведомление — полная частота
	default:
		waitFrameBg(start) // живой фон в простое — не ниже bgTargetFPS
	}
}

// selfTest — проверка боеготовности нового exe (режим --selftest, см. swapSelf):
// поднимает GDI+, конфиг, шрифты и собирает кадр КАЖДОЙ раскладки (compose→
// buildView→drawContent — главный источник возможной паники на макете). 0 — успех;
// паника или сбой → ненулевой код, и swapSelf откажется ставить битый exe. Окна
// и сети не трогаем: это процесс-проба, которому нельзя ложно падать.
func selfTest() (code int) {
	defer func() {
		if r := recover(); r != nil {
			code = 3
		}
	}()
	runtime.LockOSThread()
	setupDPI()
	gdipStart()
	loadConfig()
	uiFace = fontFace(cfg.Font)
	for n := 1; n <= 6; n++ {
		cfg.Layout = n
		resizeDims()
		s := getSurf(winW, winH)
		composeFrame(s, 0)
	}
	return 0
}

// widgetBusy — что-то движется и требует плавной перерисовки: перетаскивание,
// курсор над виджетом (анимация молнии), тревога или всплывающее уведомление.
func widgetBusy(now time.Time) bool {
	if dragging || cursorOverWidget() || alertShow.active(now) {
		return true
	}
	_, until := currentNotice()
	return now.Before(until)
}

// idleWait — сон в простое: поток ждёт ввода (клик, движение мыши, таймер) или
// короткого таймаута (~7 проходов/с хватает, чтобы вовремя сменить минуту).
func idleWait() {
	call(pMsgWaitEx, 0, 0, 150, QS_ALLINPUT, MWMO_INPUTAVAILABLE)
}

// ---------- частота кадров ----------

var (
	screenHz  = 60
	renderEMA float64 // скользящее среднее времени кадра, мс
)

func initFrameRate() { screenHz = displayHz() }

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

// frameStep — через сколько обновлений экрана рисовать кадр. Мощный ПК рисует
// каждое. Если кадр занимает больше четверти времени — реже, но всегда кратно
// частоте экрана (иначе видны рывки) и не ниже 60 к/с.
func frameStep(hz int, costMs float64) int {
	period := 1000 / float64(hz)
	step := int(math.Ceil(costMs / (0.25 * period)))
	return max(1, min(step, hz/60))
}

// bgTargetFPS — нижняя граница частоты ЖИВОГО ФОНА (погода, ореол) в простое.
// По ТЗ фон не опускается ниже 60 к/с: на мониторах 60 Гц идёт полная частота,
// на 120/144/240 — кратно обновлению экрана, но не ниже 60. Экономия CPU — через
// опцию «Спокойный фон» (замирает), а не через общий троттлинг. Частота всегда
// кратна DwmFlush (целое число обновлений экрана) → плавно, без рывков.
const bgTargetFPS = 60

// presentAfter ждёт n обновлений экрана вместе с композитором Windows.
func presentAfter(start time.Time, n int) {
	for i := 0; i < n; i++ {
		if call(pDwmFlush) != 0 {
			break
		}
	}
	// экран погас или композитор недоступен: DwmFlush вернулся сразу —
	// досыпаем сами, чтобы не крутить цикл вхолостую
	want := time.Duration(n) * time.Second / time.Duration(screenHz)
	if left := want - time.Since(start); left > want/2 {
		time.Sleep(left)
	}
}

// waitFrame — полная частота (в такт монитору), для взаимодействия и морфинга.
func waitFrame(start time.Time) { presentAfter(start, frameStep(screenHz, renderEMA)) }

// waitFrameBg — живой фон в простое: не чаще bgTargetFPS. Шаг кратен обновлению
// экрана, поэтому движение остаётся плавным, а кадров (и работы CPU) — в разы меньше.
func waitFrameBg(start time.Time) {
	n := frameStep(screenHz, renderEMA)
	// Шаг — целочисленное деление (округление вниз): частота фона всегда НЕ НИЖЕ
	// bgTargetFPS и кратна обновлению экрана. 60 Гц→30, 120→30, 144→36, 240→30 к/с.
	// Кратность = каждый кадр ложится точно на обновление монитора → без рывков.
	if capN := screenHz / bgTargetFPS; capN > n {
		n = capN
	}
	presentAfter(start, n)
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
	tickAlerts(now)
	if fetchDue() {
		go refresh() // проверка графиков каждые 30 минут
	}
	weatherHousekeep(now) // погода выбранного города (для экрана «нет отключений»)
	if time.Since(lastUpd) > time.Hour { // тихая проверка обновлений раз в час
		lastUpd = time.Now()
		go checkUpdate(false)
	}
}

func savePos() {
	mu.Lock()
	cfg.X, cfg.Y = winX, winY
	mu.Unlock()
	saveConfig()
}

func resizeDims() {
	w, h := layoutSize(cfg.Layout)
	winW, winH = S(w), S(h)
}

func resizeWindow() {
	resizeDims()
	winX, winY = clampPos(winX, winY) // новый размер не должен уйти за край
	savePos()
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
	mu.Unlock()
	for {
		mu.Lock()
		city := cityID(cfg.City)
		mu.Unlock()
		now := time.Now()
		s, err := safeFetch(city, now)
		mu.Lock()
		ok := err == nil && s != nil
		noData := !ok && isNoData(err)
		if ok {
			scheds[city] = s
		}
		if city != cityID(cfg.City) { // город сменили, пока грузили, — грузим новый
			mu.Unlock()
			continue
		}
		fetchOK, fetchNoData = ok, noData
		switch {
		case ok:
			sched, fetchFails = s, 0
		case noData:
			// «графика на сегодня нет» — это не сбой связи: показываем «Нет графика»/
			// погоду, стираем прежнее расписание и не наращиваем backoff.
			sched, fetchFails = nil, 0
		default:
			fetchFails++
		}
		fetching, lastFetch, lastFetchDay = false, time.Now(), dayKey(now)
		mu.Unlock()
		debug.FreeOSMemory() // разбор картинки графика занимает десятки МБ — вернуть сразу
		return
	}
}

// safeFetch — сбой разбора чужих данных не должен ронять виджет.
func safeFetch(city string, now time.Time) (s *Sched, err error) {
	defer func() {
		if r := recover(); r != nil {
			s, err = nil, fmt.Errorf("разбор: %v", r)
		}
	}()
	return fetchSched(city, now)
}

// fetchPending — ответа сети для этого города ещё не было, ни удачного, ни ошибки.
// «Графика нет» (noData) — это уже ответ, не ожидание.
func fetchPending() bool {
	mu.Lock()
	defer mu.Unlock()
	return !fetchOK && !fetchNoData && fetchFails == 0
}

func fetchFailed() bool {
	mu.Lock()
	defer mu.Unlock()
	return fetchFails > 0
}

func fetchDue() bool {
	mu.Lock()
	defer mu.Unlock()
	if fetching || lastFetch.IsZero() {
		return false
	}
	if (fetchOK || fetchNoData) && lastFetchDay != dayKey(time.Now()) {
		return true // наступили новые сутки — перечитать график
	}
	return time.Since(lastFetch) > fetchWaitLocked()
}

// fetchWaitLocked — пауза до следующей попытки. При успехе — 30 минут.
// При неудачах пауза растёт (2,4,8,16,30 мин) и упирается в 30 — чтобы при
// недоступном источнике не долбить сеть и не грузить систему.
func fetchWaitLocked() time.Duration {
	if fetchOK || fetchNoData { // «нет графика» — не сбой, обычная пауза 30 мин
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
	// Паника в оконной процедуре проходит через границу Go→C-коллбэка (NewCallback) —
	// Go это запрещает, итог фатальный. Гасим recover'ом: сообщение считается
	// обработанным (0), виджет живёт.
	defer func() { _ = recover() }()
	switch msg {
	case WM_TIMER: // только пока открыто меню
		housekeep(time.Now())
		renderWindow()
		return 0
	case WM_DISPLAYCHANGE: // отключили монитор или сменили частоту
		initFrameRate()
		winX, winY = clampPos(winX, winY)
		return 0
	case WM_LBUTTONDN:
		cx, cy := cursorPos()
		dragging, dragDX, dragDY = true, cx-winX, cy-winY
		call(pSetCapture, hwnd)
		return 0
	case WM_MOUSEMOVE:
		if dragging {
			cx, cy := cursorPos()
			winX, winY = clampPos(cx-dragDX, cy-dragDY) // нарисует ближайший кадр
		}
		return 0
	case WM_LBUTTONUP:
		if dragging {
			dragging = false
			if cx, cy := cursorPos(); cx-dragDX == cfg.X && cy-dragDY == cfg.Y {
				alertShow.dismiss(time.Now()) // щелчок без перетаскивания закрывает тревогу
			}
			call(pReleaseCapture)
			savePos()
		}
		return 0
	case WM_RBUTTONUP:
		openSettings()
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
