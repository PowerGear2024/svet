package main

import (
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func colLum(c col) float64 {
	r := float64((c >> 16) & 0xff)
	g := float64((c >> 8) & 0xff)
	b := float64(c & 0xff)
	return 0.2126*r + 0.7152*g + 0.0722*b
}

func colDist(a, b col) float64 {
	dr := float64(int((a>>16)&0xff) - int((b>>16)&0xff))
	dg := float64(int((a>>8)&0xff) - int((b>>8)&0xff))
	db := float64(int(a&0xff) - int(b&0xff))
	return math.Sqrt(dr*dr + dg*dg + db*db)
}

func TestRingLabelsLeaveRoomForNoon(t *testing.T) {
	// Ширина как у окошка: 312 − поля 30+30.
	x, y, w := 30.0, 248.0, 252.0
	if !ringLabelsClear(x, y, w, 8) {
		t.Fatal("подписи часов вылезают за полосу графика")
	}
	_, _, _, bottom := ringLabelBox(x, y, w, 12)
	if bottom > y+chartRing-8 {
		t.Fatalf("12:00 обрезана: низ %.2f, край полосы %.2f", bottom, y+chartRing)
	}
	_, top, _, _ := ringLabelBox(x, y, w, 0)
	if top < y+8 {
		t.Fatalf("00:00 обрезана сверху: %.2f", top)
	}
	// по вертикали полночь и полдень сидят симметрично
	_, top3, _, bot3 := ringLabelBox(x, y, w, 0)
	_, top12, _, bot12 := ringLabelBox(x, y, w, 12)
	above := top3 - y
	below := y + chartRing - bot12
	if math.Abs(above-below) > 0.6 {
		t.Fatalf("запас сверху %.2f и снизу %.2f", above, below)
	}
	_ = bot3
	_ = top12
}

func TestRingTipStaysInside(t *testing.T) {
	x, y, w := 30.0, 200.0, 252.0
	for slot := 0; slot < 48; slot += 3 {
		rx, ry, rw, rh := ringTipBox(x, y, w, slot, 170, 22)
		if rx < x || ry < y || rx+rw > x+w+0.1 || ry+rh > y+chartRing+0.1 {
			t.Fatalf("слот %d: подсказка %.1f,%.1f %.1f×%.1f", slot, rx, ry, rw, rh)
		}
	}
}

func TestRingHoverSlot(t *testing.T) {
	x, y, w := 30.0, 100.0, 252.0
	cx, cy := ringCenter(x, y, w)
	at := func(minute, r float64) (int, bool) {
		rad := (-90 + minute/1440*360) * math.Pi / 180
		return ringSlotAtPoint(x, y, w, cx+r*math.Cos(rad), cy+r*math.Sin(rad))
	}
	if slot, ok := at(7.5, ringMid); !ok || slot != 0 {
		t.Fatalf("полночь: %v %d", ok, slot)
	}
	if slot, ok := at(12*60+15, ringMid); !ok || slot != 24 {
		t.Fatalf("12:15: %v %d", ok, slot)
	}
	if slot, ok := at(15*60+15, ringMid); !ok || slot != 30 {
		t.Fatalf("15:15: %v %d", ok, slot)
	}
	if _, ok := at(12*60, 20); ok {
		t.Fatal("центр кольца не слот")
	}
	if _, ok := at(12*60, 180); ok {
		t.Fatal("далеко от кольца не слот")
	}
}

func TestRingMaskFeatherAndMidnight(t *testing.T) {
	if ringMask(10, nil) != 0 {
		t.Fatal("пустой день")
	}
	full := []Interval{{0, 1440}}
	if ringMask(0, full) < 0.99 || ringMask(1234, full) < 0.99 {
		t.Fatal("сутки целиком", ringMask(0, full), ringMask(1234, full))
	}
	iv := []Interval{{600, 900}}
	if ringMask(750, iv) < 0.98 {
		t.Fatal("середина", ringMask(750, iv))
	}
	if math.Abs(ringMask(600, iv)-0.5) > 0.08 {
		t.Fatal("стык", ringMask(600, iv))
	}
	if ringMask(200, iv) > 0.02 {
		t.Fatal("далеко", ringMask(200, iv))
	}
	prev := ringMask(560, iv)
	maxd := 0.0
	for m := 561; m <= 640; m++ {
		v := ringMask(float64(m), iv)
		if d := math.Abs(v - prev); d > maxd {
			maxd = d
		}
		prev = v
	}
	if maxd > 0.12 {
		t.Fatalf("ступенька маски %v", maxd)
	}
	// отключение через полночь — сплошная зона, без ямы в 00:00
	wrap := []Interval{{0, 90}, {1400, 1440}}
	for _, m := range []float64{0, 20, 70, 1430} {
		if ringMask(m, wrap) < 0.9 {
			t.Fatalf("полночь %v → %v", m, ringMask(m, wrap))
		}
	}
	if ringMask(700, wrap) > 0.05 {
		t.Fatal("день должен быть со светом", ringMask(700, wrap))
	}
}

func TestRingColorsBlend(t *testing.T) {
	off := []Interval{{600, 900}}
	for _, dark := range []bool{true, false} {
		onC := ringPaint(200, off, nil, -1, dark)
		offC := ringPaint(750, off, nil, -1, dark)
		edge := ringPaint(600, off, nil, -1, dark)
		if colLum(onC) < colLum(offC)+45 {
			t.Fatalf("dark=%v свет %.1f не ярче отключения %.1f", dark, colLum(onC), colLum(offC))
		}
		if colLum(edge) <= colLum(offC)+4 || colLum(edge) >= colLum(onC)-4 {
			t.Fatalf("dark=%v стык %.1f не между %.1f и %.1f", dark, colLum(edge), colLum(offC), colLum(onC))
		}
		prev := ringPaint(560, off, nil, -1, dark)
		maxd := 0.0
		for m := 561; m <= 940; m++ {
			c := ringPaint(float64(m), off, nil, -1, dark)
			if d := colDist(prev, c); d > maxd {
				maxd = d
			}
			prev = c
		}
		span := colDist(onC, offC)
		if maxd > span/4 || maxd > 28 {
			t.Fatalf("dark=%v скачок %v при размахе %v", dark, maxd, span)
		}
		// градиент света не плоский
		if colDist(ringPaint(0, nil, nil, -1, dark), ringPaint(8*60, nil, nil, -1, dark)) < 12 {
			t.Fatal("плоский градиент", dark)
		}
	}
	may := []Interval{{600, 900}}
	amber := ringPaint(750, off, may, -1, true)
	if int(amber>>16) < 170 || int((amber>>8)&0xff) < 90 || int(amber&0xff) > 140 {
		t.Fatalf("янтарь %#06x", uint32(amber))
	}
	if colLum(amber) < colLum(ringPaint(750, off, nil, -1, true))+25 {
		t.Fatal("возможное отключение сливается с обычным")
	}
}

func rgbOf(c col) (r, g, b int) {
	return int((c >> 16) & 0xff), int((c >> 8) & 0xff), int(c & 0xff)
}

func TestRingHuesAreVivid(t *testing.T) {
	off := []Interval{{0, 1440}}
	for _, dark := range []bool{true, false} {
		for m := 0; m < 1440; m += 45 {
			onC := ringPaint(float64(m), nil, nil, -1, dark)
			r, g, b := rgbOf(onC)
			if g < r+50 || g < b+30 {
				t.Fatalf("dark=%v мин %d свет %#06x не зелёный (R%d G%d B%d)", dark, m, uint32(onC), r, g, b)
			}
			offC := ringPaint(float64(m), off, nil, -1, dark)
			r, g, b = rgbOf(offC)
			if r < g+70 || r < b+70 {
				t.Fatalf("dark=%v мин %d отключение %#06x не красное (R%d G%d B%d)", dark, m, uint32(offC), r, g, b)
			}
		}
	}
}

func TestRingMidnightSeamFeathers(t *testing.T) {
	// До полуночи свет, с 00:00 — нет. Переход должен стекать через 00:00, а не щёлкать.
	off := []Interval{{0, 300}}
	deepOn := ringPaint(22*60, off, nil, -1, true)
	deepOff := ringPaint(60, off, nil, -1, true)
	span := colDist(deepOn, deepOff)
	if span < 80 {
		t.Fatal("состояния почти одного цвета", span)
	}
	prev := ringPaint(22*60, off, nil, -1, true)
	maxd := 0.0
	for m := 22*60 + 1; m <= 26*60; m++ {
		mm := float64(m)
		if mm >= 1440 {
			mm -= 1440
		}
		c := ringPaint(mm, off, nil, -1, true)
		if d := colDist(prev, c); d > maxd {
			maxd = d
		}
		prev = c
	}
	if maxd > 28 {
		t.Fatalf("скачок через полночь %v", maxd)
	}
	a := ringPaint(23*60+59, off, nil, -1, true)
	b := ringPaint(1, off, nil, -1, true)
	if d := colDist(a, b); d > span*0.22 || d > 48 {
		t.Fatalf("23:59→00:01 не перо: %v при размахе %v", d, span)
	}
	if colDist(a, deepOn) < 25 || colDist(b, deepOff) < 25 {
		t.Fatalf("стык прилип к чистому цвету %#06x %#06x", uint32(a), uint32(b))
	}
	m2359, m0000, m0001 := ringMask(23*60+59, off), ringMask(0, off), ringMask(1, off)
	if !(m2359 < m0000 && m0000 < m0001) || m0001-m2359 > 0.2 {
		t.Fatalf("маска полуночи %v %v %v", m2359, m0000, m0001)
	}
	// Отключение кончается ровно в полночь — тот же плавный сход.
	end := []Interval{{1100, 1440}}
	p := ringPaint(23*60, end, nil, -1, true)
	maxd = 0
	for m := 23*60 + 1; m <= 26*60; m++ {
		mm := float64(m)
		if mm >= 1440 {
			mm -= 1440
		}
		c := ringPaint(mm, end, nil, -1, true)
		if d := colDist(p, c); d > maxd {
			maxd = d
		}
		p = c
	}
	if maxd > 28 {
		t.Fatalf("конец отключения в полночь скачок %v", maxd)
	}
}

func TestRingWaveKeepsItsOwnColor(t *testing.T) {
	turn := 200.0 / 1440
	still := ringPaint(200, nil, nil, -1, true)
	peak := ringPaint(200, nil, nil, turn, true)
	sr, sg, sb := rgbOf(still)
	pr, pg, pb := rgbOf(peak)
	if sg < 80 || pg < int(float64(sg)*(1+ringWaveAmp*0.85)) {
		t.Fatalf("волна света слабая %d → %d", sg, pg)
	}
	// Подмес белого поднял бы слабый канал почти так же, как сильный.
	// Умножение яркости поднимает каналы пропорционально.
	if sr > 12 {
		gr := float64(pg) / float64(sg)
		rr := float64(pr) / float64(sr)
		if math.Abs(gr-rr) > 0.06 {
			t.Fatalf("белый оттенок на свете G×%.3f R×%.3f", gr, rr)
		}
	}
	_ = sb
	_ = pb
	off := []Interval{{0, 1440}}
	stillR := ringPaint(200, off, nil, -1, true)
	peakR := ringPaint(200, off, nil, turn, true)
	rr0, rg0, _ := rgbOf(stillR)
	rr1, rg1, rb1 := rgbOf(peakR)
	if rr0 < 180 || rr1 < rg1+60 || rr1 < rb1+60 {
		t.Fatalf("волна смыла красный %#06x → %#06x", uint32(stillR), uint32(peakR))
	}
	// Слабый зелёный канал красного не должен догонять белый.
	if rg1-rg0 > int(float64(rg0)*0.22)+2 {
		t.Fatalf("красный побелел G %d → %d", rg0, rg1)
	}
}

func TestRingHourLabelsFitWithMargin(t *testing.T) {
	// Узкое окно: 312 − поля 30+30. Все восемь подписей строго внутри полосы.
	x, y, w := 30.0, 248.0, 252.0
	const margin = 14.0
	for _, h := range []int{0, 3, 6, 9, 12, 15, 18, 21} {
		l, top, r, b := ringLabelBox(x, y, w, h)
		if l < x+margin || top < y+margin || r > x+w-margin || b > y+chartRing-margin {
			t.Fatalf("%02d:00 (%.1f,%.1f)-(%.1f,%.1f) вне поля %.0f; полоса %.1f×%.1f",
				h, l, top, r, b, margin, w, chartRing)
		}
	}
}

func TestRingLiveColorMatchesState(t *testing.T) {
	off := []Interval{{600, 900}}
	may := []Interval{{1000, 1200}}
	onC := ringLiveColor(200, off, may, true)
	offC := ringLiveColor(750, off, may, true)
	amb := ringLiveColor(1100, off, may, true)
	r, g, b := rgbOf(onC)
	if g < r+50 || g < b+30 {
		t.Fatalf("сейчас со светом %#06x", uint32(onC))
	}
	r, g, b = rgbOf(offC)
	if r < g+70 || r < b+70 {
		t.Fatalf("сейчас без света %#06x", uint32(offC))
	}
	r, g, b = rgbOf(amb)
	if r < 180 || g < 90 || b > 140 {
		t.Fatalf("сейчас возможное %#06x", uint32(amb))
	}
}

func TestRingWaveBrighterOnPower(t *testing.T) {
	turn := 200.0 / 1440
	onPeak := ringPaint(200, nil, nil, turn, true)
	onStill := ringPaint(200, nil, nil, -1, true)
	off := []Interval{{0, 1440}}
	offPeak := ringPaint(200, off, nil, turn, true)
	offStill := ringPaint(200, off, nil, -1, true)
	dOn := colLum(onPeak) - colLum(onStill)
	dOff := colLum(offPeak) - colLum(offStill)
	if dOn < 8 {
		t.Fatal("блик на свете", dOn)
	}
	if dOff < 0.4 {
		t.Fatal("блик на отключении погас", dOff)
	}
	if dOn < dOff*1.6 {
		t.Fatalf("на отключении блик слишком яркий: свет %v, нет %v", dOn, dOff)
	}
	if math.Abs(ringBump(0.3, 0.3)-1) > 1e-6 || ringBump(0.3, 0.5) != 0 {
		t.Fatal("форма блика")
	}
	if math.Abs(ringBump(0.99, 0)-ringBump(0.99, 1)) > 1e-9 || ringBump(0.99, 0) < 0.5 {
		t.Fatal("блик не замыкается", ringBump(0.99, 0), ringBump(0.99, 1))
	}
	if ringBump(0, 0) != ringBump(0, 1) {
		t.Fatal("фаза 0 и 1")
	}
}

func TestRingCoreStepFollowsEdges(t *testing.T) {
	off := []Interval{{600, 900}}
	if ringCoreStep(150, off, nil, -1) != ringStepFine {
		t.Fatal("стык должен быть мелким", ringCoreStep(150, off, nil, -1))
	}
	if ringCoreStep(187.5, off, nil, -1) != ringStepCoarse {
		t.Fatal("середина отключения", ringCoreStep(187.5, off, nil, -1))
	}
	if ringCoreStep(0, nil, nil, 0) != ringStepWave {
		t.Fatal("под бликом", ringCoreStep(0, nil, nil, 0))
	}
	if ringCoreStep(50, off, nil, -1) != ringStepCoarse {
		t.Fatal("ровный свет", ringCoreStep(50, off, nil, -1))
	}
	// обычный день с бликом — сотни дуг, не тысячи
	n := 0
	busy := []Interval{{120, 300}, {600, 900}, {1100, 1280}}
	maybe := []Interval{{1100, 1280}}
	for a := 0.0; a < 360; {
		step := ringCoreStep(a, busy, maybe, 0.4)
		if a+step > 360 {
			step = 360 - a
		}
		if step < 0.05 {
			break
		}
		n++
		a += step
		if n > 2000 {
			break
		}
	}
	if n < 40 || n > 500 {
		t.Fatalf("шагов обода %d", n)
	}
}

func TestRingBreathAndPhase(t *testing.T) {
	if ringBreathK(false, 0) != ringBreathK(false, 3) {
		t.Fatal("без анимации ореол не дышит")
	}
	if math.Abs(ringBreathK(true, 0)-0) > 1e-9 || math.Abs(ringBreathK(true, ringBreathSec/2)-1) > 1e-9 {
		t.Fatal("вдох", ringBreathK(true, 0), ringBreathK(true, ringBreathSec/2))
	}
	if ringPhaseNow() != -1 && !ringWaveActive() {
		t.Fatal("фаза при выключенной волне")
	}
}

func TestRingWaveOnlyWhileCircleShown(t *testing.T) {
	oldM, oldC, oldV, oldT := motionOn, cfg.Chart, view, tab
	oldD, oldP, oldPop, oldSnap := dropOpen, placesOpen, popL, snapNow
	defer func() {
		motionOn, cfg.Chart, view, tab = oldM, oldC, oldV, oldT
		dropOpen, placesOpen, popL, snapNow = oldD, oldP, oldPop, oldSnap
	}()
	snapNow = time.Time{}
	popL = &lwin{vis: true}
	motionOn = true
	view = "main"
	tab = 0
	dropOpen, placesOpen = false, false
	cfg.Chart = "ring"
	if !ringWaveActive() {
		t.Fatal("коло на экране")
	}
	cfg.Chart = "bar"
	if ringWaveActive() {
		t.Fatal("шкала не должна крутить волну")
	}
	cfg.Chart = "ring"
	popL = &lwin{vis: false}
	if ringWaveActive() {
		t.Fatal("спрятанное окно")
	}
	popL = &lwin{vis: true}
	motionOn = false
	if ringWaveActive() {
		t.Fatal("анимации Windows выключены")
	}
	motionOn = true
	tab = 2
	if ringWaveActive() {
		t.Fatal("другая вкладка")
	}
	tab = 1
	if !ringWaveActive() {
		t.Fatal("завтра тоже коло")
	}
	view = "settings"
	if ringWaveActive() {
		t.Fatal("настройки")
	}
	view = "main"
	dropOpen = true
	if ringWaveActive() {
		t.Fatal("меню очереди")
	}
}

func TestRingSlotText(t *testing.T) {
	off := []Interval{{900, 1100}}
	if ringSlotText(30, off, nil) != "15:00–15:30  ·  нет света" {
		t.Fatal(ringSlotText(30, off, nil))
	}
	if ringSlotText(10, off, nil) != "05:00–05:30  ·  Со светом" {
		t.Fatal(ringSlotText(10, off, nil))
	}
	if ringSlotText(30, off, []Interval{{900, 1100}}) != "15:00–15:30  ·  возможно нет" {
		t.Fatal(ringSlotText(30, off, []Interval{{900, 1100}}))
	}
}

func TestRingSkin(t *testing.T) {
	if !ringDarkSkin(skin{text: cWhite}) || ringDarkSkin(skin{text: 0x1C2430}) {
		t.Fatal("кожа")
	}
}

func TestRingPaintAllocFree(t *testing.T) {
	off := []Interval{{600, 900}, {1200, 1300}}
	may := []Interval{{1200, 1300}}
	allocs := testing.AllocsPerRun(200, func() {
		_ = ringPaint(610, off, may, 0.25, true)
		_ = ringPaint(200, off, may, -1, false)
		_ = ringMask(10, off)
		_ = ringBump(0.2, 0.25)
		_ = ringCoreStep(150, off, may, 0.2)
		_, _, _, _ = ringLabelBox(30, 10, 252, 12)
		_, _, _, _ = ringTipBox(30, 10, 252, 24, 160, 22)
	})
	if allocs != 0 {
		t.Fatalf("на кадр %v выделений", allocs)
	}
}

func TestGatherKeepsMaybe(t *testing.T) {
	oldS, oldQ, oldTab := sched, cfg.Queue, tab
	defer func() { sched, cfg.Queue, tab = oldS, oldQ, oldTab }()
	tab = 0
	cfg.Queue = "1.1"
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.Local)
	sched = &Sched{Today: &Day{
		Date:  dayKey(now),
		Q:     map[string][]Interval{"1.1": {{100, 200}}},
		Maybe: map[string][]Interval{"1.1": {{400, 480}}},
	}}
	d := gather(now)
	if !eq(d.day, []Interval{{100, 200}}) || !eq(d.maybe, []Interval{{400, 480}}) {
		t.Fatalf("день %v возможно %v", d.day, d.maybe)
	}
}

func TestGenresVersionMatchesApp(t *testing.T) {
	b, err := os.ReadFile("tools/genres/version.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, strings.ReplaceAll(appVer, ".", ", ")) || !strings.Contains(s, `"`+appVer+`"`) {
		t.Fatal("tools/genres/version.go не совпадает с appVer", appVer)
	}
}
