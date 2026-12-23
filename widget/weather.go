package main

// Погода выбранного города. Источник — Open-Meteo (без ключа, бесплатно).
// Обновляется раз в 30 минут и сразу при смене города. Иконки — Meteocons
// (MIT), встроены в exe как PNG с прозрачным фоном.

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"strconv"
	"time"
	"unsafe"
)

//go:embed icons/wx/*.png
var wxFS embed.FS

// ---------- координаты городов (для запроса погоды) ----------

var wxCoords = map[string][2]float64{
	"uzh":          {48.6208, 22.2879},
	"kyiv":         {50.4501, 30.5234},
	"kharkiv":      {49.9935, 36.2304},
	"lviv":         {49.8397, 24.0297},
	"dnipro":       {48.4647, 35.0462},
	"poltava":      {49.5883, 34.5514},
	"zaporizhzhia": {47.8388, 35.1396},
	"ivano":        {48.9226, 24.7111},
	"ternopil":     {49.5535, 25.5948},
	"chernihiv":    {51.4982, 31.2893},
	"khmelnytskyi": {49.4229, 26.9871},
	"chernivtsi":   {48.2921, 25.9358},
	"sumy":         {50.9077, 34.7981},
	"rivne":        {50.6199, 26.2516},
	"zhytomyr":     {50.2547, 28.6587},
	"krop":         {48.5079, 32.2623},
	"cherkasy":     {49.4444, 32.0598},
}

// ---------- данные погоды ----------

type weather struct {
	temp int  // °C, округлённо
	code int  // код погоды WMO
	day  bool // сейчас день (для выбора дневной/ночной иконки)
	ok   bool
	at   time.Time
}

var (
	wxCache = map[string]weather{} // по городу; под mu
	wxLast  time.Time
	wxFails int
	wxBusy  bool
)

// currentWeather — погода для выбранного сейчас города (или пусто).
func currentWeather() weather {
	mu.Lock()
	defer mu.Unlock()
	w := wxCache[cityID(cfg.City)]
	return w
}

