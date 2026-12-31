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
	// реальные метеоданные (Open-Meteo, current+daily) — ими управляются эффекты
	precipMM   float64 // осадки, мм/ч
	snowCm     float64 // снег, см/ч
	windKmh    float64 // скорость ветра
	gustKmh    float64 // порывы
	windDir    float64 // откуда дует, градусы
	cloudPct   float64 // облачность, %
	sunriseMin int     // восход, минут от полуночи (-1 нет)
	sunsetMin  int     // закат, минут от полуночи (-1 нет)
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
			"&current=temperature_2m,weather_code,is_day,precipitation,snowfall,"+
			"wind_speed_10m,wind_gusts_10m,wind_direction_10m,cloud_cover"+
			"&daily=weather_code,temperature_2m_max,temperature_2m_min,sunrise,sunset"+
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
			Precip      float64 `json:"precipitation"`
			Snow        float64 `json:"snowfall"`
			Wind        float64 `json:"wind_speed_10m"`
			Gust        float64 `json:"wind_gusts_10m"`
			WindDir     float64 `json:"wind_direction_10m"`
			Cloud       float64 `json:"cloud_cover"`
		} `json:"current"`
		Daily struct {
			Max     []float64 `json:"temperature_2m_max"`
			Min     []float64 `json:"temperature_2m_min"`
			Sunrise []string  `json:"sunrise"`
			Sunset  []string  `json:"sunset"`
		} `json:"daily"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return
	}
	ws := weatherState{
		ok: true, fetchedCity: id, at: time.Now(),
		tempC: r.Current.Temperature, code: r.Current.WeatherCode,
		isDay: r.Current.IsDay == 1, cond: wmoCond(r.Current.WeatherCode),
		precipMM: r.Current.Precip, snowCm: r.Current.Snow,
		windKmh: r.Current.Wind, gustKmh: r.Current.Gust,
		windDir: r.Current.WindDir, cloudPct: r.Current.Cloud,
		sunriseMin: -1, sunsetMin: -1,
	}
	if len(r.Daily.Max) > 0 {
		ws.hiC = r.Daily.Max[0]
	}
	if len(r.Daily.Min) > 0 {
		ws.loC = r.Daily.Min[0]
	}
	if len(r.Daily.Sunrise) > 0 {
		ws.sunriseMin = isoMinOfDay(r.Daily.Sunrise[0])
	}
	if len(r.Daily.Sunset) > 0 {
		ws.sunsetMin = isoMinOfDay(r.Daily.Sunset[0])
	}
	wMu.Lock()
	curWeather = ws
	wMu.Unlock()
}

// isoMinOfDay — из "2026-12-25T07:45" берёт минуты от полуночи (локальное время
// города, т.к. timezone=auto). -1, если не разобрать.
func isoMinOfDay(s string) int {
	i := -1
	for k := 0; k < len(s); k++ {
		if s[k] == 'T' {
			i = k
			break
		}
	}
	if i < 0 || i+5 >= len(s) {
		return -1
	}
	hh := int(s[i+1]-'0')*10 + int(s[i+2]-'0')
	mm := int(s[i+4]-'0')*10 + int(s[i+5]-'0')
	if hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return -1
	}
	return hh*60 + mm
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

// weatherDrivers — числовые параметры эффектов, выведенные из реальных данных.
// Так анимация показывает именно то, что происходит: интенсивность осадков,
// ветер, облачность, день/ночь, рассвет/закат.
type weatherDrivers struct {
	cond       condKind
	isDay      bool
	rain       float64 // интенсивность дождя 0..1 (морось→ливень)
	snow       float64 // интенсивность снега 0..1
	wind       float64 // горизонтальный снос −1..1 (знак = сторона)
	cloud      float64 // облачность 0..1
	flash      bool    // гроза → вспышки молний
	dusk       float64 // 0..1 близость к рассвету/закату (тёплый тон)
}

// weatherAnim — что рисовать частицами в composeFrame (ставится при сборке слоя).
var weatherAnim struct {
	active bool
	weatherDrivers
}

// codeRainFloor — минимальная интенсивность дождя по коду WMO (если поле осадков
// пустое, всё равно покажем адекватный дождь по коду).
func codeRainFloor(code int) float64 {
	switch code {
	case 51:
		return 0.22
	case 53:
		return 0.38
	case 55, 56:
		return 0.55
	case 57:
		return 0.6
	case 61, 80:
		return 0.35
	case 63, 81:
		return 0.6
	case 65, 82:
		return 0.95
	case 66:
		return 0.45
	case 67:
		return 0.7
	case 95:
		return 0.6
	case 96:
		return 0.8
	case 99:
		return 1.0
	}
	return 0
}

// codeSnowFloor — минимальная интенсивность снега по коду WMO.
func codeSnowFloor(code int) float64 {
	switch code {
	case 71, 77:
		return 0.3
	case 73, 85:
		return 0.55
	case 75, 86:
		return 0.95
	}
	return 0
}

// weatherDrive — перевести реальные данные в параметры эффектов.
func weatherDrive(ws weatherState) weatherDrivers {
	d := weatherDrivers{cond: ws.cond, isDay: ws.isDay}
	// дождь: мм/ч (6 мм/ч ≈ сильный) ∪ пол по коду
	d.rain = math.Max(clamp01(ws.precipMM/6.0), codeRainFloor(ws.code))
	if ws.cond == condSnow { // при снеге капли не рисуем
		d.rain = 0
	}
	// снег: см/ч (3 см/ч ≈ сильный) ∪ пол по коду
	d.snow = math.Max(clamp01(ws.snowCm/3.0), codeSnowFloor(ws.code))
	// облачность 0..1
	d.cloud = clamp01(ws.cloudPct / 100.0)
	// ветер: нормируем к ~55 км/ч, знак от направления (куда дует по горизонтали)
	strength := clamp01(ws.windKmh / 55.0)
	toEast := -math.Sin(ws.windDir * math.Pi / 180) // + = вправо
	d.wind = strength * toEast
	d.flash = ws.cond == condThunder
	d.dusk = duskFactor(ws)
	return d
}

// duskFactor — 0..1 близость текущего времени к восходу/закату (для тёплого тона).
func duskFactor(ws weatherState) float64 {
	if ws.sunriseMin < 0 || ws.sunsetMin < 0 {
		return 0
	}
	n := float64(clock().Hour()*60 + clock().Minute())
	d := math.Min(math.Abs(n-float64(ws.sunriseMin)), math.Abs(n-float64(ws.sunsetMin)))
	if d >= 55 {
		return 0
	}
	return 1 - d/55
}

// hashf — детерминированный «шум» 0..1 по индексу (стабильные позиции частиц).
func hashf(i int, salt float64) float64 {
	v := math.Sin(float64(i)*12.9898+salt*78.233) * 43758.5453
	return v - math.Floor(v)
}

// weatherSprites — фоновые частицы по РЕАЛЬНЫМ данным: солнце/звёзды, объёмные
// облака (плотность по облачности), снег (интенсивность), туман. Струйки дождя и
// вспышки молний рисуются отдельно (weatherStreaks, lightningFlash). t — секунды.
func weatherSprites(d weatherDrivers, w, h, t float64) []sprite {
	var out []sprite
	switch d.cond {
	case condClear:
		if d.isDay {
			out = sun(w, h, t, d.dusk)
		} else {
			out = stars(w, h, t, 24)
		}
	case condPartly:
		if d.isDay {
			out = sun(w, h, t, d.dusk)
		} else {
			out = stars(w, h, t, 16)
		}
		out = append(out, clouds(w, h, t, d.isDay, math.Max(d.cloud, 0.35), d.wind, false)...)
	case condCloud:
		out = clouds(w, h, t, d.isDay, math.Max(d.cloud, 0.7), d.wind, false)
	case condFog:
		out = append(clouds(w, h, t, true, math.Max(d.cloud, 0.3), d.wind, false),
			fog(w, h, t, 0.5+0.5*math.Max(d.cloud, 0.3))...)
	case condDrizzle:
		out = clouds(w, h, t, d.isDay, math.Max(d.cloud, 0.55), d.wind, false)
	case condRain:
		out = clouds(w, h, t, d.isDay, math.Max(d.cloud, 0.75), d.wind, false)
	case condThunder:
		out = clouds(w, h, t, false, math.Max(d.cloud, 0.85), d.wind, true)
	case condSnow:
		out = append(clouds(w, h, t, d.isDay, math.Max(d.cloud, 0.55), d.wind, false),
			flakes(w, h, t, math.Max(d.snow, 0.3), d.wind)...)
	}
	return out
}

// sun — мягкое свечение солнца; к рассвету/закату (dusk) теплее, краснее и ниже.
func sun(w, h, t, dusk float64) []sprite {
	pulse := 0.5 + 0.5*math.Sin(t*0.7)
	halo, core := col(0xFFC46A), col(0xFFE3A0)
	if dusk > 0 {
		halo = mix(0xFFC46A, 0xFF7A3C, dusk)
		core = mix(0xFFE3A0, 0xFFB46A, dusk)
	}
	cy := h * (0.22 + 0.12*dusk)
	return []sprite{
		{w * 0.82, cy, math.Min(w, h) * 0.60, 0.13 + 0.05*pulse + 0.05*dusk, halo},
		{w * 0.82, cy, math.Min(w, h) * 0.30, 0.22 + 0.05*pulse, core},
	}
}

// stars — живо мерцающие звёзды (ясная ночь): у каждой свои скорость, фаза, цвет.
func stars(w, h, t float64, n int) []sprite {
	out := make([]sprite, 0, n)
	for i := 0; i < n; i++ {
		x := hashf(i, 1) * w
		y := hashf(i, 2) * h * 0.74
		base := 0.20 + 0.55*hashf(i, 3)
		spd := 1.1 + 2.4*hashf(i, 4)
		ph := hashf(i, 5) * 6.283
		tw := 0.30 + 0.70*(0.5+0.5*math.Sin(t*spd+ph))
		r := 1.0 + 1.5*hashf(i, 6)
		cl := col(0xEAF1FF)
		if hashf(i, 7) <= 0.5 {
			cl = 0xCBD8FF
		}
		out = append(out, sprite{x, y, r, base * tw * 0.7, cl})
	}
	return out
}

// cloudPuffs — смещения и радиусы комков одного облака (объёмная форма).
var cloudPuffs = [...][3]float64{
	{-0.55, 0.10, 0.46}, {0.55, 0.12, 0.42}, {-0.18, -0.18, 0.54},
	{0.22, -0.10, 0.50}, {0.0, 0.14, 0.60},
}

// clouds — объёмные облака: число и плотность по облачности cover(0..1), снос по
// ветру wind(−1..1, знак = сторона). dark — грозовые (темнее). Каждое облако —
// кластер мягких комков, так форма выглядит пышной, а не плоским кругом.
func clouds(w, h, t float64, isDay bool, cover, wind float64, dark bool) []sprite {
	n := int(1 + cover*5 + 0.5)
	if n < 1 {
		n = 1
	}
	cl := col(0x8D9BB0)
	if dark {
		cl = 0x3E4656
	} else if !isDay {
		cl = 0x4C5668
	}
	base := 0.10 + 0.10*cover
	if dark {
		base += 0.05
	}
	span := w + w*0.6
	out := make([]sprite, 0, n*len(cloudPuffs))
	for i := 0; i < n; i++ {
		speed := 0.004 + 0.006*hashf(i, 5) + 0.03*math.Abs(wind)
		p := math.Mod(hashf(i, 4)*span+t*w*speed, span)
		if wind < 0 {
			p = span - p
		}
		x := p - w*0.3
		y := h*(0.12+0.34*hashf(i, 6)) + math.Sin(t*0.3+float64(i))*h*0.02
		scale := math.Min(w, h) * (0.24 + 0.18*hashf(i, 7))
		a := base + 0.05*hashf(i, 8)
		for _, pf := range cloudPuffs {
			out = append(out, sprite{x + pf[0]*scale, y + pf[1]*scale, pf[2] * scale, a, cl})
		}
	}
	return out
}

// fog — вуаль тумана: слои мягких полос, плотность dense(0..1), плавно плывут и
// колышутся по прозрачности — создаёт ощущение ограниченной видимости.
func fog(w, h, t, dense float64) []sprite {
	bands := [...][2]float64{{0.32, 0.0}, {0.52, 1.7}, {0.70, 3.1}}
	out := make([]sprite, 0, len(bands)*5)
	for _, b := range bands {
		y := h*b[0] + math.Sin(t*0.25+b[1])*h*0.03
		drift := math.Sin(t*0.12+b[1]) * w * 0.05
		for k := 0; k < 5; k++ {
			x := w*float64(k)/4 + drift
			a := (0.06 + 0.06*(0.5+0.5*math.Sin(t*0.4+b[1]+float64(k)))) * (0.5 + 0.9*dense)
			out = append(out, sprite{x, y, math.Max(w, h) * 0.34, a, 0xB7C2D0})
		}
	}
	return out
}

// streak — струйка дождя: отрезок, падающий сверху вниз с лёгким наклоном.
type streak struct {
	x, y, dx, len, w, a float64
	cl                  col
}

// weatherStreaks — струйки дождя по РЕАЛЬНОЙ интенсивности rain(0..1) и ветру
// wind(−1..1): сильнее дождь → струек больше, они быстрее, длиннее и плотнее;
// ветер даёт косой дождь. Слои глубины (depth) дают ощущение объёма. t — секунды.
func weatherStreaks(rain, wind, w, h, t float64) []streak {
	if rain <= 0.02 {
		return nil
	}
	n := int(10 + rain*40)
	slant := 0.08 + 0.55*wind
	out := make([]streak, 0, n)
	for i := 0; i < n; i++ {
		depth := hashf(i, 2)
		speed := (0.8 + 1.5*depth) * (0.8 + 0.6*rain)
		length := h * (0.07 + (0.09+0.14*rain)*depth)
		width := 0.6 + 1.0*depth
		alpha := (0.16 + 0.36*depth) * (0.45 + 0.55*rain)
		y := math.Mod(hashf(i, 9)+t*speed, 1.4)*h - h*0.4
		x := hashf(i, 8)*w + y*slant
		out = append(out, streak{x: x, y: y, dx: length * slant * 1.3, len: length,
			w: width, a: alpha, cl: 0xB6D8FA})
	}
	return out
}

// lightningFlash — яркость вспышки молнии 0..1 для момента t (двойная вспышка
// каждые ~4.5 с). При «спокойном фоне» t=0 → вспышек нет.
func lightningFlash(t float64) float64 {
	if t <= 0 { // «спокойный фон» замораживает t=0 → без вспышек (иначе залипала засветка)
		return 0
	}
	p := math.Mod(t, 4.5)
	switch {
	case p < 0.10:
		return 1 - p/0.10
	case p >= 0.16 && p < 0.26:
		return 0.55 * (1 - (p-0.16)/0.10)
	}
	return 0
}

// flakes — снежинки по РЕАЛЬНОЙ интенсивности snow(0..1) и ветру wind: разные
// размер, скорость и траектория; ветер несёт вбок — вплоть до метели. t — секунды.
func flakes(w, h, t, snow, wind float64) []sprite {
	if snow <= 0.02 {
		return nil
	}
	n := int(10 + snow*40)
	out := make([]sprite, 0, n)
	for i := 0; i < n; i++ {
		depth := hashf(i, 11)
		fall := (0.05 + 0.12*depth) * (0.7 + 0.7*snow)
		sway := math.Sin(t*(0.5+0.7*depth)+float64(i)) * w * (0.02 + 0.03*depth)
		drift := wind * t * w * 0.03 * (0.5 + depth)
		x := math.Mod(hashf(i, 8)*w+sway+drift, w*1.2) - w*0.1
		y := math.Mod(hashf(i, 9)+t*fall, 1.0) * h
		r := 1.3 + 2.4*depth
		a := math.Min((0.4+0.45*depth)*(0.6+0.5*snow), 0.95)
		out = append(out, sprite{x, y, r, a, 0xFFFFFF})
	}
	return out
}

// ---------- контент погоды (вместо «нет графика») ----------

// weatherShow — показывать ли погоду (с её живым фоном) вместо графика. Правило:
// погода, когда свет сейчас есть и СЕГОДНЯ отключений больше не будет; график и
// отсчёт — когда отключение идёт сейчас или запланировано ещё сегодня. Отключение
// завтра (nextDay) погоду сегодня не прячет. Когда графика нет вовсе — тоже погода
// вместо пустого экрана.
func weatherShow(v view) (weatherState, bool) {
	if v.loading || v.off {
		return weatherState{}, false
	}
	// v.failed (нет связи с графиком): если погода есть — покажем её с пометкой
	// (см. drawContent), это лучше пустого «Нет связи».
	if v.hasUntil && !v.nextDay { // отключение впереди ещё сегодня — показываем график
		return weatherState{}, false
	}
	w := weatherNow()
	if !w.ok || w.fetchedCity != cityID(cfgCopy().City) {
		return weatherState{}, false
	}
	return w, true
}

// tempStr — температура «NN°», без вырожденного «-0°» (его даёт округление
// значений из (-0.5; 0) через %.0f).
func tempStr(c float64) string {
	s := fmt.Sprintf("%.0f°", c)
	if s == "-0°" {
		return "0°"
	}
	return s
}

// drawWeatherContent — погода в карточке: город, крупная температура,
// условие и максимум/минимум на день. Подстраивается под размер карточки.
func drawWeatherContent(c canvas, w, h float64, ws weatherState, note string) {
	city := cityLabel(cfgCopy().City)
	temp := tempStr(ws.tempC)
	label := condLabel(ws.cond)
	hilo := tempStr(ws.hiC) + " / " + tempStr(ws.loC)
	if note != "" { // нет связи с графиком — внизу вместо hi/lo пометка
		hilo = note
	}

	if h < 84 { // узкая строка (layout «строка»): боксы разведены, с усечением «…»
		c.textFit(city, 16, 0, w*0.40-22, h, 13.5, fSemibold, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
		c.text(temp, w*0.42, 0, w*0.22, h, 16, fBold, cText, DT_RIGHT|DT_SINGLELINE|DT_VCENTER)
		right := label
		if note != "" {
			right = note
		}
		c.textFit(right, w*0.66, 0, w*0.34-16, h, 12, fMedium, cMuted, DT_RIGHT|DT_SINGLELINE|DT_VCENTER)
		return
	}
	ts := h * 0.30
	if ts > 44 {
		ts = 44
	}
	// Город — в верхнем левом углу: не занимает центральный ряд, освобождает
	// место под крупную температуру и не зажимается при увеличенном шрифте.
	c.textFit(city, 16, h*0.05, w*0.62, 18, 13.5, fSemibold, cMuted, DT_LEFT|DT_SINGLELINE)

	// иконка + температура — одной центрированной группой. Иконка — встроенный
	// PNG по коду WMO (детальнее); если такой нет — векторный откат.
	tw := c.measure(temp, ts, fBold)
	cyRow := h * 0.40
	gap := h * 0.05
	n := wicon(ws.code, ws.isDay)
	usePNG := n >= 0 && loadWIcon(n) != nil
	box := ts * 1.35 // сторона квадратной PNG-иконки (чуть крупнее числа)
	iconW := box
	if !usePNG {
		iconW = h * 0.125 * 2.9 // ширина векторной иконки (с лучами/облаком)
	}
	groupW := iconW + gap + tw
	x0 := (w - groupW) / 2
	if usePNG {
		c.image(n, x0, cyRow-box/2, box, box)
	} else {
		drawWeatherIcon(c, x0+iconW*0.5, cyRow, h*0.125, ws.cond, ws.isDay)
	}
	c.text(temp, x0+iconW+gap, cyRow-ts*0.85, tw+8, ts*1.7, ts, fBold, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)

	c.textFit(label, 10, h*0.64, w-20, 20, 15, fMedium, cText, DT_CENTER|DT_SINGLELINE)

	// Нижняя строка одна: восход/заход + мин/макс рядом. Запас снизу, чтобы
	// увеличенный шрифт (до 135%) не обрезался краем карточки.
	if note == "" && h >= 118 && ws.sunriseMin >= 0 && ws.sunsetMin >= 0 {
		drawWeatherExtra(c, w/2, h*0.84, w-20, ws, hilo, cMuted)
	} else {
		c.textFit(hilo, 10, h*0.84, w-20, 18, 13.5, fRegular, cMuted, DT_CENTER|DT_SINGLELINE)
	}
}

// drawWeatherExtra — строка «⛅восход · ⛅заход» с рисованными иконками восхода и
// заката вместо стрелок. Центрируется по cx, вписывается в maxW (кегль
// уменьшается, если не влезает).
func drawWeatherExtra(c canvas, cx, cy, maxW float64, ws weatherState, hilo string, cl col) {
	rise, set := hhmm(ws.sunriseMin), hhmm(ws.sunsetMin)

	size := 13.5
	for {
		ic := size * 0.95    // ширина иконки восхода/заката
		gTxt := size * 0.28  // зазор иконка→время
		gSeg := size * 0.72  // зазор между восходом и закатом
		gHilo := size * 0.95 // зазор до мин/макс
		total := ic + gTxt + c.measure(rise, size, fRegular) + gSeg + ic + gTxt + c.measure(set, size, fRegular) + gHilo + c.measure(hilo, size, fMedium)
		if total > maxW && size > 9 {
			size -= 0.5
			continue
		}
		x := cx - total/2
		drawText := func(s string, w int) {
			tw := c.measure(s, size, w)
			c.text(s, x, cy-size, tw+2, size*2, size, w, cl, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
			x += tw
		}
		drawSunGlyph(c, x+ic*0.5, cy, size*0.5, true, cl)
		x += ic + gTxt
		drawText(rise, fRegular)
		x += gSeg
		drawSunGlyph(c, x+ic*0.5, cy, size*0.5, false, cl)
		x += ic + gTxt
		drawText(set, fRegular)
		x += gHilo
		drawText(hilo, fMedium) // мин/макс — чуть жирнее, как акцент
		return
	}
}

// drawSunGlyph — иконка восхода (rise) или заката: верхняя половина солнца над
// линией горизонта и стрелка направления. (x,y) — центр, s — полувысота.
func drawSunGlyph(c canvas, x, y, s float64, rise bool, cl col) {
	base := y + s*0.5 // линия горизонта
	r := s * 0.74
	// половина солнца (верхняя дуга) — заливка; polyFill требует px-координаты
	const n = 12
	pts := make([]pointF, 0, n+1)
	for i := 0; i <= n; i++ {
		a := math.Pi + math.Pi*float64(i)/float64(n)
		pts = append(pts, pointF{float32(px(x + r*math.Cos(a))), float32(px(base + r*math.Sin(a)))})
	}
	c.polyFill(pts, cl, 255)
	// линия горизонта
	c.line(x-s*1.1, base, x+s*1.1, base, s*0.16, cl, 255)
	// стрелка направления
	if rise { // над солнцем, вверх
		ay := y - s*0.5
		c.line(x, ay+s*0.55, x, ay-s*0.35, s*0.16, cl, 255)
		c.line(x-s*0.4, ay, x, ay-s*0.35, s*0.16, cl, 255)
		c.line(x+s*0.4, ay, x, ay-s*0.35, s*0.16, cl, 255)
	} else { // под горизонтом, вниз
		ay := base + s*0.5
		c.line(x, ay-s*0.5, x, ay+s*0.4, s*0.16, cl, 255)
		c.line(x-s*0.4, ay+s*0.05, x, ay+s*0.4, s*0.16, cl, 255)
		c.line(x+s*0.4, ay+s*0.05, x, ay+s*0.4, s*0.16, cl, 255)
	}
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
