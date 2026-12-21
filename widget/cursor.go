package main

// Курсор над виджетом: яркая молния с белым ядром, чёрной обводкой и мерцанием.
// Кадры крутятся по таймеру, пока указатель над окном.

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"unsafe"
)

const boltFrameN = 8

var (
	boltCursors [boltFrameN]uintptr
	boltTheme   int
	boltFrame   int
)

func cursorSize() (int, int) {
	w := int(call(pGetSystemMetrics, SM_CXCURSOR))
	h := int(call(pGetSystemMetrics, SM_CYCURSOR))
	if w < 32 {
		w = 32
	}
	if h < 32 {
		h = 32
	}
	return w, h
}

func boltShape(w, h int) (pts [][2]float64, hotX, hotY int) {
	cx, cy := float64(w)*0.50, float64(h)*0.54
	r := math.Min(float64(w), float64(h)) * 0.40
	raw := [][2]float64{{0.15, -1.0}, {-0.45, 0.15}, {-0.05, 0.15}, {-0.15, 1.0}, {0.45, -0.15}, {0.05, -0.15}}
	pts = make([][2]float64, len(raw))
	for i, p := range raw {
		pts[i] = [2]float64{cx + p[0]*r, cy + p[1]*r}
	}
	hotX = int(math.Round(pts[0][0]))
	hotY = int(math.Round(pts[0][1]))
	if hotX < 0 {
		hotX = 0
	}
	if hotY < 0 {
		hotY = 0
	}
	if hotX >= w {
		hotX = w - 1
	}
	if hotY >= h {
		hotY = h - 1
	}
	return pts, hotX, hotY
}

func pointInPoly(x, y float64, pts [][2]float64) bool {
	in := false
	j := len(pts) - 1
	for i := 0; i < len(pts); i++ {
		xi, yi := pts[i][0], pts[i][1]
		xj, yj := pts[j][0], pts[j][1]
		if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi+1e-12)+xi {
			in = !in
		}
		j = i
	}
	return in
}

func distToPoly(x, y float64, pts [][2]float64) float64 {
	best := 1e9
	j := len(pts) - 1
	for i := 0; i < len(pts); i++ {
		d := distToSeg(x, y, pts[j][0], pts[j][1], pts[i][0], pts[i][1])
		if d < best {
			best = d
		}
		j = i
	}
	return best
}

func distToSeg(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*dx + (py-ay)*dy) / l2
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func over(dstR, dstG, dstB, dstA, srcR, srcG, srcB, srcA float64) (float64, float64, float64, float64) {
	if srcA <= 0 {
		return dstR, dstG, dstB, dstA
	}
	sa, da := srcA/255, dstA/255
	na := sa + da*(1-sa)
	if na <= 0 {
		return 0, 0, 0, 0
	}
	return (srcR*sa + dstR*da*(1-sa)) / na,
		(srcG*sa + dstG*da*(1-sa)) / na,
		(srcB*sa + dstB*da*(1-sa)) / na,
		na * 255
}

func sparkleAt(fx, fy, cx, cy, arm float64) float64 {
	dx, dy := math.Abs(fx-cx), math.Abs(fy-cy)
	cross := math.Max(
		clamp01(1-dx/(arm*0.16))*clamp01(1-dy/arm),
		clamp01(1-dy/(arm*0.16))*clamp01(1-dx/arm),
	)
	diag := math.Max(
		clamp01(1-math.Abs(fx-cx-(fy-cy))/(arm*0.22))*clamp01(1-math.Hypot(fx-cx, fy-cy)/(arm*0.72)),
		clamp01(1-math.Abs(fx-cx+(fy-cy))/(arm*0.22))*clamp01(1-math.Hypot(fx-cx, fy-cy)/(arm*0.72)),
	)
	core := clamp01(1 - math.Hypot(fx-cx, fy-cy)/(arm*0.28))
	return math.Max(core, math.Max(cross, diag*0.85))
}

