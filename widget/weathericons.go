package main

// Растровые иконки погоды (встроены в exe). Детальный набор по кодам Yahoo
// (0..47 + na): это точнее 8 категорий condKind — различает морось/дождь/ливень,
// снег слабый/сильный, грозу день/ночь, перем. облачность день/ночь и т.д.
// Выбор иконки — прямо по коду WMO (ws.code) и признаку день/ночь (ws.isDay).
// Рисуются самим GDI+ (масштаб + альфа), слои виджета восстанавливают прозрачность
// так же, как у рисованных фигур. Если иконки нет — откат на векторную
// drawWeatherIcon, чтобы ничего не ломалось.

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"unsafe"
)

//go:embed wicons/*.png
var wiconFS embed.FS

var (
	pGdipCreateBitmapFromScan0 = gdiplus.NewProc("GdipCreateBitmapFromScan0")
	pGdipDrawImageRect         = gdiplus.NewProc("GdipDrawImageRect")
	pGdipSetInterpolationMode  = gdiplus.NewProc("GdipSetInterpolationMode")
)

// PixelFormat32bppARGB — 32-битный ARGB с прямой (непредумноженной) альфой.
const pixelFormat32bppARGB = 2498570

// wimg — загруженная GDI+-картинка. pix держим живым: GdipCreateBitmapFromScan0
// не копирует память, а ссылается на неё на всё время жизни картинки.
type wimg struct {
	h   uintptr // GpBitmap*
	pix []byte
}

var (
	wiconCache = map[int]*wimg{}
	wiconMiss  = map[int]bool{}
)

// wicon — код WMO (weather_code Open-Meteo) + день/ночь → номер иконки (0..47).
// -1 означает «нет подходящей» → откат на векторную иконку. У условий, где не
// видно солнца/луны (сплошная облачность, туман, обложной дождь/снег), день/ночь
// не влияет; у ясно/перем.облачно/ливней/гроз — свой дневной и ночной вариант.
func wicon(code int, day bool) int {
	switch code {
	case 0: // ясно
		if day {
			return 32
		}
		return 31
	case 1: // преимущ. ясно
		if day {
			return 34
		}
		return 33
	case 2: // переменная облачность
		if day {
			return 30
		}
		return 29
	case 3: // сплошная облачность
		return 26
	case 45, 48: // туман
		return 20
	case 51, 53, 55: // морось
		return 9
	case 56, 57: // ледяная морось
		return 8
	case 61: // слабый дождь
		return 11
	case 63: // дождь
		return 12
	case 65: // сильный дождь
		return 40
	case 66, 67: // ледяной дождь
		return 10
	case 71, 77: // слабый снег / снежные зёрна
		return 13
	case 73: // снег
		return 16
	case 75: // сильный снег
		return 43
	case 80: // слабые ливни
		if day {
			return 39
		}
		return 45
	case 81: // ливни
		return 11
	case 82: // сильные ливни
		return 40
	case 85: // слабые снежные ливни
		if day {
			return 41
		}
		return 46
	case 86: // сильные снежные ливни
		return 42
	case 95: // гроза
		if day {
			return 37
		}
		return 47
	case 96, 99: // гроза с градом
		return 3
	}
	return -1
}

// Пороги экстремумов для отдельных иконок (значения для климата Украины).
const (
	hotC      = 30.0 // жара, °C
	coldC     = -10.0 // мороз, °C
	windKmhHi = 40.0 // сильный ветер, км/ч
	gustKmhHi = 55.0 // шквал/порывы, км/ч
	blowWind  = 28.0 // ветер для метели, км/ч
	blowGust  = 40.0 // порывы для метели, км/ч
)

// wiconFor — иконка с учётом экстремумов поверх кода WMO. Приоритет: метель
// (снег + сильный ветер) → активные осадки/гроза/туман (иконка по коду) →
// в сухую погоду: шквал → жара → мороз → обычная иконка по коду. Так редкие
// явления получают выразительный значок, не перебивая реальные осадки.
func wiconFor(ws weatherState) int {
	if ws.cond == condSnow { // снег: при сильном ветре — метель
		if ws.gustKmh >= blowGust || ws.windKmh >= blowWind {
			return 15
		}
		return wicon(ws.code, ws.isDay)
	}
	// «Сухо» — только ясно/малооблачно/облачно: поверх них уместны жара/мороз/ветер.
	// Дождь, морось, гроза, туман оставляют иконку по коду (осадки важнее).
	dry := ws.cond == condClear || ws.cond == condPartly || ws.cond == condCloud
	if dry {
		if ws.gustKmh >= gustKmhHi || ws.windKmh >= windKmhHi {
			return 24 // шквалистый ветер
		}
		if ws.tempC >= hotC {
			return 36 // жара
		}
		if ws.tempC <= coldC {
			return 25 // сильный мороз
		}
	}
	return wicon(ws.code, ws.isDay)
}

// loadWIcon — загрузить (и закешировать) иконку по номеру. nil, если нет/ошибка.
func loadWIcon(n int) *wimg {
	if w, ok := wiconCache[n]; ok {
		return w
	}
	if wiconMiss[n] {
		return nil
	}
	data, err := wiconFS.ReadFile(fmt.Sprintf("wicons/%d.png", n))
	if err != nil {
		wiconMiss[n] = true
		return nil
	}
	w := decodeWImg(data)
	if w == nil {
		wiconMiss[n] = true
		return nil
	}
	wiconCache[n] = w
	return w
}

// decodeWImg — PNG → GDI+ bitmap (32bppARGB, прямая альфа). Переводим в BGRA
// (порядок байт Windows) с непредумноженной альфой — именно так ждёт 32bppARGB.
func decodeWImg(data []byte) *wimg {
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	b := im.Bounds()
	wdt, hgt := b.Dx(), b.Dy()
	if wdt <= 0 || hgt <= 0 {
		return nil
	}
	// Любой тип → NRGBA (прямая альфа), затем читаем .Pix (R,G,B,A по байтам).
	nr := image.NewNRGBA(image.Rect(0, 0, wdt, hgt))
	draw.Draw(nr, nr.Bounds(), im, b.Min, draw.Src)
	pix := make([]byte, wdt*hgt*4)
	for y := 0; y < hgt; y++ {
		so := y * nr.Stride
		do := y * wdt * 4
		for x := 0; x < wdt; x++ {
			r := nr.Pix[so]
			g := nr.Pix[so+1]
			bl := nr.Pix[so+2]
			a := nr.Pix[so+3]
			pix[do] = bl
			pix[do+1] = g
			pix[do+2] = r
			pix[do+3] = a
			so += 4
			do += 4
		}
	}
	var bmp uintptr
	call(pGdipCreateBitmapFromScan0, uintptr(wdt), uintptr(hgt), uintptr(wdt*4),
		pixelFormat32bppARGB, uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&bmp)))
	if bmp == 0 {
		return nil
	}
	return &wimg{h: bmp, pix: pix}
}

// image — нарисовать иконку n в прямоугольнике (x,y,w,h) в логических координатах.
// Возвращает false, если иконки нет (вызывающий рисует векторный откат).
func (c canvas) image(n int, x, y, w, h float64) bool {
	wi := loadWIcon(n)
	if wi == nil || wi.h == 0 {
		return false
	}
	call(pGdipSetInterpolationMode, c.g, 7) // HighQualityBicubic
	call(pGdipDrawImageRect, c.g, wi.h, f32(px(x)), f32(px(y)), f32(px(w)), f32(px(h)))
	return true
}
