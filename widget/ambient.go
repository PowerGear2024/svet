package main

// Живой фон карточки (позади содержимого), одинаково на всех 5 видах.
//   • нет света  → неспешно плавают «медузы», переливающиеся красным;
//   • есть свет  → мягкие светящиеся огоньки в цвете темы (лёгкий бокэ).
// Всё дёшево: мало фигур, низкая прозрачность, кадр считается из времени
// (без состояния). Углы карточки маскируются при финальном скруглении,
// поэтому фон не вылезает за скругление.

import "math"

func ambientTime() float64 {
	return float64(clock().UnixNano()) / 1e9
}

// ambientAlpha — общая прозрачность фона с учётом непрозрачности окна.
func ambientScale() float64 {
	op := cfgCopy().Opacity
	if op >= 40 && op < 100 {
		return float64(op) / 100
	}
	return 1
}

func drawAmbient(c canvas, w, h float64, v view) {
	t := ambientTime()
	k := ambientScale()
	// Лёгкие плавающие огоньки: цвет темы при свете, красные при отключении.
	drawOrbs(c, w, h, t, k, statusColor(v))
}

// drawOrbs — несколько мягких светящихся огоньков, медленно плавают и дышат.
// Дёшево: немного фигур, низкая прозрачность, кадр считается из времени.
func drawOrbs(c canvas, w, h, t, k float64, cl col) {
	n := 3
	if w >= 330 {
		n = 4
	}
	for i := 0; i < n; i++ {
		ph := float64(i) * 1.9
		r := h * (0.11 + 0.05*float64(i%2))
		cx := w*(0.16+0.68*float64(i)/math.Max(1, float64(n-1))) + math.Sin(t*0.28+ph)*w*0.05
		cy := h*(0.4+0.2*math.Sin(t*0.22+ph*1.3)) + math.Sin(t*0.4+ph)*h*0.05
		sh := 0.5 + 0.5*math.Sin(t*1.1+ph)
		c.glow(cx, cy, r, cl, uint8((20+14*sh)*k))
		c.circleA(cx, cy, r*0.32, lighten(cl, 0.4), uint8((26+14*sh)*k))
	}
}
