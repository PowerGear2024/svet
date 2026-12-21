package main

// Живой фон карточки: мягкие огоньки медленно плавают позади содержимого,
// в цвете состояния (свет есть / отключение). Каждый огонёк — гладкое радиальное
// пятно с субпиксельным положением: движется без ступенек и без резких краёв.

import "math"

type sprite struct {
	x, y, r, a float64 // центр и радиус в логических единицах, a — сила 0..1
	cl         col
}

func ambientSprites(w, h, t float64, cl col) []sprite {
	n := 3
	if w >= 300 {
		n = 4
	}
	out := make([]sprite, 0, n*2)
	for i := 0; i < n; i++ {
		ph := float64(i) * 1.9
		r := math.Min(h, 170) * (0.24 + 0.08*float64(i%2))
		x := w*(0.14+0.72*float64(i)/float64(n-1)) + math.Sin(t*0.31+ph)*w*0.07
		y := h*(0.5+0.24*math.Sin(t*0.23+ph*1.3)) + math.Sin(t*0.43+ph)*h*0.06
		br := 0.5 + 0.5*math.Sin(t*0.9+ph) // «дыхание»
		out = append(out,
			sprite{x, y, r, 0.15 + 0.08*br, cl},
			sprite{x, y, r * 0.36, 0.12 + 0.10*br, lighten(cl, 0.45)})
	}
	return out
}
