package main

// Установщик «Свет» в стиле виджета «Світло».
// Тёмная карточка со скруглениями (UpdateLayeredWindow), зелёная молния,
// кнопка «Встановити»: ставит Свет в папку и кладёт ярлык на рабочий стол.

import (
	"runtime"
	"syscall"
	"unsafe"
)

const className = "SvetInstallWnd"
const ver = "2.27"

// размер карточки (логические px).
const (
	W    = 360.0
	H    = 288.0
	padX = 20.0
)

// состояния.
const (
	stIdle = iota
	stDone
	stError
)

// идентификаторы кликабельных областей.
const (
	cNone = iota
	cInstall
	cRun
	cFolder
	cRetry
)

type box struct{ x, y, w, h float64 }

func (b box) hit(lx, ly float64) bool {
	return lx >= b.x && lx < b.x+b.w && ly >= b.y && ly < b.y+b.h
}

var (
	bxInstall = box{padX, 150, W - 2*padX, 48}
	bxRun     = box{padX, 198, (W - 2*padX - 12) / 2, 46}
	bxFolder  = box{padX + (W-2*padX-12)/2 + 12, 198, (W - 2*padX - 12) / 2, 46}
	bxRetry   = box{padX, 198, W - 2*padX, 46}
)

var (
	state   = stIdle
	errMsg  string
	doneDir string

	hoverID  int
	pressID  int
	dragging bool
	dragDX   int
	dragDY   int
)

func main() {
	runtime.LockOSThread()
	setupDPI()
	gdipStart()

	winW, winH = S(W), S(H)
	sw := int(call(pGetSystemMetrics, SM_CXSCREEN))
	sh := int(call(pGetSystemMetrics, SM_CYSCREEN))
	winX = (sw - winW) / 2
	winY = (sh-winH)/2 - S(24)

	hinst := call(pGetModuleHandle, 0)
	wc := WNDCLASSEX{
		Size:      uint32(unsafe.Sizeof(WNDCLASSEX{})),
		WndProc:   syscall.NewCallback(wndProc),
		Instance:  hinst,
		Cursor:    call(pLoadCursor, 0, IDC_ARROW),
		Icon:      call(pLoadIcon, hinst, 1),
		IconSm:    call(pLoadIcon, hinst, 1),
		ClassName: utf16(className),
	}
	call(pRegisterClassEx, uintptr(unsafe.Pointer(&wc)))

	winHwnd = call(pCreateWindowEx,
		WS_EX_LAYERED|WS_EX_APPWIN,
		wptr(className), wptr("Свет — встановлення"), WS_POPUP,
		uintptr(winX), uintptr(winY), 10, 10, 0, 0, hinst, 0)
	if winHwnd == 0 {
		return
	}
	renderWindow()
	call(pShowWindow, winHwnd, SW_SHOW)
	call(pSetForegroundWin, winHwnd)

	var msg MSG
	for call(pGetMessage, uintptr(unsafe.Pointer(&msg)), 0, 0, 0) != 0 {
		call(pTranslateMessage, uintptr(unsafe.Pointer(&msg)))
		call(pDispatchMessage, uintptr(unsafe.Pointer(&msg)))
	}
}

// lcur — курсор в логических координатах окна.
func lcur() (float64, float64) {
	var p POINT
	call(pGetCursorPos, uintptr(unsafe.Pointer(&p)))
	return (float64(p.X) - float64(winX)) / scale, (float64(p.Y) - float64(winY)) / scale
}

// hitID — какая область под точкой (lx,ly) в текущем состоянии.
func hitID(lx, ly float64) int {
	switch state {
	case stIdle:
		if bxInstall.hit(lx, ly) {
			return cInstall
		}
	case stDone:
		if bxRun.hit(lx, ly) {
			return cRun
		}
		if bxFolder.hit(lx, ly) {
			return cFolder
		}
	case stError:
		if bxRetry.hit(lx, ly) {
			return cRetry
		}
	}
	return cNone
}

func install() {
	dir, err := doInstall()
	doneDir = dir
	if err != nil {
		state, errMsg = stError, err.Error()
	} else {
		state = stDone
	}
	renderWindow()
}

func doAction(id int) {
	switch id {
	case cInstall, cRetry:
		install()
	case cRun:
		launchSvet()
		call(pPostQuitMessage, 0)
	case cFolder:
		openFolder()
	}
}

