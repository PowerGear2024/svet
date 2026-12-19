package main

import "fmt"

// ---------- палитра «Світло» ----------

const (
	cBg     col = 0x0C121B
	cBorder col = 0x222D3A
	cDiv    col = 0x18212D
	cText   col = 0xE7EDF4
	cSub    col = 0x7D8A99
	cFaint  col = 0x4A5563

	cGreen  col = 0x34D399
	cAmber  col = 0xFBBF24
	cRed    col = 0xE11D48
	cBlue   col = 0x38BDF8
	cViolet col = 0xA78BFA
	cTeal   col = 0x2DD4BF
	cNvidia col = 0x77B900
)

// heatCol — плавно зелёный → жёлтый → красный по значению в диапазоне.
func heatCol(v, lo, hi float64) col {
	t := (v - lo) / (hi - lo)
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	if t < 0.5 {
		return mix(cGreen, cAmber, t*2)
	}
	return mix(cAmber, cRed, (t-0.5)*2)
}

// ---------- вёрстка ----------

const (
	cardW   = 238.0
	padX    = 13.0
	headerH = 34.0
	rowH    = 35.0
	footerH = 27.0
	iconS   = 16.0
	sparkW  = 58.0
	sparkH  = 22.0
)

const (
	idCPU = iota
	idRAM
	idDisk
	idNet
	idGPUd
	idGPUi
)

var (
	rowIDs []int
	cardH  float64
)

func setupLayout() {
	rowIDs = []int{idCPU, idRAM, idDisk, idNet}
	if st.haveNV {
		rowIDs = append(rowIDs, idGPUd)
	}
	if st.haveIGPU {
		rowIDs = append(rowIDs, idGPUi)
	}
	cardH = headerH + float64(len(rowIDs))*rowH + footerH
}

// ---------- форматирование ----------

func fpct(v float64) string  { return fmt.Sprintf("%.0f%%", v) }
func fghz(v float64) string  { if v <= 0 { return "" }; return fmt.Sprintf("%.2f ГГц", v) }
func ftemp(v float64) string { if v <= 0 { return "" }; return fmt.Sprintf("%.0f°C", v) }
func fupt(sec uint64) string {
	return fmt.Sprintf("%d:%02d:%02d", sec/3600, (sec%3600)/60, sec%60)
}
func frate(b float64) string {
	switch {
	case b < 1024:
		return fmt.Sprintf("%.0f Б/с", b)
	case b < 1024*1024:
		return fmt.Sprintf("%.0f КБ/с", b/1024)
	default:
		return fmt.Sprintf("%.1f МБ/с", b/1024/1024)
	}
}

