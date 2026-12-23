package main

// Цветовые темы виджета — выбираются в настройках, как вид и шкала.
// Меняют цвет «есть свет» / «отключение» и фон карточки.

type palette struct {
	name string
	on   col // свет есть / шкала
	off  col // отключение
	bg   col // фон карточки
}

var palettes = []palette{
	{"Неон", 0x2EE6C6, 0xF5A623, 0x0A0E15}, // как в макете: бирюза + оранжевый
	{"Бирюза", 0x22D3EE, 0xFB7185, 0x0B1620},
	{"Синяя", 0x60A5FA, 0xF59E0B, 0x0C1426},
	{"Фиолет", 0xA78BFA, 0xF472B6, 0x140E21},
	{"Лайм", 0xA3E635, 0xFB7185, 0x0F1A0E},
}

func paletteOf(n int) palette {
	if n < 1 || n > len(palettes) {
		n = 1
	}
	return palettes[n-1]
}

func applyTheme() {
	p := paletteOf(cfgCopy().Theme)
	tOn, tOff, tBg = p.on, p.off, p.bg
}
