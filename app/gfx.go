package main

// Рисование: фигуры со сглаживанием через GDI+ (flat API), текст через GDI (ClearType),
// иконки — системный шрифт Segoe MDL2 Assets (есть в Windows 10 и 11).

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
	pGdipFillRectangle    = gdiplus.NewProc("GdipFillRectangle")
	pGdipCreatePen1       = gdiplus.NewProc("GdipCreatePen1")
	pGdipDeletePen        = gdiplus.NewProc("GdipDeletePen")
)

func gdipStart() {
	type input struct {
		Version                  uint32
		DebugEventCallback       uintptr
		SuppressBackgroundThread int32
		SuppressExternalCodecs   int32
	}
	in := input{Version: 1}
	var token uintptr
	call(pGdiplusStartup, uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&in)), 0)
}

// col — цвет 0xRRGGBB.
type col uint32

func (c col) ref() uintptr         { return uintptr((c>>16)&0xff | (c & 0xff00) | (c&0xff)<<16) }
func (c col) argb(a uint8) uintptr { return uintptr(uint32(a)<<24 | uint32(c)) }

// mix смешивает два цвета (t=0 → a, t=1 → b).
func mix(a, b col, t float64) col {
	ch := func(s uint) col {
		x := float64((a>>s)&0xff)*(1-t) + float64((b>>s)&0xff)*t
		return col(uint32(math.Round(x))) << s
	}
	return ch(16) | ch(8) | ch(0)
}

func f32(v float64) uintptr { return uintptr(math.Float32bits(float32(v))) }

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

func px(v float64) float64 { return v * scale }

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

// round — скруглённый прямоугольник (r = h/2 даёт «таблетку»).
func (c canvas) round(x, y, w, h, r float64, cl col) { c.roundA(x, y, w, h, r, cl, 255) }

func (c canvas) roundA(x, y, w, h, r float64, cl col, a uint8) {
	p := c.path(x, y, w, h, r)
	b := c.brush(cl, a)
	call(pGdipFillPath, c.g, b, p)
	call(pGdipDeleteBrush, b)
	call(pGdipDeletePath, p)
}

func (c canvas) pill(x, y, w, h float64, cl col) { c.round(x, y, w, h, h/2, cl) }

func (c canvas) circle(cx, cy, r float64, cl col) {
	b := c.brush(cl, 255)
	call(pGdipFillEllipse, c.g, b, f32(px(cx-r)), f32(px(cy-r)), f32(px(2*r)), f32(px(2*r)))
	call(pGdipDeleteBrush, b)
}

func (c canvas) fill(x, y, w, h float64, cl col) {
	b := c.brush(cl, 255)
	call(pGdipFillRectangle, c.g, b, f32(px(x)), f32(px(y)), f32(px(w)), f32(px(h)))
	call(pGdipDeleteBrush, b)
}

func (c canvas) rect(x, y, w, h float64) RECT {
	return RECT{int32(S(x)), int32(S(y)), int32(S(x + w)), int32(S(y + h))}
}

var fonts = map[string]uintptr{}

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
	fSemibold = 600
	fBold     = 700
	uiFace    = "Segoe UI"
	iconFace  = "Segoe MDL2 Assets"
)

func (c canvas) textF(s string, x, y, w, h float64, face string, size float64, weight int, cl col, flags uintptr) {
	call(pGdipFlush, c.g, 1)
	r := c.rect(x, y, w, h)
	call(pSelectObject, c.dc, font(face, size, weight))
	call(pSetTextColor, c.dc, cl.ref())
	call(pDrawText, c.dc, wptr(s), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|DT_NOPREFIX)
}

func (c canvas) text(s string, x, y, w, h, size float64, weight int, cl col, flags uintptr) {
	c.textF(s, x, y, w, h, uiFace, size, weight, cl, flags)
}

