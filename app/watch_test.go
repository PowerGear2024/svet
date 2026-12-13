package main

import (
	"strings"
	"testing"
)

func wideText(s string, size float64, _ int) float64 {
	// Шире среднего Segoe UI Semibold: если влезает здесь, на экране тоже.
	return float64(len([]rune(s))) * size * 0.72
}

func TestWatchBackLabelFits(t *testing.T) {
	want := [3]string{"К виджету", "До віджета", "To widget"}
	if watchBackLbl != want {
		t.Fatal(watchBackLbl)
	}
	title := "Монітор комп'ютера"
	tabs := [3]string{"Мережа", "Автозапуск", "Живлення"}
	for _, s := range watchBackLbl {
		if strings.Contains(s, "←") || strings.Contains(s, "<") {
			t.Fatalf("лишняя стрелка: %q", s)
		}
		ch := layoutWatchChrome(popupW, s, title, tabs, wideText)
		need := wideText(s, ch.backSize, fSemibold)
		if ch.labelW+0.5 < need {
			t.Fatalf("%q: поле текста %v уже строки %v", s, ch.labelW, need)
		}
		if ch.labelX+ch.labelW > ch.backX+ch.backW-6 {
			t.Fatalf("%q: текст вылезает из кнопки", s)
		}
	}
}

func TestWatchChromeFitsWidget(t *testing.T) {
	defer setLang("ru")
	widths := []float64{popupW, 440}
	for _, lang := range []string{"ru", "uk", "en"} {
		setLang(lang)
		back := watchPhrase(watchBackLbl)
		title := tr("Монитор компьютера")
		tabs := [3]string{watchPhrase(watchTabNet), watchPhrase(watchTabBoot), watchPhrase(watchTabPower)}
		for _, W := range widths {
			ch := layoutWatchChrome(W, back, title, tabs, wideText)
			if ch.titleX < ch.backX+ch.backW-0.5 {
				t.Fatalf("%s W=%v: заголовок наехал на кнопку", lang, W)
			}
			if ch.titleX+ch.titleW > W-watchMargin+0.6 {
				t.Fatalf("%s W=%v: заголовок правее окна (%v)", lang, W, ch.titleX+ch.titleW)
			}
			needT := wideText(title, ch.titleSize, fSemibold)
			if ch.titleW+0.5 < needT {
				t.Fatalf("%s W=%v: заголовок %v < %v", lang, W, ch.titleW, needT)
			}
			needB := wideText(back, ch.backSize, fSemibold)
			if ch.labelW+0.5 < needB {
				t.Fatalf("%s W=%v: «%s» %v < %v", lang, W, back, ch.labelW, needB)
			}
			right := ch.tabX + 3*ch.tabW + 2*ch.tabGap
			if right > W-watchMargin+0.6 {
				t.Fatalf("%s W=%v: вкладки правее окна (%v)", lang, W, right)
			}
			for _, lab := range tabs {
				room := tabRoom(ch.tabW, ch.tabIcon, ch.tabPad)
				need := wideText(lab, ch.tabSize, fSemibold)
				if room+0.5 < need {
					t.Fatalf("%s %q: поле %v < %v (icon %v size %v W %v)", lang, lab, room, need, ch.tabIcon, ch.tabSize, W)
				}
			}
		}
	}
}

func TestGuardOffCopy(t *testing.T) {
	defer setLang("ru")
	setLang("uk")
	if tr("Сторож выключен") != "Сторож вимкнений" {
		t.Fatal(tr("Сторож выключен"))
	}
	if tr("Включите Сторожа, чтобы отслеживать сеть, автозапуск и питание.") != "Увімкніть Сторожа, щоб відстежувати мережу, автозапуск і живлення." {
		t.Fatal(tr("Включите Сторожа, чтобы отслеживать сеть, автозапуск и питание."))
	}
	if tr("Включить Сторожа") != "Увімкнути Сторожа" {
		t.Fatal(tr("Включить Сторожа"))
	}
	setLang("en")
	if tr("Сторож выключен") != "Guard is off" {
		t.Fatal(tr("Сторож выключен"))
	}
	if tr("Включите Сторожа, чтобы отслеживать сеть, автозапуск и питание.") != "Enable Guard to monitor network, startup, and power." {
		t.Fatal(tr("Включите Сторожа, чтобы отслеживать сеть, автозапуск и питание."))
	}
	if tr("Включить Сторожа") != "Enable Guard" {
		t.Fatal(tr("Включить Сторожа"))
	}
	setLang("ru")
	if tr("Сторож выключен") != "Сторож выключен" || tr("Включить Сторожа") != "Включить Сторожа" {
		t.Fatal("ru")
	}
}

