package main

// Окна с попиксельной прозрачностью (UpdateLayeredWindow): сглаженные скругления,
// плавное появление и исчезание, живая анимация содержимого.

import (
	"math"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

var (
	pUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	pKillTimer           = user32.NewProc("KillTimer")
	pGdiFlush            = gdi32.NewProc("GdiFlush")
)

const (
	WS_EX_LAYERED = 0x00080000
	animTimer     = 2
)

type SIZE struct{ CX, CY int32 }

type blendFn struct{ Op, Flags, Alpha, Format byte }

// ---------- поверхность для рисования ----------

type surf struct {
	dc, dib, old uintptr
	pix          []byte
	w, h         int
}

var surfs = map[uintptr]*surf{}

func getSurf(key uintptr, w, h int) *surf {
	if s, ok := surfs[key]; ok {
		if s.w == w && s.h == h && s.dc != 0 {
			return s
		}
		if s.dc != 0 {
			call(pSelectObject, s.dc, s.old)
			call(pDeleteObject, s.dib)
			call(pDeleteDC, s.dc)
		}
		delete(surfs, key)
	}
	bmi := BITMAPINFOHEADER{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits *byte
	dib := call(pCreateDIBSection, 0, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	dc := call(pCreateCompatibleDC, 0)
	if dib == 0 || dc == 0 || bits == nil { // не разыменовываем нулевой указатель, если GDI отказал
		if dib != 0 {
			call(pDeleteObject, dib)
		}
		if dc != 0 {
			call(pDeleteDC, dc)
		}
		return &surf{w: w, h: h, pix: make([]byte, w*h*4)}
	}
	s := &surf{dc: dc, dib: dib, old: call(pSelectObject, dc, dib), w: w, h: h,
		pix: unsafe.Slice(bits, w*h*4)}
	surfs[key] = s
	return s
}

var grain [64 * 64]int8

func init() {
	seed := uint32(2463534242)
	for i := range grain {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		grain[i] = int8(int(seed%13) - 6)
	}
}

// paintSurf: рисунок → маска скруглённого окна и предумножение альфы.
func paintSurf(s *surf, draw func(canvas), radius float64, noise bool, inkTop int) {
	clear(s.pix)
	c := newCanvas(s.dc)
	draw(c)
	c.done()
	call(pGdiFlush)
	w, h, r := s.w, s.h, radius
	ri := int(math.Ceil(r))
	// скругление углов и зерно — по полосам строк, на всех ядрах процессора
	parallelRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := s.pix[y*w*4 : (y+1)*w*4]
			if inkTop > 0 && y < inkTop {
				// Над плашкой только чернила: точка, красный текст и тень. Пустое место прозрачно
				// и клики сквозь него уходят на обои.
				for x := 0; x < w; x++ {
					i := x * 4
					lum := row[i]
					if row[i+1] > lum {
						lum = row[i+1]
					}
					if row[i+2] > lum {
						lum = row[i+2]
					}
					if lum == 0 {
						row[i+3] = 0
						continue
					}
					a := 255
					if lum < 180 {
						a = int(lum)*3 + 48
						if a > 255 {
							a = 255
						}
					}
					row[i+3] = byte(a)
				}
				continue
			}
			fy := float64(y-inkTop) + 0.5
			pillH := float64(h - inkTop)
			dy := math.Max(math.Max(r-fy, fy-(pillH-r)), 0)
			g := grain[(y&63)*64 : (y&63)*64+64]
			for x := 0; x < w; x++ {
				i := x * 4
				if dy > 0 && (x < ri || x >= w-ri) { // скруглённый угол: сглаженный край
					fx := float64(x) + 0.5
					dx := math.Max(math.Max(r-fx, fx-(float64(w)-r)), 0)
					if dx > 0 {
						cov := math.Max(0, math.Min(1, r-math.Hypot(dx, dy)+0.5))
						if cov < 1 {
							row[i+0] = byte(float64(row[i+0]) * cov)
							row[i+1] = byte(float64(row[i+1]) * cov)
							row[i+2] = byte(float64(row[i+2]) * cov)
							row[i+3] = byte(255 * cov)
							continue
						}
					}
				}
				if noise {
					n := int(g[x&63])
					row[i+0] = clamp8(int(row[i+0]) + n)
					row[i+1] = clamp8(int(row[i+1]) + n)
					row[i+2] = clamp8(int(row[i+2]) + n)
				}
				row[i+3] = 255
			}
		}
	})
}