// boltPixels рисует кадр молнии в BGRA с предумноженной альфой.
func boltPixels(w, h, frame int, theme col) (pix []byte, hotX, hotY int) {
	pts, hotX, hotY := boltShape(w, h)
	pix = make([]byte, w*h*4)
	minSide := math.Min(float64(w), float64(h))
	glowR := minSide * 0.22
	outline := math.Max(1.6, minSide*0.07)
	coreW := outline + math.Max(1.1, minSide*0.045)
	phase := float64(frame%boltFrameN) / float64(boltFrameN)
	pulse := 0.72 + 0.28*math.Sin(phase*2*math.Pi)
	flash := frame%boltFrameN == 0 || frame%boltFrameN == 4
	body := mix(0xFFE566, 0xFFFDF2, pulse)
	if flash {
		body = 0xFFFFFF
	}
	rim := mix(theme, 0xFFFFFF, 0.35)
	sparks := [][2]float64{
		{0.16, 0.20}, {0.84, 0.26}, {0.18, 0.78}, {0.80, 0.70}, {0.52, 0.10}, {0.62, 0.88},
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			dist := distToPoly(fx, fy, pts)
			inside := pointInPoly(fx, fy, pts)
			signed := dist
			if inside {
				signed = -dist
			}
			cover := clamp01(0.6 - signed)
			var r, g, b, a float64

			if dist < glowR {
				ga := (1 - dist/glowR)
				ga *= ga
				halo := 0.35 + 0.65*pulse
				if flash {
					halo = 1
				}
				r, g, b, a = over(r, g, b, a, 255, 255, 255, ga*halo*150)
				r, g, b, a = over(r, g, b, a,
					float64((rim>>16)&0xff), float64((rim>>8)&0xff), float64(rim&0xff),
					ga*halo*170)
			}

			if cover > 0 {
				var cr, cg, cb col
				switch {
				case signed > -outline:
					cr, cg, cb = 0x08, 0x08, 0x0A
				case signed > -coreW:
					cr, cg, cb = (body>>16)&0xff, (body>>8)&0xff, body&0xff
				default:
					cr, cg, cb = 0xFF, 0xFF, 0xFF
				}
				r, g, b, a = over(r, g, b, a, float64(cr), float64(cg), float64(cb), cover*255)
			}

			for i, sp := range sparks {
				on := (frame + i*2) % boltFrameN
				if on > 2 {
					continue
				}
				str := 1.0 - float64(on)/3
				arm := minSide * (0.16 + 0.06*str)
				sv := sparkleAt(fx, fy, sp[0]*float64(w), sp[1]*float64(h), arm) * str
				if sv <= 0 {
					continue
				}
				r, g, b, a = over(r, g, b, a, 255, 255, 255, sv*255)
				r, g, b, a = over(r, g, b, a,
					float64((rim>>16)&0xff), float64((rim>>8)&0xff), float64(rim&0xff),
					sv*90)
			}

			if a < 1 {
				continue
			}
			i := (y*w + x) * 4
			aa := a / 255
			pix[i+0] = byte(math.Round(b * aa))
			pix[i+1] = byte(math.Round(g * aa))
			pix[i+2] = byte(math.Round(r * aa))
			pix[i+3] = byte(math.Round(a))
		}
	}
	return pix, hotX, hotY
}

func makeBoltCursor(frame int, theme col) uintptr {
	w, h := cursorSize()
	pix, hotX, hotY := boltPixels(w, h, frame, theme)
	bmi := BITMAPINFOHEADER{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits *byte
	dib := call(pCreateDIBSection, 0, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return 0
	}
	copy(unsafe.Slice(bits, w*h*4), pix)
	maskStride := ((w + 15) / 16) * 2
	maskBits := make([]byte, maskStride*h)
	mask := call(pCreateBitmap, uintptr(w), uintptr(h), 1, 1, uintptr(unsafe.Pointer(&maskBits[0])))
	if mask == 0 {
		call(pDeleteObject, dib)
		return 0
	}
	ii := ICONINFO{FIcon: 0, XHotspot: uint32(hotX), YHotspot: uint32(hotY), HbmMask: mask, HbmColor: dib}
	cur := call(pCreateIconIndirect, uintptr(unsafe.Pointer(&ii)))
	call(pDeleteObject, dib)
	call(pDeleteObject, mask)
	return cur
}

func currentBoltCursor() uintptr {
	if boltFrame < 0 || boltFrame >= boltFrameN {
		boltFrame = 0
	}
	return boltCursors[boltFrame]
}

func refreshBoltCursor() {
	th := cfgCopy().Theme
	if boltCursors[0] != 0 && boltTheme == th {
		return
	}
	theme := paletteOf(th).on
	var next [boltFrameN]uintptr
	for i := 0; i < boltFrameN; i++ {
		next[i] = makeBoltCursor(i, theme)
		if next[i] == 0 {
			for j := 0; j < i; j++ {
				call(pDestroyCursor, next[j])
			}
			return
		}
	}
	old := boltCursors
	boltCursors, boltTheme = next, th
	for i := 0; i < boltFrameN; i++ {
		if old[i] != 0 {
			call(pDestroyCursor, old[i])
		}
	}
}

func cursorOverWidget() bool {
	cx, cy := cursorPos()
	return cx >= winX && cy >= winY && cx < winX+winW && cy < winY+winH
}

func applyBoltCursor() {
	refreshBoltCursor()
	if cur := currentBoltCursor(); cur != 0 {
		call(pSetCursor, cur)
		return
	}
	call(pSetCursor, call(pLoadCursor, 0, 32512))
}

func tickBoltCursor() {
	refreshBoltCursor()
	over := cursorOverWidget() || dragging
	if !over {
		return
	}
	boltFrame = (boltFrame + 1) % boltFrameN
	if cur := currentBoltCursor(); cur != 0 {
		call(pSetCursor, cur)
	}
}

func freeBoltCursor() {
	for i := 0; i < boltFrameN; i++ {
		if boltCursors[i] != 0 {
			call(pDestroyCursor, boltCursors[i])
			boltCursors[i] = 0
		}
	}
	boltTheme, boltFrame = 0, 0
}

func writeBoltPreview(path string, theme col) error {
	w, h := 64, 64
	img := image.NewRGBA(image.Rect(0, 0, w*boltFrameN, h*2))
	bgs := [][3]byte{{0x0F, 0x1A, 0x0E}, {0xA3, 0xE6, 0x35}}
	for row, bg := range bgs {
		for frame := 0; frame < boltFrameN; frame++ {
			pix, _, _ := boltPixels(w, h, frame, theme)
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					si := (y*w + x) * 4
					di := ((row*h+y)*w*boltFrameN + frame*w + x) * 4
					a := int(pix[si+3])
					img.Pix[di+0] = byte(int(pix[si+2]) + int(bg[0])*(255-a)/255)
					img.Pix[di+1] = byte(int(pix[si+1]) + int(bg[1])*(255-a)/255)
					img.Pix[di+2] = byte(int(pix[si+0]) + int(bg[2])*(255-a)/255)
					img.Pix[di+3] = 255
				}
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
