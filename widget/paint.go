package main

// Поверхность попиксельной прозрачности (UpdateLayeredWindow): сглаженные
// скругления, мягкая тень не нужна — плашка почти непрозрачна.

import (
	"math"
	"syscall"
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

var (
	cornerMask []byte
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

// paintSurf рисует содержимое, затем скругляет углы и предумножает альфу.
func paintSurf(s *surf, draw func(canvas), radius float64) {
	clear(s.pix)
	c := newCanvas(s.dc)
	draw(c)
	c.done()
	call(pGdiFlush)
	mask := cornerCoverage(s.w, s.h, radius)
	for i := 3; i < len(s.pix); i += 4 {
		s.pix[i] = 255
	}
	ri := int(math.Ceil(radius))
	if ri < 1 {
		return
	}
	for y := 0; y < s.h; y++ {
		if y >= ri && y < s.h-ri {
			continue
		}
		for x := 0; x < s.w; x++ {
			if x >= ri && x < s.w-ri {
				continue
			}
			i := y*s.w + x
			cov := mask[i]
			if cov == 255 {
				continue
			}
			p := i * 4
			s.pix[p+0] = byte(int(s.pix[p+0]) * int(cov) / 255)
			s.pix[p+1] = byte(int(s.pix[p+1]) * int(cov) / 255)
			s.pix[p+2] = byte(int(s.pix[p+2]) * int(cov) / 255)
			s.pix[p+3] = cov
		}
	}
}

// ---------- окно ----------

var (
	winHwnd    uintptr
	winX, winY int // экранные координаты левого верхнего угла
	winW, winH int // размер в пикселях
	cardRadius = 22.0
)

func renderWindow() {
	if winHwnd == 0 {
		return
	}
	paintSig = paintSignature(clock())
	cardRadius = layoutRadius(cfgCopy().Layout)
	s := getSurf(winW, winH)
	paintSurf(s, drawWidget, px(cardRadius))
	pt := POINT{int32(winX), int32(winY)}
	sz := SIZE{int32(winW), int32(winH)}
	src := POINT{}
	a := byte(255)
	op := cfgCopy().Opacity
	if op >= 40 && op < 100 {
		a = byte(op * 255 / 100)
	}
	bl := blendFn{0, 0, a, 1}
	call(pUpdateLayeredWin, winHwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), s.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bl)), 2)
}

func utf16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
