package main

// Поверхность попиксельной прозрачности (UpdateLayeredWindow): сглаженные
// скругления, мягкая тень не нужна — плашка почти непрозрачна.

import (
	"math"
	"syscall"
	"time"
	"unsafe"
)

type surf struct {
	dc, dib, old uintptr
	pix          []byte
	w, h         int
}

var theSurf *surf

func getSurf(w, h int) *surf {
	if theSurf != nil && theSurf.w == w && theSurf.h == h && theSurf.dc != 0 {
		return theSurf
	}
	if theSurf != nil && theSurf.dc != 0 {
		call(pSelectObject, theSurf.dc, theSurf.old)
		call(pDeleteObject, theSurf.dib)
		call(pDeleteDC, theSurf.dc)
	}
	bmi := BITMAPINFOHEADER{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits *byte
	dib := call(pCreateDIBSection, 0, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	dc := call(pCreateCompatibleDC, 0)
	if dib == 0 || dc == 0 || bits == nil {
		return &surf{w: w, h: h, pix: make([]byte, w*h*4)}
	}
	s := &surf{dc: dc, dib: dib, old: call(pSelectObject, dc, dib), w: w, h: h,
		pix: unsafe.Slice(bits, w*h*4)}
	theSurf = s
	return s
}

// makeSurf — отдельная поверхность GDI (не трогает общий theSurf). Нужна для
// печати слоёв в увеличенном разрешении (супер-сэмплинг), чтобы не освободить
// рабочую поверхность, в которую собирается кадр. Освобождать через free().
func makeSurf(w, h int) *surf {
	bmi := BITMAPINFOHEADER{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits *byte
	dib := call(pCreateDIBSection, 0, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	dc := call(pCreateCompatibleDC, 0)
	if dib == 0 || dc == 0 || bits == nil {
		return &surf{w: w, h: h, pix: make([]byte, w*h*4)}
	}
	return &surf{dc: dc, dib: dib, old: call(pSelectObject, dc, dib), w: w, h: h,
		pix: unsafe.Slice(bits, w*h*4)}
}

func (s *surf) free() {
	if s == nil || s.dc == 0 {
		return
	}
	call(pSelectObject, s.dc, s.old)
	call(pDeleteObject, s.dib)
	call(pDeleteDC, s.dc)
}

var (
	cornerMask   []byte
	maskW, maskH int
	maskR        float64
)

// cornerCoverage кэширует сглаживание углов: считать hypot каждый кадр незачем.
func cornerCoverage(w, h int, r float64) []byte {
	if cornerMask != nil && maskW == w && maskH == h && maskR == r {
		return cornerMask
	}
	m := make([]byte, w*h)
	for i := range m {
		m[i] = 255
	}
	ri := int(math.Ceil(r))
	for y := 0; y < h; y++ {
		fy := float64(y) + 0.5
		dy := math.Max(math.Max(r-fy, fy-(float64(h)-r)), 0)
		if dy <= 0 {
			continue
		}
		for x := 0; x < w; x++ {
			if x >= ri && x < w-ri {
				continue
			}
			fx := float64(x) + 0.5
			dx := math.Max(math.Max(r-fx, fx-(float64(w)-r)), 0)
			if dx <= 0 {
				continue
			}
			cov := math.Max(0, math.Min(1, r-math.Hypot(dx, dy)+0.5))
			m[y*w+x] = byte(255 * cov)
		}
	}
	cornerMask, maskW, maskH, maskR = m, w, h, r
	return m
}

// ---------- окно ----------

var (
	winHwnd    uintptr
	winX, winY int // экранные координаты левого верхнего угла
	winW, winH int // размер в пикселях
	cardRadius = 22.0

	// widgetMorphAlpha — множитель прозрачности виджета во время морфинга настроек:
	// 1 — обычно; при открытии угасает к 0 (график растворяется, пока растут
	// настройки), при закрытии проявляется обратно. Кроссфейд работает с любым
	// дизайном виджета, т.к. это реальная текущая картинка виджета.
	widgetMorphAlpha = 1.0
)

func renderWindow() {
	if winHwnd == 0 || widgetHidden {
		return // виджет скрыт (открыты настройки) — не тратим кадры на него
	}
	now, r := time.Now(), widgetRect()
	t := float64(now.UnixNano()%(1e9*86400)) / 1e9
	var s *surf
	switch {
	case settings.anim: // морфинг «виджет ⇄ панель» — в окне виджета, как у тревоги
		s, r = renderSettingsMorph(now, r, func(s *surf) { composeFrame(s, t) })
	case alertShow.active(now):
		s, r = alertShow.render(now, r, func(s *surf) { composeFrame(s, t) })
	default:
		s = getSurf(r.w, r.h)
		composeFrame(s, t)
	}
	pt := POINT{int32(r.x), int32(r.y)}
	sz := SIZE{int32(r.w), int32(r.h)}
	src := POINT{}
	a := byte(255)
	if !settings.anim { // во время морфинга панель непрозрачна, как готовое окно настроек
		op := cfgCopy().Opacity
		if op >= 40 && op < 100 {
			a = byte(op * 255 / 100)
		}
	}
	bl := blendFn{0, 0, a, 1}
	call(pUpdateLayeredWin, winHwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), s.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bl)), 2)
	syncShadow(now) // тень следует за виджетом (и прячется в настройках/тревоге)
}

func utf16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
