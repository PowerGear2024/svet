package main

// «Світло · Монітор» — компактный живой виджет системы на рабочем столе.
// Лёгкий: софтверная отрисовка GDI+, опрос раз в секунду, без фоновых потоков.
// Перетаскивается мышью, правый клик — «Закрити».

import (
	"runtime"
	"syscall"
	"unsafe"
)

const className = "SvetMonitorWnd"

var (
	dragging       bool
	dragDX, dragDY int
)

func main() {
	runtime.LockOSThread()
	setupDPI()

	// один экземпляр
	call(pCreateMutex, 0, 0, wptr("SvetMonitor.SingleInstance"))
	if call(pGetLastError) == 183 { // ERROR_ALREADY_EXISTS
		return
	}

	gdipStart()
	gpuInit()
	pdhInit()
	readHost()
	setupLayout()

	winW, winH = S(cardW), S(cardH)
	screenW := int(call(pGetSystemMetrics, SM_CXSCREEN))
	winX, winY = screenW-winW-S(18), S(22)

	hinst := call(pGetModuleHandle, 0)
	cursor := call(pLoadCursor, 0, 32512) // IDC_ARROW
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
		wptr(className), wptr("Світло · Монітор"), WS_POPUP,
		uintptr(winX), uintptr(winY), 10, 10, 0, 0, hinst, 0)
	if winHwnd == 0 {
		return
	}

	sample()
	renderWindow()
	call(pShowWindow, winHwnd, SW_SHOWNOACTIVATE)
	call(pSetWindowPos, winHwnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOSIZE|SWP_NOMOVE|SWP_NOACTIVATE|SWP_SHOWWINDOW)
	call(pSetTimer, winHwnd, 1, 1000, 0)

	var msg MSG
	for call(pGetMessage, uintptr(unsafe.Pointer(&msg)), 0, 0, 0) != 0 {
		call(pTranslateMessage, uintptr(unsafe.Pointer(&msg)))
		call(pDispatchMessage, uintptr(unsafe.Pointer(&msg)))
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
		sample()
		renderWindow()
		return 0
	case WM_LBUTTONDN:
		cx, cy := cursorPos()
		dragging, dragDX, dragDY = true, cx-winX, cy-winY
		call(pSetCapture, hwnd)
		return 0
	case WM_MOUSEMOVE:
		if dragging {
			cx, cy := cursorPos()
			winX, winY = cx-dragDX, cy-dragDY
			renderWindow()
		}
		return 0
	case WM_LBUTTONUP:
		if dragging {
			dragging = false
			call(pReleaseCapture)
		}
		return 0
	case WM_RBUTTONUP:
		showMenu(hwnd)
		return 0
	case WM_COMMAND:
		if wParam&0xffff == idExit {
			call(pPostQuitMessage, 0)
		}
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

func showMenu(hwnd uintptr) {
	m := call(pCreatePopupMenu)
	call(pAppendMenu, m, MF_STRING, idExit, wptr("Закрити"))
	cx, cy := cursorPos()
	call(pSetForegroundWin, hwnd)
	call(pTrackPopupMenu, m, TPM_RIGHTBUTTON, uintptr(cx), uintptr(cy), 0, hwnd, 0)
	call(pDestroyMenu, m)
}
