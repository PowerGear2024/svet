package main

// Окно-уведомление о скором отключении — в дизайне виджета (отдельное слоёное
// окно). Появляется за выбранное в настройках время до отключения, само
// исчезает. Клик — закрыть.

import (
	"syscall"
	"time"
	"unsafe"
)

const toastClass = "SvetWidgetToast"

var (
	toastHwnd                 uintptr
	toastX, toastY            int
	toastW, toastH            int
	toastUntil                time.Time
	toastT1, toastT2, toastT3 string
	notifiedStart             time.Time // за какое отключение уже предупредили
	toastSurfP                *surf
)

const toastLW, toastLH = 320.0, 100.0

func createToast(hinst uintptr) {
	wc := WNDCLASSEX{
		Size:      uint32(unsafe.Sizeof(WNDCLASSEX{})),
		WndProc:   syscall.NewCallback(toastProc),
		Instance:  hinst,
		Cursor:    call(pLoadCursor, 0, 32512),
		ClassName: utf16(toastClass),
	}
	call(pRegisterClassEx, uintptr(unsafe.Pointer(&wc)))
	toastW, toastH = S(toastLW), S(toastLH)
	toastHwnd = call(pCreateWindowEx,
		WS_EX_LAYERED|WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_NOACTIVATE,
		wptr(toastClass), wptr("Світло · Повідомлення"), WS_POPUP,
		0, 0, 10, 10, 0, 0, hinst, 0)
}

func toastProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_LBUTTONUP, WM_RBUTTONUP:
		hideToast()
		return 0
	case WM_SETCURSOR:
		call(pSetCursor, call(pLoadCursor, 0, 32512))
		return 1
	}
	return call(pDefWindowProc, hwnd, uintptr(msg), wParam, lParam)
}

func toastGetSurf(w, h int) *surf {
	if toastSurfP != nil && toastSurfP.w == w && toastSurfP.h == h && toastSurfP.dc != 0 {
		return toastSurfP
	}
	if toastSurfP != nil && toastSurfP.dc != 0 {
		call(pSelectObject, toastSurfP.dc, toastSurfP.old)
		call(pDeleteObject, toastSurfP.dib)
		call(pDeleteDC, toastSurfP.dc)
	}
	bmi := BITMAPINFOHEADER{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits *byte
	dib := call(pCreateDIBSection, 0, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	dc := call(pCreateCompatibleDC, 0)
	if dib == 0 || dc == 0 || bits == nil {
		return &surf{w: w, h: h, pix: make([]byte, w*h*4)}
	}
	s := &surf{dc: dc, dib: dib, old: call(pSelectObject, dc, dib), w: w, h: h, pix: unsafe.Slice(bits, w*h*4)}
	toastSurfP = s
	return s
}

func showToast(t1, t2, t3 string) {
	if toastHwnd == 0 {
		return
	}
	toastT1, toastT2, toastT3 = t1, t2, t3
	wa := workAreaAt(winX+winW/2, winY+winH/2)
	toastX, toastY = int(wa.Right)-toastW-S(20), int(wa.Top)+S(58)
	if toastX < int(wa.Left) {
		toastX = int(wa.Left)
	}
	if toastY+toastH > int(wa.Bottom) {
		toastY = int(wa.Bottom) - toastH
	}
	s := toastGetSurf(toastW, toastH)
	paintSurf(s, drawToast, px(16))
	pt := POINT{int32(toastX), int32(toastY)}
	sz := SIZE{int32(toastW), int32(toastH)}
	src := POINT{}
	bl := blendFn{0, 0, 255, 1}
	call(pUpdateLayeredWin, toastHwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), s.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bl)), 2)
	call(pShowWindow, toastHwnd, SW_SHOWNOACTIVATE)
	call(pSetWindowPos, toastHwnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOSIZE|SWP_NOMOVE|SWP_NOACTIVATE|SWP_SHOWWINDOW)
	toastUntil = time.Now().Add(30 * time.Second)
}

func hideToast() {
	if toastHwnd != 0 {
		call(pShowWindow, toastHwnd, SW_HIDE)
	}
	toastUntil = time.Time{}
}

func boltPts(cx, cy, r float64) []pointF {
	raw := [][2]float64{{0.15, -1.0}, {-0.45, 0.15}, {-0.05, 0.15}, {-0.15, 1.0}, {0.45, -0.15}, {0.05, -0.15}}
	pts := make([]pointF, len(raw))
	for i, p := range raw {
		pts[i] = pointF{float32(px(cx + p[0]*r)), float32(px(cy + p[1]*r))}
	}
	return pts
}

func drawToast(c canvas) {
	applyTheme()
	w, h := toastLW, toastLH
	c.roundGrad(0, 0, w, h, 16, lighten(tBg, 0.12), darken(tBg, 0.05), 255)
	c.borderA(0.8, 0.8, w-1.6, h-1.6, 16, tOff, 255, 1.5) // акцентная рамка тревоги
	// значок-кружок с молнией
	cx, cy := 34.0, h/2
	c.glow(cx, cy, 18, tOff, 120)
	c.circleA(cx, cy, 16, tOff, 255)
	c.polyFill(boltPts(cx, cy, 9), 0xFFFFFF, 255)
	// тексты
	c.text(toastT1, 62, 20, w-74, 22, 15, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.text(toastT2, 62, 45, w-74, 18, 12, fSemibold, tOff, DT_LEFT|DT_SINGLELINE)
	c.text(toastT3, 62, 66, w-74, 16, 10, fRegular, cMuted, DT_LEFT|DT_SINGLELINE)
}

// checkNotify показывает уведомление за cfg.NotifyMin минут до ближайшего отключения.
func checkNotify(now time.Time) {
	nmin := cfgCopy().NotifyMin
	if nmin <= 0 {
		return
	}
	v := buildView(now)
	if !v.hasData || v.off || !v.hasUntil {
		return
	}
	left := v.until.Sub(now)
	if left <= 0 || left > time.Duration(nmin)*time.Minute {
		return
	}
	if v.until.Equal(notifiedStart) {
		return // уже предупредили об этом отключении
	}
	notifiedStart = v.until
	showToast("Скоро отключение",
		"в "+v.untilClock+" · через "+v.untilDur,
		v.city+" · Очередь "+v.queue)
}
