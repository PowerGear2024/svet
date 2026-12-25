package main

// Погода выбранного города (Open-Meteo, бесплатно, без ключа). Показывается
// вместо пустого «Нет графика», когда отключений нет. Данные — текущая
// температура, код погоды (WMO), день/ночь и минимум/максимум на сегодня.
// Обновляется в фоне раз в 30 минут и при смене города.

import (
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"time"
)

type condKind int

const (
	condClear condKind = iota
	condPartly
	condCloud
	condFog
	condDrizzle
	condRain
	condSnow
	condThunder
)

type weatherState struct {
	ok          bool
	fetchedCity string
	at          time.Time
	tempC       float64
	code        int
	isDay       bool
	hiC, loC    float64
	cond        condKind
}

var (
	wMu        sync.Mutex
	curWeather weatherState
	wLastTry   time.Time
)

// Координаты центров областей (для Open-Meteo). Ключ — ID из cityCatalog.
var cityCoords = map[string][2]float64{
	"uzh":          {48.62, 22.29},
	"kyiv":         {50.45, 30.52},
	"kharkiv":      {49.99, 36.23},
	"lviv":         {49.84, 24.03},
	"dnipro":       {48.46, 35.04},
	"poltava":      {49.59, 34.55},
	"zaporizhzhia": {47.84, 35.14},
	"ivano":        {48.92, 24.71},
	"ternopil":     {49.55, 25.59},
	"chernihiv":    {51.49, 31.29},
	"khmelnytskyi": {49.42, 26.99},
	"chernivtsi":   {48.29, 25.94},
	"sumy":         {50.91, 34.80},
	"rivne":        {50.62, 26.25},
	"zhytomyr":     {50.25, 28.66},
	"krop":         {48.51, 32.26},
	"cherkasy":     {49.44, 32.06},
}

// wmoCond — код WMO (weather_code) → наша категория условий.
func wmoCond(code int) condKind {
	switch {
	case code == 0:
		return condClear
	case code == 1 || code == 2:
		return condPartly
	case code == 3:
		return condCloud
	case code == 45 || code == 48:
		return condFog
	case code >= 51 && code <= 57:
		return condDrizzle
	case code >= 61 && code <= 67:
		return condRain
	case code >= 71 && code <= 77:
		return condSnow
	case code >= 80 && code <= 82:
		return condRain
	case code >= 85 && code <= 86:
		return condSnow
	case code >= 95:
		return condThunder
	}
	return condCloud
}

// condLabel — короткая русская подпись условия.
func condLabel(k condKind) string {
	switch k {
	case condClear:
		return "Ясно"
	case condPartly:
		return "Малооблачно"
	case condCloud:
		return "Облачно"
	case condFog:
		return "Туман"
	case condDrizzle:
		return "Морось"
	case condRain:
		return "Дождь"
	case condSnow:
		return "Снег"
	case condThunder:
		return "Гроза"
	}
	return "Облачно"
}

// weatherNow — снимок текущей погоды (копия, потокобезопасно).
func weatherNow() weatherState {
	wMu.Lock()
	defer wMu.Unlock()
	return curWeather
}

