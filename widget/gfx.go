package main

// Рисование: сглаженные фигуры через GDI+ (flat API), текст — GDI (ClearType).

import (
	"fmt"
	"math"
	"syscall"
	"unsafe"
)

var (
	gdiplus               = syscall.NewLazyDLL("gdiplus.dll")
	pGdiplusStartup       = gdiplus.NewProc("GdiplusStartup")
	pGdipCreateFromHDC    = gdiplus.NewProc("GdipCreateFromHDC")
	pGdipDeleteGraphics   = gdiplus.NewProc("GdipDeleteGraphics")
	pGdipSetSmoothingMode = gdiplus.NewProc("GdipSetSmoothingMode")
	pGdipSetPixelOffset   = gdiplus.NewProc("GdipSetPixelOffsetMode")
	pGdipFlush            = gdiplus.NewProc("GdipFlush")
	pGdipCreateSolidFill  = gdiplus.NewProc("GdipCreateSolidFill")
	pGdipDeleteBrush      = gdiplus.NewProc("GdipDeleteBrush")
	pGdipCreatePath       = gdiplus.NewProc("GdipCreatePath")
	pGdipAddPathArc       = gdiplus.NewProc("GdipAddPathArc")
	pGdipClosePathFigure  = gdiplus.NewProc("GdipClosePathFigure")
	pGdipFillPath         = gdiplus.NewProc("GdipFillPath")
	pGdipDrawPath         = gdiplus.NewProc("GdipDrawPath")
	pGdipDeletePath       = gdiplus.NewProc("GdipDeletePath")
	pGdipFillEllipse      = gdiplus.NewProc("GdipFillEllipse")
	pGdipDrawEllipse      = gdiplus.NewProc("GdipDrawEllipse")
	pGdipFillRectangle    = gdiplus.NewProc("GdipFillRectangle")
	pGdipCreatePen1       = gdiplus.NewProc("GdipCreatePen1")
	pGdipDeletePen        = gdiplus.NewProc("GdipDeletePen")
	pGdipSetPenStartCap   = gdiplus.NewProc("GdipSetPenStartCap")
	pGdipSetPenEndCap     = gdiplus.NewProc("GdipSetPenEndCap")
	pGdipSetPenLineJoin   = gdiplus.NewProc("GdipSetPenLineJoin")
	pGdipFillPolygon      = gdiplus.NewProc("GdipFillPolygon")
	pGdipDrawLines        = gdiplus.NewProc("GdipDrawLines")
	pGdipDrawArcI         = gdiplus.NewProc("GdipDrawArc")
	pGdipCreateLineBrush  = gdiplus.NewProc("GdipCreateLineBrush")
	pGdipSetClipRect      = gdiplus.NewProc("GdipSetClipRect")
	pGdipResetClip        = gdiplus.NewProc("GdipResetClip")
	pGdipCreateBitmapS0   = gdiplus.NewProc("GdipCreateBitmapFromScan0")
	pGdipDrawImageRectI   = gdiplus.NewProc("GdipDrawImageRectI")
	pGdipDrawImageRectR   = gdiplus.NewProc("GdipDrawImageRectRectI")
	pGdipSetInterpolation = gdiplus.NewProc("GdipSetInterpolationMode")
)

// image рисует картинку (иконку) целиком в прямоугольник x,y,w,h логических единиц.
func (c canvas) image(bm uintptr, x, y, w, h float64) {
	if bm == 0 {
		return
	}
	call(pGdipSetInterpolation, c.g, 7) // HighQualityBicubic
	call(pGdipDrawImageRectI, c.g, bm, uintptr(int32(S(x))), uintptr(int32(S(y))), uintptr(int32(S(w))), uintptr(int32(S(h))))
}

// imageFrame рисует кадр спрайт-листа: прямоугольник [sx..sx+sw) из картинки
// в прямоугольник x,y,w,h. Для покадровой анимации иконок.
func (c canvas) imageFrame(bm uintptr, sx, sy, sw, sh int, x, y, w, h float64) {
	if bm == 0 {
		return
	}
	call(pGdipSetInterpolation, c.g, 7)
	call(pGdipDrawImageRectR, c.g, bm,
		uintptr(int32(S(x))), uintptr(int32(S(y))), uintptr(int32(S(w))), uintptr(int32(S(h))),
		uintptr(int32(sx)), uintptr(int32(sy)), uintptr(int32(sw)), uintptr(int32(sh)),
		2 /*UnitPixel*/, 0, 0, 0)
}

