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

var layoutNames = []string{"", "Большой", "Компактный", "Средний", "Минимал", "Плитка"}
var scaleNames = []string{"", "Полоса", "Столбики", "Свечение", "Точки", "Сетка"}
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
	for i, ci := range cityCatalog {
		menuItem(city, checkFlag(ci.ID == cfg.City), uintptr(idCityBase+i), ci.Name)
	}
	menuItem(m, MF_POPUP, city, "Город")

	queue := subMenu()
	for i, q := range Queues {
		menuItem(queue, checkFlag(q == cfg.Queue), uintptr(idQueueBase+i), "Очередь "+q)
	}
	menuItem(m, MF_POPUP, queue, "Очередь")

	lay := subMenu()
	for n := 1; n <= 5; n++ {
		menuItem(lay, checkFlag(n == cfg.Layout), uintptr(idLayoutBase+n), layoutNames[n])
	}
	menuItem(m, MF_POPUP, lay, "Вид виджета")

	sc := subMenu()
	for n := 1; n <= 5; n++ {
		menuItem(sc, checkFlag(n == cfg.Scale), uintptr(idScaleBase+n), scaleNames[n])
	}
	menuItem(m, MF_POPUP, sc, "Дизайн шкалы")

	th := subMenu()
	for i, p := range palettes {
		menuItem(th, checkFlag(i+1 == cfg.Theme), uintptr(idThemeBase+i+1), p.name)
	}
	menuItem(m, MF_POPUP, th, "Цвет")

	op := subMenu()
	for i, lvl := range opacityLevels {
		menuItem(op, checkFlag(lvl == cfg.Opacity), uintptr(idOpacityBase+i), itoa(lvl)+"%")
	}
	menuItem(m, MF_POPUP, op, "Прозрачность")

	nf := subMenu()
	for i, lvl := range notifyLevels {
		menuItem(nf, checkFlag(lvl == cfg.NotifyMin), uintptr(idNotifyBase+i), notifyLabel(lvl))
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
		cfg.City = cityCatalog[id-idCityBase].ID
		saveConfig()
		go refresh()
	case id >= idQueueBase && id < idQueueBase+len(Queues):
		cfg.Queue = Queues[id-idQueueBase]
		saveConfig()
		renderWindow()
	case id > idLayoutBase && id <= idLayoutBase+5:
		cfg.Layout = id - idLayoutBase
		saveConfig()
		resizeWindow()
	case id > idScaleBase && id <= idScaleBase+5:
		cfg.Scale = id - idScaleBase
		saveConfig()
		renderWindow()
	case id > idThemeBase && id <= idThemeBase+len(palettes):
		cfg.Theme = id - idThemeBase
		saveConfig()
		renderWindow()
	case id >= idOpacityBase && id < idOpacityBase+len(opacityLevels):
		cfg.Opacity = opacityLevels[id-idOpacityBase]
		saveConfig()
		renderWindow()
	case id >= idNotifyBase && id < idNotifyBase+len(notifyLevels):
		cfg.NotifyMin = notifyLevels[id-idNotifyBase]
		notifiedStart = time.Time{} // сбросить, чтобы предупредить заново
		saveConfig()
	}
}