func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_MOUSEMOVE:
		if dragging {
			var p POINT
			call(pGetCursorPos, uintptr(unsafe.Pointer(&p)))
			winX, winY = int(p.X)-dragDX, int(p.Y)-dragDY
			renderWindow()
			return 0
		}
		lx, ly := lcur()
		if h := hitID(lx, ly); h != hoverID {
			hoverID = h
			renderWindow()
		}
		return 0
	case WM_SETCURSOR:
		lx, ly := lcur()
		cur := uintptr(IDC_ARROW)
		if hitID(lx, ly) != cNone {
			cur = IDC_HAND
		}
		call(pSetCursor, call(pLoadCursor, 0, cur))
		return 1
	case WM_LBUTTONDN:
		lx, ly := lcur()
		if id := hitID(lx, ly); id != cNone {
			pressID = id
			return 0
		}
		var p POINT
		call(pGetCursorPos, uintptr(unsafe.Pointer(&p)))
		dragging, dragDX, dragDY = true, int(p.X)-winX, int(p.Y)-winY
		call(pSetCapture, hwnd)
		return 0
	case WM_LBUTTONUP:
		if dragging {
			dragging = false
			call(pReleaseCapture)
			return 0
		}
		if pressID != cNone {
			lx, ly := lcur()
			if hitID(lx, ly) == pressID {
				id := pressID
				pressID = cNone
				doAction(id)
				return 0
			}
			pressID = cNone
		}
		return 0
	case WM_KEYDOWN:
		switch wParam {
		case VK_ESCAPE:
			call(pPostQuitMessage, 0)
		case VK_RETURN:
			switch state {
			case stIdle:
				doAction(cInstall)
			case stDone:
				doAction(cRun)
			case stError:
				doAction(cRetry)
			}
		}
		return 0
	case WM_DESTROY, WM_CLOSE:
		call(pPostQuitMessage, 0)
		return 0
	}
	return call(pDefWindowProc, hwnd, uintptr(msg), wParam, lParam)
}

// ---------- отрисовка ----------

func drawButton(c canvas, b box, label string, primary, hover bool) {
	bg, tx := cPanel, cText
	if primary {
		bg, tx = cGreen, cInk
	}
	if hover {
		if primary {
			bg = mix(cGreen, cWhite, 0.12)
		} else {
			bg = mix(cPanel, cWhite, 0.07)
		}
	}
	c.round(b.x, b.y, b.w, b.h, 11, bg)
	if !primary {
		c.borderA(b.x+0.5, b.y+0.5, b.w-1, b.h-1, 11, cBorder, 255, 1)
	}
	c.text(label, b.x, b.y+(b.h-20)/2, b.w, 20, 12.5, fBold, tx, DT_CENTER|DT_SINGLELINE)
}

func drawInstaller(c canvas) {
	c.round(0, 0, W, H, cardRadius, cBg)
	c.borderA(0.5, 0.5, W-1, H-1, cardRadius, cBorder, 255, 1)

	// шапка
	iconBolt(c, padX, 20, 22, cGreen, 255)
	c.text("Свет", padX+32, 16, 240, 20, 15, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.text("Графіки відключень світла", padX+32, 41, 280, 14, 10.5, fRegular, cSub, DT_LEFT|DT_SINGLELINE)
	c.fill(padX, 70, W-2*padX, 1, cDiv, 255)

	switch state {
	case stIdle:
		c.text("КУДИ ВСТАНОВИТИ", padX, 90, 260, 14, 9, fSemibold, cFaint, DT_LEFT|DT_SINGLELINE)
		c.text(installDir(), padX, 105, W-2*padX, 16, 10.5, fRegular, cSub, DT_LEFT|DT_SINGLELINE|DT_END_ELLIPSIS)
		drawButton(c, bxInstall, "Встановити", true, hoverID == cInstall)
		c.text("Ярлик «Свет» з'явиться на робочому столі та в меню «Пуск».",
			padX, 210, W-2*padX, 44, 9.5, fRegular, cSub, DT_LEFT|DT_WORDBREAK)

	case stDone:
		c.circleA(W/2, 104, 26, cGreenD, 255)
		c.circleA(W/2, 104, 26, cGreen, 40)
		iconCheck(c, W/2, 104, 30, cGreen)
		c.text("Свет встановлено!", 0, 142, W, 24, 16, fBold, cText, DT_CENTER|DT_SINGLELINE)
		c.text(doneDir, padX, 170, W-2*padX, 16, 10, fRegular, cSub, DT_CENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
		drawButton(c, bxRun, "Запустити", true, hoverID == cRun)
		drawButton(c, bxFolder, "Відкрити папку", false, hoverID == cFolder)

	case stError:
		iconBolt(c, W/2-12, 82, 24, cRed, 255)
		c.text("Не вдалося встановити", 0, 116, W, 20, 13, fBold, cText, DT_CENTER|DT_SINGLELINE)
		c.text(errMsg, padX, 142, W-2*padX, 48, 10, fRegular, cSub, DT_CENTER|DT_WORDBREAK)
		drawButton(c, bxRetry, "Повторити", true, hoverID == cRetry)
	}

	c.text("Свет "+ver, padX, H-22, W-2*padX, 14, 9, fRegular, cFaint, DT_RIGHT|DT_SINGLELINE)
}
