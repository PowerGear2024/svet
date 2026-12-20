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

// paintSurf рисует содержимое, затем скругляет углы и предумножает альфу.
func paintSurf(s *surf, draw func(canvas), radius float64) {
	clear(s.pix)
	c := newCanvas(s.dc)
	draw(c)
	c.done()
	call(pGdiFlush)
	w, h, r := s.w, s.h, radius
	ri := int(math.Ceil(r))
	for y := 0; y < h; y++ {
		row := s.pix[y*w*4 : (y+1)*w*4]
		fy := float64(y) + 0.5
		dy := math.Max(math.Max(r-fy, fy-(float64(h)-r)), 0)
		for x := 0; x < w; x++ {
			i := x * 4
			if dy > 0 && (x < ri || x >= w-ri) {
				fx := float64(x) + 0.5
				dx := math.Max(math.Max(r-fx, fx-(float64(w)-r)), 0)
				if dx > 0 {
					cov := math.Max(0, math.Min(1, r-math.Hypot(dx, dy)+0.5))
					if cov < 1 {
						row[i+0] = byte(float64(row[i+0]) * cov)
						row[i+1] = byte(float64(row[i+1]) * cov)
						row[i+2] = byte(float64(row[i+2]) * cov)
						row[i+3] = byte(255 * cov)
						continue
					}
				}
			}
			row[i+3] = 255
		}
	}
}

// ---------- окно ----------

var (
	winHwnd    uintptr
	winX, winY int // экранные координаты левого верхнего угла
	winW, winH int // размер в пикселях
	cardRadius = 16.0
)

func renderWindow() {
	if winHwnd == 0 {
		return
	}
	s := getSurf(winW, winH)
	paintSurf(s, drawWidget, px(cardRadius))
	pt := POINT{int32(winX), int32(winY)}
	sz := SIZE{int32(winW), int32(winH)}
	src := POINT{}
	a := byte(255)
	if cfg.Opacity >= 40 && cfg.Opacity < 100 {
		a = byte(cfg.Opacity * 255 / 100)
	}
	bl := blendFn{0, 0, a, 1}
	call(pUpdateLayeredWin, winHwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), s.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bl)), 2)
}

func utf16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