func fetchWeather(city string) (weather, error) {
	ll, ok := wxCoords[cityID(city)]
	if !ok {
		return weather{}, fmt.Errorf("нет координат города")
	}
	url := fmt.Sprintf("https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f&current=temperature_2m,weather_code,is_day&timezone=auto", ll[0], ll[1])
	body, err := httpGet(url, "Accept: application/json\r\n")
	if err != nil {
		return weather{}, err
	}
	var r struct {
		Current struct {
			Temp float64 `json:"temperature_2m"`
			Code int     `json:"weather_code"`
			Day  int     `json:"is_day"`
		} `json:"current"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return weather{}, err
	}
	return weather{
		temp: int(math.Round(r.Current.Temp)),
		code: r.Current.Code,
		day:  r.Current.Day == 1,
		ok:   true,
		at:   time.Now(),
	}, nil
}

// refreshWeather загружает погоду выбранного города в фоне. Если город сменили
// во время загрузки — грузит новый (как и график).
func refreshWeather() {
	mu.Lock()
	if wxBusy {
		mu.Unlock()
		return
	}
	wxBusy = true
	mu.Unlock()
	for {
		mu.Lock()
		city := cityID(cfg.City)
		mu.Unlock()
		w, err := safeWeather(city)
		mu.Lock()
		if err == nil && w.ok {
			wxCache[city] = w
		}
		if city != cityID(cfg.City) {
			mu.Unlock()
			continue
		}
		if err == nil && w.ok {
			wxFails = 0
		} else {
			wxFails++
		}
		wxBusy, wxLast = false, time.Now()
		mu.Unlock()
		return
	}
}

func safeWeather(city string) (w weather, err error) {
	defer func() {
		if r := recover(); r != nil {
			w, err = weather{}, fmt.Errorf("погода: %v", r)
		}
	}()
	return fetchWeather(city)
}

// weatherDue — пора ли обновлять погоду. При успехе — раз в 30 минут,
// при сбоях пауза растёт, но не больше 30 минут.
func weatherDue() bool {
	mu.Lock()
	defer mu.Unlock()
	if wxBusy || wxLast.IsZero() {
		return false
	}
	wait := 30 * time.Minute
	if wxFails > 0 {
		wait = time.Duration(1<<min(wxFails, 4)) * time.Minute
		if wait > 30*time.Minute {
			wait = 30 * time.Minute
		}
	}
	return time.Since(wxLast) > wait
}

// ---------- код погоды → текст и иконка ----------

func wxText(code int) string {
	switch {
	case code == 0:
		return "Ясно"
	case code == 1:
		return "Малооблачно"
	case code == 2:
		return "Облачно с прояснениями"
	case code == 3:
		return "Пасмурно"
	case code == 45 || code == 48:
		return "Туман"
	case code >= 51 && code <= 57:
		return "Морось"
	case code >= 61 && code <= 67:
		return "Дождь"
	case code >= 71 && code <= 77:
		return "Снег"
	case code == 80 || code == 81 || code == 82:
		return "Ливень"
	case code == 85 || code == 86:
		return "Снегопад"
	case code == 95:
		return "Гроза"
	case code == 96 || code == 99:
		return "Гроза с градом"
	}
	return "—"
}

// wxIconName — имя встроенной иконки Meteocons под код погоды и время суток.
func wxIconName(code int, day bool) string {
	dn := func(base string) string {
		if day {
			return base + "-day"
		}
		return base + "-night"
	}
	switch {
	case code == 0:
		return dn("clear")
	case code == 1 || code == 2:
		return dn("partly-cloudy")
	case code == 3:
		return dn("overcast")
	case code == 45 || code == 48:
		return dn("fog")
	case code >= 51 && code <= 55:
		return "drizzle"
	case code == 56 || code == 57 || code == 66 || code == 67:
		return "sleet"
	case code >= 61 && code <= 65:
		return "rain"
	case code == 80 || code == 81 || code == 82:
		return "rain"
	case (code >= 71 && code <= 77) || code == 85 || code == 86:
		return "snow"
	case code >= 95:
		return dn("thunderstorms")
	}
	return "mist"
}

// wxScene — цвет фона-сцены и свечения по краям карточки под погоду.
// wxScene — базовый цвет фона и цвет неоновой кромки под погоду. Цвета заметно
// разные и насыщённые, чтобы вид сразу читался: карточка строит вертикальный
// градиент (светлее сверху — «небо», темнее снизу), поэтому bg — средний тон.
func wxScene(code int, day bool) (bg, edge col) {
	switch {
	case code == 0 && day:
		return 0x1E5AA0, 0x5CC0FF // ясно днём — голубое небо
	case code == 0:
		return 0x141E52, 0x6E7CF6 // ясно ночью — тёмный индиго со звёздами
	case code == 1 || code == 2:
		if day {
			return 0x27608F, 0x66C2F2 // малооблачно днём
		}
		return 0x161F4A, 0x7684E6 // малооблачно ночью
	case code == 3:
		if day {
			return 0x3C4653, 0xAEBCCC // пасмурно днём — стальной серый
		}
		return 0x252B38, 0x8695A8 // пасмурно ночью
	case code == 45 || code == 48:
		return 0x444B55, 0xC2CCD6 // туман — светло-серый
	case code == 56 || code == 57 || code == 66 || code == 67:
		return 0x2B4E6E, 0x95CCF0 // гололёд
	case (code >= 71 && code <= 77) || code == 85 || code == 86:
		return 0x345C82, 0xC2E2FF // снег — холодный светло-голубой
	case (code >= 51 && code <= 65) || code == 80 || code == 81 || code == 82:
		return 0x1E4064, 0x53A1E6 // дождь — глубокий синий
	case code >= 95:
		return 0x2E2258, 0xA885FF // гроза — насыщенный фиолетовый
	}
	return tBg, tOn
}

// wxParticle — вид осадков для анимации фона.
func wxParticle(code int) string {
	switch {
	case (code >= 71 && code <= 77) || code == 85 || code == 86:
		return "snow"
	case code >= 95:
		return "storm"
	case (code >= 51 && code <= 67) || code == 80 || code == 81 || code == 82:
		return "rain"
	case code == 0 || code == 1:
		return "clear"
	}
	return "none"
}

// weatherSprites — анимированные осадки для вида «Панель» (снег/дождь/гроза).
// Дёшево: до ~22 радиальных пятен на кадр, зациклены по вертикали.
func weatherSprites(w, h, t float64, wv weather) []sprite {
	switch wxParticle(wv.code) {
	case "snow":
		return fallParticles(w, h, t, 16, 9, 2.4, 0xFFFFFF, 0.60, 8)
	case "rain":
		return fallParticles(w, h, t, 20, 54, 1.3, 0xAACCFF, 0.50, 2)
	case "storm":
		return fallParticles(w, h, t, 22, 66, 1.3, 0xB2C8FF, 0.50, 2)
	}
	return nil
}

func fallParticles(w, h, t, n, speed, r float64, cl col, a, sway float64) []sprite {
	ni := int(n)
	out := make([]sprite, 0, ni)
	for i := 0; i < ni; i++ {
		ph := float64(i) * 2.3999632
		x := math.Mod(float64(i)/n*w+math.Sin(t*0.6+ph)*sway+w, w)
		y := math.Mod(t*speed+ph*37.0, h+24) - 12
		rr := r * (0.7 + 0.5*math.Abs(math.Sin(ph)))
		out = append(out, sprite{x, y, rr, a, cl})
	}
	return out
}

// stormFlash — яркость вспышки молнии 0..1, цикл ~7 c (две вспышки подряд).
func stormFlash(t float64) float64 {
	p := math.Mod(t, 7.0)
	switch {
	case p < 0.12:
		return 1 - p/0.12
	case p >= 0.20 && p < 0.30:
		return 0.6 * (1 - (p-0.20)/0.10)
	}
	return 0
}

func wxTempStr(w weather) string {
	s := strconv.Itoa(w.temp)
	if w.temp > 0 {
		s = "+" + s
	}
	return s + "°C"
}

// ---------- встроенные иконки как битмапы GDI+ ----------

type gimg struct {
	h    uintptr
	keep []byte // буфер пикселей должен жить, пока жив битмап
}

var wxBitmaps = map[string]*gimg{}

// wxBitmap лениво загружает иконку по имени (без .png) и создаёт битмап GDI+.
func wxBitmap(name string) uintptr {
	if b, ok := wxBitmaps[name]; ok {
		return b.h
	}
	bm, keep := loadBitmap("icons/wx/" + name + ".png")
	wxBitmaps[name] = &gimg{bm, keep}
	return bm
}

func loadBitmap(path string) (uintptr, []byte) {
	data, err := wxFS.ReadFile(path)
	if err != nil {
		return 0, nil
	}
	return bitmapFromPNG(data)
}

// bitmapFromPNG декодирует PNG в BGRA-буфер (прямая альфа) и создаёт битмап GDI+.
func bitmapFromPNG(data []byte) (uintptr, []byte) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return 0, nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	buf := make([]byte, w*h*4) // BGRA, прямая альфа (Format32bppARGB)
	i := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			buf[i], buf[i+1], buf[i+2], buf[i+3] = byte(bl>>8), byte(g>>8), byte(r>>8), byte(a>>8)
			i += 4
		}
	}
	var bm uintptr
	call(pGdipCreateBitmapS0, uintptr(w), uintptr(h), uintptr(w*4),
		0x26200A /*Format32bppARGB*/, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bm)))
	return bm, buf
}

func pngSize(path string) (int, int) {
	data, err := wxFS.ReadFile(path)
	if err != nil {
		return 0, 0
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// ---------- русские дата и время ----------

var ruWeekdayShort = [...]string{"Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"}
var ruMonthGen = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня",
	"июля", "августа", "сентября", "октября", "ноября", "декабря"}
var ruMonthShort = [...]string{"янв.", "фев.", "мар.", "апр.", "мая", "июн.",
	"июл.", "авг.", "сен.", "окт.", "ноя.", "дек."}

// ruDate — «Ср, 23 декабря».
func ruDate(t time.Time) string {
	return ruWeekdayShort[int(t.Weekday())] + ", " + itoa(t.Day()) + " " + ruMonthGen[int(t.Month())-1]
}

// ruDateShort — «Ср, 23 дек.».
func ruDateShort(t time.Time) string {
	return ruWeekdayShort[int(t.Weekday())] + ", " + itoa(t.Day()) + " " + ruMonthShort[int(t.Month())-1]
}