func gdipStart() {
	type input struct {
		Version            uint32
		DebugEventCallback uintptr
		SuppressBackground int32
		SuppressExtCodecs  int32
	}
	in := input{Version: 1}
	var token uintptr
	call(pGdiplusStartup, uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&in)), 0)
	loadDisplayFonts()
}

// col — цвет 0xRRGGBB.
type col uint32

func (c col) ref() uintptr         { return uintptr((c>>16)&0xff | (c & 0xff00) | (c&0xff)<<16) }
func (c col) argb(a uint8) uintptr { return uintptr(uint32(a)<<24 | uint32(c)) }

func mix(a, b col, t float64) col {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	ch := func(s uint) col {
		x := float64((a>>s)&0xff)*(1-t) + float64((b>>s)&0xff)*t
		return col(uint32(math.Round(x))) << s
	}
	return ch(16) | ch(8) | ch(0)
}

func f32(v float64) uintptr { return uintptr(math.Float32bits(float32(v))) }

type pointF struct{ X, Y float32 }

type canvas struct{ dc, g uintptr }

func newCanvas(dc uintptr) canvas {
	var g uintptr
	call(pGdipCreateFromHDC, dc, uintptr(unsafe.Pointer(&g)))
	call(pGdipSetSmoothingMode, g, 4) // AntiAlias
	call(pGdipSetPixelOffset, g, 4)   // HighQuality
	call(pSetBkMode, dc, 1)
	return canvas{dc, g}
}

func (c canvas) done() { call(pGdipDeleteGraphics, c.g) }

func (c canvas) brush(cl col, a uint8) uintptr {
	var b uintptr
	call(pGdipCreateSolidFill, cl.argb(a), uintptr(unsafe.Pointer(&b)))
	return b
}

func (c canvas) path(x, y, w, h, r float64) uintptr {
	x, y, w, h, r = px(x), px(y), px(w), px(h), px(r)
	if r*2 > h {
		r = h / 2
	}
	if r*2 > w {
		r = w / 2
	}
	var p uintptr
	call(pGdipCreatePath, 0, uintptr(unsafe.Pointer(&p)))
	d := r * 2
	if d <= 0 {
		d = 0.01
	}
	call(pGdipAddPathArc, p, f32(x), f32(y), f32(d), f32(d), f32(180), f32(90))
	call(pGdipAddPathArc, p, f32(x+w-d), f32(y), f32(d), f32(d), f32(270), f32(90))
	call(pGdipAddPathArc, p, f32(x+w-d), f32(y+h-d), f32(d), f32(d), f32(0), f32(90))
	call(pGdipAddPathArc, p, f32(x), f32(y+h-d), f32(d), f32(d), f32(90), f32(90))
	call(pGdipClosePathFigure, p)
	return p
}

func (c canvas) roundA(x, y, w, h, r float64, cl col, a uint8) {
	p := c.path(x, y, w, h, r)
	b := c.brush(cl, a)
	call(pGdipFillPath, c.g, b, p)
	call(pGdipDeleteBrush, b)
	call(pGdipDeletePath, p)
}

func (c canvas) borderA(x, y, w, h, r float64, cl col, a uint8, width float64) {
	p := c.path(x, y, w, h, r)
	var pen uintptr
	call(pGdipCreatePen1, cl.argb(a), f32(px(width)), 2, uintptr(unsafe.Pointer(&pen)))
	call(pGdipDrawPath, c.g, pen, p)
	call(pGdipDeletePen, pen)
	call(pGdipDeletePath, p)
}

