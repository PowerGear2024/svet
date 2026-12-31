package main

// Окно настроек (правый клик по виджету): все настройки с живым превью и
// кнопкой «Применить». По ПКМ виджет плавно разворачивается в панель, а по
// закрытию — сворачивается обратно. Контролы — выпадающие списки, ползунок,
// переключатели; цвет — пресеты + кнопка случайного цвета из всей палитры.

import (
	"math"
	"syscall"
	"time"
	"unsafe"
)

var (
	pBitBlt         = gdi32.NewProc("BitBlt")
	pStretchBlt     = gdi32.NewProc("StretchBlt")
	pSetStretchMode = gdi32.NewProc("SetStretchBltMode")
	pValidateRect   = user32.NewProc("ValidateRect")
	pGetWindowRectS = user32.NewProc("GetWindowRect")
	pSetLayeredAttr = user32.NewProc("SetLayeredWindowAttributes")
	pRoundRectRgn   = gdi32.NewProc("CreateRoundRectRgn")
	pSetWindowRgn   = user32.NewProc("SetWindowRgn")
)

func applyRoundRgn(w, h int) {
	rr := S(16)
	if rr > w/2 {
		rr = w / 2
	}
	if rr > h/2 {
		rr = h / 2
	}
	rgn := call(pRoundRectRgn, 0, 0, uintptr(w+1), uintptr(h+1), uintptr(rr*2), uintptr(rr*2))
	if rgn != 0 {
		call(pSetWindowRgn, settings.hwnd, rgn, 1)
	}
}

type rectW struct{ left, top, right, bottom int32 }

const (
	srcCopy       = 0x00CC0020
	settingsClass = "SvetSettingsWnd"
	lwaAlpha      = 0x02
)

// логические размеры окна и сетки (компактно, но читабельно)
const (
	stW    = 392.0
	stH    = 590.0 // +ряд «Размер»
	stPad  = 16.0
	ctrlW  = 194.0
	rowH   = 26.0
	rowGap = 32.0
	sScale = 0.95 // лёгкое уменьшение; текст остаётся читаемым
)

func ctrlX() float64 { return stW - stPad - ctrlW }

type sctl struct {
	x0, y0, x1, y1 int32
	act, arg       int
}

const (
	aClose = iota + 1
	aApply
	aDrop
	aPick
	aSwatch
	aRandom
	aAutostart
	aSound
	aCalmBg
	aRefresh
	aUpdate
	aKeys
	aExit
)

const (
	fCity = iota
	fQueue
	fView
	fFont
	fNotify
)

var settings struct {
	hwnd       uintptr
	reg        bool
	pending    wconfig
	ctls       []sctl
	dropCtls   []sctl
	openField  int
	dropX      float64
	dropY      float64
	dropW      float64
	sldX0      int
	sldX1      int
	sldY0      int
	sldY1      int
	fsldX0     int
	fsldX1     int
	fsldY0     int
	fsldY1     int
	dragSld    int // 0 — нет, 1 — прозрачность, 2 — размер шрифта
	pw, ph     int // полный физический размер панели
	curW, curH int // текущий размер блита (для анимации)
	// анимация-морфинг
	anim           bool
	animT          float64
	animDir        int
	animLast       time.Time // время прошлого кадра анимации (для шага по времени)
	sx, sy, sw, sh int // стартовый прямоугольник (виджет)
	ex, ey         int // конечная позиция панели
	ssurf          *surf
	psurf          *surf
	// морфинг «виджет ⇄ панель» рисуется в ОКНЕ ВИДЖЕТА (как у тревоги): форма
	// тянется, надписи стоят, новое содержимое открывается светящейся волной.
	lay            layers // панель настроек как слой-пьеса (фон тянется, текст на месте)
	fromBuf        []byte // буфер кадра виджета (пьеса «from»)
	toSurf         *surf  // пьеса «to»: слой панели + впечённое превью виджета
}