func TestWatchInlineView(t *testing.T) {
	prevView, prevTab, prevScroll, prevST := view, watchTab, watchScroll, watchScrollT
	prevPop := popL
	old, oldOK := guardCur, guardOK
	mu.Lock()
	prevOn := cfg.GuardOn
	cfg.GuardOn = false
	mu.Unlock()
	t.Cleanup(func() {
		view, watchTab, watchScroll, watchScrollT = prevView, prevTab, prevScroll, prevST
		popL = prevPop
		guardCur, guardOK = old, oldOK
		mu.Lock()
		cfg.GuardOn = prevOn
		mu.Unlock()
	})
	popL = nil
	guardOK = false
	guardCur = guardSnap{}

	view = "settings"
	openWatch()
	if view != "watch" {
		t.Fatalf("открытие: %s", view)
	}
	if watchPopupHeight() > watchMaxH || watchPopupHeight() < watchMinH {
		t.Fatalf("высота %v", watchPopupHeight())
	}
	backToWidget()
	if view != "main" {
		t.Fatalf("назад: %s", view)
	}

	view = "stats"
	openWatch()
	escape()
	if view != "main" {
		t.Fatalf("esc: %s", view)
	}

	openWatch()
	watchTab = 0
	key(0x27)
	if view != "watch" || watchTab != 1 {
		t.Fatalf("вкладка view=%s tab=%d", view, watchTab)
	}
	key(0x25)
	if watchTab != 0 {
		t.Fatal(watchTab)
	}
	popupHidden()
	if view != "main" || watchScroll != 0 {
		t.Fatalf("после закрытия view=%s scroll=%v", view, watchScroll)
	}

	view = "main"
	trayCommand(5)
	if view != "watch" {
		t.Fatalf("трей: %s", view)
	}
}

func TestWatchCompactHeight(t *testing.T) {
	prevView, prevTab := view, watchTab
	old, oldOK := guardCur, guardOK
	mu.Lock()
	prevOn := cfg.GuardOn
	mu.Unlock()
	modSetVer("svetguard", "")
	modSetBusy("svetguard", false)
	t.Cleanup(func() {
		view, watchTab = prevView, prevTab
		guardCur, guardOK = old, oldOK
		mu.Lock()
		cfg.GuardOn = prevOn
		mu.Unlock()
		modSetVer("svetguard", "")
		modSetBusy("svetguard", false)
		watchScroll, watchScrollT = 0, 0
	})
	view = "watch"
	watchTab = 0

	mu.Lock()
	cfg.GuardOn = false
	mu.Unlock()
	guardOK = false
	guardCur = guardSnap{}
	hOff := watchPopupHeight()
	if hOff < watchMinH || hOff > 340 {
		t.Fatalf("сторож выключен: %v", hOff)
	}
	if hOff != watchNaturalH() {
		t.Fatalf("карточка сторожа должна задавать высоту: %v vs %v", hOff, watchNaturalH())
	}
	if watchNeedsScroll() || watchScrollMax() != 0 {
		t.Fatal("выключенный сторож не должен прокручиваться")
	}
	if popupHeight() != hOff {
		t.Fatalf("попап %v, монитор %v", popupHeight(), hOff)
	}

	mu.Lock()
	cfg.GuardOn = true
	mu.Unlock()
	guardOK = true
	guardCur = guardSnap{Version: "1.3.0"}
	hEmpty := watchPopupHeight()
	if hEmpty != watchMinH {
		t.Fatalf("пустая вкладка должна сесть на минимум: %v (natural %v)", hEmpty, watchNaturalH())
	}
	if hEmpty >= hOff {
		t.Fatalf("пустая вкладка %v не компактнее карточки %v", hEmpty, hOff)
	}
	if watchNeedsScroll() {
		t.Fatal("пустая вкладка прокручивается")
	}
	watchScroll, watchScrollT = 0, 0
	if watchWheelBy(48) || watchScrollT != 0 {
		t.Fatal("колесо на коротком списке")
	}

	var net []guardConn
	for i := 0; i < 5; i++ {
		net = append(net, guardConn{Process: "chrome", Proto: "TCP", State: "ESTABLISHED"})
	}
	guardCur.Net = net
	hPop := watchPopupHeight()
	if hPop <= hEmpty || hPop >= watchMaxH {
		t.Fatalf("пять соединений: %v", hPop)
	}
	if hPop != watchNaturalH() || watchNeedsScroll() {
		t.Fatalf("пять соединений должны войти целиком: %v scroll %v", hPop, watchNeedsScroll())
	}

	watchTab = 2
	guardCur.Power = nil
	if h := watchPopupHeight(); h != watchMinH || watchNeedsScroll() {
		t.Fatalf("питание без данных: %v", h)
	}
	guardCur.Power = &guardPower{AC: "online", Present: true, Percent: 80}
	hPower := watchPopupHeight()
	if hPower <= watchMinH || hPower >= watchMaxH || watchNeedsScroll() {
		t.Fatalf("карточка питания: %v scroll %v", hPower, watchNeedsScroll())
	}
	watchTab = 0

	for i := 0; i < 30; i++ {
		net = append(net, guardConn{Process: "svc", Proto: "TCP"})
	}
	guardCur.Net = net
	if watchPopupHeight() != watchMaxH || !watchNeedsScroll() {
		t.Fatalf("длинный список: h=%v scroll=%v max=%v", watchPopupHeight(), watchNeedsScroll(), watchScrollMax())
	}
	watchScrollT = 0
	if !watchWheelBy(48) || watchScrollT != 48 {
		t.Fatalf("колесо: %v", watchScrollT)
	}
	watchWheelBy(10000)
	if watchScrollT != watchScrollMax() {
		t.Fatalf("упор прокрутки %v != %v", watchScrollT, watchScrollMax())
	}
}

