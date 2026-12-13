package main

import "testing"

// Виджет над панелью задач: и меню, и настройки растут вверх от его нижнего края,
// правый край остаётся на месте. Раньше окно ставилось целиком над виджетом
// с зазором — между низом окна и панелью задач оставалась пустая полоса.
func TestGrowFromBottomRightStaysFlush(t *testing.T) {
	wa := RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1000}
	aw, ah := 220, 58
	ax := int(wa.Right) - aw - 12
	ay := int(wa.Bottom) - ah - 12
	widgetBottom, widgetRight := ay+ah, ax+aw

	var prevBottom, prevRight int
	for i, h := range []int{420, 640} { // меню и настройки — разная высота, тот же край
		w := 312
		x, y := growFrom(ax, ay, aw, ah, w, h, wa)
		if y+h != widgetBottom {
			t.Fatalf("height %d: window bottom %d, widget bottom %d", h, y+h, widgetBottom)
		}
		if x+w != widgetRight {
			t.Fatalf("height %d: window right %d, widget right %d", h, x+w, widgetRight)
		}
		if y < int(wa.Top) || y+h > int(wa.Bottom) || x < int(wa.Left) || x+w > int(wa.Right) {
			t.Fatalf("height %d: window %d,%d %dx%d leaves the work area", h, x, y, w, h)
		}
		// зазор высотой с виджет больше не появляется
		if y+h == ay-10 {
			t.Fatalf("height %d: window still sits a gap above the widget", h)
		}
		if i > 0 && (y+h != prevBottom || x+w != prevRight) {
			t.Fatalf("anchor moved when the window changed height")
		}
		prevBottom, prevRight = y+h, x+w
	}
}

// Виджет вплотную к панели задач (низ рабочей области) — низ окна там же.
func TestGrowFromFlushWithTaskbar(t *testing.T) {
	wa := RECT{Left: 0, Top: 0, Right: 1600, Bottom: 900}
	aw, ah := 220, 58
	ax := int(wa.Right) - aw
	ay := int(wa.Bottom) - ah
	x, y := growFrom(ax, ay, aw, ah, 312, 480, wa)
	if y+480 != int(wa.Bottom) || x+312 != int(wa.Right) {
		t.Fatalf("got %d,%d bottom-right %d,%d, want flush with %d,%d", x, y, x+312, y+480, wa.Right, wa.Bottom)
	}
}

// Виджет у верхнего правого угла — окно растёт вниз, верх и правый край на месте.
func TestGrowFromTopRightGrowsDown(t *testing.T) {
	wa := RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
	aw, ah := 220, 58
	ax := int(wa.Right) - aw - 12
	ay := int(wa.Top) + 12
	x, y := growFrom(ax, ay, aw, ah, 312, 420, wa)
	if y != ay {
		t.Fatalf("top moved: got %d, widget top %d", y, ay)
	}
	if x+312 != ax+aw {
		t.Fatalf("right moved: got %d, widget right %d", x+312, ax+aw)
	}
	x2, y2 := growFrom(ax, ay, aw, ah, 312, 640, wa)
	if y2 != ay || x2+312 != ax+aw {
		t.Fatalf("settings left the top-right anchor: %d,%d", x2, y2)
	}
}

// Виджет у левого края — окно растёт вправо от его левого края.
func TestGrowFromTopLeft(t *testing.T) {
	wa := RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
	ax, ay, aw, ah := int(wa.Left)+12, int(wa.Top)+12, 220, 58
	x, y := growFrom(ax, ay, aw, ah, 312, 420, wa)
	if x != ax || y != ay {
		t.Fatalf("got %d,%d, want top-left %d,%d", x, y, ax, ay)
	}
}

// Виджет внизу слева — низ и левый край общие.
func TestGrowFromBottomLeft(t *testing.T) {
	wa := RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
	aw, ah := 220, 58
	ax := int(wa.Left) + 12
	ay := int(wa.Bottom) - ah - 12
	x, y := growFrom(ax, ay, aw, ah, 312, 420, wa)
	if x != ax || y+420 != ay+ah {
		t.Fatalf("got %d,%d (bottom %d), want left %d bottom %d", x, y, y+420, ax, ay+ah)
	}
}