func newLocalSurf(prev *surf, w, h int) *surf {
	if prev != nil && prev.w == w && prev.h == h && prev.dc != 0 {
		return prev
	}
	if prev != nil && prev.dc != 0 {
		call(pSelectObject, prev.dc, prev.old)
		call(pDeleteObject, prev.dib)
		call(pDeleteDC, prev.dc)
	}
	bmi := BITMAPINFOHEADER{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits *byte
	dib := call(pCreateDIBSection, 0, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	dc := call(pCreateCompatibleDC, 0)
	if dib == 0 || dc == 0 || bits == nil {
		return &surf{w: w, h: h, pix: make([]byte, w*h*4)}
	}
	return &surf{dc: dc, dib: dib, old: call(pSelectObject, dc, dib), w: w, h: h, pix: unsafe.Slice(bits, w*h*4)}
}

func fillRGB(s *surf, r, g, b byte) {
	for i := 0; i < len(s.pix); i += 4 {
		s.pix[i], s.pix[i+1], s.pix[i+2], s.pix[i+3] = b, g, r, 255
	}
}

func reg(x, y, w, h float64, act, arg int) {
	settings.ctls = append(settings.ctls, sctl{int32(S(x)), int32(S(y)), int32(S(x + w)), int32(S(y + h)), act, arg})
}

func spf(x, y float64) pointF { return pointF{float32(px(x)), float32(px(y))} }

// акцентный цвет ожидающих настроек: кастомный, если задан, иначе пресет.
func pendAccent() col {
	if settings.pending.Accent != 0 {
		return col(settings.pending.Accent & 0xFFFFFF)
	}
	return paletteOf(settings.pending.Theme).on
}

var rngState uint64

func randomAccent() uint32 {
	if rngState == 0 {
		rngState = uint64(clock().UnixNano()) | 1
	}
	rngState ^= rngState << 13
	rngState ^= rngState >> 7
	rngState ^= rngState << 17
	h := float64(rngState % 360)
	return uint32(hsv2col(h, 0.68, 0.93)) | 0x1000000 // верхний бит — «цвет задан»
}

// ---------- открытие / анимация ----------

func registerSettingsClass() {
	cur := call(pLoadCursor, 0, 32512)
	wc := WNDCLASSEX{
		Size:      uint32(unsafe.Sizeof(WNDCLASSEX{})),
		WndProc:   syscall.NewCallback(settingsWndProc),
		Instance:  call(pGetModuleHandle, 0),
		Cursor:    cur,
		ClassName: utf16(settingsClass),
	}
	call(pRegisterClassEx, uintptr(unsafe.Pointer(&wc)))
}

func widgetScreenRect() (x, y, w, h int) {
	if winHwnd == 0 {
		return winX, winY, winW, winH
	}
	var r rectW
	call(pGetWindowRectS, winHwnd, uintptr(unsafe.Pointer(&r)))
	return int(r.left), int(r.top), int(r.right - r.left), int(r.bottom - r.top)
}

func openSettings() {
	if settings.anim {
		return // идёт анимация открытия/закрытия — не перезапускаем морфинг с нуля
	}
	if !settings.reg {
		registerSettingsClass()
		settings.reg = true
	}
	settings.pending = cfgCopy()
	settings.pending.Autostart = autoOn.Load()
	settings.openField = -1

	savedScale := scale
	scale *= sScale
	settings.pw, settings.ph = S(stW), S(stH)
	scale = savedScale

	if settings.hwnd == 0 {
		settings.hwnd = call(pCreateWindowEx,
			WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_LAYERED,
			wptr(settingsClass), wptr("Настройки · Світло"), WS_POPUP,
			0, 0, uintptr(settings.pw), uintptr(settings.ph), 0, 0, call(pGetModuleHandle, 0), 0)
	}
	if settings.hwnd == 0 {
		return
	}

	// старт — прямоугольник виджета; конец — панель, выросшая из его центра.
	// Держим панель в рабочей области монитора, чтобы не налезать на панель задач.
	wx, wy, ww, wh := widgetScreenRect()
	wa := workAreaAt(wx+ww/2, wy+wh/2)
	gap := S(6)
	ex := wx + ww/2 - settings.pw/2
	ey := wy + wh/2 - settings.ph/2
	if ex+settings.pw > int(wa.Right)-gap {
		ex = int(wa.Right) - settings.pw - gap
	}
	if ex < int(wa.Left)+gap {
		ex = int(wa.Left) + gap
	}
	if ey+settings.ph > int(wa.Bottom)-gap {
		ey = int(wa.Bottom) - settings.ph - gap
	}
	if ey < int(wa.Top)+gap {
		ey = int(wa.Top) + gap
	}
	settings.sx, settings.sy, settings.sw, settings.sh = wx, wy, ww, wh
	settings.ex, settings.ey = ex, ey

	buildSettingsLay()   // панель как слой-пьеса — для морфинга в окне виджета
	renderSettingsSurf() // интерактивная панель (регистрирует ctls) — показать после морфинга

	// Окно настроек пока НЕ показываем: морфинг «виджет → панель» рисуется прямо в
	// окне виджета (как у тревоги) — форма тянется, текст на месте, содержимое
	// открывается светящейся волной. Готовую панель покажем в конце (animTick).
	widgetHidden = false
	widgetMorphAlpha = 1.0
	settings.anim, settings.animT, settings.animDir = true, 0, 1
	settings.animLast = time.Now()
}

func closeSettings() {
	if settings.hwnd == 0 {
		return
	}
	if settings.anim && settings.animDir < 0 {
		return
	}
	buildSettingsLay() // панель могла измениться за сеанс — пересобрать пьесу для морфинга
	// Обратный морфинг «панель → виджет» рисуется в окне виджета: показываем виджет,
	// прячем окно настроек.
	widgetHidden = false
	widgetMorphAlpha = 1.0
	call(pShowWindow, winHwnd, SW_SHOWNOACTIVATE)
	call(pShowWindow, settings.hwnd, SW_HIDE)
	settings.anim, settings.animT, settings.animDir = true, 1, -1
	settings.animLast = time.Now()
}

func lerpI(a, b int, t float64) int { return a + int(float64(b-a)*t+0.5) }

func easeOut(t float64) float64 { u := 1 - t; return 1 - u*u*u }

// easeInOut — мягкий старт и мягкое торможение (smoothstep-подобная кривая),
// морфинг ощущается спокойнее быстрого easeOut.
func easeInOut(t float64) float64 {
	if t < 0.5 {
		return 4 * t * t * t
	}
	u := -2*t + 2
	return 1 - u*u*u/2
}

// settAnimDur — длительность открытия/закрытия настроек, сек (0.4 — живее, но плавно).
const settAnimDur = 0.4

// animTick — продвигает время морфинга; сам кадр рисует renderWindow в окне
// виджета (пьесы from/to и morph — см. renderSettingsMorph). По завершении
// открытия показывает готовое окно настроек, при закрытии — возвращает виджет.
func animTick() {
	now := time.Now()
	dt := now.Sub(settings.animLast).Seconds()
	settings.animLast = now
	if dt <= 0 || dt > 0.1 {
		dt = 1.0 / 60 // первый кадр или скачок — берём типовой шаг
	}
	settings.animT += float64(settings.animDir) * dt / settAnimDur
	done := false
	if settings.animT >= 1 {
		settings.animT, done = 1, settings.animDir > 0
	}
	if settings.animT <= 0 {
		settings.animT, done = 0, settings.animDir < 0
	}
	if !done {
		return // кадр морфинга нарисует renderWindow в окне виджета
	}
	settings.anim = false
	if settings.animDir > 0 {
		// Открытие завершено: показываем готовое окно настроек и прячем виджет.
		// Панель в окне виджета (последний кадр морфинга) и в окне настроек
		// совпадают, поэтому подмена незаметна.
		settings.curW, settings.curH = settings.pw, settings.ph
		call(pSetLayeredAttr, settings.hwnd, 0, 255, lwaAlpha)
		call(pSetWindowPos, settings.hwnd, HWND_TOPMOST, uintptr(settings.ex), uintptr(settings.ey), uintptr(settings.pw), uintptr(settings.ph), SWP_SHOWWINDOW|SWP_NOACTIVATE)
		applyRoundRgn(settings.pw, settings.ph) // скруглить углы готовой панели
		settingsBlit()
		call(pSetForegroundWin, settings.hwnd)
		widgetHidden = true
		call(pShowWindow, winHwnd, SW_HIDE) // виджет прячем ПОСЛЕ показа панели — без мигания
		syncShadow(now)
	} else {
		// Закрытие завершено: виджет снова виден, тень вернулась.
		call(pShowWindow, settings.hwnd, SW_HIDE)
		widgetHidden = false
		widgetMorphAlpha = 1.0
		call(pShowWindow, winHwnd, SW_SHOWNOACTIVATE)
		renderWindow()
	}
}

// buildSettingsLay строит панель настроек как слой-пьесу (разложенные фон/маска/
// содержимое): при морфинге фон тянется, а надписи стоят на месте и не искажаются.
func buildSettingsLay() {
	savedScale, savedRadius := scale, cardRadius
	scale *= sScale
	cardRadius = 16
	mu.Lock()
	savedCfg := cfg
	cfg = settings.pending // превью темы — как в renderSettingsSurf
	mu.Unlock()
	applyTheme()
	bg := func(c canvas) { drawSettingsPanelBg(c, stW, stH) }
	ui := func(c canvas) {
		drawSettingsUI(c)
		if settings.openField >= 0 {
			drawDropOverlay(c)
		}
	}
	settings.lay.build(getSurf(settings.pw, settings.ph),
		contentKey{w: settings.pw, h: settings.ph}, stW, stH, bg, ui)
	mu.Lock()
	cfg = savedCfg
	mu.Unlock()
	applyTheme()
	scale, cardRadius = savedScale, savedRadius
	settings.ctls = settings.ctls[:0] // настоящие ctls зарегистрирует renderSettingsSurf

	// Готовим пьесу «to» = base + статичное превью виджета поверх бокса. Превью
	// рисуется через StretchBlt (нужен DC) и в byte-буферы build не попадает —
	// иначе при морфинге на его месте зияла бы чернота. В piece.at итог =
	// black + card·trans + (to.pix − base); превью кладём ТОЛЬКО в to.pix (не в
	// base), и в непрозрачном боксе итог = to.pix = превью.
	settings.toSurf = newLocalSurf(settings.toSurf, settings.pw, settings.ph)
	copy(settings.toSurf.pix, settings.lay.base)
	drawPreviewInto(settings.toSurf)
	call(pGdiFlush)
}

// renderSettingsMorph — один кадр превращения «виджет ⇄ панель» в окне виджета,
// тем же механизмом morph(), что и у тревоги. wr — место виджета, under собирает
// его кадр. Волна раскрытия исходит из центра виджета, откуда растёт панель.
func renderSettingsMorph(now time.Time, wr rectI, under func(*surf)) (*surf, rectI) {
	settings.fromBuf = resizeBuf(settings.fromBuf, wr.w*wr.h*4)
	from := &surf{w: wr.w, h: wr.h, pix: settings.fromBuf}
	under(from)
	fRad := layoutRadius(cfgCopy().Layout)

	pr := rectI{settings.ex, settings.ey, settings.pw, settings.ph}
	to := settings.toSurf // base + впечённое превью (построено в buildSettingsLay)
	if to == nil {
		to = &surf{w: pr.w, h: pr.h, pix: settings.lay.base}
	}

	u := rectI{x: min(wr.x, pr.x), y: min(wr.y, pr.y)}
	u.w = max(wr.x+wr.w, pr.x+pr.w) - u.x
	u.h = max(wr.y+wr.h, pr.y+pr.h) - u.y
	s := getSurf(u.w, u.h)
	ox := float64(wr.x) + float64(wr.w)/2
	oy := float64(wr.y) + float64(wr.h)/2
	morph(s, u, piece{from, &lay, wr, px(fRad)}, piece{to, &settings.lay, pr, px(16)},
		clamp01(settings.animT), ox, oy, 9) // кромка тоньше, чем у тревоги — собраннее
	return s, u
}

// ---------- рисование ----------

func renderSettingsSurf() {
	savedScale := scale
	scale *= sScale
	defer func() { scale = savedScale }()

	// Фон панели — в стиле выбираемой темы виджета, чтобы настройки выглядели
	// как разросшийся виджет, а не отдельное окно.
	mu.Lock()
	savedCfg := cfg
	cfg = settings.pending
	mu.Unlock()
	// Глобальный cfg подменён на pending ради превью темы — вернуть его ОБЯЗАТЕЛЬНО,
	// в т.ч. если отрисовка словит панику, иначе cfg навсегда останется pending.
	restored := false
	restore := func() {
		if restored {
			return
		}
		restored = true
		mu.Lock()
		cfg = savedCfg
		mu.Unlock()
		applyTheme()
	}
	defer restore()
	applyTheme()

	settings.ssurf = newLocalSurf(settings.ssurf, settings.pw, settings.ph)
	s := settings.ssurf
	settings.ctls = settings.ctls[:0]
	bg := darken(tBg, 0.12) // тёмная база (углы — в цвет темы)
	fillRGB(s, byte(bg>>16), byte(bg>>8), byte(bg))
	c := newCanvas(s.dc)
	drawSettingsPanelBg(c, stW, stH)
	drawSettingsUI(c)
	if settings.openField >= 0 {
		drawDropOverlay(c)
	}
	c.done()
	call(pGdiFlush)

	restore() // штатно вернуть cfg до превью (как было); defer выше — страховка
	drawPreviewInto(s)
}

// drawSettingsPanelBg — фон панели настроек как карточка виджета: градиент темы,
// верхний блик и кромка. Углы скругляются регионом окна (S(16)).
func drawSettingsPanelBg(c canvas, w, h float64) {
	c.roundGrad(0, 0, w, h, 16, lighten(tBg, 0.18), darken(tBg, 0.10), 255)
	c.roundA(3, 2.5, w-6, h*0.10, 13, 0xFFFFFF, 12) // мягкий верхний блик
	c.line(16, 1.4, w-16, 1.4, 1.2, lighten(tBg, 0.42), 110)
	c.borderA(0.7, 0.7, w-1.4, h-1.4, 16, lighten(cBorder, 0.14), 255, 1.1)
}

// settingsRender — перерисовать содержимое и показать (когда не анимируем).
func settingsRender() {
	if settings.hwnd == 0 {
		return
	}
	renderSettingsSurf()
	if !settings.anim {
		settings.curW, settings.curH = settings.pw, settings.ph
	}
	settingsBlit()
}

func settingsBlit() {
	if settings.ssurf == nil || settings.hwnd == 0 {
		return
	}
	hdc := call(pGetDC, settings.hwnd)
	if hdc == 0 {
		return
	}
	cw, ch := settings.curW, settings.curH
	if cw == settings.pw && ch == settings.ph {
		call(pBitBlt, hdc, 0, 0, uintptr(cw), uintptr(ch), settings.ssurf.dc, 0, 0, srcCopy)
	} else {
		call(pSetStretchMode, hdc, 4)
		call(pStretchBlt, hdc, 0, 0, uintptr(cw), uintptr(ch), settings.ssurf.dc, 0, 0, uintptr(settings.pw), uintptr(settings.ph), srcCopy)
	}
	call(pReleaseDC, settings.hwnd, hdc)
}

func animBlit() { settingsBlit() }

const (
	dtL = DT_LEFT | DT_SINGLELINE | DT_VCENTER
	dtC = DT_CENTER | DT_SINGLELINE | DT_VCENTER
)

func rowLabel(c canvas, y float64, s string) {
	c.text(s, stPad, y, ctrlX()-stPad-6, rowH, 11, fMedium, cMuted, dtL)
}

func drawDrop(c canvas, y float64, label, value string, field int) {
	rowLabel(c, y, label)
	cx, cw := ctrlX(), ctrlW
	open := settings.openField == field
	c.roundGrad(cx, y, cw, rowH, 8, lighten(cTrack, 0.14), darken(cTrack, 0.04), 255)
	bc := lighten(cBorder, 0.14)
	if open {
		bc = pendAccent()
	}
	c.borderA(cx+0.5, y+0.5, cw-1, rowH-1, 8, bc, 220, 1.1)
	c.textFit(value, cx+11, y, cw-32, rowH, 11, fSemibold, cText, dtL)
	chx, chy := cx+cw-17, y+rowH/2
	c.polyFill([]pointF{spf(chx-4, chy-2), spf(chx+4, chy-2), spf(chx, chy+3)}, cMuted, 255)
	reg(cx, y, cw, rowH, aDrop, field)
	if open {
		settings.dropX, settings.dropY, settings.dropW = cx, y+rowH+3, cw
	}
}

func drawToggle(c canvas, y float64, label string, on bool, act int) {
	c.text(label, stPad, y, 220, rowH, 11, fMedium, cText, dtL)
	tw, th := 42.0, 22.0
	tx, ty := stW-stPad-tw, y+(rowH-th)/2
	track := col(0x27303E)
	if on {
		track = pendAccent()
	}
	c.roundGrad(tx, ty, tw, th, th/2, lighten(track, 0.10), darken(track, 0.06), 255)
	knobX := tx + th/2
	if on {
		knobX = tx + tw - th/2
	}
	c.circleA(knobX, ty+th/2, th/2-3, 0xFFFFFF, 255)
	reg(tx-8, y, tw+16, rowH, act, 0)
}

// кнопка «случайный цвет» — цветовое колесо (из всей палитры).
func drawColorWheel(c canvas, cx, cy, r float64) {
	seg := 24
	for i := 0; i < seg; i++ {
		a0 := float64(i) / float64(seg) * 2 * math.Pi
		a1 := float64(i+1) / float64(seg) * 2 * math.Pi
		h := float64(i) / float64(seg) * 360
		cl := hsv2col(h, 0.72, 0.98)
		c.polyFill([]pointF{
			spf(cx, cy),
			spf(cx+r*math.Cos(a0), cy+r*math.Sin(a0)),
			spf(cx+r*math.Cos((a0+a1)/2), cy+r*math.Sin((a0+a1)/2)),
			spf(cx+r*math.Cos(a1), cy+r*math.Sin(a1)),
		}, cl, 255)
	}
	c.circleA(cx, cy, r*0.34, 0x12161F, 255) // тёмная серединка
	c.ring(cx, cy, r, 1.4, lighten(cBorder, 0.3), 220)
}

func drawSwatchRow(c canvas, y float64) {
	rowLabel(c, y, "Цвет")
	n := len(palettes)
	rr := 13.0
	rx := stW - stPad - rr
	drawColorWheel(c, rx, y+rowH/2, rr)
	reg(rx-rr, y, 2*rr, rowH, aRandom, 0)
	rx = rx - rr // левый край колеса для раскладки кружков
	d, gap := 22.0, 8.0
	total := float64(n)*d + float64(n-1)*gap
	x0 := rx - 12 - total
	for i, p := range palettes {
		cx := x0 + float64(i)*(d+gap) + d/2
		cy := y + rowH/2
		c.circleA(cx, cy, d/2, p.on, 255)
		c.circleA(cx+3.6, cy+3.6, 4, p.off, 255)
		if settings.pending.Accent == 0 && i+1 == settings.pending.Theme {
			c.ring(cx, cy, d/2+3, 2, cText, 255)
		}
		reg(cx-d/2-2, y, d+4, rowH, aSwatch, i+1)
	}
}

func drawSliderRow(c canvas, y float64) {
	rowLabel(c, y, "Прозрачность")
	tx0 := stW - stPad - 190
	tx1 := stW - stPad - 44
	cy := y + rowH/2
	c.line(tx0, cy, tx1, cy, 4, lighten(cTrack, 0.22), 255)
	frac := float64(settings.pending.Opacity-40) / 60
	kx := tx0 + frac*(tx1-tx0)
	c.line(tx0, cy, kx, cy, 4, pendAccent(), 255)
	c.circleA(kx, cy, 7.5, 0xFFFFFF, 255)
	c.text(itoa(settings.pending.Opacity)+"%", tx1+8, y, 40, rowH, 11, fSemibold, cText, dtL)
	settings.sldX0, settings.sldX1 = S(tx0), S(tx1)
	settings.sldY0, settings.sldY1 = S(y-4), S(y+rowH+4)
}

const (
	fontMin = 90
	fontMax = 135
)

func drawFontSliderRow(c canvas, y float64) {
	rowLabel(c, y, "Размер шрифта")
	tx0 := stW - stPad - 190
	tx1 := stW - stPad - 44
	cy := y + rowH/2
	c.line(tx0, cy, tx1, cy, 4, lighten(cTrack, 0.22), 255)
	sc := settings.pending.Scale
	if sc < fontMin || sc > fontMax {
		sc = 100
	}
	frac := float64(sc-fontMin) / float64(fontMax-fontMin)
	kx := tx0 + frac*(tx1-tx0)
	c.line(tx0, cy, kx, cy, 4, pendAccent(), 255)
	c.circleA(kx, cy, 7.5, 0xFFFFFF, 255)
	c.text(itoa(sc)+"%", tx1+8, y, 44, rowH, 11, fSemibold, cText, dtL)
	settings.fsldX0, settings.fsldX1 = S(tx0), S(tx1)
	settings.fsldY0, settings.fsldY1 = S(y-4), S(y+rowH+4)
}

func layoutTitle(n int) string {
	if n >= 1 && n <= 6 {
		return layoutNames[n]
	}
	return "—"
}

func cityTitle(id string) string {
	for _, ci := range cityCatalog {
		if ci.ID == id {
			return ci.Name
		}
	}
	return id
}

func fontTitle(face string) string {
	for _, f := range fontChoices {
		if f.face == fontFace(face) {
			return f.name
		}
	}
	return "Segoe UI"
}

func drawSettingsUI(c canvas) {
	p := settings.pending
	c.text("Настройки", stPad, 10, 240, 22, 15, fBold, cText, DT_LEFT|DT_SINGLELINE)
	c.roundGrad(stW-stPad-24, 10, 24, 24, 7, lighten(cTrack, 0.1), darken(cTrack, 0.05), 255)
	c.text("✕", stW-stPad-24, 9, 24, 24, 11, fMedium, cMuted, dtC)
	reg(stW-stPad-24, 10, 24, 24, aClose, 0)

	// превью
	c.roundGrad(stPad, 36, stW-2*stPad, 104, 12, 0x0C1018, 0x080C14, 255)
	c.borderA(stPad+0.5, 36.5, stW-2*stPad-1, 103, 12, lighten(cBorder, 0.06), 150, 1)

	y := 150.0
	drawDrop(c, y, "Город", cityTitle(p.City), fCity)
	y += rowGap
	drawDrop(c, y, "Очередь", "№ "+p.Queue, fQueue)
	y += rowGap
	drawDrop(c, y, "Вид виджета", layoutTitle(p.Layout), fView)
	y += rowGap
	drawFontSliderRow(c, y)
	y += rowGap
	drawDrop(c, y, "Шрифт", fontTitle(p.Font), fFont)
	y += rowGap
	drawDrop(c, y, "Напоминание", notifyLabel(p.NotifyMin), fNotify)
	y += rowGap
	drawSwatchRow(c, y)
	y += rowGap
	drawSliderRow(c, y)
	y += rowGap
	drawToggle(c, y, "Автозагрузка", p.Autostart, aAutostart)
	y += rowGap
	drawToggle(c, y, "Звук тревоги", !p.Mute, aSound)
	y += rowGap
	drawToggle(c, y, "Спокойный фон", p.CalmBg, aCalmBg)
	y += rowGap + 6

	bw := stW - 2*stPad
	aw := bw*0.66 - 5
	ac := pendAccent()
	c.roundGrad(stPad, y, aw, 34, 9, lighten(ac, 0.14), darken(ac, 0.08), 255)
	c.text("Применить", stPad, y, aw, 34, 12.5, fBold, 0x0C1018, dtC)
	reg(stPad, y, aw, 34, aApply, 0)
	cw := bw - aw - 10
	c.roundGrad(stPad+aw+10, y, cw, 34, 9, lighten(cTrack, 0.1), darken(cTrack, 0.05), 255)
	c.borderA(stPad+aw+10.5, y+0.5, cw-1, 33, 9, lighten(cBorder, 0.12), 180, 1)
	c.text("Закрыть", stPad+aw+10, y, cw, 34, 12, fSemibold, cText, dtC)
	reg(stPad+aw+10, y, cw, 34, aClose, 0)
	y += 34 + 14

	// разделитель
	c.line(stPad, y-7, stW-stPad, y-7, 1, lighten(cBorder, 0.08), 110)

	// нижний ряд — кнопки-пилюли переменной ширины (под текст), по центру.
	// Подписи однозначные: «Обновить график» — перезагрузить расписание сейчас,
	// «Проверить версию» — проверить новую версию программы.
	links := []struct {
		s    string
		act  int
		exit bool
	}{{"Обновить график", aRefresh, false}, {"Проверить версию", aUpdate, false}, {"Ключи", aKeys, false}, {"Выход", aExit, true}}
	n := len(links)
	gap := 7.0
	fh := 25.0
	avail := float64(stW - 2*stPad)
	fs, padX := 10.0, 11.0
	var ws []float64
	var total float64
	for {
		ws = ws[:0]
		total = gap * float64(n-1)
		for _, l := range links {
			w := c.measure(l.s, fs, fMedium) + 2*padX
			ws = append(ws, w)
			total += w
		}
		if total <= avail || fs <= 8.5 {
			break
		}
		fs -= 0.5
		padX -= 0.5
	}
	x := float64(stPad) + (avail-total)/2
	if x < float64(stPad) {
		x = float64(stPad)
	}
	for i, l := range links {
		fw := ws[i]
		tc := cText
		if l.exit {
			c.roundGrad(x, y, fw, fh, 8, col(0x3A1620), col(0x2A1018), 255)
			c.borderA(x+0.5, y+0.5, fw-1, fh-1, 8, col(0xC0485C), 150, 1)
			tc = col(0xF2889A)
		} else {
			c.roundGrad(x, y, fw, fh, 8, lighten(cTrack, 0.08), darken(cTrack, 0.04), 255)
			c.borderA(x+0.5, y+0.5, fw-1, fh-1, 8, lighten(cBorder, 0.1), 150, 1)
		}
		c.text(l.s, x, y, fw, fh, fs, fMedium, tc, dtC)
		reg(x, y, fw, fh, l.act, 0)
		x += fw + gap
	}
}

// ---------- выпадающий список ----------

func fieldItems(f int) []string {
	switch f {
	case fCity:
		out := make([]string, len(cityCatalog))
		for i, ci := range cityCatalog {
			out[i] = ci.Name
		}
		return out
	case fQueue:
		qs := queuesFor(settings.pending.City)
		out := make([]string, len(qs))
		for i, q := range qs {
			out[i] = "№ " + q
		}
		return out
	case fView:
		return layoutNames[1:]
	case fFont:
		out := make([]string, len(fontChoices))
		for i, fc := range fontChoices {
			out[i] = fc.name
		}
		return out
	case fNotify:
		out := make([]string, len(notifyLevels))
		for i, lv := range notifyLevels {
			out[i] = notifyLabel(lv)
		}
		return out
	}
	return nil
}

func fieldSel(f int) int {
	p := settings.pending
	switch f {
	case fCity:
		for i, ci := range cityCatalog {
			if ci.ID == p.City {
				return i
			}
		}
	case fQueue:
		for i, q := range queuesFor(p.City) {
			if q == p.Queue {
				return i
			}
		}
	case fView:
		return p.Layout - 1
	case fFont:
		for i, fc := range fontChoices {
			if fc.face == fontFace(p.Font) {
				return i
			}
		}
	case fNotify:
		for i, lv := range notifyLevels {
			if lv == p.NotifyMin {
				return i
			}
		}
	}
	return 0
}

func fieldPick(f, idx int) {
	switch f {
	case fCity:
		if idx >= 0 && idx < len(cityCatalog) {
			settings.pending.City = cityCatalog[idx].ID
			qs := queuesFor(settings.pending.City)
			ok := false
			for _, q := range qs {
				if q == settings.pending.Queue {
					ok = true
				}
			}
			if !ok && len(qs) > 0 {
				settings.pending.Queue = qs[0]
			}
		}
	case fQueue:
		qs := queuesFor(settings.pending.City)
		if idx >= 0 && idx < len(qs) {
			settings.pending.Queue = qs[idx]
		}
	case fView:
		settings.pending.Layout = idx + 1
	case fFont:
		if idx >= 0 && idx < len(fontChoices) {
			settings.pending.Font = fontChoices[idx].face
		}
	case fNotify:
		if idx >= 0 && idx < len(notifyLevels) {
			settings.pending.NotifyMin = notifyLevels[idx]
		}
	}
}

func drawDropOverlay(c canvas) {
	f := settings.openField
	items := fieldItems(f)
	sel := fieldSel(f)
	n := len(items)
	if n == 0 {
		return
	}
	ih := 22.0
	// сколько строк помещается снизу/сверху — выбираем бо́льшую сторону
	below := stH - 6 - settings.dropY
	above := (settings.dropY - rowH - 6) - 40
	space := below
	up := false
	if above > below {
		space, up = above, true
	}
	rowsFit := int(space / ih)
	if rowsFit < 1 {
		rowsFit = 1
	}
	cols := (n + rowsFit - 1) / rowsFit
	if cols < 1 {
		cols = 1
	}
	rows := (n + cols - 1) / cols
	// ширина колонок
	colW := settings.dropW
	if cols > 1 {
		colW = 150
		if max := (stW - 12) / float64(cols); colW > max {
			colW = max
		}
	}
	ow := float64(cols) * colW
	h := float64(rows)*ih + 8
	ox := settings.dropX
	if ox+ow > stW-6 {
		ox = stW - 6 - ow
	}
	if ox < 6 {
		ox = 6
	}
	oy := settings.dropY
	if up {
		oy = settings.dropY - rowH - 6 - h
	}
	if oy+h > stH-6 {
		oy = stH - 6 - h
	}
	if oy < 6 {
		oy = 6
	}
	c.roundA(ox+2, oy+3, ow, h, 10, 0x000000, 90)
	c.roundGrad(ox, oy, ow, h, 10, lighten(cTrack, 0.18), darken(cTrack, 0.02), 255)
	c.borderA(ox+0.5, oy+0.5, ow-1, h-1, 10, pendAccent(), 160, 1.1)
	settings.dropCtls = settings.dropCtls[:0]
	for i, it := range items {
		col := i / rows
		row := i % rows
		ix := ox + float64(col)*colW
		iy := oy + 4 + float64(row)*ih
		if i == sel {
			c.roundA(ix+4, iy, colW-8, ih, 6, pendAccent(), 70)
		}
		c.textFit(it, ix+13, iy, colW-22, ih, 11, fMedium, cText, dtL)
		settings.dropCtls = append(settings.dropCtls,
			sctl{int32(S(ix)), int32(S(iy)), int32(S(ix + colW)), int32(S(iy + ih)), aPick, i})
	}
}

// ---------- превью ----------

func drawPreviewInto(dst *surf) {
	p := settings.pending
	mu.Lock()
	saved := cfg
	cfg = p
	mu.Unlock()
	savedFace, savedRadius := uiFace, cardRadius
	uiFace = fontFace(p.Font)
	applyTheme()
	n := p.Layout
	lw, lh := layoutSize(n)
	cardRadius = layoutRadius(n)
	pw, ph := S(lw), S(lh)
	settings.psurf = newLocalSurf(settings.psurf, pw, ph)
	ps := settings.psurf
	fillRGB(ps, 0x0A, 0x0E, 0x16)
	c := newCanvas(ps.dc)
	fontScale = fontScaleOf(p.Scale) // превью показывает выбранный размер текста
	drawCard(c, lw, lh)
	v := buildView(clock())
	drawContent(c, n, lw, lh, v)
	fontScale = 1.0
	c.done()
	call(pGdiFlush)
	// показать непрозрачность: приглушить карточку к фону бокса превью
	if op := p.Opacity; op < 100 {
		f := float64(op) / 100
		bgv := [3]int{0x16, 0x0E, 0x0A} // B, G, R
		px := ps.pix
		for i := 0; i < len(px); i += 4 {
			for k := 0; k < 3; k++ {
				b := bgv[k]
				px[i+k] = byte(b + int(float64(int(px[i+k])-b)*f))
			}
		}
	}
	mu.Lock()
	cfg = saved
	mu.Unlock()
	uiFace, cardRadius = savedFace, savedRadius
	applyTheme()

	boxX, boxY, boxW, boxH := S(stPad+2), S(38), S(stW-2*stPad-4), S(100)
	f := float64(boxW) / float64(pw)
	if fh := float64(boxH) / float64(ph); fh < f {
		f = fh
	}
	if f > 1 {
		f = 1
	}
	dw, dh := int(float64(pw)*f), int(float64(ph)*f)
	dx, dy := boxX+(boxW-dw)/2, boxY+(boxH-dh)/2
	call(pSetStretchMode, dst.dc, 4)
	call(pStretchBlt, dst.dc, uintptr(dx), uintptr(dy), uintptr(dw), uintptr(dh),
		ps.dc, 0, 0, uintptr(pw), uintptr(ph), srcCopy)
}

// ---------- взаимодействие ----------

func lpXY(lParam uintptr) (int, int) {
	return int(int16(uint16(lParam & 0xffff))), int(int16(uint16((lParam >> 16) & 0xffff)))
}

func inSlider(x, y int) bool {
	return x >= settings.sldX0-S(8) && x <= settings.sldX1+S(8) && y >= settings.sldY0 && y <= settings.sldY1
}

func setOpacityFromX(x int) {
	w := settings.sldX1 - settings.sldX0
	if w <= 0 {
		return
	}
	frac := float64(x-settings.sldX0) / float64(w)
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	op := 40 + int(frac*60+0.5)
	op = (op + 2) / 5 * 5
	if op < 40 {
		op = 40
	}
	if op > 100 {
		op = 100
	}
	if op != settings.pending.Opacity {
		settings.pending.Opacity = op
		settingsRender()
	}
}

func inFontSlider(x, y int) bool {
	return x >= settings.fsldX0-S(8) && x <= settings.fsldX1+S(8) && y >= settings.fsldY0 && y <= settings.fsldY1
}

func setFontFromX(x int) {
	w := settings.fsldX1 - settings.fsldX0
	if w <= 0 {
		return
	}
	frac := float64(x-settings.fsldX0) / float64(w)
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	sc := fontMin + int(frac*float64(fontMax-fontMin)+0.5)
	sc = (sc + 2) / 5 * 5 // шаг 5%
	if sc < fontMin {
		sc = fontMin
	}
	if sc > fontMax {
		sc = fontMax
	}
	if sc != settings.pending.Scale {
		settings.pending.Scale = sc
		settingsRender()
	}
}

func settingsWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	// Паника в оконной процедуре через границу Go→C-коллбэка фатальна — гасим.
	defer func() { _ = recover() }()
	switch msg {
	case WM_LBUTTONDN:
		if settings.anim {
			return 0
		}
		x, y := lpXY(lParam)
		if settings.openField < 0 && inSlider(x, y) {
			settings.dragSld = 1
			call(pSetCapture, hwnd)
			setOpacityFromX(x)
		} else if settings.openField < 0 && inFontSlider(x, y) {
			settings.dragSld = 2
			call(pSetCapture, hwnd)
			setFontFromX(x)
		}
		return 0
	case WM_MOUSEMOVE:
		if settings.dragSld == 1 {
			x, _ := lpXY(lParam)
			setOpacityFromX(x)
		} else if settings.dragSld == 2 {
			x, _ := lpXY(lParam)
			setFontFromX(x)
		}
		return 0
	case WM_LBUTTONUP:
		if settings.anim {
			return 0
		}
		x, y := lpXY(lParam)
		if settings.dragSld != 0 {
			settings.dragSld = 0
			call(pReleaseCapture)
			return 0
		}
		settingsClick(x, y)
		return 0
	case WM_PAINT:
		settingsBlit()
		call(pValidateRect, hwnd, 0)
		return 0
	case WM_CLOSE:
		closeSettings()
		return 0
	}
	return call(pDefWindowProc, hwnd, uintptr(msg), wParam, lParam)
}

func settingsClick(x, y int) {
	if settings.openField >= 0 {
		for _, ct := range settings.dropCtls {
			if int32(x) >= ct.x0 && int32(x) < ct.x1 && int32(y) >= ct.y0 && int32(y) < ct.y1 {
				fieldPick(settings.openField, ct.arg)
				settings.openField = -1
				settingsRender()
				return
			}
		}
		// клик по другому списку — сразу открыть его; иначе закрыть
		settings.openField = -1
		for _, ct := range settings.ctls {
			if ct.act == aDrop && int32(x) >= ct.x0 && int32(x) < ct.x1 && int32(y) >= ct.y0 && int32(y) < ct.y1 {
				settings.openField = ct.arg
				break
			}
		}
		settingsRender()
		return
	}
	for _, ct := range settings.ctls {
		if int32(x) >= ct.x0 && int32(x) < ct.x1 && int32(y) >= ct.y0 && int32(y) < ct.y1 {
			settingsDo(ct.act, ct.arg)
			return
		}
	}
}

func settingsDo(act, arg int) {
	switch act {
	case aClose:
		closeSettings()
		return
	case aApply:
		settingsApply()
		return
	case aDrop:
		if settings.openField == arg {
			settings.openField = -1
		} else {
			settings.openField = arg
		}
	case aSwatch:
		settings.pending.Theme = arg
		settings.pending.Accent = 0
	case aRandom:
		settings.pending.Accent = randomAccent()
	case aAutostart:
		settings.pending.Autostart = !settings.pending.Autostart
	case aSound:
		settings.pending.Mute = !settings.pending.Mute
	case aCalmBg:
		settings.pending.CalmBg = !settings.pending.CalmBg
	case aRefresh:
		go refresh()
		return
	case aUpdate:
		go checkUpdate(true)
		return
	case aKeys:
		keysFromClipboard()
		return
	case aExit:
		call(pPostQuitMessage, 0)
		return
	}
	settingsRender()
}

func settingsApply() {
	p := settings.pending
	mu.Lock()
	changedCity := cfg.City != p.City
	cfg.City, cfg.Queue = p.City, p.Queue
	cfg.Layout, cfg.Theme, cfg.Opacity, cfg.NotifyMin = p.Layout, p.Theme, p.Opacity, p.NotifyMin
	cfg.Font, cfg.Mute, cfg.Accent = p.Font, p.Mute, p.Accent
	cfg.Scale = p.Scale
	cfg.CalmBg, calmBg = p.CalmBg, p.CalmBg
	if changedCity {
		sched = scheds[cfg.City]
		fetchOK, fetchFails = false, 0
	}
	mu.Unlock()
	uiFace = fontFace(cfg.Font)
	saveConfig()
	if p.Autostart != autoOn.Load() {
		go func(on bool) {
			if autostartSet(on, selfExe()) {
				autoOn.Store(on)
			}
		}(p.Autostart)
	}
	refreshBoltCursor()
	applyBoltCursor()
	lay.ok = false
	resizeWindow()
	if changedCity {
		go refresh()
	}
	closeSettings()
}
