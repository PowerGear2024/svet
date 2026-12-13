package main

// Превращение мини-виджета в окошко и обратно.
// Окошко (popL) само рисует переходный кадр: рамка плавно едет и растёт от места
// виджета к своему, содержимое окошка открывается из-под картинки виджета,
// а та тает. Закрытие — тот же путь назад. Направление можно сменить на полпути.

import (
	"math"
	"time"
	"unsafe"
)

const morphDur = 420 * time.Millisecond

var morph struct {
	on     bool      // идёт превращение
	docked bool      // окошко открыто из виджета: закроется — снова станет виджетом
	p      float64   // 0 — виджет, 1 — окошко
	dir    float64   // +1 раскрываемся, −1 сворачиваемся
	last   time.Time // прошлый кадр
}

const morphKey = 1 // ключ поверхности переходного кадра (не hwnd)

// canMorph — виджет на экране и анимации не выключены.
func canMorph() bool {
	return motionOn && miniL != nil && miniL.vis && miniL.a > 0.5 && !safeMode
}

// openFromMini — щелчок по виджету: он вырастает в окошко.
func openFromMini() { growPopup(true) }

// growPopup раскрывает виджет в попап. reset — обычный график;
// false — вид уже выбран (монитор), showPopup его не сбрасывает.
func growPopup(reset bool) {
	if !canMorph() {
		if reset {
			showPopup()
			return
		}
		hover = ""
		refreshMotion()
		if popL != nil {
			popL.show()
			call(pSetForegroundWindow, popHwnd)
		}
		return
	}
	if reset {
		showPopup()
	} else {
		hover = ""
		dropOpen = false
		placesOpen, rmArm = false, -1
		refreshMotion()
		popL.show()
		call(pSetForegroundWindow, popHwnd)
	}
	popL.a, popL.from = 1, 1 // прозрачность не анимируем — рамка растёт из виджета
	if !morph.on {
		morph.p = 0
	}
	morph.on, morph.docked, morph.dir, morph.last = true, true, 1, time.Now()
	// виджет сразу убираем: дальше его рисует переходный кадр
	miniL.shown, miniL.a, miniL.vis = false, 0, false
	call(pShowWindow, miniL.hwnd, SW_HIDE)
	popL.render()
	startAnim()
}

// morphClose — окошко прячется и сворачивается обратно в виджет; false — обычное исчезание.
func morphClose() bool {
	if !morph.docked || !motionOn || !miniOn() || safeMode {
		morph.docked, morph.on = false, false
		return false
	}
	if !morph.on {
		morph.p = 1
	}
	miniL.layout() // куда возвращаемся (виджет могли не двигать, но экран мог смениться)
	morph.on, morph.dir, morph.last = true, -1, time.Now()
	startAnim()
	return true
}

// morphStep продвигает превращение; true — ещё идёт.
func morphStep(now time.Time) bool {
	if !morph.on {
		return false
	}
	dt := float64(now.Sub(morph.last)) / float64(morphDur)
	morph.last = now
	morph.p = math.Max(0, math.Min(1, morph.p+morph.dir*dt))
	switch {
	case morph.dir > 0 && morph.p >= 1: // стали окошком
		morph.on = false
		popL.relayout()
		return false
	case morph.dir < 0 && morph.p <= 0: // снова виджет
		morph.on, morph.docked = false, false
		popL.a, popL.vis = 0, false
		if view == "alert" { // уведомление досмотрело свёртку — следующее открытие снова меню
			view, alertBack, alertAsk = "main", "", false
		}
		popupHidden()
		call(pShowWindow, popL.hwnd, SW_HIDE)
		miniL.layout()
		miniL.shown, miniL.vis, miniL.a, miniL.from = true, true, 1, 1
		miniL.render()
		call(pSetWindowPos, miniL.hwnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_SHOWWINDOW|SWP_NOSIZE|SWP_NOMOVE|SWP_NOACTIVATE)
		return false
	}
	return true
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

// renderMorph — переходный кадр окошка.
func renderMorph(l *lwin) {
	x, y, fs := composeMorph(l, miniL, morph.p)
	pt := POINT{int32(x), int32(y)}
	sz := SIZE{int32(fs.w), int32(fs.h)}
	src := POINT{}
	bl := blendFn{0, 0, 255, 1}
	call(pUpdateLayeredWindow, l.hwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), fs.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bl)), 2)
}

