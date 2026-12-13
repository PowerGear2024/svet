package main

// Перетаскивание закреплённого окна мышкой: тянуть за любое пустое место.
// Окно плавно догоняет курсор (как на пружинке), на время переноса «приподнимается»:
// чуть прозрачнее и с подсветкой края. Отпущенное у края экрана — мягко прилипает к нему.
// Позиция запоминается; если окно открепить, оно возвращается к значку в трее.

import (
	"math"
	"time"
	"unsafe"
)

var (
	pSetCapture       = user32.NewProc("SetCapture")
	pReleaseCapture   = user32.NewProc("ReleaseCapture")
	pMonitorFromPoint = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfo   = user32.NewProc("GetMonitorInfoW")

	dragL               *lwin // какое окно тянут (закреплённое окошко или мини-виджет)
	dragging, dragMoved bool
	gliding             bool    // окно ещё едет к цели после отпускания
	dragStart           POINT   // курсор в момент нажатия
	dragFrom            POINT   // левый верхний угол окна в момент нажатия
	dragX, dragY        float64 // текущее (плавное) положение окна
	dragTX, dragTY      float64 // куда окно стремится
	dragLast            time.Time
	liftT0              time.Time // начало «подъёма» или «опускания» окна
	dragPush            float64   // 0..1: насколько сильно окно тянут за край экрана (цель)
	dragPushV           float64   // то же, плавно — для красных краёв
)

const (
	WM_LBUTTONDOWN = 0x0201
	snapDist       = 28.0 // на каком расстоянии от края окно прилипает
)

func cursorPos() POINT {
	var pt POINT
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	return pt
}

// dragBegin — нажатие на пустом месте окна l.
func dragBegin(l *lwin) {
	if gliding && dragL != l {
		return // другое окно ещё доезжает
	}
	dragL, dragging, dragMoved = l, true, false
	dragStart, dragFrom = cursorPos(), POINT{int32(l.x), int32(l.y)}
	if !gliding {
		dragX, dragY = float64(l.x), float64(l.y)
	}
	call(pSetCapture, l.hwnd)
}

func dragMove() {
	pt := cursorPos()
	dx, dy := pt.X-dragStart.X, pt.Y-dragStart.Y
	if !dragMoved && abs32(dx) < int32(S(4)) && abs32(dy) < int32(S(4)) {
		return // дрожание руки — ещё не перетаскивание
	}
	if !dragMoved {
		dragMoved, liftT0 = true, time.Now()
	}
	rx, ry := int(dragFrom.X+dx), int(dragFrom.Y+dy)
	x, y := clampToScreen(rx, ry, dragL.w, dragL.h)
	// за край экрана окно не пускаем: тянут сильнее — чуть поддаётся (как резинка), края краснеют
	ox, oy := float64(rx-x), float64(ry-y)
	if o := math.Hypot(ox, oy); o > 0 {
		give := float64(S(10)) * (1 - math.Exp(-o/float64(S(40))))
		x += int(math.Round(ox / o * give))
		y += int(math.Round(oy / o * give))
		dragPush = math.Min(1, o/float64(S(70)))
	} else {
		dragPush = 0
	}
	dragTX, dragTY = float64(x), float64(y)
	gliding, dragLast = true, time.Now()
	startAnim()
}

// dragEnd — отпустили кнопку; true — это было перетаскивание, а не клик.
func dragEnd() bool {
	if !dragging {
		return false
	}
	dragging = false
	call(pReleaseCapture)
	dragPush = 0 // отпустили — возвращается на место, красное гаснет
	if dragMoved {
		x, y := clampToScreen(int(dragTX), int(dragTY), dragL.w, dragL.h)
		x, y = snapToEdges(x, y, dragL.w, dragL.h)
		dragTX, dragTY = float64(x), float64(y)
		liftT0 = time.Now()
		startAnim()
	}
	return dragMoved
}

