// Package boltart рисует значок-молнию через поле расстояний (SDF):
// чёткие сглаженные края на любом размере — от 16 до 256 пикселей.
package boltart

import (
	"image"
	"image/color"
	"math"
)

// Молния в единичном квадрате (по часовой стрелке).
var bolt = [][2]float64{
	{0.560, 0.020}, {0.110, 0.600}, {0.430, 0.600}, {0.330, 0.980},
	{0.890, 0.385}, {0.565, 0.385}, {0.760, 0.020},
}

// sdPoly — знаковое расстояние до многоугольника (минус внутри).
func sdPoly(p [][2]float64, x, y float64) float64 {
	d := math.Inf(1)
	inside := false
	for i, j := 0, len(p)-1; i < len(p); j, i = i, i+1 {
		ax, ay, bx, by := p[j][0], p[j][1], p[i][0], p[i][1]
		ex, ey := bx-ax, by-ay
		wx, wy := x-ax, y-ay
		t := math.Max(0, math.Min(1, (wx*ex+wy*ey)/(ex*ex+ey*ey)))
		dx, dy := wx-ex*t, wy-ey*t
		d = math.Min(d, dx*dx+dy*dy)
		if (ay > y) != (by > y) && x < ex*(y-ay)/ey+ax {
			inside = !inside
		}
	}
	d = math.Sqrt(d)
	if inside {
		return -d
	}
	return d
}

// sdRoundRect — знаковое расстояние до скруглённого квадрата с центром 0.5.
func sdRoundRect(x, y, half, r float64) float64 {
	qx := math.Abs(x-0.5) - half + r
	qy := math.Abs(y-0.5) - half + r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

type rgba struct{ r, g, b, a float64 }

// over — наложение src поверх dst (непремультиплицированные цвета 0..1).
func over(dst, src rgba) rgba {
	a := src.a + dst.a*(1-src.a)
	if a == 0 {
		return rgba{}
	}
	f := func(s, d float64) float64 { return (s*src.a + d*dst.a*(1-src.a)) / a }
	return rgba{f(src.r, dst.r), f(src.g, dst.g), f(src.b, dst.b), a}
}

func hex(c uint32) rgba {
	return rgba{float64(c>>16&0xff) / 255, float64(c>>8&0xff) / 255, float64(c&0xff) / 255, 1}
}

func toImage(size int, px func(x, y float64) rgba) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for j := 0; j < size; j++ {
		for i := 0; i < size; i++ {
			c := px((float64(i)+0.5)/float64(size), (float64(j)+0.5)/float64(size))
			img.SetNRGBA(i, j, color.NRGBA{uint8(c.r*255 + 0.5), uint8(c.g*255 + 0.5), uint8(c.b*255 + 0.5), uint8(c.a*255 + 0.5)})
		}
	}
	return img
}

// Tray — голая молния цвета fill (0xRRGGBB) с тонкой тёмной обводкой,
// чтобы читалась и на светлой, и на тёмной панели задач.
func Tray(size int, fill uint32) *image.NRGBA {
	px := 1 / float64(size) // один пиксель в единицах квадрата
	outline := math.Max(1.0, float64(size)/20) * px
	fc := hex(fill)
	return toImage(size, func(x, y float64) rgba {
		// небольшой отступ, чтобы обводка не обрезалась
		const k = 0.96
		u := 0.5 + (x-0.5)/k
		v := 0.5 + (y-0.5)/k
		d := sdPoly(bolt, u, v) * k
		ol := rgba{0.05, 0.05, 0.07, 0.55 * clamp01(0.5-(d-outline)/px)}
		f := fc
		f.a = clamp01(0.5 - d/px)
		return over(ol, f)
	})
}

// App — значок приложения: скруглённая плитка с градиентом и жёлтая молния с тенью.
func App(size int) *image.NRGBA {
	px := 1 / float64(size)
	top, bot := hex(0x4F46E5), hex(0x1E1B4B)
	yel, org := hex(0xFDE047), hex(0xF59E0B)
	return toImage(size, func(x, y float64) rgba {
		var c rgba
		// плитка
		dt := sdRoundRect(x, y, 0.44, 0.13)
		if a := clamp01(0.5 - dt/px); a > 0 {
			t := clamp01((y - 0.06) / 0.88)
			c = rgba{top.r*(1-t) + bot.r*t, top.g*(1-t) + bot.g*t, top.b*(1-t) + bot.b*t, a}
		}
		// молния в центре плитки
		k := 0.60
		u := 0.5 + (x-0.5)/k
		v := 0.5 + (y-0.5)/k
		// тень
		ds := sdPoly(bolt, u, v-0.035/k) * k
		if sa := 0.35 * clamp01(1-ds/0.05); sa > 0 && dt < 0 {
			c = over(c, rgba{0, 0, 0.05, sa})
		}
		d := sdPoly(bolt, u, v) * k
		if a := clamp01(0.5 - d/px); a > 0 {
			t := clamp01(v)
			c = over(c, rgba{yel.r*(1-t) + org.r*t, yel.g*(1-t) + org.g*t, yel.b*(1-t) + org.b*t, a})
		}
		return c
	})
}

// TrayFX — молния с эффектами для анимации: мягкий ореол свечения glow (0..1)
// и подсветка lift (0..1 — насколько цвет «вспыхивает» к белому).
func TrayFX(size int, fill uint32, glow, lift float64) *image.NRGBA {
	px := 1 / float64(size)
	outline := math.Max(1.0, float64(size)/20) * px
	halo := math.Max(2.2, float64(size)*0.16) * px
	fc := hex(fill)
	fc = rgba{fc.r + (1-fc.r)*lift*0.45, fc.g + (1-fc.g)*lift*0.45, fc.b + (1-fc.b)*lift*0.45, 1}
	return toImage(size, func(x, y float64) rgba {
		const k = 0.90
		u := 0.5 + (x-0.5)/k
		v := 0.5 + (y-0.5)/k
		d := sdPoly(bolt, u, v) * k
		var c rgba
		if glow > 0 && d > 0 {
			t := clamp01(1 - d/halo)
			c = rgba{fc.r, fc.g, fc.b, glow * 0.6 * t * t}
		}
		c = over(c, rgba{0.05, 0.05, 0.07, (1 - glow*0.7) * 0.55 * clamp01(0.5-(d-outline)/px)})
		f := fc
		f.a = clamp01(0.5 - d/px)
		return over(c, f)
	})
}
