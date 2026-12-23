package main

// Темы виджета. 1..5 — прежние цвета. 6..9 — цельные оформления:
// Стекло, Минимализм, Градиент, Техно. Одна тема красит все 6 видов.

const (
	lookClassic  = 0
	lookGlass    = 1
	lookMinimal  = 2
	lookGradient = 3
	lookTechno   = 4
)

type palette struct {
	name       string
	on         col // свет есть / шкала
	off        col // отключение
	bg         col // фон карточки
	look       int
	text, mute col
	border     col
	track      col
	amber      col
}

var palettes = []palette{
	{"Неон", 0x2EE6C6, 0xF5A623, 0x0A0E15, lookClassic, 0xEAF2FF, 0x8AA0B8, 0x2A3A4E, 0x17222F, 0xF59E0B},
	{"Бирюза", 0x22D3EE, 0xFB7185, 0x0B1620, lookClassic, 0xEAF2FF, 0x8AA0B8, 0x2A3A4E, 0x17222F, 0xF59E0B},
	{"Синяя", 0x60A5FA, 0xF59E0B, 0x0C1426, lookClassic, 0xEAF2FF, 0x8AA0B8, 0x2A3A4E, 0x17222F, 0xF59E0B},
	{"Фиолет", 0xA78BFA, 0xF472B6, 0x140E21, lookClassic, 0xEAF2FF, 0x8AA0B8, 0x2A3A4E, 0x17222F, 0xF59E0B},
	{"Лайм", 0xA3E635, 0xFB7185, 0x0F1A0E, lookClassic, 0xEAF2FF, 0x8AA0B8, 0x2A3A4E, 0x17222F, 0xF59E0B},
	{"Стекло", 0x8ED9B0, 0xE7A08C, 0x3C4654, lookGlass, 0xF4F7FB, 0xC5D0DC, 0xD5DEE8, 0x2C3542, 0xE0A070},
	{"Минимализм", 0x3DDC84, 0xE0A23A, 0x111113, lookMinimal, 0xF5F5F4, 0x8A8A86, 0x2C2C2A, 0x1C1C1B, 0xE0A23A},
	{"Градиент", 0x9BE7C8, 0xF0C27A, 0x1B4A46, lookGradient, 0xF7FBFF, 0xD5E4EA, 0xFFFFFF, 0x163E3C, 0xF0C27A},
	{"Техно", 0x3EE0C4, 0xF0A03A, 0x0B1012, lookTechno, 0xF2FBFA, 0x8AA8A6, 0x1C2A2C, 0x121A1C, 0xF0A03A},
}

var tLook int

func paletteOf(n int) palette {
	if n < 1 || n > len(palettes) {
		n = 1
	}
	return palettes[n-1]
}

func applyTheme() {
	p := paletteOf(cfgCopy().Theme)
	tOn, tOff, tBg = p.on, p.off, p.bg
	tLook = p.look
	cText, cMuted, cBorder, cTrack, cAmber = p.text, p.mute, p.border, p.track, p.amber
}

func themeLook() int { return tLook }

func classicLook() bool { return tLook == lookClassic }
