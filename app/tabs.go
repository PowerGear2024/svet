package main

import (
	"math"
	"strconv"
	"time"
)

// mainTab — вкладка верхнего ряда. id стабильный: 0 сегодня, 1 завтра, 2 неделя,
// 3 тревоги, 4 сторож. На экране видны только включённые модули.
type mainTab struct {
	id    int
	label string
}

func mainTabs() []mainTab {
	t := []mainTab{{0, tr("Сегодня")}, {1, tr("Завтра")}, {2, tr("Неделя")}}
	if alertOn() {
		t = append(t, mainTab{3, tr("Тревоги")})
	}
	if guardOn() {
		t = append(t, mainTab{4, tr("Сторож")})
	}
	return t
}

func tabPos(tabs []mainTab, id int) int {
	for i, t := range tabs {
		if t.id == id {
			return i
		}
	}
	return 0
}

func visibleTabIDs() []int {
	tabs := mainTabs()
	out := make([]int, len(tabs))
	for i, t := range tabs {
		out[i] = t.id
	}
	return out
}

func cycleTab(dir int) {
	ids := visibleTabIDs()
	if len(ids) == 0 {
		return
	}
	i := 0
	for j, id := range ids {
		if id == tab {
			i = j
		}
	}
	i = (i + dir) % len(ids)
	if i < 0 {
		i += len(ids)
	}
	switchTab(ids[i])
}

// tabRow раскладывает подписи и, если влезает, переключатель графика справа.
// Ширины можно чуть уменьшить (scale < 1), но не больше чем до 0.82 — иначе
// переключатель уезжает в подвал, а вкладки остаются читаемыми. Текст и зоны
// нажатия не пересекаются и не вылезают за [left, right].
func tabRow(widths []float64, left, right, toggleW, minGap, maxGap float64) (xs, ws []float64, toggleX float64, toggleOK bool, scale float64) {
	n := len(widths)
	scale = 1
	if n == 0 || right <= left {
		return
	}
	sum := 0.0
	for _, w := range widths {
		if w > 0 {
			sum += w
		}
	}
	gaps := 0.0
	if n > 1 {
		gaps = minGap * float64(n-1)
	}
	fitScale := func(span float64) float64 {
		if span <= gaps || sum <= 0 {
			return 0
		}
		if sum+gaps <= span+0.01 {
			return 1
		}
		return (span - gaps) / sum
	}
	place := func(spanRight float64, sc float64) ([]float64, []float64) {
		outW := make([]float64, n)
		for i, w := range widths {
			outW[i] = w * sc
		}
		used := 0.0
		for _, w := range outW {
			used += w
		}
		gap := minGap
		if n > 1 {
			g := (spanRight - left - used) / float64(n-1)
			if g < minGap {
				g = minGap
			}
			if g > maxGap {
				g = maxGap
			}
			gap = g
		}
		outX := make([]float64, n)
		x := left
		for i := range outW {
			outX[i] = x
			x += outW[i]
			if i+1 < n {
				x += gap
			}
		}
		return outX, outW
	}
	if toggleW > 0 {
		togX := right - toggleW
		if sc := fitScale(togX - minGap - left); sc >= 0.82 {
			xs, ws = place(togX-minGap, sc)
			return xs, ws, togX, true, sc
		}
	}
	sc := fitScale(right - left)
	if sc <= 0 {
		sc = 0.5
	}
	if sc > 1 {
		sc = 1
	}
	xs, ws = place(right, sc)
	return xs, ws, 0, false, sc
}

// dpiWidth — как GDI округляет ширину до физического пикселя и возвращает логическую.
func dpiWidth(logical, scale float64) float64 {
	if scale <= 0 {
		return logical
	}
	return math.Round(logical*scale) / scale
}

