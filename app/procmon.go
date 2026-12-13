package main

import (
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

// Живая нагрузка собственного процесса: раз в секунду, кольцо на минуту.
// Считается только этот процесс (GetCurrentProcess), без внешних библиотек.

const procHistN = 60

const (
	cCPU  col = 0x38BDF8
	cRAM  col = 0xA78BFA
	cDisk col = 0xF59E0B
	cGDI  col = 0x34D399
)

const (
	watchSparkY = 56.0
	watchSparkH = 152.0
	watchTabsY  = 216.0
	watchBodyY  = 256.0
)

var (
	pGetCurrentProcess     = kernel32.NewProc("GetCurrentProcess")
	pGetProcessTimes       = kernel32.NewProc("GetProcessTimes")
	pGetProcessIoCounters  = kernel32.NewProc("GetProcessIoCounters")
	pGetProcessHandleCount = kernel32.NewProc("GetProcessHandleCount")
	pGetProcessMemoryInfo  = newLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	pGetGuiResources       = user32.NewProc("GetGuiResources")
)

type procHist struct {
	cpu, ram, disk, gdi [procHistN]float64
	at, n               int
	handles             uint32
	ready               bool
	prevCPU, prevIO     uint64
	prev                time.Time
}

var procH procHist

func (h *procHist) push(cpu, ram, disk, gdi float64, handles uint32) {
	h.cpu[h.at] = cpu
	h.ram[h.at] = ram
	h.disk[h.at] = disk
	h.gdi[h.at] = gdi
	h.handles = handles
	h.at = (h.at + 1) % procHistN
	if h.n < procHistN {
		h.n++
	}
}

func (h *procHist) series(src *[procHistN]float64) []float64 {
	if h.n == 0 {
		return nil
	}
	out := make([]float64, h.n)
	start := h.at - h.n
	if start < 0 {
		start += procHistN
	}
	for i := 0; i < h.n; i++ {
		out[i] = src[(start+i)%procHistN]
	}
	return out
}

func (h *procHist) latest(src *[procHistN]float64) (float64, bool) {
	if h.n == 0 {
		return 0, false
	}
	i := h.at - 1
	if i < 0 {
		i = procHistN - 1
	}
	return src[i], true
}

// cpuPercent — доля процессора этого процесса: (user+kernel) / прошедшее время / число ядер.
// Время в единицах FILETIME (100 нс). Результат зажат в 0..100.
func cpuPercent(prev, cur, wall uint64, ncpu int) float64 {
	if ncpu < 1 || wall == 0 || cur < prev {
		return 0
	}
	pct := float64(cur-prev) / float64(wall) / float64(ncpu) * 100
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func diskKBs(prev, cur uint64, elapsed time.Duration) float64 {
	if elapsed <= 0 || cur < prev {
		return 0
	}
	return float64(cur-prev) / elapsed.Seconds() / 1024
}

func sparkNorm(v []float64) []float64 {
	if len(v) == 0 {
		return nil
	}
	minV, maxV := v[0], v[0]
	for _, x := range v[1:] {
		if x < minV {
			minV = x
		}
		if x > maxV {
			maxV = x
		}
	}
	out := make([]float64, len(v))
	span := maxV - minV
	if span < 1e-6 {
		for i := range out {
			out[i] = 0.42
		}
		return out
	}
	for i, x := range v {
		out[i] = (x - minV) / span
	}
	return out
}

func procSample(now time.Time) {
	cpu, ws, io, gdi, handles, ok := readProcRaw()
	if !ok {
		return
	}
	var cpuPct, disk float64
	if procH.ready {
		wall := uint64(now.Sub(procH.prev).Nanoseconds() / 100)
		cpuPct = cpuPercent(procH.prevCPU, cpu, wall, runtime.NumCPU())
		disk = diskKBs(procH.prevIO, io, now.Sub(procH.prev))
	}
	procH.push(cpuPct, float64(ws)/(1024*1024), disk, float64(gdi), handles)
	procH.prevCPU, procH.prevIO, procH.prev, procH.ready = cpu, io, now, true
}

func readProcRaw() (cpu100ns, wsBytes, ioBytes uint64, gdi, handles uint32, ok bool) {
	h, _, _ := pGetCurrentProcess.Call()
	if h == 0 {
		return
	}
	var create, exit, kernel, user struct{ lo, hi uint32 }
	if r, _, _ := pGetProcessTimes.Call(h,
		uintptr(unsafe.Pointer(&create)), uintptr(unsafe.Pointer(&exit)),
		uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); r == 0 {
		return
	}
	cpu100ns = (uint64(kernel.hi)<<32 | uint64(kernel.lo)) + (uint64(user.hi)<<32 | uint64(user.lo))

	var mem struct {
		cb, faults                     uint32
		peakWS, ws                     uintptr
		qPeakPaged, qPaged             uintptr
		qPeakNon, qNon, page, peakPage uintptr
	}
	mem.cb = uint32(unsafe.Sizeof(mem))
	if r, _, _ := pGetProcessMemoryInfo.Call(h, uintptr(unsafe.Pointer(&mem)), uintptr(mem.cb)); r != 0 {
		wsBytes = uint64(mem.ws)
	}
	var io struct {
		readOps, writeOps, otherOps uint64
		readB, writeB, otherB       uint64
	}
	if r, _, _ := pGetProcessIoCounters.Call(h, uintptr(unsafe.Pointer(&io))); r != 0 {
		ioBytes = io.readB + io.writeB
	}
	if r, _, _ := pGetGuiResources.Call(h, 0 /*GR_GDIOBJECTS*/); r != 0 {
		gdi = uint32(r)
	}
	var hc uint32
	if r, _, _ := pGetProcessHandleCount.Call(h, uintptr(unsafe.Pointer(&hc))); r != 0 {
		handles = hc
	}
	ok = true
	return
}

func fmtDot(v float64, prec int) string {
	s := strconv.FormatFloat(v, 'f', prec, 64)
	if decSep() == "," {
		s = strings.ReplaceAll(s, ".", ",")
	}
	return s
}

func fmtCPU(v float64) string {
	if v < 10 {
		return fmtDot(v, 1) + "%"
	}
	return fmtDot(v, 0) + "%"
}

func fmtMB(v float64) string {
	if v >= 10 {
		return fmtDot(v, 0)
	}
	return fmtDot(v, 1)
}

func fmtKBs(v float64) string {
	if v < 0.05 {
		return "0"
	}
	if v < 10 {
		return fmtDot(v, 1)
	}
	return fmtDot(v, 0)
}

func drawProcCard(c canvas, sk skin, x, y, w, h float64) {
	sk.card(c, x, y, w, h, 16)
	type cell struct {
		label, big, unit string
		cl               col
		series           []float64
	}
	cpu, okC := procH.latest(&procH.cpu)
	ram, okR := procH.latest(&procH.ram)
	disk, okD := procH.latest(&procH.disk)
	gdi, okG := procH.latest(&procH.gdi)
	dash := "—"
	cells := []cell{
		{tr("ЦП"), dash, "", cCPU, procH.series(&procH.cpu)},
		{tr("Память"), dash, tr("МБ"), cRAM, procH.series(&procH.ram)},
		{tr("Диск"), dash, tr("КБ/с"), cDisk, procH.series(&procH.disk)},
		{"GDI", dash, "", cGDI, procH.series(&procH.gdi)},
	}
	if okC {
		cells[0].big = fmtCPU(cpu)
	}
	if okR {
		cells[1].big = fmtMB(ram)
	}
	if okD {
		cells[2].big = fmtKBs(disk)
	}
	if okG {
		cells[3].big = strconv.Itoa(int(gdi + 0.5))
		if procH.handles > 0 {
			cells[3].unit = trf("дескр. %d", procH.handles)
		}
	}
	colW := w / 4
	for i, cell := range cells {
		cx := x + float64(i)*colW
		c.circle(cx+14, y+16, 3.4, cell.cl)
		c.text(cell.label, cx+22, y+6, colW-28, 18, 11, fSemibold, cell.cl, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		c.text(cell.big, cx+10, y+24, colW-16, 26, 18, fBold, sk.text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		if cell.unit != "" {
			c.text(cell.unit, cx+10, y+48, colW-16, 14, 10, fRegular, sk.dim, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		}
	}
	gx, gy, gw, gh := x+12, y+66, w-24, h-78
	if gh < 24 {
		return
	}
	c.roundA(gx, gy+gh-1, gw, 1, 0, cWhite, 22)
	restore := c.clipIn(gx, gy-4, gw, gh+6)
	for _, cell := range cells {
		drawSpark(c, cell.series, gx, gy, gw, gh-2, cell.cl)
	}
	restore()
}

func drawSpark(c canvas, series []float64, x, y, w, h float64, cl col) {
	if len(series) == 0 || w < 8 || h < 8 {
		return
	}
	norm := sparkNorm(series)
	n := len(norm)
	base := y + h
	yAt := func(v float64) float64 {
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		return base - h*v
	}
	var pts []pointF
	if n == 1 {
		yy := yAt(norm[0])
		pts = []pointF{{float32(px(x)), float32(px(yy))}, {float32(px(x + w)), float32(px(yy))}}
	} else {
		xAt := func(i int) float64 { return x + w*float64(i)/float64(n-1) }
		pts = smoothCurve(norm, xAt, yAt)
	}
	if len(pts) < 2 {
		return
	}
	poly := append([]pointF{}, pts...)
	poly = append(poly, pointF{pts[len(pts)-1].X, float32(px(base))}, pointF{pts[0].X, float32(px(base))})
	b := c.lineBrush(x, y, x, base, []gstop{{0, cl, 78}, {1, cl, 0}})
	call(pGdipFillPolygon, c.g, b, uintptr(unsafe.Pointer(&poly[0])), uintptr(len(poly)), 0)
	call(pGdipDeleteBrush, b)
	c.polyline(pts, 4.4, cl, 42)
	c.polyline(pts, 1.7, cl, 235)
}