// lerpRect интерполирует прямоугольник. Общий край (левый или правый, верхний или
// нижний) остаётся на одном пикселе всю дорогу — округление ширины и координаты
// по отдельности иначе сдвигает его на пиксель.
func lerpRect(ax, ay, aw, ah, bx, by, bw, bh int, t float64) (x, y, w, h int) {
	w = int(math.Round(lerp(float64(aw), float64(bw), t)))
	h = int(math.Round(lerp(float64(ah), float64(bh), t)))
	switch {
	case ax+aw == bx+bw:
		x = ax + aw - w
	case ax == bx:
		x = ax
	default:
		x = int(math.Round(lerp(float64(ax), float64(bx), t)))
	}
	switch {
	case ay+ah == by+bh:
		y = ay + ah - h
	case ay == by:
		y = ay
	default:
		y = int(math.Round(lerp(float64(ay), float64(by), t)))
	}
	return
}

// composeMorph собирает кадр на полпути p (0 — виджет m, 1 — окошко l): место и картинка.
func composeMorph(l, m *lwin, p float64) (int, int, *surf) {
	e := easeIO(p)
	x, y, w, h := lerpRect(m.x, m.y, m.w, m.h, l.x, l.y, l.w, l.h, e)
	r := lerp(float64(S(18)), float64(S(24)), e)

	// обе картинки в полный размер: окошко и виджет
	ps := getSurf(l.hwnd, l.w, l.h)
	paintSurf(ps, l.draw, float64(S(l.radius())), l.noise(), l.inkTop())
	ms := getSurf(m.hwnd, m.w, m.h)
	paintSurf(ms, m.draw, float64(S(m.radius())), m.noise(), m.inkTop())
	fs := getSurf(morphKey, w, h)

	// Картинки прижаты к общему краю виджета и окошка, а не к левому верхнему углу кадра:
	// пока рамка растёт вверх от панели задач, низ картинки остаётся на низе виджета.
	right := stickRight(m.x, m.w, l.x, l.w)
	bottom := stickBottom(m.y, m.h, l.y, l.h)
	popDX, popDY := 0, 0
	miniDX, miniDY := 0, 0
	if right {
		popDX, miniDX = ps.w-w, ms.w-w
	}
	if bottom {
		popDY, miniDY = ps.h-h, ms.h-h
	}

	// виджет тает в первой половине пути, окошко проявляется из-под него
	ma := 1 - smooth(0, 0.2, e) // пока рамка почти с виджет — он и виден, потом быстро тает
	parallelRows(h, func(y0, y1 int) {
		for yy := y0; yy < y1; yy++ {
			fy := float64(yy) + 0.5
			dy := math.Max(math.Max(r-fy, fy-(float64(h)-r)), 0)
			syP, syM := yy+popDY, yy+miniDY
			for xx := 0; xx < w; xx++ {
				o := (yy*w + xx) * 4
				var px [4]float64
				if sx := xx + popDX; sx >= 0 && syP >= 0 && sx < ps.w && syP < ps.h {
					i := (syP*ps.w + sx) * 4
					for k := 0; k < 4; k++ {
						px[k] = float64(ps.pix[i+k])
					}
					px[3] = 255 // внутри рамки окошко непрозрачно (его скругление — ниже, своё)
				}
				if ma > 0 {
					if sx := xx + miniDX; sx >= 0 && syM >= 0 && sx < ms.w && syM < ms.h {
						i := (syM*ms.w + sx) * 4
						a := ma * float64(ms.pix[i+3]) / 255 // скруглённые углы виджета прозрачны
						for k := 0; k < 3; k++ {
							px[k] = px[k]*(1-a) + float64(ms.pix[i+k])*ma
						}
					}
				}
				cov := 1.0
				if dy > 0 {
					fx := float64(xx) + 0.5
					if dx := math.Max(math.Max(r-fx, fx-(float64(w)-r)), 0); dx > 0 {
						cov = math.Max(0, math.Min(1, r-math.Hypot(dx, dy)+0.5))
					}
				}
				for k := 0; k < 4; k++ {
					fs.pix[o+k] = byte(px[k]*cov + 0.5)
				}
			}
		}
	})
	return x, y, fs
}

// smooth — плавная ступенька от a до b.
func smooth(a, b, x float64) float64 {
	t := math.Max(0, math.Min(1, (x-a)/(b-a)))
	return t * t * (3 - 2*t)
}