// drawMainTabs рисует только подписи вкладок. «Шкала | Коло» живёт в области графика,
// а ряд вкладок остаётся внутри компактной ширины без многоточия.
func drawMainTabs(c canvas, sk skin, W float64) {
	tabs := mainTabs()
	if len(tabs) == 0 {
		return
	}
	labels := make([]string, len(tabs))
	for i, t := range tabs {
		labels[i] = t.label
	}
	xs, ws, size := layoutMainTabs(labels, W, textW)
	if len(xs) != len(tabs) {
		return
	}
	up := animP(tabT0, 260*time.Millisecond)
	pi, oi := tabPos(tabs, tab), tabPos(tabs, tabOld)
	ux := xs[oi] + (xs[pi]-xs[oi])*up
	uw := ws[oi] + (ws[pi]-ws[oi])*up
	if len(xs) > 0 {
		c.blob(ux+uw/2, 201, uw/2+6, 5, auroraPal()[0], 140)
		c.pill(ux, 199, math.Max(uw, 8), 2, auroraPal()[0])
	}
	for i, t := range tabs {
		id := "tab" + strconv.Itoa(t.id)
		tc := col(0x8C93A6)
		if tab == t.id {
			tc = mix(tc, cWhite, up)
		} else if hover == id {
			tc = sk.sub
		}
		flags := uintptr(DT_SINGLELINE | DT_VCENTER)
		c.text(t.label, xs[i], 177, ws[i]+1, 20, size, fSemibold, tc, flags)
		pad := 4.0
		if i+1 < len(xs) {
			if g := (xs[i+1] - (xs[i] + ws[i])) / 2; g < pad {
				pad = math.Max(0, g)
			}
		}
		addHit(&popHits, c, xs[i]-pad, 170, ws[i]+2*pad, 34, id)
	}
}

// chartToggleInContent — переключатель графика только на «Сегодня» и «Завтра»,
// когда график вообще есть. Не в ряду вкладок.
func chartToggleInContent(tabID int, hasDay bool, q string) bool {
	return (tabID == 0 || tabID == 1) && hasDay && q != ""
}

const chartToggleW = 156.0

func chartToggleBox(contentX, contentW float64) (x, w float64) {
	return contentX + contentW - chartToggleW, chartToggleW
}

func scheduleChrome(d mainData) float64 {
	if chartToggleInContent(tab, d.hasDay, d.q) {
		return 34
	}
	return 0
}

func popupWidth() float64 { return popupW }

// tabTextWidth — ширина подписи. Если GDI не посчитал, оценка по числу букв.
func tabTextWidth(s string, size float64, measure func(string, float64, int) float64) float64 {
	if measure == nil {
		measure = textW
	}
	w := measure(s, size, fSemibold)
	if w > 0 && w < 4000 {
		return w
	}
	n := 0
	for range s {
		n++
	}
	return float64(n) * size * 0.62
}

// layoutMainTabs раскладывает подписи в компактной ширине окна.
// Сначала полный размер, затем чуть меньший шрифт. Окно из-за вкладок не растёт,
// подписи не обрезаются многоточием и не наезжают друг на друга.
func layoutMainTabs(labels []string, W float64, measure func(string, float64, int) float64) (xs, ws []float64, size float64) {
	if len(labels) == 0 || W <= 0 {
		return
	}
	left, right := 18.0, W-18
	for _, sz := range []float64{12, 11.5, 11, 10.5, 10, 9.5} {
		widths := make([]float64, len(labels))
		for i, lab := range labels {
			widths[i] = tabTextWidth(lab, sz, measure)
		}
		xs, ws, _, _, sc := tabRow(widths, left, right, 0, 4, 16)
		if len(xs) != len(labels) {
			continue
		}
		end := xs[len(xs)-1] + ws[len(ws)-1]
		ok := sc >= 0.999 && end <= right+0.2
		for i := range xs {
			if ws[i]+0.2 < widths[i] {
				ok = false
			}
			if i+1 < len(xs) && xs[i]+ws[i] > xs[i+1]+0.01 {
				ok = false
			}
			if xs[i] < left-0.01 {
				ok = false
			}
		}
		size = sz
		if ok {
			return xs, ws, sz
		}
	}
	return xs, ws, size
}
