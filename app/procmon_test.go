package main

import (
	"math"
	"testing"
	"time"
)

func TestCPUPercent(t *testing.T) {
	const sec = uint64(10_000_000) // 1 с в единицах FILETIME
	if p := cpuPercent(0, sec/2, sec, 1); math.Abs(p-50) > 0.01 {
		t.Fatal(p)
	}
	if p := cpuPercent(0, sec/2, sec, 2); math.Abs(p-25) > 0.01 {
		t.Fatal(p)
	}
	if cpuPercent(0, sec*4, sec, 1) != 100 {
		t.Fatal("не зажато сверху")
	}
	if cpuPercent(10, 9, sec, 1) != 0 || cpuPercent(0, sec, 0, 1) != 0 || cpuPercent(0, sec, sec, 0) != 0 {
		t.Fatal("пустой или обратный интервал")
	}
}

func TestDiskKBs(t *testing.T) {
	if v := diskKBs(0, 2048, time.Second); math.Abs(v-2) > 0.001 {
		t.Fatal(v)
	}
	if diskKBs(100, 50, time.Second) != 0 || diskKBs(0, 100, 0) != 0 {
		t.Fatal("счётчик не должен уходить назад")
	}
}

func TestProcRingOrder(t *testing.T) {
	var h procHist
	for i := 0; i < procHistN+5; i++ {
		h.push(float64(i), float64(i), 0, 0, uint32(i))
	}
	if h.n != procHistN {
		t.Fatal(h.n)
	}
	cpu := h.series(&h.cpu)
	if len(cpu) != procHistN || cpu[0] != 5 || cpu[len(cpu)-1] != float64(procHistN+4) {
		t.Fatalf("старые должны уйти: %v…%v", cpu[0], cpu[len(cpu)-1])
	}
	last, ok := h.latest(&h.cpu)
	if !ok || last != float64(procHistN+4) || h.handles != uint32(procHistN+4) {
		t.Fatal(last, h.handles)
	}
}

func TestSparkNorm(t *testing.T) {
	flat := sparkNorm([]float64{3, 3, 3})
	for _, v := range flat {
		if v != 0.42 {
			t.Fatal(flat)
		}
	}
	up := sparkNorm([]float64{0, 5, 10})
	if up[0] != 0 || up[1] != 0.5 || up[2] != 1 {
		t.Fatal(up)
	}
	if sparkNorm(nil) != nil {
		t.Fatal("пусто")
	}
}

func TestProcFormats(t *testing.T) {
	defer setLang("ru")
	setLang("uk")
	if fmtCPU(4.2) != "4,2%" || fmtCPU(12) != "12%" || fmtMB(8.5) != "8,5" || fmtKBs(1.2) != "1,2" {
		t.Fatal(fmtCPU(4.2), fmtCPU(12), fmtMB(8.5), fmtKBs(1.2))
	}
	setLang("en")
	if fmtCPU(4.2) != "4.2%" || fmtMB(86) != "86" || fmtKBs(0) != "0" || fmtKBs(24) != "24" {
		t.Fatal(fmtCPU(4.2), fmtMB(86), fmtKBs(0), fmtKBs(24))
	}
}