func TestWatchEnableGuard(t *testing.T) {
	prevView, prevTab := view, watchTab
	prevPop := popL
	old, oldOK := guardCur, guardOK
	oldDir := cfgDir
	oldKick := guardModuleKick
	mu.Lock()
	prev := cfg
	cfg.GuardOn = false
	mu.Unlock()
	cfgDir = t.TempDir()
	var kicked string
	guardModuleKick = func(id string) { kicked = id }
	modSetBusy("svetguard", false)
	t.Cleanup(func() {
		view, watchTab = prevView, prevTab
		popL = prevPop
		guardCur, guardOK = old, oldOK
		cfgDir = oldDir
		guardModuleKick = oldKick
		mu.Lock()
		cfg = prev
		mu.Unlock()
		modSetBusy("svetguard", false)
	})

	view = "watch"
	watchTab = 0
	guardOK = false
	guardCur = guardSnap{}
	popL = nil
	before := watchPopupHeight()
	watchClick("watch:on")
	if view != "watch" {
		t.Fatalf("вид ушёл: %s", view)
	}
	if !guardOn() {
		t.Fatal("сторож не включился")
	}
	if kicked != "svetguard" {
		t.Fatalf("запуск: %q", kicked)
	}
	var got Config
	if !loadJSON("config.json", &got) || !got.GuardOn {
		t.Fatal("конфиг не сохранил сторожа")
	}
	guardCur = guardSnap{Version: "1.3.0"}
	guardOK = true
	after := watchPopupHeight()
	if after == before {
		t.Fatalf("высота не сменилась: %v", after)
	}
	if after != watchMinH {
		t.Fatalf("пустой монитор после включения: %v", after)
	}
}

func TestOpenWatchKeepsPopupPlace(t *testing.T) {
	prevView, prevPop := view, popL
	old, oldOK := guardCur, guardOK
	mu.Lock()
	prevOn := cfg.GuardOn
	cfg.GuardOn = false
	mu.Unlock()
	t.Cleanup(func() {
		view, popL = prevView, prevPop
		guardCur, guardOK = old, oldOK
		mu.Lock()
		cfg.GuardOn = prevOn
		mu.Unlock()
	})
	guardOK = false
	guardCur = guardSnap{}
	const ax, ay = 40, 80
	popL = &lwin{
		vis: true, shown: true,
		x: ax, y: ay,
		draw:   drawPopup,
		size:   func() (float64, float64) { return popupWidth(), popupHeight() },
		place:  func(int, int) (int, int) { return ax, ay },
		radius: func() float64 { return 24 },
		noise:  func() bool { return true },
	}
	view = "main"
	openWatch()
	if view != "watch" {
		t.Fatalf("view %s", view)
	}
	if popL.x != ax || popL.y != ay {
		t.Fatalf("окно уехало в %d,%d", popL.x, popL.y)
	}
	if popupWidth() != popupW {
		t.Fatalf("ширина %v, у виджета %v", popupWidth(), popupW)
	}
	if popL.w != S(popupW) {
		t.Fatalf("ширина окна %d", popL.w)
	}
	if popL.h < S(watchMinH) || popL.h > S(watchMaxH) {
		t.Fatalf("высота окна %d", popL.h)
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