func clamp8(v int) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

// ---------- окно с анимацией ----------

type lwin struct {
	hwnd     uintptr
	activate bool
	draw     func(canvas)
	size     func() (float64, float64) // логические ширина и высота
	place    func(w, h int) (int, int) // экранные координаты левого верхнего угла
	radius   func() float64
	noise    func() bool

	shown   bool // куда идём: показать или спрятать
	vis     bool // окно на экране
	a, from float64
	t0      time.Time
	x, y    int
	w, h    int

	hFrom, hTo float64 // анимация высоты
	hT0        time.Time
}

var popL, alertL *lwin

func ease(p float64) float64 { return 1 - math.Pow(1-p, 3) }

func (l *lwin) offset() int { return int(math.Round((1 - ease(l.a)) * float64(S(14)))) }

func (l *lwin) layout() {
	wl, hl := l.size()
	if hl != l.hTo { // высота содержимого изменилась — едем к ней плавно, если окно уже на экране
		if l.vis && l.hTo > 0 && motionOn {
			l.hFrom, l.hT0 = l.curH(), time.Now()
		} else {
			l.hFrom, l.hT0 = hl, time.Time{}
		}
		l.hTo = hl
	}
	l.w, l.h = S(wl), S(l.curH())
	if (dragging || gliding) && l == dragL {
		return // окно сейчас тянут мышкой или оно ещё доезжает
	}
	l.x, l.y = l.place(l.w, l.h)
}

const heightDur = 280 * time.Millisecond

// curH — текущая (анимированная) логическая высота окна.
func (l *lwin) curH() float64 {
	if l.hT0.IsZero() {
		return l.hTo
	}
	p := float64(time.Since(l.hT0)) / float64(heightDur)
	if p >= 1 {
		l.hT0 = time.Time{}
		return l.hTo
	}
	return l.hFrom + (l.hTo-l.hFrom)*easeIO(p)
}

// resizing — идёт плавное изменение высоты.
func (l *lwin) resizing() bool { return !l.hT0.IsZero() }

// easeIO — плавный разгон и торможение.
func easeIO(p float64) float64 {
	if p < 0.5 {
		return 4 * p * p * p
	}
	return 1 - math.Pow(-2*p+2, 3)/2
}

// render перерисовывает содержимое и отдаёт его окну с текущей прозрачностью.
func (l *lwin) render() {
	if !l.vis {
		return
	}
	if l == popL && morph.on { // превращение из виджета или в виджет
		renderMorph(l)
		return
	}
	s := getSurf(l.hwnd, l.w, l.h)
	paintSurf(s, l.draw, float64(S(l.radius())), l.noise(), l.inkTop())
	pt := POINT{int32(l.x), int32(l.y + l.offset())}
	sz := SIZE{int32(l.w), int32(l.h)}
	src := POINT{}
	bl := blendFn{0, 0, l.alpha(), 1}
	call(pUpdateLayeredWindow, l.hwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), s.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bl)), 2)
}

// fade меняет только прозрачность и сдвиг — без перерисовки.
func (l *lwin) fade() {
	pt := POINT{int32(l.x), int32(l.y + l.offset())}
	bl := blendFn{0, 0, l.alpha(), 1}
	call(pUpdateLayeredWindow, l.hwnd, 0, uintptr(unsafe.Pointer(&pt)), 0, 0, 0, 0, uintptr(unsafe.Pointer(&bl)), 2)
}

