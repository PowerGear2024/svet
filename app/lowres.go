package main

// Сияние на фоне — мягкие пятна без чётких краёв. Рисуем их в маленькую картинку
// (в 4 раза меньше) и растягиваем со сглаживанием: глазу не отличить, а кадр
// считается в разы быстрее — хватает на 120 кадров в секунду.

import "unsafe"

var (
	pGdipCreateBitmapFromScan0   = gdiplus.NewProc("GdipCreateBitmapFromScan0")
	pGdipGetImageGraphicsContext = gdiplus.NewProc("GdipGetImageGraphicsContext")
	pGdipDisposeImage            = gdiplus.NewProc("GdipDisposeImage")
	pGdipSetInterpolationMode    = gdiplus.NewProc("GdipSetInterpolationMode")
	pGdipDrawImageRectRect       = gdiplus.NewProc("GdipDrawImageRectRect")
	pGdipTranslateWorldTransform = gdiplus.NewProc("GdipTranslateWorldTransform")
)

const (
	lowDiv = 4.0 // во сколько раз меньше
	lowPad = 2   // запас по краям, чтобы растянутые края не темнели
)

type lowBmp struct {
	img  uintptr
	w, h int
}

var lowCache = map[[2]int]*lowBmp{}

// lowres рисует draw в уменьшенную картинку и растягивает её на W×H (логические единицы).
func (c canvas) lowres(W, H float64, draw func(c canvas)) {
	if safeMode {
		draw(c)
		return
	}
	pw, ph := px(W), px(H)
	bw, bh := int(pw/lowDiv)+1+2*lowPad, int(ph/lowDiv)+1+2*lowPad
	key := [2]int{bw, bh}
	b := lowCache[key]
	if b == nil {
		if len(lowCache) > 6 { // размеры меняются при анимации высоты — не копим
			for k, v := range lowCache {
				call(pGdipDisposeImage, v.img)
				delete(lowCache, k)
			}
		}
		b = &lowBmp{w: bw, h: bh}
		// 0xE200B — 32 бита, предумноженная прозрачность
		call(pGdipCreateBitmapFromScan0, uintptr(bw), uintptr(bh), 0, 0xE200B, 0, uintptr(unsafe.Pointer(&b.img)))
		if b.img == 0 {
			draw(c) // не получилось — рисуем как раньше
			return
		}
		lowCache[key] = b
	}
	var g uintptr
	call(pGdipGetImageGraphicsContext, b.img, uintptr(unsafe.Pointer(&g)))
	call(pGdipSetSmoothingMode, g, 4)
	call(pGdipTranslateWorldTransform, g, f32(lowPad), f32(lowPad), 0)
	old := scale
	scale = old / lowDiv
	draw(canvas{0, g})
	scale = old
	call(pGdipDeleteGraphics, g)

	call(pGdipSetInterpolationMode, c.g, 6) // HighQualityBilinear
	call(pGdipDrawImageRectRect, c.g, b.img,
		f32(0), f32(0), f32(pw), f32(ph),
		f32(lowPad), f32(lowPad), f32(pw/lowDiv), f32(ph/lowDiv),
		2, 0, 0, 0) // UnitPixel
}
