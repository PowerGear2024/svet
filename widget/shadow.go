package main

// Парящая тень карточки — отдельное прозрачное кликонепроницаемое окно позади
// виджета. Так рендер, живой фон и альерт-морф не затрагиваются. Тень — мягкий
// силуэт карточки (размытый, со сдвигом вниз-вправо), рисуется один раз на смену
// размера и просто передвигается вместе с виджетом.

import (
	"syscall"
	"time"
	"unsafe"
)

const shadowClass = "SvetShadowWnd"

// Параметры тени в логических единицах.
const (
	shBlur  = 13.0 // радиус размытия кромки
	shOffX  = 4.0  // смещение вправо (свет сверху-слева)
	shOffY  = 12.0 // смещение вниз
	shAlpha = 0.5  // непрозрачность тени
)

var (
	shadowHwnd                         uintptr
	shadowShown                        bool
	shLastX, shLastY, shLastW, shLastH int
	widgetHidden                       bool
)

func shadowMargin() int { return S(shBlur*2 + 12) }

func shadowProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	return call(pDefWindowProc, hwnd, uintptr(msg), wParam, lParam)
}

func createShadow(hinst uintptr) {
	wc := WNDCLASSEX{
		Size:      uint32(unsafe.Sizeof(WNDCLASSEX{})),
		WndProc:   syscall.NewCallback(shadowProc),
		Instance:  hinst,
		ClassName: utf16(shadowClass),
	}
	call(pRegisterClassEx, uintptr(unsafe.Pointer(&wc)))
	shadowHwnd = call(pCreateWindowEx,
		WS_EX_LAYERED|WS_EX_TRANSPARENT|WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_NOACTIVATE,
		wptr(shadowClass), wptr(""), WS_POPUP,
		0, 0, 10, 10, 0, 0, hinst, 0)
}

// roundedInside — точка внутри скруглённого прямоугольника (для силуэта).
func roundedInside(ptx, pty, x, y, w, h, r float64) bool {
	if ptx < x || pty < y || ptx >= x+w || pty >= y+h {
		return false
	}
	cx := clampf(ptx, x+r, x+w-r)
	cy := clampf(pty, y+r, y+h-r)
	dx, dy := ptx-cx, pty-cy
	return dx*dx+dy*dy <= r*r
}

func clampf(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// blur1D — усреднение по окну 2r+1 вдоль одной оси (края — зажатием индекса).
func blur1D(src, dst []float64, w, h, r int, horiz bool) {
	win := float64(2*r + 1)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sum float64
			for k := -r; k <= r; k++ {
				if horiz {
					xx := x + k
					if xx < 0 {
						xx = 0
					} else if xx >= w {
						xx = w - 1
					}
					sum += src[y*w+xx]
				} else {
					yy := y + k
					if yy < 0 {
						yy = 0
					} else if yy >= h {
						yy = h - 1
					}
					sum += src[yy*w+x]
				}
			}
			dst[y*w+x] = sum / win
		}
	}
}

func boxBlur(a []float64, w, h, r, passes int) {
	if r < 1 || passes < 1 {
		return
	}
	tmp := make([]float64, len(a))
	for p := 0; p < passes; p++ {
		blur1D(a, tmp, w, h, r, true)
		blur1D(tmp, a, w, h, r, false)
	}
}

// paintShadow строит DIB мягкой тени и показывает его через UpdateLayeredWindow
// (эта же функция задаёт позицию и размер окна тени).
func paintShadow() {
	if shadowHwnd == 0 {
		return
	}
	M := shadowMargin()
	sw, sh := winW+2*M, winH+2*M
	s := makeSurf(sw, sh)
	defer s.free()
	rad := px(layoutRadius(cfgCopy().Layout))
	a := make([]float64, sw*sh)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			if roundedInside(float64(x)+0.5, float64(y)+0.5, float64(M), float64(M), float64(winW), float64(winH), rad) {
				a[y*sw+x] = 1
			}
		}
	}
	boxBlur(a, sw, sh, max(1, int(px(shBlur))), 2)
	cr, cg, cb := 6.0, 9.0, 16.0 // почти чёрный, чуть холодный
	for i := 0; i < sw*sh; i++ {
		al := a[i] * shAlpha
		if al > 1 {
			al = 1
		}
		s.pix[i*4+0] = byte(cb * al)
		s.pix[i*4+1] = byte(cg * al)
		s.pix[i*4+2] = byte(cr * al)
		s.pix[i*4+3] = byte(al * 255)
	}
	tx, ty := winX-M+S(shOffX), winY-M+S(shOffY)
	pt := POINT{int32(tx), int32(ty)}
	sz := SIZE{int32(sw), int32(sh)}
	src := POINT{}
	bl := blendFn{0, 0, 255, 1}
	call(pUpdateLayeredWin, shadowHwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), s.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bl)), 2)
	shLastW, shLastH, shLastX, shLastY = sw, sh, tx, ty
}

// syncShadow держит тень в нужном состоянии: видимость (скрыта в настройках и
// во время тревоги), размер (перерисовка при смене макета) и позиция (следует
// за виджетом при перетаскивании). Вызывается каждый кадр из renderWindow.
func syncShadow(now time.Time) {
	if shadowHwnd == 0 {
		return
	}
	if widgetHidden || settings.anim || alertShow.active(now) {
		if shadowShown {
			call(pShowWindow, shadowHwnd, SW_HIDE)
			shadowShown = false
		}
		return
	}
	M := shadowMargin()
	if shLastW != winW+2*M || shLastH != winH+2*M {
		paintShadow() // размер изменился — перерисовать силуэт (и позиционировать)
	} else {
		tx, ty := winX-M+S(shOffX), winY-M+S(shOffY)
		if tx != shLastX || ty != shLastY {
			call(pSetWindowPos, shadowHwnd, 0, uintptr(int32(tx)), uintptr(int32(ty)), 0, 0,
				SWP_NOSIZE|SWP_NOACTIVATE|SWP_NOZORDER)
			shLastX, shLastY = tx, ty
		}
	}
	if !shadowShown {
		call(pShowWindow, shadowHwnd, SW_SHOWNOACTIVATE)
		call(pSetWindowPos, shadowHwnd, winHwnd, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE) // сразу под виджетом
		shadowShown = true
	}
}
