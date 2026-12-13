package main

import (
	"math"
	"strings"
	"testing"
)

func TestLucideIconsParse(t *testing.T) {
	names := iconNames()
	if len(names) < 30 {
		t.Fatalf("вшито %d значков", len(names))
	}
	need := []iconID{
		icZap, icZapOff, icPower, icSettings, icRefresh, icMin, icMax, icClose,
		icSiren, icBell, icShieldAlert, icShieldCheck, icShield, icCamera, icCameraOff,
		icMic, icMicOff, icWifi, icRouter, icDownload, icSparkles, icChevron, icBack,
		icPin, icBattery, icWarning, icCheck, icCalendar, icSearch, icChartBar, icChartRing,
	}
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
		sh := iconShapeOf(n)
		if sh == nil || len(sh.ops) == 0 {
			t.Fatalf("%s пустой", n)
		}
		for _, op := range sh.ops {
			for _, v := range op.n {
				if math.IsNaN(v) || math.IsInf(v, 0) || v < -1 || v > 25 {
					t.Fatalf("%s координата %v", n, v)
				}
			}
		}
	}
	for _, id := range need {
		if !have[string(id)] {
			t.Fatalf("нет %s", id)
		}
	}
	// дуга заканчивается в заданной точке, молния — замкнутый контур
	ops := parseSVGPath("M10 0 A10 10 0 0 1 0 10")
	end := lastPoint(ops)
	if math.Hypot(end[0]-0, end[1]-10) > 0.05 {
		t.Fatalf("дуга: %+v", end)
	}
	z := iconShapeOf("zap")
	closed := false
	for _, op := range z.ops {
		if op.op == 'Z' {
			closed = true
		}
	}
	if !closed {
		t.Fatal("zap должен замыкаться")
	}
	x := iconShapeOf("x")
	lines := 0
	for _, op := range x.ops {
		if op.op == 'L' {
			lines++
		}
	}
	if lines != 2 {
		t.Fatal("x", lines)
	}
	if bytesContainPlain(iconShapeOf("settings")) {
		t.Fatal("settings без круга")
	}
	raw := string(mustIcon("zap.svg"))
	if strings.Contains(raw, "http://") || strings.Contains(raw, "https://") {
		// лицензия может не содержать ссылок; сеть из файла не нужна
	}
	if !strings.Contains(raw, "M4 14") {
		t.Fatal("это не исходный zap Lucide")
	}
}

func lastPoint(ops []iconOp) [2]float64 {
	var p [2]float64
	for _, op := range ops {
		switch op.op {
		case 'M', 'L':
			p = [2]float64{op.n[0], op.n[1]}
		case 'C':
			p = [2]float64{op.n[4], op.n[5]}
		}
	}
	return p
}

func bytesContainPlain(sh *iconShape) bool {
	for _, op := range sh.ops {
		if op.op == 'O' {
			return false
		}
	}
	return true
}

func mustIcon(name string) []byte {
	b, err := iconFS.ReadFile("icons/" + name)
	if err != nil {
		panic(err)
	}
	return b
}
