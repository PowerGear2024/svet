package main

import "time"

// Настройки — через контекстное меню (правый клик): город, очередь,
// вид виджета (все 5), дизайн шкалы (все 5), автозагрузка, обновление.

const (
	idRefresh    = 2
	idAutostart  = 3
	idUpdate     = 4
	idCityBase   = 100
	idQueueBase  = 200
	idLayoutBase = 300
	idScaleBase  = 400
	idThemeBase   = 500
	idOpacityBase = 600
	idNotifyBase  = 700
)

var layoutNames = []string{"", "Кольцо", "Свечение", "Строка", "Большой", "Шкала"}
var opacityLevels = []int{100, 90, 80, 70, 60, 50}
var notifyLevels = []int{0, 5, 10, 15, 30, 60}

func notifyLabel(m int) string {
	if m == 0 {
		return "Выкл"
	}
	return "за " + itoa(m) + " мин"
}

func checkFlag(on bool) uintptr {
	if on {
		return MF_STRING | MF_CHECKED
	}
	return MF_STRING
}

func showMenu(hwnd uintptr) {
	m := call(pCreatePopupMenu)

	city := subMenu()
	cur := cfgCopy()
	for i, ci := range cityCatalog {
		menuItem(city, checkFlag(ci.ID == cur.City), uintptr(idCityBase+i), ci.Name)
	}
	menuItem(m, MF_POPUP, city, "Город")

	queue := subMenu()
	qs := queuesFor(cfgCopy().City)
	curQ := cfgCopy().Queue
	for i, q := range qs {
		menuItem(queue, checkFlag(q == curQ), uintptr(idQueueBase+i), "Очередь "+q)
	}
	menuItem(m, MF_POPUP, queue, "Очередь")

	lay := subMenu()
	for n := 1; n <= 5; n++ {
		menuItem(lay, checkFlag(n == cur.Layout), uintptr(idLayoutBase+n), layoutNames[n])
	}
	menuItem(m, MF_POPUP, lay, "Вид виджета")

	th := subMenu()
	for i, p := range palettes {
		menuItem(th, checkFlag(i+1 == cur.Theme), uintptr(idThemeBase+i+1), p.name)
	}
	menuItem(m, MF_POPUP, th, "Цвет")

	op := subMenu()
	for i, lvl := range opacityLevels {
		menuItem(op, checkFlag(lvl == cur.Opacity), uintptr(idOpacityBase+i), itoa(lvl)+"%")
	}
	menuItem(m, MF_POPUP, op, "Прозрачность")

	nf := subMenu()
	for i, lvl := range notifyLevels {
		menuItem(nf, checkFlag(lvl == cur.NotifyMin), uintptr(idNotifyBase+i), notifyLabel(lvl))
	}
	menuItem(m, MF_POPUP, nf, "Уведомление об отключении")

	menuItem(m, MF_SEPARATOR, 0, "")
	menuItem(m, checkFlag(autostartEnabled()), idAutostart, "Автозагрузка")
	menuItem(m, MF_STRING, idRefresh, "Обновить графики")
	menuItem(m, MF_STRING, idUpdate, "Проверить обновления")
	menuItem(m, MF_SEPARATOR, 0, "")
	menuItem(m, MF_STRING, idExit, "Закрыть")

	cx, cy := cursorPos()
	call(pSetForegroundWin, hwnd)
	call(pTrackPopupMenu, m, TPM_RIGHTBUTTON, uintptr(cx), uintptr(cy), 0, hwnd, 0)
	call(pDestroyMenu, m)
}

func onCommand(id int) {
	switch {
	case id == idExit:
		call(pPostQuitMessage, 0)
	case id == idRefresh:
		go refresh()
	case id == idUpdate:
		go checkUpdate(true)
	case id == idAutostart:
		autostartSet(!autostartEnabled(), selfExe())
	case id >= idCityBase && id < idCityBase+len(cityCatalog):
		mu.Lock()
		cfg.City = cityCatalog[id-idCityBase].ID
		qs := queuesFor(cfg.City)
		ok := false
		for _, q := range qs {
			if q == cfg.Queue {
				ok = true
				break
			}
		}
		if !ok && len(qs) > 0 {
			cfg.Queue = qs[0]
		}
		mu.Unlock()
		saveConfig()
		go refresh()
		warnRegionAlert()
	case id >= idQueueBase && id < idQueueBase+len(queuesFor(cfgCopy().City)):
		qs := queuesFor(cfgCopy().City)
		mu.Lock()
		cfg.Queue = qs[id-idQueueBase]
		mu.Unlock()
		saveConfig()
		renderWindow()
		warnRegionAlert()
	case id > idLayoutBase && id <= idLayoutBase+5:
		mu.Lock()
		cfg.Layout = id - idLayoutBase
		mu.Unlock()
		saveConfig()
		resizeWindow()
	case id > idScaleBase && id <= idScaleBase+5:
		mu.Lock()
		cfg.Scale = id - idScaleBase
		mu.Unlock()
		saveConfig()
		renderWindow()
	case id > idThemeBase && id <= idThemeBase+len(palettes):
		mu.Lock()
		cfg.Theme = id - idThemeBase
		mu.Unlock()
		saveConfig()
		refreshBoltCursor()
		applyBoltCursor()
		renderWindow()
	case id >= idOpacityBase && id < idOpacityBase+len(opacityLevels):
		mu.Lock()
		cfg.Opacity = opacityLevels[id-idOpacityBase]
		mu.Unlock()
		saveConfig()
		renderWindow()
	case id >= idNotifyBase && id < idNotifyBase+len(notifyLevels):
		mu.Lock()
		cfg.NotifyMin = notifyLevels[id-idNotifyBase]
		mu.Unlock()
		notifiedStart = time.Time{} // сбросить, чтобы предупредить заново
		saveConfig()
	}
}