// glyph — значок из Segoe MDL2 Assets по центру прямоугольника.
func (c canvas) glyph(code rune, x, y, w, h, size float64, cl col) {
	c.textF(string(code), x, y, w, h, iconFace, size, fRegular, cl, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
}

// Значки Segoe MDL2 Assets.
const (
	icSettings = ''
	icRefresh  = ''
	icChevron  = ''
	icBack     = ''
	icPin      = '\uE718'
	icPinned   = '\uE840'
	icBattery  = '\uE83F'
	icClose    = ''
	icWarning  = ''
	icCheck    = ''
	icCalendar = ''
	icPower    = ''
	icSearch   = '\uE721'
)

// ---------- градиенты, свечение, дуги ----------

var (
	pGdipCreateLineBrush         = gdiplus.NewProc("GdipCreateLineBrush")
	pGdipSetLinePresetBlend      = gdiplus.NewProc("GdipSetLinePresetBlend")
	pGdipAddPathEllipse          = gdiplus.NewProc("GdipAddPathEllipse")
	pGdipCreatePathGradientPath  = gdiplus.NewProc("GdipCreatePathGradientFromPath")
	pGdipSetPathGradientCenter   = gdiplus.NewProc("GdipSetPathGradientCenterColor")
	pGdipSetPathGradientSurround = gdiplus.NewProc("GdipSetPathGradientSurroundColorsWithCount")
	pGdipSetPathGradientSigma    = gdiplus.NewProc("GdipSetPathGradientSigmaBlend")
	pGdipSetPenStartCap          = gdiplus.NewProc("GdipSetPenStartCap")
	pGdipSetPenEndCap            = gdiplus.NewProc("GdipSetPenEndCap")
)

type pointF struct{ X, Y float32 }

// gstop — точка градиента: позиция 0..1, цвет, прозрачность.
type gstop struct {
	pos float64
	c   col
	a   uint8
}

func (c canvas) lineBrush(x1, y1, x2, y2 float64, st []gstop) uintptr {
	p1 := pointF{float32(px(x1)), float32(px(y1))}
	p2 := pointF{float32(px(x2)), float32(px(y2))}
	if p1 == p2 {
		p2.Y += 1
	}
	var b uintptr
	call(pGdipCreateLineBrush, uintptr(unsafe.Pointer(&p1)), uintptr(unsafe.Pointer(&p2)),
		st[0].c.argb(st[0].a), st[len(st)-1].c.argb(st[len(st)-1].a), 3, uintptr(unsafe.Pointer(&b)))
	if len(st) > 2 {
		cs := make([]uint32, len(st))
		ps := make([]float32, len(st))
		for i, s := range st {
			cs[i], ps[i] = uint32(s.c.argb(s.a)), float32(s.pos)
		}
		call(pGdipSetLinePresetBlend, b, uintptr(unsafe.Pointer(&cs[0])), uintptr(unsafe.Pointer(&ps[0])), uintptr(len(st)))
	}
	return b
}

// gradRound — скруглённый прямоугольник с линейным градиентом от (x1,y1) к (x2,y2).
func (c canvas) gradRound(x, y, w, h, r, x1, y1, x2, y2 float64, st ...gstop) {
	p := c.path(x, y, w, h, r)
	b := c.lineBrush(x1, y1, x2, y2, st)
	call(pGdipFillPath, c.g, b, p)
	call(pGdipDeleteBrush, b)
	call(pGdipDeletePath, p)
}

// blob — мягкое размытое пятно (радиальный градиент к прозрачному краю).
func (c canvas) blob(cx, cy, rx, ry float64, cl col, a uint8) {
	var p uintptr
	call(pGdipCreatePath, 0, uintptr(unsafe.Pointer(&p)))
	call(pGdipAddPathEllipse, p, f32(px(cx-rx)), f32(px(cy-ry)), f32(px(2*rx)), f32(px(2*ry)))
	var b uintptr
	call(pGdipCreatePathGradientPath, p, uintptr(unsafe.Pointer(&b)))
	call(pGdipSetPathGradientCenter, b, cl.argb(a))
	sc := uint32(cl.argb(0))
	n := int32(1)
	call(pGdipSetPathGradientSurround, b, uintptr(unsafe.Pointer(&sc)), uintptr(unsafe.Pointer(&n)))
	call(pGdipSetPathGradientSigma, b, f32(1), f32(1))
	call(pGdipFillPath, c.g, b, p)
	call(pGdipDeleteBrush, b)
	call(pGdipDeletePath, p)
}

func (c canvas) circleA(cx, cy, r float64, cl col, a uint8) {
	b := c.brush(cl, a)
	call(pGdipFillEllipse, c.g, b, f32(px(cx-r)), f32(px(cy-r)), f32(px(2*r)), f32(px(2*r)))
	call(pGdipDeleteBrush, b)
}

var pGdipDrawArc = gdiplus.NewProc("GdipDrawArc")

// arc — дуга окружности. Угол 0 — это 3 часа, дальше по часовой (как в GDI+).
func (c canvas) arc(cx, cy, r, start, sweep, width float64, cl col, a uint8) {
	if sweep <= 0 || r <= 0 {
		return
	}
	var pen uintptr
	call(pGdipCreatePen1, cl.argb(a), f32(px(width)), 2, uintptr(unsafe.Pointer(&pen)))
	call(pGdipSetPenStartCap, pen, 0) // плоские торцы, иначе соседние сектора слипаются
	call(pGdipSetPenEndCap, pen, 0)
	call(pGdipDrawArc, c.g, pen, f32(px(cx-r)), f32(px(cy-r)), f32(px(2*r)), f32(px(2*r)), f32(start), f32(sweep))
	call(pGdipDeletePen, pen)
}

func (c canvas) borderA(x, y, w, h, r float64, cl col, a uint8, width float64) {
	p := c.path(x, y, w, h, r)
	var pen uintptr
	call(pGdipCreatePen1, cl.argb(a), f32(px(width)), 2, uintptr(unsafe.Pointer(&pen)))
	call(pGdipDrawPath, c.g, pen, p)
	call(pGdipDeletePen, pen)
	call(pGdipDeletePath, p)
}

// measure — ширина строки в логических пикселях.
func (c canvas) measure(s string, size float64, weight int) float64 {
	r := RECT{0, 0, 10000, 1000}
	call(pSelectObject, c.dc, font(uiFace, size, weight))
	call(pDrawText, c.dc, wptr(s), ^uintptr(0), uintptr(unsafe.Pointer(&r)), DT_SINGLELINE|DT_NOPREFIX|0x400 /*DT_CALCRECT*/)
	return float64(r.Right-r.Left) / scale
}

var pGdipFillPolygon = gdiplus.NewProc("GdipFillPolygon")

// bolt — молния-логотип векторно, левый верхний угол (x,y), сторона size.
func (c canvas) bolt(x, y, size float64, cl col, a uint8) {
	pts := []pointF{}
	for _, p := range [][2]float64{{0.560, 0.020}, {0.110, 0.600}, {0.430, 0.600}, {0.330, 0.980}, {0.890, 0.385}, {0.565, 0.385}, {0.760, 0.020}} {
		pts = append(pts, pointF{float32(px(x + p[0]*size)), float32(px(y + p[1]*size))})
	}
	b := c.brush(cl, a)
	call(pGdipFillPolygon, c.g, b, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)), 0)
	call(pGdipDeleteBrush, b)
}