// roundGrad — скруглённый прямоугольник с вертикальным градиентом (объём).
func (c canvas) roundGrad(x, y, w, h, r float64, top, bot col, a uint8) {
	p := c.path(x, y, w, h, r)
	p1 := pointF{float32(px(x)), float32(px(y))}
	p2 := pointF{float32(px(x)), float32(px(y + h))}
	var b uintptr
	call(pGdipCreateLineBrush, uintptr(unsafe.Pointer(&p1)), uintptr(unsafe.Pointer(&p2)),
		top.argb(a), bot.argb(a), 0, uintptr(unsafe.Pointer(&b)))
	call(pGdipFillPath, c.g, b, p)
	call(pGdipDeleteBrush, b)
	call(pGdipDeletePath, p)
}

// rectGrad — прямоугольник с вертикальным градиентом (сегменты шкалы).
func (c canvas) rectGrad(x, y, w, h float64, top, bot col, a uint8) {
	if w <= 0 || h <= 0 {
		return
	}
	p1 := pointF{float32(px(x)), float32(px(y))}
	p2 := pointF{float32(px(x)), float32(px(y + h))}
	var b uintptr
	call(pGdipCreateLineBrush, uintptr(unsafe.Pointer(&p1)), uintptr(unsafe.Pointer(&p2)),
		top.argb(a), bot.argb(a), 0, uintptr(unsafe.Pointer(&b)))
	call(pGdipFillRectangle, c.g, b, f32(px(x)), f32(px(y)), f32(px(w)), f32(px(h)))
	call(pGdipDeleteBrush, b)
}

// glow — мягкое свечение: вложенные полупрозрачные круги.
func (c canvas) glow(cx, cy, r float64, cl col, a uint8) {
	n := 6
	for i := n; i >= 1; i-- {
		rr := r * float64(i) / float64(n)
		aa := uint8(float64(a) * float64(n-i+1) / float64(n*n))
		c.circleA(cx, cy, rr, cl, aa)
	}
}

// lighten/darken — оттенки для бликов и теней.
func lighten(c col, t float64) col { return mix(c, 0xFFFFFF, t) }
func darken(c col, t float64) col  { return mix(c, 0x000000, t) }

func (c canvas) circleA(cx, cy, r float64, cl col, a uint8) {
	b := c.brush(cl, a)
	call(pGdipFillEllipse, c.g, b, f32(px(cx-r)), f32(px(cy-r)), f32(px(2*r)), f32(px(2*r)))
	call(pGdipDeleteBrush, b)
}

// line — отрезок со скруглёнными торцами.
func (c canvas) line(x1, y1, x2, y2, width float64, cl col, a uint8) {
	pts := []pointF{{float32(px(x1)), float32(px(y1))}, {float32(px(x2)), float32(px(y2))}}
	var pen uintptr
	call(pGdipCreatePen1, cl.argb(a), f32(px(width)), 2, uintptr(unsafe.Pointer(&pen)))
	call(pGdipSetPenStartCap, pen, 2)
	call(pGdipSetPenEndCap, pen, 2)
	call(pGdipDrawLines, c.g, pen, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	call(pGdipDeletePen, pen)
}

func (c canvas) pen(cl col, a uint8, width float64, round bool) uintptr {
	var pen uintptr
	call(pGdipCreatePen1, cl.argb(a), f32(px(width)), 2, uintptr(unsafe.Pointer(&pen)))
	if round {
		call(pGdipSetPenStartCap, pen, 2)
		call(pGdipSetPenEndCap, pen, 2)
	}
	return pen
}

// ring — кольцо (контур круга) заданной толщины.
func (c canvas) ring(cx, cy, r, width float64, cl col, a uint8) {
	pen := c.pen(cl, a, width, false)
	call(pGdipDrawEllipse, c.g, pen, f32(px(cx-r)), f32(px(cy-r)), f32(px(2*r)), f32(px(2*r)))
	call(pGdipDeletePen, pen)
}

// arc — дуга окружности со скруглёнными торцами (start/sweep — градусы).
func (c canvas) arc(cx, cy, r, start, sweep, width float64, cl col, a uint8) {
	pen := c.pen(cl, a, width, true)
	call(pGdipDrawArcI, c.g, pen,
		f32(px(cx-r)), f32(px(cy-r)), f32(px(2*r)), f32(px(2*r)), f32(start), f32(sweep))
	call(pGdipDeletePen, pen)
}

// polyFill / polyLine — для графиков.
func (c canvas) polyFill(pts []pointF, cl col, a uint8) {
	if len(pts) < 3 {
		return
	}
	b := c.brush(cl, a)
	call(pGdipFillPolygon, c.g, b, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)), 0)
	call(pGdipDeleteBrush, b)
}

