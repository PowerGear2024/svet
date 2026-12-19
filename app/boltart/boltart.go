// Package boltart рисует значок-молнию через поле расстояний (SDF):
// чёткие сглаженные края на любом размере — от 16 до 256 пикселей.
package boltart

import (
	"image"
	"image/color"
	"math"
)

// Контур Lucide zap (24×24), приведённый к единичному квадрату.
// Это тот же силуэт, что рисуется в окне, только залитый для значка 16–256 px.
var bolt = [][2]float64{
	{0.167, 0.583}, {0.152, 0.582}, {0.138, 0.573}, {0.129, 0.560},
	{0.124, 0.546}, {0.125, 0.534}, {0.131, 0.520}, {0.547, 0.090},
	{0.557, 0.083}, {0.569, 0.084}, {0.579, 0.091}, {0.583, 0.103},
	{0.503, 0.360}, {0.500, 0.372}, {0.501, 0.386}, {0.507, 0.399},
	{0.515, 0.408}, {0.528, 0.415}, {0.542, 0.417}, {0.833, 0.417},
	{0.848, 0.418}, {0.862, 0.427}, {0.871, 0.440}, {0.876, 0.454},
	{0.875, 0.466}, {0.869, 0.480}, {0.453, 0.910}, {0.443, 0.917},
	{0.431, 0.916}, {0.421, 0.909}, {0.417, 0.897}, {0.498, 0.640},
	{0.500, 0.628}, {0.499, 0.614}, {0.493, 0.601}, {0.485, 0.592},
	{0.472, 0.585}, {0.458, 0.583},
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

// Mon — значок виджета-монитора в стиле «Світло»: тёмная скруглённая плитка
// с тонкой рамкой и зелёной молнией с мягким свечением. Тот же силуэт, что в окне.
func Mon(size int) *image.NRGBA {
	px := 1 / float64(size)
	grn := hex(0x34D399)
	bord := hex(0x2A3647)
	return toImage(size, func(x, y float64) rgba {
		var c rgba
		dt := sdRoundRect(x, y, 0.44, 0.15)
		if a := clamp01(0.5 - dt/px); a > 0 {
			t := clamp01((y - 0.06) / 0.88)
			top, bot := hex(0x151D2B), hex(0x0A0F17)
			c = rgba{top.r*(1-t) + bot.r*t, top.g*(1-t) + bot.g*t, top.b*(1-t) + bot.b*t, a}
		}
		// тонкая внутренняя рамка у края плитки
		bw := 1.6 * px
		if ring := clamp01(0.5 - (math.Abs(dt+bw)-bw)/px); ring > 0 {
			c = over(c, rgba{bord.r, bord.g, bord.b, ring * 0.85})
		}
		// молния с мягким свечением
		k := 0.62
		u := 0.5 + (x-0.5)/k
		v := 0.5 + (y-0.5)/k
		d := sdPoly(bolt, u, v) * k
		if d > 0 && dt < 0 {
			halo := math.Max(2.4, float64(size)*0.14) * px
			g := clamp01(1 - d/halo)
			c = over(c, rgba{grn.r, grn.g, grn.b, 0.45 * g * g})
		}
		if a := clamp01(0.5 - d/px); a > 0 {
			c = over(c, rgba{grn.r, grn.g, grn.b, a})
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