var (
	pIntersectClipRect = gdi32.NewProc("IntersectClipRect")
	pSelectClipRgn     = gdi32.NewProc("SelectClipRgn")
	pGdipSetClipRect   = gdiplus.NewProc("GdipSetClipRect")
	pGdipResetClip     = gdiplus.NewProc("GdipResetClip")
)

// clip ограничивает рисование прямоугольником (и фигуры, и текст).
func (c canvas) clip(x, y, w, h float64) {
	r := c.rect(x, y, w, h)
	call(pIntersectClipRect, c.dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	call(pGdipSetClipRect, c.g, f32(px(x)), f32(px(y)), f32(px(w)), f32(px(h)), 0)
}

func (c canvas) unclip() {
	call(pSelectClipRgn, c.dc, 0)
	call(pGdipResetClip, c.g)
}

var (
	pSaveDC              = gdi32.NewProc("SaveDC")
	pRestoreDC           = gdi32.NewProc("RestoreDC")
	pGdipSaveGraphics    = gdiplus.NewProc("GdipSaveGraphics")
	pGdipRestoreGraphics = gdiplus.NewProc("GdipRestoreGraphics")
)

// clipIn — сузить область рисования, не теряя внешнюю (например, прокрутку настроек);
// вернуть прежнюю — вызвать результат.
func (c canvas) clipIn(x, y, w, h float64) func() {
	var st uint32
	call(pGdipSaveGraphics, c.g, uintptr(unsafe.Pointer(&st)))
	saved := call(pSaveDC, c.dc)
	r := c.rect(x, y, w, h)
	call(pIntersectClipRect, c.dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	call(pGdipSetClipRect, c.g, f32(px(x)), f32(px(y)), f32(px(w)), f32(px(h)), 1) // Intersect
	return func() {
		call(pRestoreDC, c.dc, saved)
		call(pGdipRestoreGraphics, c.g, uintptr(st))
	}
}
