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
	fetching       bool
)

func main() {
	runtime.LockOSThread()
	setupDPI()

	if len(os.Args) > 1 && os.Args[1] == "--version" {
		os.Stdout.WriteString(wgtVer + "\n")
		return
	}
	relaunch := len(os.Args) > 1 && os.Args[1] == "--relaunch"

	call(pCreateMutex, 0, 0, wptr("SvetWidget.SingleInstance"))
	if call(pGetLastError) == 183 { // ERROR_ALREADY_EXISTS
		if !relaunch {
			return
		}
		ok := false // самообновление: ждём, пока старая копия выйдет
		for i := 0; i < 50; i++ {
			time.Sleep(100 * time.Millisecond)
			call(pCreateMutex, 0, 0, wptr("SvetWidget.SingleInstance"))
			if call(pGetLastError) != 183 {
				ok = true
				break
			}
		}
		if !ok {
			return
		}
	}

	gdipStart()
	loadConfig()
	os.Remove(selfExe() + ".old") // хвост прошлого обновления
	if autostartEnabled() {       // обновить путь, если exe перенесли
		autostartSet(true, selfExe())
	}

	resizeDims()
	screenW := int(call(pGetSystemMetrics, SM_CXSCREEN))
	if cfg.X >= 0 && cfg.Y >= 0 {
		winX, winY = cfg.X, cfg.Y
	} else {
		winX, winY = screenW-winW-S(18), S(22)
	}
	winX, winY = clampPos(winX, winY)

	hinst := call(pGetModuleHandle, 0)
	cursor := call(pLoadCursor, 0, 32512)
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
	call(pSetTimer, winHwnd, 1, 33, 0) // ~30 fps — плавная анимация

	lastUpd = time.Now()
	go refresh()
	go checkUpdate(false)

	var msg MSG
	for call(pGetMessage, uintptr(unsafe.Pointer(&msg)), 0, 0, 0) != 0 {
		call(pTranslateMessage, uintptr(unsafe.Pointer(&msg)))
		call(pDispatchMessage, uintptr(unsafe.Pointer(&msg)))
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

// clampPos держит окно в пределах экрана.
func clampPos(x, y int) (int, int) {
	sw := int(call(pGetSystemMetrics, SM_CXSCREEN))
	sh := int(call(pGetSystemMetrics, SM_CYSCREEN))
	if x > sw-winW {
		x = sw - winW
	}
	if y > sh-winH {
		y = sh - winH
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return x, y
}

func refresh() {
	if fetching {
		return
	}
	fetching = true
	defer func() { fetching = false; lastFetch = time.Now() }()
	if s, err := fetchSched(cfg.City, time.Now()); err == nil && s != nil {
		sched = s
	}
}

func cursorPos() (int, int) {
	var p POINT
	call(pGetCursorPos, uintptr(unsafe.Pointer(&p)))
	return int(p.X), int(p.Y)
}

func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_TIMER:
		renderWindow()
		now := time.Now()
		checkNotify(now)
		if !toastUntil.IsZero() && now.After(toastUntil) {
			hideToast()
		}
		if time.Since(lastFetch) > 30*time.Minute && !fetching {
			go refresh() // проверка графиков каждые 30 минут
		}
		if time.Since(lastUpd) > 3*time.Hour {
			lastUpd = time.Now()
			go checkUpdate(false)
		}
		return 0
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
		call(pSetCursor, call(pLoadCursor, 0, 32512))
		return 1
	case WM_DESTROY, WM_CLOSE:
		call(pPostQuitMessage, 0)
		return 0
	}
	return call(pDefWindowProc, hwnd, uintptr(msg), wParam, lParam)
}