func (l *lwin) show() {
	if l == popL && morph.on { // открыли снова на полпути к виджету — разворачиваемся
		morph.dir, morph.last = 1, time.Now()
	}
	l.layout()
	if !l.vis {
		l.a = 0
		l.vis = true
	}
	l.shown, l.from, l.t0 = true, l.a, time.Now()
	l.render()
	fl := uintptr(SWP_SHOWWINDOW | SWP_NOSIZE | SWP_NOMOVE)
	if !l.activate {
		fl |= SWP_NOACTIVATE
	}
	call(pSetWindowPos, l.hwnd, HWND_TOPMOST, 0, 0, 0, 0, fl)
	startAnim()
}

func (l *lwin) hide() {
	if !l.shown {
		return
	}
	if l == popL && morphClose() { // окошко открывали из виджета — сворачиваемся в него
		l.shown = false
		return
	}
	l.shown, l.from, l.t0 = false, l.a, time.Now()
	startAnim()
}

// relayout — содержимое изменило высоту: окно заново встаёт у того же края.
func (l *lwin) relayout() {
	if !l.vis {
		return
	}
	l.layout()
	l.render()
}

// step продвигает появление/исчезание; true — анимация ещё идёт.
func (l *lwin) step(now time.Time) bool {
	if l == popL && morph.on {
		return morphStep(now)
	}
	target, dur := 0.0, 170*time.Millisecond
	if l.shown {
		target, dur = 1, 240*time.Millisecond
	}
	if !l.vis || l.a == target {
		return false
	}
	p := math.Min(1, float64(now.Sub(l.t0))/float64(dur))
	l.a = l.from + (target-l.from)*ease(p)
	if p >= 1 {
		l.a = target
	}
	if l.a == 0 && !l.shown {
		call(pShowWindow, l.hwnd, SW_HIDE)
		l.vis = false
		if l == popL && view == "alert" {
			view, alertBack, alertAsk = "main", "", false
		}
		if l == popL {
			popupHidden()
		}
		return false
	}
	l.fade()
	return p < 1
}

var animOn bool

func startAnim() {
	if !animOn {
		animOn = true
		startFramePump()
	}
}

// animTick — кадр анимации (~60 раз в секунду, пока что-то движется).
func animTick() {
	now := time.Now()
	miniYield()
	busy := false
	for _, l := range []*lwin{popL, alertL, miniL} {
		if l == nil {
			continue
		}
		if l.step(now) {
			busy = true
		}
		if l.vis {
			busy = true
			if l.resizing() { // меняем высоту — каждый кадр, чтобы было плавно
				l.layout()
				l.render()
			} else { // живой фон, свечение, бегущая строка — каждый кадр монитора
				l.render()
			}
		}
	}
	if dragStep(now) {
		busy = true
	}
	if trayAnimTick(now) {
		busy = true
	}
	// Волна «Кола» живёт в этом же цикле и только пока кольцо на экране:
	// в «Шкале» и при спрятанном окне флаг ложный, отдельных кадров нет.
	if ringWaveActive() {
		busy = true
	}
	if !busy {
		animOn = false
		stopFramePump()
	}
}

func redraw(h uintptr) {
	switch h {
	case popHwnd:
		popL.render()
	case alertHwnd:
		alertL.render()
	case miniHwnd:
		miniL.render()
	}
}

// alpha — прозрачность кадра: при перетаскивании окно чуть «приподнимается» и светлеет насквозь.
// inkTop — пиксели над непрозрачной плашкой. У мини-виджета это подпись тревоги.
func (l *lwin) inkTop() int {
	if l == nil || miniL == nil || l != miniL {
		return 0
	}
	top := l.h - S(miniH)
	if top < 0 {
		return 0
	}
	return top
}

func (l *lwin) alpha() byte {
	a := 255 * l.a
	if l == dragL {
		a *= 1 - 0.1*dragLift()
	}
	return byte(math.Round(a))
}

// parallelRows делит строки картинки между ядрами процессора (маленькие — одним куском).
func parallelRows(h int, f func(y0, y1 int)) {
	n := min(runtime.NumCPU(), h/64)
	if n <= 1 || safeMode {
		f(0, h)
		return
	}
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		y0, y1 := h*i/n, h*(i+1)/n
		wg.Add(1)
		go func() {
			defer wg.Done()
			f(y0, y1)
		}()
	}
	wg.Wait()
}