// dragStep — кадр плавного движения окна; true — ещё движется.
func dragStep(now time.Time) bool {
	if !gliding || dragL == nil || !dragL.vis {
		gliding = false
		if dragPushV > 0 { // доехало, а красное ещё гаснет
			dragPushV = math.Max(0, dragPushV-now.Sub(dragLast).Seconds()*4)
			dragLast = now
			return dragPushV > 0
		}
		return false
	}
	dt := now.Sub(dragLast).Seconds()
	dragLast = now
	dt = math.Min(dt, 0.05)
	k := 1 - math.Exp(-dt*22) // пружинка: чем дальше цель, тем быстрее догоняет
	if !motionOn {
		k = 1
	}
	dragX += (dragTX - dragX) * k
	dragY += (dragTY - dragY) * k
	dragPushV += (dragPush - dragPushV) * (1 - math.Exp(-dt*14))
	if dragPush == 0 && dragPushV < 0.01 {
		dragPushV = 0
	}
	if !dragging && math.Abs(dragTX-dragX) < 0.5 && math.Abs(dragTY-dragY) < 0.5 {
		dragX, dragY, gliding = dragTX, dragTY, false
		mu.Lock()
		if dragL == miniL {
			pillY := int(dragY) + dragL.h - S(miniH)
			if pillY < int(dragY) {
				pillY = int(dragY)
			}
			cfg.MiniX, cfg.MiniY, cfg.MiniPos = int(dragX), pillY, true
		} else {
			cfg.PinX, cfg.PinY, cfg.PinPos = int(dragX), int(dragY), true
		}
		saveJSON("config.json", cfg)
		mu.Unlock()
	}
	dragL.x, dragL.y = int(math.Round(dragX)), int(math.Round(dragY))
	dragL.fade()
	return gliding || dragLift() > 0 || dragPushV > 0
}

// dragLift — насколько окно «приподнято» (0..1): плавно при захвате и отпускании.
func dragLift() float64 {
	if liftT0.IsZero() {
		return 0
	}
	if dragging && dragMoved {
		return animP(liftT0, 180*time.Millisecond)
	}
	return 1 - animP(liftT0, 260*time.Millisecond)
}

// drawLift — подсветка края приподнятого окна w (радиус скругления r).
func drawLift(c canvas, w *lwin, W, H, r float64) {
	drawLiftBox(c, w, 0, 0, W, H, r)
}

// drawLiftBox — то же, но прямоугольник плашки может стоять ниже верха окна.
func drawLiftBox(c canvas, w *lwin, x, y, W, H, r float64) {
	l := dragLift()
	if w != dragL {
		return
	}
	if p := dragPushV; p > 0 { // упёрлись в край экрана — красные края
		c.borderA(x+0.5, y+0.5, W-1, H-1, r, cRed, uint8(240*p), 1.8)
		c.borderA(x+2, y+2, W-4, H-4, r-2, cRed, uint8(90*p), 3.5)
		l *= 1 - p
	}
	if l <= 0 {
		return
	}
	c.borderA(x+0.5, y+0.5, W-1, H-1, r, cAccent, uint8(220*l), 1.6)
	c.borderA(x+2, y+2, W-4, H-4, r-2, cAccent, uint8(70*l), 3)
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

type monitorInfo struct {
	Size          uint32
	Monitor, Work RECT
	Flags         uint32
}

// workAreaAt — рабочая область монитора, на котором точка (без панели задач).
func workAreaAt(x, y int) RECT {
	pt := uint64(uint32(int32(x))) | uint64(uint32(int32(y)))<<32
	m := call(pMonitorFromPoint, uintptr(pt), 2 /*MONITOR_DEFAULTTONEAREST*/)
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if m == 0 || call(pGetMonitorInfo, m, uintptr(unsafe.Pointer(&mi))) == 0 {
		return workArea()
	}
	return mi.Work
}

// snapToEdges — у края экрана окно мягко прилипает к нему с отступом.
func snapToEdges(x, y, w, h int) (int, int) {
	wa := workAreaAt(x+w/2, y+h/2)
	m, d := S(12), S(snapDist)
	l, t, r, b := int(wa.Left)+m, int(wa.Top)+m, int(wa.Right)-m-w, int(wa.Bottom)-m-h
	switch {
	case abs(x-l) < d:
		x = l
	case abs(x-r) < d:
		x = r
	}
	switch {
	case abs(y-t) < d:
		y = t
	case abs(y-b) < d:
		y = b
	}
	return x, y
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// clampToScreen держит окно в рабочей области монитора (без панели задач):
// на панель «Пуск» оно не заезжает ни при перетаскивании, ни при запуске.
func clampToScreen(x, y, w, h int) (int, int) {
	return clampToWork(x, y, w, h, workAreaAt(x+w/2, y+h/2))
}

// clampToWork держит прямоугольник внутри уже известной рабочей области.
// Край впритык к границе области остаётся на месте — лишнего отступа нет.
func clampToWork(x, y, w, h int, wa RECT) (int, int) {
	if wa.Right <= wa.Left || wa.Bottom <= wa.Top {
		return x, y
	}
	x = max(int(wa.Left), min(x, int(wa.Right)-w))
	y = max(int(wa.Top), min(y, int(wa.Bottom)-h))
	return x, y
}
