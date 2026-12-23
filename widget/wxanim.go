package main

// Анимированные иконки погоды (как в Meteocons): для каждой иконки заранее
// снят горизонтальный спрайт-лист из N кадров одного цикла. Каждый кадр мы
// выбираем по времени t и рисуем одной операцией GdipDrawImageRectRect —
// это дёшево для процессора (одна картинка на кадр, без пересборки содержимого).

import (
	"bytes"
	"embed"
	"encoding/json"
	"image"
)

//go:embed icons/wxa/*.png icons/wxa/periods.json
var wxaFS embed.FS

type wxSheetInfo struct {
	N      int     `json:"n"`
	Period float64 `json:"period"`
}

var (
	wxPeriods       = map[string]wxSheetInfo{}
	wxPeriodsLoaded bool
)

func loadWxPeriods() {
	if wxPeriodsLoaded {
		return
	}
	wxPeriodsLoaded = true
	if data, err := wxaFS.ReadFile("icons/wxa/periods.json"); err == nil {
		_ = json.Unmarshal(data, &wxPeriods)
	}
}

type wxSheet struct {
	bm     uintptr
	keep   []byte
	n      int
	period float64
	fw, fh int
}

var wxSheets = map[string]*wxSheet{}

// wxSheetFor лениво загружает спрайт-лист иконки по имени (без .png).
func wxSheetFor(name string) *wxSheet {
	if sh, ok := wxSheets[name]; ok {
		return sh
	}
	loadWxPeriods()
	info, ok := wxPeriods[name]
	path := "icons/wxa/" + name + ".png"
	data, err := wxaFS.ReadFile(path)
	if !ok || info.N <= 0 || err != nil {
		wxSheets[name] = nil
		return nil
	}
	bm, keep := bitmapFromPNG(data)
	if bm == 0 {
		wxSheets[name] = nil
		return nil
	}
	w, h := 0, 0
	if cfg, _, e := image.DecodeConfig(bytes.NewReader(data)); e == nil {
		w, h = cfg.Width, cfg.Height
	}
	if w == 0 || info.N == 0 {
		wxSheets[name] = nil
		return nil
	}
	sh := &wxSheet{bm: bm, keep: keep, n: info.N, period: info.Period, fw: w / info.N, fh: h}
	wxSheets[name] = sh
	return sh
}

// drawWxAnim рисует текущий кадр анимированной иконки для момента t (секунды).
// Если листа нет — рисует статичную иконку как запасной вариант.
func (c canvas) drawWxAnim(name string, t float64, x, y, w, h float64) {
	sh := wxSheetFor(name)
	if sh == nil || sh.period <= 0 {
		c.image(wxBitmap(name), x, y, w, h)
		return
	}
	f := int(t/sh.period*float64(sh.n)) % sh.n
	if f < 0 {
		f += sh.n
	}
	c.imageFrame(sh.bm, f*sh.fw, 0, sh.fw, sh.fh, x, y, w, h)
}

// ---------- регистрация иконки для покадровой отрисовки ----------

// animIcon — иконка погоды, которую composeFrame рисует поверх готового
// содержимого на каждом кадре (чтобы она анимировалась). Координаты —
// логические, относительно карточки.
var animIcon struct {
	name       string
	x, y, w, h float64
	ok         bool
}

// setAnimIcon запоминает, где и какую иконку рисовать покадрово. Вызывается из
// раскладки вместо непосредственной отрисовки иконки в статичном содержимом.
func setAnimIcon(name string, x, y, w, h float64) {
	animIcon.name, animIcon.x, animIcon.y, animIcon.w, animIcon.h, animIcon.ok = name, x, y, w, h, true
}