// Окно выше экрана не уезжает за рабочую область: верх прижат к верху, низ не ниже панели.
func TestGrowFromClampsTallWindow(t *testing.T) {
	wa := RECT{Left: 0, Top: 0, Right: 800, Bottom: 600}
	ax, ay, aw, ah := 800-220-12, 12, 220, 58
	x, y := growFrom(ax, ay, aw, ah, 312, 700, wa)
	if y != int(wa.Top) {
		t.Fatalf("tall window y=%d, want %d", y, wa.Top)
	}
	if x < int(wa.Left) || x+312 > int(wa.Right) {
		t.Fatalf("tall window x=%d leaves the work area", x)
	}
	// у нижнего края то же самое: окно остаётся в рабочей области
	ay = int(wa.Bottom) - ah
	_, y = growFrom(ax, ay, aw, ah, 312, 700, wa)
	if y != int(wa.Top) {
		t.Fatalf("tall window from the bottom y=%d, want %d", y, wa.Top)
	}
}

// Поровну места сверху и снизу — растём вниз (верх виджета остаётся верхом окна).
func TestGrowFromTiePrefersDownAndRight(t *testing.T) {
	wa := RECT{Left: 0, Top: 0, Right: 1000, Bottom: 800}
	aw, ah := 200, 40
	ax := (int(wa.Left) + int(wa.Right) - aw) / 2
	ay := (int(wa.Top) + int(wa.Bottom) - ah) / 2
	x, y := growFrom(ax, ay, aw, ah, 300, 200, wa)
	if y != ay {
		t.Fatalf("tie grew up: y=%d, widget top %d", y, ay)
	}
	if x+300 != ax+aw {
		t.Fatalf("tie grew left-aligned: right %d, widget right %d", x+300, ax+aw)
	}
}

func TestClampToWork(t *testing.T) {
	wa := RECT{Left: 0, Top: 0, Right: 1000, Bottom: 800}
	x, y := clampToWork(800, 700, 200, 100, wa)
	if x != 800 || y != 700 {
		t.Fatalf("flush rect moved to %d,%d", x, y)
	}
	x, y = clampToWork(900, 750, 200, 100, wa)
	if x != 800 || y != 700 {
		t.Fatalf("overhang clamped to %d,%d, want 800,700", x, y)
	}
	x, y = clampToWork(-10, -20, 50, 40, wa)
	if x != 0 || y != 0 {
		t.Fatalf("negative origin clamped to %d,%d", x, y)
	}
	x, y = clampToWork(-10, -20, 50, 40, RECT{})
	if x != -10 || y != -20 {
		t.Fatalf("invalid work area changed coords to %d,%d", x, y)
	}
}

func TestLerpRectKeepsSharedEdge(t *testing.T) {
	// Низ и правый край общие. Дробный шаг раньше сдвигал низ на пиксель
	// из-за раздельного округления y и h.
	const ax, ay, aw, ah = 1400, 942, 220, 58
	const bx, by, bw, bh = 1308, 600, 312, 400
	if ax+aw != bx+bw || ay+ah != by+bh {
		t.Fatal("fixture does not share the bottom-right corner")
	}
	for _, tStep := range []float64{0, 0.0043859649122807016, 0.5, 1} {
		x, y, w, h := lerpRect(ax, ay, aw, ah, bx, by, bw, bh, tStep)
		if y+h != ay+ah {
			t.Fatalf("t=%v bottom %d, want %d", tStep, y+h, ay+ah)
		}
		if x+w != ax+aw {
			t.Fatalf("t=%v right %d, want %d", tStep, x+w, ax+aw)
		}
	}
	// Общий верх: растём вниз, верх не двигается.
	_, y, _, h := lerpRect(100, 12, 220, 58, 100, 12, 220, 400, 0.3)
	if y != 12 {
		t.Fatalf("shared top moved to %d (h=%d)", y, h)
	}
}

func TestStickEdges(t *testing.T) {
	if !stickBottom(942, 58, 600, 400) || stickBottom(12, 58, 12, 400) {
		t.Fatal("stickBottom")
	}
	if !stickRight(1400, 220, 1308, 312) || stickRight(12, 220, 12, 312) {
		t.Fatal("stickRight")
	}
}
