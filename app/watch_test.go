package main

import (
	"strings"
	"testing"
)

func TestWatchBackLabelFits(t *testing.T) {
	want := [3]string{"К виджету", "До віджета", "To widget"}
	if watchBackLbl != want {
		t.Fatal(watchBackLbl)
	}
	for _, s := range watchBackLbl {
		if strings.Contains(s, "←") || strings.Contains(s, "<") {
			t.Fatalf("лишняя стрелка: %q", s)
		}
		_, btnW, labelX, labelW := watchBackMetrics(s)
		measured := textW(s, 13, fSemibold)
		if labelW < measured {
			t.Fatalf("%q: поле текста %v уже строки %v", s, labelW, measured)
		}
		if btnW < (labelX-16)+measured+12 {
			t.Fatalf("%q: кнопка %v не вмещает текст %v", s, btnW, measured)
		}
	}
}

func TestGuardPowerDot(t *testing.T) {
	old, oldOK := guardCur, guardOK
	t.Cleanup(func() {
		guardCur, guardOK = old, oldOK
	})
	guardOK = false
	guardCur = guardSnap{Power: &guardPower{AC: "online", Present: true, Percent: 100}}
	if _, on := guardPowerDot(); on {
		t.Fatal("без модуля точки нет")
	}
	guardOK = true
	cl, on := guardPowerDot()
	if !on || cl != cGreen {
		t.Fatalf("сеть: %v %v", cl, on)
	}
	guardCur.Power.AC = "battery"
	cl, on = guardPowerDot()
	if !on || cl != cAmber {
		t.Fatalf("батарея: %v %v", cl, on)
	}
	guardCur.Power.Present = false
	if _, on := guardPowerDot(); on {
		t.Fatal("без батареи точки нет")
	}
	guardCur.Power = nil
	if _, on := guardPowerDot(); on {
		t.Fatal("старый снимок без питания")
	}
}

func TestGuardWatchStaleAndUpgrade(t *testing.T) {
	old, oldOK := guardCur, guardOK
	modSetVer("svetguard", "")
	modSetBusy("svetguard", false)
	mu.Lock()
	prevOn := cfg.GuardOn
	cfg.GuardOn = false
	mu.Unlock()
	stageMu.Lock()
	oldQ := stageQ
	stageQ = nil
	stageMu.Unlock()
	t.Cleanup(func() {
		guardCur, guardOK = old, oldOK
		modSetVer("svetguard", "")
		modSetBusy("svetguard", false)
		mu.Lock()
		cfg.GuardOn = prevOn
		mu.Unlock()
		stageMu.Lock()
		stageQ = oldQ
		stageMu.Unlock()
	})

	guardOK = true
	guardCur = guardSnap{Version: "1.2.0"}
	if !guardWatchStale() || !shouldUpgradeGuard() {
		t.Fatal("1.2.0 должен обновляться")
	}
	oldSnap, err := parseGuardSnap([]byte(`{"ok":true,"version":"1.2.0","cam":false,"mic":false,"devices":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	guardCur = oldSnap
	if !guardWatchStale() || oldSnap.Power != nil || oldSnap.Net != nil || oldSnap.Startup != nil {
		t.Fatal("снимок 1.2.0 без питания, сети и автозапуска")
	}

	guardCur = guardSnap{Version: "1.3.0", Power: &guardPower{AC: "online", Present: true, Percent: 80}}
	if guardWatchStale() || shouldUpgradeGuard() {
		t.Fatal("1.3.0 уже с питанием")
	}
	empty := []guardConn{}
	guardCur = guardSnap{Version: "1.3.0", Net: empty}
	if guardWatchStale() {
		t.Fatal("пустой список сети у 1.3.0 — это не старый модуль")
	}

	guardOK = false
	guardCur = guardSnap{}
	modSetVer("svetguard", "")
	if !guardWatchStale() || shouldUpgradeGuard() {
		t.Fatal("выключенный сторож без снимка не качаем")
	}
	mu.Lock()
	cfg.GuardOn = true
	mu.Unlock()
	if !shouldUpgradeGuard() || !watchShowsUpgrade() {
		t.Fatal("включённый сторож без данных 1.3.0")
	}
	modSetBusy("svetguard", true)
	if shouldUpgradeGuard() || !watchShowsUpgrade() {
		t.Fatal("повторный запуск, пока проверка уже идёт")
	}
}
