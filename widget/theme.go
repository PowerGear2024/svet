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
	{"Зелёная", 0x34D399, 0xE11D48, 0x0E1521},
	{"Бирюза", 0x22D3EE, 0xFB7185, 0x0B1620},
	{"Синяя", 0x60A5FA, 0xF43F5E, 0x0C1426}, // off был 0xF59E0B == янтарный «возможного» → неразличимо
	{"Фиолет", 0xA78BFA, 0xF472B6, 0x140E21},
	{"Лайм", 0xA3E635, 0xFB7185, 0x0F1A0E},
}

func paletteOf(n int) palette {
	if n < 1 || n > len(palettes) {
		n = 1
	}
	return palettes[n-1]
}

// customPalette — палитра из произвольного акцентного цвета (кнопка «случайный»).
// off делаем контрастным (поворот оттенка), фон — тёмный в тон акценту.
func customPalette(accent uint32) palette {
	on := col(accent & 0xFFFFFF)
	h, _, _ := rgb2hsv(on)
	oh := mod360(h + 152)
	if oh > 20 && oh < 56 { // попало в янтарный диапазон «возможного» (cAmber≈38°) — уводим дальше
		oh = mod360(oh + 45)
	}
	off := hsv2col(oh, 0.74, 0.92)
	bg := hsv2col(h, 0.42, 0.09)
	return palette{"свой", on, off, bg}
}

// activePalette — текущая палитра: кастомный цвет, если задан, иначе пресет.
func activePalette() palette {
	c := cfgCopy()
	if c.Accent != 0 {
		return customPalette(c.Accent)
	}
	return paletteOf(c.Theme)
}

func applyTheme() {
	p := activePalette()
	tOn, tOff, tBg = p.on, p.off, p.bg
}

func mod360(h float64) float64 {
	for h < 0 {
		h += 360
	}
	for h >= 360 {
		h -= 360
	}
	return h
}

func rgb2hsv(c col) (h, s, v float64) {
	r := float64((c>>16)&0xff) / 255
	g := float64((c>>8)&0xff) / 255
	b := float64(c&0xff) / 255
	mx, mn := r, r
	if g > mx {
		mx = g
	}
	if b > mx {
		mx = b
	}
	if g < mn {
		mn = g
	}
	if b < mn {
		mn = b
	}
	v = mx
	d := mx - mn
	if mx > 0 {
		s = d / mx
	}
	if d == 0 {
		return 0, s, v
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, v
}

func hsv2col(h, s, v float64) col {
	h = mod360(h) / 60
	i := int(h)
	f := h - float64(i)
	p := v * (1 - s)
	q := v * (1 - s*f)
	t := v * (1 - s*(1-f))
	var r, g, b float64
	switch i {
	case 0:
		r, g, b = v, t, p
	case 1:
		r, g, b = q, v, p
	case 2:
		r, g, b = p, v, t
	case 3:
		r, g, b = p, q, v
	case 4:
		r, g, b = t, p, v
	default:
		r, g, b = v, p, q
	}
	return col(uint32(r*255+0.5)<<16 | uint32(g*255+0.5)<<8 | uint32(b*255+0.5))
}