// shortGPU укорачивает имя адаптера для подписи.
func shortGPU(name string) string {
	up := name
	for _, k := range []string{"RTX", "GTX", "RX"} {
		if i := indexOf(up, k); i >= 0 {
			rest := up[i:]
			// до слова "Laptop"/конца
			out := k
			tail := rest[len(k):]
			num := ""
			for _, r := range tail {
				if r == ' ' && num != "" {
					break
				}
				if r >= '0' && r <= '9' {
					num += string(r)
				} else if num != "" {
					break
				}
			}
			if num != "" {
				return out + " " + num
			}
			return out
		}
	}
	if indexOf(up, "Intel") >= 0 {
		if indexOf(up, "UHD") >= 0 {
			return "Intel UHD"
		}
		if indexOf(up, "Iris") >= 0 {
			return "Intel Iris"
		}
		return "Intel"
	}
	if len(name) > 14 {
		return name[:14]
	}
	return name
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// ---------- рисование ----------

func (c canvas) valueLine(x, y float64, big string, bigCl col, sub string, subCl col) {
	c.text(big, x, y, 130, 16, 12.5, fBold, bigCl, DT_LEFT|DT_SINGLELINE)
	if sub != "" {
		w := c.measure(big, 12.5, fBold)
		c.text(sub, x+w+5, y+2.5, 130, 14, 8.6, fSemibold, subCl, DT_LEFT|DT_SINGLELINE)
	}
}

func drawSpark(c canvas, x, y, w, h float64, s *series, maxv float64, cl col) {
	if maxv <= 0 {
		maxv = 1
	}
	pts := make([]pointF, 0, histN)
	for i := 0; i < histN; i++ {
		v := s.get(i) / maxv
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		fx := x + w*float64(i)/float64(histN-1)
		fy := y + h - h*v
		pts = append(pts, pointF{float32(px(fx)), float32(px(fy))})
	}
	area := make([]pointF, 0, histN+2)
	area = append(area, pts...)
	area = append(area, pointF{float32(px(x + w)), float32(px(y + h))}, pointF{float32(px(x)), float32(px(y + h))})
	c.polyFill(area, cl, 38)
	c.polyLine(pts, 1.5, cl, 255)
}

func drawWidget(c canvas) {
	// фон, рамка, лёгкий блик сверху
	c.round(0, 0, cardW, cardH, cardRadius, cBg)
	c.fill(0, 0, cardW, 0.8, 0x1B2736, 90)
	c.borderA(0.5, 0.5, cardW-1, cardH-1, cardRadius, cBorder, 255, 1)

	// шапка
	iconBolt(c, padX, 9, 15, cGreen, 255)
	c.text("Світло", padX+20, 8, 80, 16, 11, fBold, cText, DT_LEFT|DT_SINGLELINE)
	wl := c.measure("Світло", 11, fBold)
	c.text("Монітор", padX+20+wl+6, 9.5, 80, 14, 8.6, fSemibold, cSub, DT_LEFT|DT_SINGLELINE)
	c.text(fupt(st.uptime), cardW-padX-110, 10, 110, 14, 8.8, fSemibold, cSub, DT_RIGHT|DT_SINGLELINE)
	c.line(padX, headerH-1, cardW-padX, headerH-1, 1, cDiv, 255)

	for i, id := range rowIDs {
		ry := headerH + float64(i)*rowH
		if i > 0 {
			c.line(padX, ry, cardW-padX, ry, 0.8, cDiv, 255)
		}
		drawRow(c, ry, id)
	}

	foot := fmt.Sprintf("процеси %d   ·   потоки %d", st.procs, st.threads)
	c.text(foot, 0, cardH-footerH+7, cardW, 14, 8.6, fMedium, cSub, DT_CENTER|DT_SINGLELINE)
}

func drawRow(c canvas, ry float64, id int) {
	var (
		label, big, sub       string
		accent, bigCl, subCl  col
		sparkS                *series
		maxv                  float64
		sparkCl               col
		iconFn                func(canvas, float64, float64, float64, col)
	)
	subCl = cSub

	switch id {
	case idCPU:
		label, iconFn, accent = "Процесор", iconCPU, cBlue
		big, bigCl = fpct(st.cpuPct), heatCol(st.cpuPct, 0, 100)
		sub = fghz(st.cpuGhz)
		sparkS, maxv, sparkCl = &st.cpu, 100, heatCol(st.cpuPct, 0, 100)
	case idRAM:
		label, iconFn, accent = "Пам'ять", iconRAM, cViolet
		big, bigCl = fpct(st.memPct), heatCol(st.memPct, 0, 100)
		sub = fmt.Sprintf("%.1f/%.0f ГБ", st.memUsed, st.memTot)
		sparkS, maxv, sparkCl = &st.mem, 100, heatCol(st.memPct, 0, 100)
	case idDisk:
		label, iconFn, accent = "Диск", iconDisk, cTeal
		big, bigCl = fpct(st.diskPct), heatCol(st.diskPct, 0, 100)
		sparkS, maxv, sparkCl = &st.disk, 100, heatCol(st.diskPct, 0, 100)
	case idNet:
		label, iconFn, accent = "Мережа", iconNet, cGreen
		big, bigCl = "↓ "+frate(st.netDown), cText
		sub, subCl = "↑ "+frate(st.netUp), cSub
		m := st.net.max() * 1.25
		if m < 64*1024 {
			m = 64 * 1024
		}
		sparkS, maxv, sparkCl = &st.net, m, cGreen
	case idGPUd:
		label, iconFn, accent = shortGPU(gDiscreteName), iconGPU, cNvidia
		big, bigCl = fpct(st.nvLoad), heatCol(st.nvLoad, 0, 100)
		if st.nvTempOK {
			sub, subCl = ftemp(st.nvTemp), heatCol(st.nvTemp, 45, 85)
			if st.nvMemT > 0 {
				sub += fmt.Sprintf(" · %.1f ГБ", st.nvMemU)
			}
		}
		sparkS, maxv, sparkCl = &st.gpuN, 100, heatCol(st.nvLoad, 0, 100)
	case idGPUi:
		label, iconFn, accent = shortGPU(gIGPUName), iconGPU, cBlue
		big, bigCl = fpct(st.igpuLoad), heatCol(st.igpuLoad, 0, 100)
		sparkS, maxv, sparkCl = &st.gpuI, 100, heatCol(st.igpuLoad, 0, 100)
	}

	iconFn(c, padX, ry+(rowH-iconS)/2, iconS, accent)
	c.text(label, padX+iconS+6, ry+4.5, 120, 12, 8.3, fMedium, cSub, DT_LEFT|DT_SINGLELINE)
	c.valueLine(padX+iconS+6, ry+13.5, big, bigCl, sub, subCl)
	drawSpark(c, cardW-padX-sparkW, ry+(rowH-sparkH)/2, sparkW, sparkH, sparkS, maxv, sparkCl)
}