// ---------- текст ----------

var fonts = map[string]uintptr{}

const uiFace = "Segoe UI"

func font(face string, size float64, weight int) uintptr {
	k := fmt.Sprintf("%s/%.1f/%d", face, size, weight)
	if f, ok := fonts[k]; ok {
		return f
	}
	f := call(pCreateFont, uintptr(-S(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, wptr(face))
	fonts[k] = f
	return f
}

const (
	fRegular  = 400
	fMedium   = 500
	fSemibold = 600
	fBold     = 700
)

func (c canvas) rect(x, y, w, h float64) RECT {
	return RECT{int32(S(x)), int32(S(y)), int32(S(x + w)), int32(S(y + h))}
}

func (c canvas) text(s string, x, y, w, h, size float64, weight int, cl col, flags uintptr) {
	c.textFace(uiFace, s, x, y, w, h, size, weight, cl, flags)
}

func (c canvas) textFace(face, s string, x, y, w, h, size float64, weight int, cl col, flags uintptr) {
	call(pGdipFlush, c.g, 1)
	r := c.rect(x, y, w, h)
	call(pSelectObject, c.dc, font(face, size, weight))
	call(pSetTextColor, c.dc, cl.ref())
	call(pDrawText, c.dc, wptr(s), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|DT_NOPREFIX)
}

// textFit — строка, которая гарантированно не вылезет из своей ширины: сначала
// уменьшаем кегль (не ниже 78%), и только потом обрезаем многоточием.
func (c canvas) textFit(s string, x, y, w, h, size float64, weight int, cl col, flags uintptr) {
	c.textFitFace(uiFace, s, x, y, w, h, size, weight, cl, flags)
}

// textDisplay — крупные цифры и часы. В теме «Техно» это Tektur, иначе Segoe UI.
func (c canvas) textDisplay(s string, x, y, w, h, size float64, weight int, cl col, flags uintptr) {
	c.textFitFace(displayFace(), s, x, y, w, h, size, weight, cl, flags)
}

func (c canvas) textFitFace(face, s string, x, y, w, h, size float64, weight int, cl col, flags uintptr) {
	low := size * 0.78
	for size-0.5 >= low && c.measureFace(face, s, size, weight) > w {
		size -= 0.5
	}
	if probe != nil {
		tw := math.Min(w, c.measureFace(face, s, size, weight))
		tx := x
		if flags&DT_CENTER != 0 {
			tx += (w - tw) / 2
		}
		probe("text "+s, tx, y+size*0.24, tw, size)
	}
	c.textFace(face, s, x, y, w, h, size, weight, cl, flags|DT_END_ELLIPSIS)
}

// probe — в тестах собирает занятые прямоугольники, чтобы ловить наложения.
var probe func(name string, x, y, w, h float64)

func (c canvas) measure(s string, size float64, weight int) float64 {
	return c.measureFace(uiFace, s, size, weight)
}

func (c canvas) measureFace(face, s string, size float64, weight int) float64 {
	r := RECT{0, 0, 10000, 1000}
	call(pSelectObject, c.dc, font(face, size, weight))
	call(pDrawText, c.dc, wptr(s), ^uintptr(0), uintptr(unsafe.Pointer(&r)), DT_SINGLELINE|DT_NOPREFIX|DT_CALCRECT)
	return float64(r.Right-r.Left) / scale
}

func (c canvas) measureDisplay(s string, size float64, weight int) float64 {
	return c.measureFace(displayFace(), s, size, weight)
}

func (c canvas) clip(x, y, w, h float64) {
	r := c.rect(x, y, w, h)
	call(pIntersectClipRect, c.dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	call(pGdipSetClipRect, c.g, f32(px(x)), f32(px(y)), f32(px(w)), f32(px(h)), 0)
}

func (c canvas) unclip() {
	call(pSelectClipRgn, c.dc, 0)
	call(pGdipResetClip, c.g)
}