// fetchWeather — загрузить погоду города из Open-Meteo и сохранить.
func fetchWeather(city string) {
	defer func() { _ = recover() }()
	id := cityID(city)
	co, ok := cityCoords[id]
	if !ok {
		return
	}
	url := fmt.Sprintf(
		"https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f"+
			"&current=temperature_2m,weather_code,is_day"+
			"&daily=weather_code,temperature_2m_max,temperature_2m_min"+
			"&timezone=auto&forecast_days=1", co[0], co[1])
	raw, err := httpGet(url, "")
	if err != nil {
		return
	}
	var r struct {
		Current struct {
			Temperature float64 `json:"temperature_2m"`
			WeatherCode int     `json:"weather_code"`
			IsDay       int     `json:"is_day"`
		} `json:"current"`
		Daily struct {
			Max []float64 `json:"temperature_2m_max"`
			Min []float64 `json:"temperature_2m_min"`
		} `json:"daily"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return
	}
	ws := weatherState{
		ok: true, fetchedCity: id, at: time.Now(),
		tempC: r.Current.Temperature, code: r.Current.WeatherCode,
		isDay: r.Current.IsDay == 1, cond: wmoCond(r.Current.WeatherCode),
	}
	if len(r.Daily.Max) > 0 {
		ws.hiC = r.Daily.Max[0]
	}
	if len(r.Daily.Min) > 0 {
		ws.loC = r.Daily.Min[0]
	}
	wMu.Lock()
	curWeather = ws
	wMu.Unlock()
}

// weatherHousekeep — фоновое обновление: при смене города, устаревании (30 мин)
// или если ещё не загружено. Вызывается из общего housekeep.
func weatherHousekeep(now time.Time) {
	city := cityID(cfgCopy().City)
	wMu.Lock()
	need := !curWeather.ok || curWeather.fetchedCity != city || now.Sub(curWeather.at) > 30*time.Minute
	recent := now.Sub(wLastTry) < 20*time.Second
	if need && !recent {
		wLastTry = now
	} else {
		need = false
	}
	wMu.Unlock()
	if need {
		go fetchWeather(city)
	}
}

// ---------- анимированный фон погоды ----------

// weatherAnim — что рисовать частицами в composeFrame (ставится при сборке слоя).
var weatherAnim struct {
	active bool
	cond   condKind
	isDay  bool
}

// hashf — детерминированный «шум» 0..1 по индексу (стабильные позиции частиц).
func hashf(i int, salt float64) float64 {
	v := math.Sin(float64(i)*12.9898+salt*78.233) * 43758.5453
	return v - math.Floor(v)
}

// weatherSprites — частицы фона по погодному условию. Радиальные пятна (как
// ambient), рисуются позади содержимого. t — время в секундах.
func weatherSprites(cond condKind, isDay bool, w, h, t float64) []sprite {
	var out []sprite
	switch cond {
	case condClear:
		if isDay {
			out = append(out,
				sprite{w * 0.82, h * 0.20, math.Min(w, h) * 0.55, 0.16 + 0.03*math.Sin(t*0.6), 0xFFC978},
				sprite{w * 0.82, h * 0.20, math.Min(w, h) * 0.28, 0.26, 0xFFE6B0})
		} else {
			out = stars(w, h, t)
		}
	case condPartly:
		if isDay {
			out = append(out, sprite{w * 0.84, h * 0.22, math.Min(w, h) * 0.34, 0.18, 0xFFD98A})
		} else {
			out = append(out, stars(w, h, t)...)
		}
		out = append(out, clouds(w, h, t, isDay, 2)...)
	case condCloud:
		out = clouds(w, h, t, isDay, 4)
	case condFog:
		out = fog(w, h, t)
	case condDrizzle:
		out = clouds(w, h, t, isDay, 2) // струйки рисуются отдельно (weatherStreaks)
	case condRain:
		out = clouds(w, h, t, isDay, 3)
	case condThunder:
		out = clouds(w, h, t, false, 3)
	case condSnow:
		out = append(clouds(w, h, t, isDay, 2), flakes(w, h, t, 18)...)
	}
	return out
}

// stars — мерцающие звёзды (ясная ночь).
func stars(w, h, t float64) []sprite {
	n := 14
	out := make([]sprite, 0, n)
	for i := 0; i < n; i++ {
		x := hashf(i, 1) * w
		y := hashf(i, 2) * h * 0.8
		tw := 0.4 + 0.6*math.Abs(math.Sin(t*0.7+float64(i)))
		out = append(out, sprite{x, y, 1.6 + hashf(i, 3), 0.25 * tw, 0xDCE8FF})
	}
	return out
}

// clouds — мягкие облака, медленно дрейфуют вбок.
func clouds(w, h, t float64, isDay bool, n int) []sprite {
	cl := col(0x8290A4)
	if !isDay {
		cl = 0x56617A
	}
	out := make([]sprite, 0, n)
	for i := 0; i < n; i++ {
		speed := 0.006 + 0.004*hashf(i, 5)
		x := math.Mod(hashf(i, 4)*w+t*w*speed, w+w*0.4) - w*0.2
		y := h * (0.18 + 0.30*hashf(i, 6))
		r := math.Min(w, h) * (0.30 + 0.16*hashf(i, 7))
		out = append(out, sprite{x, y, r, 0.16, cl})
	}
	return out
}

// fog — горизонтальная дымка, слабо колышется.
func fog(w, h, t float64) []sprite {
	out := make([]sprite, 0, 4)
	for i := 0; i < 4; i++ {
		y := h * (0.25 + 0.2*float64(i))
		x := w*0.5 + math.Sin(t*0.2+float64(i))*w*0.08
		out = append(out, sprite{x, y, math.Max(w, h) * 0.6, 0.10, 0xAAB4C2})
	}
	return out
}

// streak — струйка дождя: отрезок, падающий сверху вниз с лёгким наклоном.
type streak struct {
	x, y, dx, len, w, a float64
	cl                  col
}

// weatherStreaks — струйки дождя/мороси/грозы. t — секунды.
func weatherStreaks(cond condKind, w, h, t float64) []streak {
	var n int
	var speed, alpha, length, width float64
	switch cond {
	case condDrizzle:
		n, speed, alpha, length, width = 14, 0.9, 0.30, h*0.10, 1.1
	case condRain:
		n, speed, alpha, length, width = 20, 1.5, 0.48, h*0.16, 1.5
	case condThunder:
		n, speed, alpha, length, width = 22, 1.8, 0.52, h*0.18, 1.6
	default:
		return nil
	}
	out := make([]streak, 0, n)
	for i := 0; i < n; i++ {
		phase := hashf(i, 9)
		// падаем из-за верхнего края и уходим за нижний (диапазон 1.3 с запасом)
		y := math.Mod(phase+t*speed, 1.3)*h - h*0.3
		x := hashf(i, 8)*w + y*0.06 // лёгкий снос вбок
		out = append(out, streak{x: x, y: y, dx: length * 0.14, len: length,
			w: width, a: alpha, cl: 0xB2D4F6})
	}
	return out
}

// lightningFlash — яркость вспышки молнии 0..1 для момента t (двойная вспышка
// каждые ~4.5 с). При «спокойном фоне» t=0 → вспышек нет.
func lightningFlash(t float64) float64 {
	p := math.Mod(t, 4.5)
	switch {
	case p < 0.10:
		return 1 - p/0.10
	case p >= 0.16 && p < 0.26:
		return 0.55 * (1 - (p-0.16)/0.10)
	}
	return 0
}

// flakes — снежинки: падают и покачиваются вбок.
func flakes(w, h, t float64, n int) []sprite {
	out := make([]sprite, 0, n)
	for i := 0; i < n; i++ {
		x := hashf(i, 8)*w + math.Sin(t*0.6+float64(i))*w*0.03
		phase := hashf(i, 9)
		y := math.Mod(phase+t*0.12, 1.0) * h
		r := 2.0 + 1.6*hashf(i, 10)
		out = append(out, sprite{x, y, r, 0.55, 0xFFFFFF})
	}
	return out
}

// ---------- контент погоды (вместо «нет графика») ----------

// weatherShow — показывать ли ПОЛНУЮ карточку погоды вместо графика: когда нет
// текущего/предстоящего отключения (экран был бы пустым) и погода загружена.
// Отсчёт до отключения карточка не прячет (при hasUntil остаётся график).
func weatherShow(v view) (weatherState, bool) {
	if v.loading || v.failed || v.off || v.hasUntil {
		return weatherState{}, false
	}
	return weatherReady()
}

// weatherFxShow — показывать ли живые погодные эффекты (дождь, снег, облака,
// звёзды, вспышки молнии) ПОЗАДИ содержимого. Шире карточки: эффекты идут всегда,
// когда свет сейчас есть (отключения нет прямо сейчас), даже если отключение
// запланировано позже — тогда график и отсчёт остаются на месте, а погода живёт
// фоном за ними. В отключении (off) фон отдаём статусному свечению.
func weatherFxShow(v view) (weatherState, bool) {
	if v.loading || v.failed || v.off {
		return weatherState{}, false
	}
	return weatherReady()
}

// weatherReady — снимок погоды, если он загружен и относится к выбранному городу.
func weatherReady() (weatherState, bool) {
	w := weatherNow()
	if !w.ok || w.fetchedCity != cityID(cfgCopy().City) {
		return weatherState{}, false
	}
	return w, true
}

// drawWeatherContent — погода в карточке: город, крупная температура,
// условие и максимум/минимум на день. Подстраивается под размер карточки.
func drawWeatherContent(c canvas, w, h float64, ws weatherState) {
	city := cityLabel(cfgCopy().City)
	temp := fmt.Sprintf("%.0f°", ws.tempC)
	label := condLabel(ws.cond)
	hilo := fmt.Sprintf("%.0f° / %.0f°", ws.hiC, ws.loC)

	if h < 84 { // узкая строка (layout «строка»)
		c.text(city, 16, 0, w*0.46, h, 12.5, fSemibold, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
		c.text(temp, w*0.40, 0, w*0.24, h, 15, fBold, cText, DT_RIGHT|DT_SINGLELINE|DT_VCENTER)
		c.text(label, w*0.64, 0, w*0.36-16, h, 10.5, fMedium, cMuted, DT_RIGHT|DT_SINGLELINE|DT_VCENTER)
		return
	}
	ts := h * 0.30
	if ts > 46 {
		ts = 46
	}
	c.text(city, 0, h*0.10, w, 16, 12, fSemibold, cMuted, DT_CENTER|DT_SINGLELINE)

	// иконка + температура одной центрированной группой
	iconR := h * 0.12
	gap := h * 0.07
	tw := c.measure(temp, ts, fBold)
	iconW := iconR * 2.9 // с лучами/облаком
	groupW := iconW + gap + tw
	x0 := (w - groupW) / 2
	cyRow := h * 0.44
	drawWeatherIcon(c, x0+iconW*0.5, cyRow, iconR, ws.cond, ws.isDay)
	c.text(temp, x0+iconW+gap, cyRow-ts*0.85, tw+8, ts*1.7, ts, fBold, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)

	c.text(label, 0, h*0.68, w, 18, 13, fMedium, cText, DT_CENTER|DT_SINGLELINE)
	c.text(hilo, 0, h*0.83, w, 15, 11, fRegular, cMuted, DT_CENTER|DT_SINGLELINE)
}

// ---------- рисованные иконки погоды ----------

func cloudCol(isDay bool) col {
	if isDay {
		return 0xCAD4E0
	}
	return 0xA2AEBF
}

// drawWeatherIcon — глиф условия с центром (cx,cy) и «радиусом» r.
func drawWeatherIcon(c canvas, cx, cy, r float64, cond condKind, isDay bool) {
	switch cond {
	case condClear:
		if isDay {
			drawSun(c, cx, cy, r)
		} else {
			drawMoon(c, cx, cy, r)
		}
	case condPartly:
		if isDay {
			drawSun(c, cx-r*0.4, cy-r*0.45, r*0.6)
		} else {
			drawMoon(c, cx-r*0.4, cy-r*0.45, r*0.58)
		}
		drawCloud(c, cx+r*0.12, cy+r*0.25, r*0.9, cloudCol(isDay), 255)
	case condCloud:
		drawCloud(c, cx, cy, r*1.05, cloudCol(isDay), 255)
	case condFog:
		drawCloud(c, cx, cy-r*0.3, r*0.95, cloudCol(isDay), 235)
		for i := 0; i < 3; i++ {
			y := cy + r*0.4 + float64(i)*r*0.3
			c.line(cx-r*0.7, y, cx+r*0.7, y, r*0.16, 0xB8C2CE, 220)
		}
	case condDrizzle, condRain:
		drawCloud(c, cx, cy-r*0.22, r*1.0, cloudCol(isDay), 255)
		for i := 0; i < 3; i++ {
			x := cx - r*0.5 + float64(i)*r*0.5
			c.line(x+r*0.08, cy+r*0.5, x-r*0.08, cy+r*0.95, r*0.13, 0x7FB4E6, 255)
		}
	case condSnow:
		drawCloud(c, cx, cy-r*0.22, r*1.0, cloudCol(isDay), 255)
		for i := 0; i < 3; i++ {
			x := cx - r*0.45 + float64(i)*r*0.45
			c.circleA(x, cy+r*0.72, r*0.11, 0xFFFFFF, 255)
		}
	case condThunder:
		drawCloud(c, cx, cy-r*0.22, r*1.0, cloudCol(false), 255)
		drawBolt(c, cx, cy+r*0.2, r*0.7)
	}
}

func drawSun(c canvas, cx, cy, r float64) {
	c.glow(cx, cy, r*1.7, 0xFFC24A, 70)
	for i := 0; i < 8; i++ {
		a := float64(i) * math.Pi / 4
		dx, dy := math.Cos(a), math.Sin(a)
		c.line(cx+dx*r*1.05, cy+dy*r*1.05, cx+dx*r*1.5, cy+dy*r*1.5, r*0.17, 0xFFD15A, 255)
	}
	c.circleA(cx, cy, r*0.72, 0xFFD15A, 255)
}

func drawMoon(c canvas, cx, cy, r float64) {
	c.glow(cx, cy, r*1.5, 0xAEC4E8, 55)
	c.circleA(cx, cy, r*0.78, 0xE8EEF8, 255)
}

// drawCloud — облако из кружков и плоского основания. s — полуширина.
func drawCloud(c canvas, cx, cy, s float64, cl col, a uint8) {
	c.circleA(cx-s*0.48, cy+s*0.06, s*0.44, cl, a)
	c.circleA(cx+s*0.52, cy+s*0.1, s*0.4, cl, a)
	c.circleA(cx, cy-s*0.3, s*0.56, cl, a)
	c.roundA(cx-s*0.92, cy, s*1.84, s*0.6, s*0.3, cl, a)
}

// drawBolt — молния (зигзаг) с центром сверху в (cx, cy), высотой ~h.
func drawBolt(c canvas, cx, cy, h float64) {
	p := func(x, y float64) pointF { return pointF{float32(px(x)), float32(px(y))} }
	pts := []pointF{
		p(cx+h*0.12, cy-h*0.1),
		p(cx-h*0.22, cy+h*0.32),
		p(cx-h*0.02, cy+h*0.32),
		p(cx-h*0.28, cy+h*0.78),
		p(cx+h*0.26, cy+h*0.2),
		p(cx+h*0.04, cy+h*0.2),
		p(cx+h*0.3, cy-h*0.1),
	}
	c.polyFill(pts, 0xFFD24A, 255)
}
