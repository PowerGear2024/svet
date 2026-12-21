package main

// Несколько адресов (дом, работа, родители…). У каждого свой город и своя очередь.
// Окно показывает выбранный адрес; предупреждения и изменения графика приходят по всем.
// Загрузка: по одному запросу на каждый город, где есть адреса.

import (
	"fmt"
	"time"
)

type Place struct {
	Name  string `json:"name"`
	City  string `json:"city"`
	Queue string `json:"queue"`
}

const maxPlaces = 4

var (
	placeNames = []string{"Дом", "Работа", "Родители", "Дача", "Офис", "Квартира"}
	scheds     = map[string]*Sched{} // график по городам (под mu)

	pendTitle, pendBody string // уведомление об изменении графика (под mu)
	pendN               int    // сколько адресов изменилось за текущую загрузку
	tomCity             string // город, где опубликовали график на завтра (под mu)
)

// placesInit — переход со старых настроек (один город и очередь) на список адресов.
func placesInit() {
	if len(cfg.Places) == 0 {
		cfg.Places = []Place{{Name: "Дом", City: cityID(cfg.City), Queue: cfg.Queue}}
		cfg.Active = 0
	}
	if cfg.Active < 0 || cfg.Active >= len(cfg.Places) {
		cfg.Active = 0
	}
	p := cfg.Places[cfg.Active]
	cfg.City, cfg.Queue = cityID(p.City), p.Queue
}

// syncPlace записывает текущие город и очередь в выбранный адрес (под mu).
func syncPlace() {
	if cfg.Active >= 0 && cfg.Active < len(cfg.Places) {
		cfg.Places[cfg.Active].City, cfg.Places[cfg.Active].Queue = cityID(cfg.City), cfg.Queue
	}
}

// activatePlace переключает окно на адрес i (под mu).
func activatePlace(i int) {
	if i < 0 || i >= len(cfg.Places) {
		return
	}
	syncPlace()
	cfg.Active = i
	p := cfg.Places[i]
	cfg.City, cfg.Queue = cityID(p.City), p.Queue
	sched, lastErr = scheds[cfg.City], ""
}

// placeName — название выбранного адреса (под mu не вызывать).
func placeName() string {
	mu.Lock()
	defer mu.Unlock()
	if cfg.Active >= 0 && cfg.Active < len(cfg.Places) {
		return tr(cfg.Places[cfg.Active].Name) // стандартные названия переводятся
	}
	return ""
}

func multiPlaces() bool {
	mu.Lock()
	defer mu.Unlock()
	return len(cfg.Places) > 1
}

// freeName — первое незанятое название для нового адреса.
func freeName(skip string) string {
	used := map[string]bool{}
	for _, p := range cfg.Places {
		if p.Name != skip {
			used[p.Name] = true
		}
	}
	start := 0
	for i, n := range placeNames {
		if n == skip {
			start = i + 1
		}
	}
	for k := 0; k < len(placeNames); k++ {
		if n := placeNames[(start+k)%len(placeNames)]; !used[n] {
			return n
		}
	}
	return fmt.Sprintf("Адрес %d", len(cfg.Places)+1)
}

func addPlace() {
	if len(cfg.Places) >= maxPlaces {
		return
	}
	syncPlace()
	cfg.Places = append(cfg.Places, Place{Name: freeName(""), City: cityID(cfg.City)})
	activatePlace(len(cfg.Places) - 1)
}

func removePlace(i int) {
	if len(cfg.Places) <= 1 || i < 0 || i >= len(cfg.Places) {
		return
	}
	syncPlace()
	cfg.Places = append(cfg.Places[:i], cfg.Places[i+1:]...)
	a := cfg.Active
	if a > i || a >= len(cfg.Places) {
		a--
	}
	cfg.Active = -1
	activatePlace(max(a, 0))
}

// placeCities — города, по которым нужен график; выбранный — первым (под mu).
func placeCities() []string {
	out := []string{cityID(cfg.City)}
	for _, p := range cfg.Places {
		c := cityID(p.City)
		dup := false
		for _, x := range out {
			dup = dup || x == c
		}
		if !dup {
			out = append(out, c)
		}
	}
	return out
}

// ---------- загрузка ----------

func saveCaches() { saveJSON("cache.json", scheds) }

func loadCaches() {
	m := map[string]*Sched{}
	if loadJSON("cache.json", &m) {
		for k, s := range m {
			if s != nil && s.City == k && (s.Today != nil || s.Tomorrow != nil) {
				scheds[k] = s
			}
		}
	}
	if len(scheds) == 0 { // старый формат кэша: один город
		var one Sched
		if loadJSON("cache.json", &one) && one.City != "" {
			scheds[one.City] = &one
		}
	}
	normalizeDays(time.Now())
	sched = scheds[cityID(cfg.City)]
}

const (
	dataTomorrow = 1 << iota // опубликовали график на завтра
	dataChanged              // облэнерго поменяло график
)

func fetch() {
	mu.Lock()
	if fetching {
		mu.Unlock()
		return
	}
	fetching = true
	lastFetch = time.Now()
	cities := placeCities()
	pendN = 0 // изменения по всем адресам этой загрузки — в одно уведомление
	mu.Unlock()
	go func() {
		flags := uintptr(0)
		defer func() {
			if r := recover(); r != nil { // сбой разбора графика не должен ронять программу
				logCrash("fetch", r)
			}
			mu.Lock()
			fetching = false
			mu.Unlock()
			call(pPostMessage, mainHwnd, WM_DATA, flags, 0)
		}()
		// список дополняем на ходу: адрес могли добавить или сменить, пока грузили
		done := map[string]bool{}
		for {
			city := firstNew(cities, done)
			if city == "" {
				mu.Lock()
				cities = placeCities()
				mu.Unlock()
				if city = firstNew(cities, done); city == "" {
					break
				}
			}
			done[city] = true
			s, err := fetchSched(city, time.Now())
			func() {
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					if city == cityID(cfg.City) {
						switch {
						case isNoData(err):
							lastErr = tr("График пока не опубликован")
						case isParseErr(err):
							lastErr = tr("Не удалось разобрать график облэнерго")
						default:
							lastErr = tr("Нет связи с сайтом облэнерго")
						}
					}
					return
				}
				flags |= mergeSched(city, s)
				if city == cityID(cfg.City) {
					sched, lastErr = s, ""
				}
			}()
		}
		mu.Lock()
		defer mu.Unlock()
		sched = scheds[cityID(cfg.City)] // город могли сменить, пока грузили
		saveCaches()
		recordHistory(time.Now())
	}()
}

// firstNew — первый ещё не загруженный город.
func firstNew(cities []string, done map[string]bool) string {
	for _, c := range cities {
		if !done[c] {
			return c
		}
	}
	return ""
}

// mergeSched кладёт свежий график города, сохраняя то, что сеть не отдала,
// и отмечает изменения и новый график на завтра (под mu).
func mergeSched(city string, s *Sched) uintptr {
	now := time.Now()
	old := scheds[city]
	flags := uintptr(0)
	// если сеть дала только частичные данные — не теряем то, что уже было,
	// и не выдаём старое за свежее: время обновления остаётся прежним
	if old != nil {
		if s.Today == nil && old.Today != nil && old.Today.Date == dayKey(now) {
			s.Today, s.Updated = old.Today, old.Updated
		}
		if s.Tomorrow == nil && old.Tomorrow != nil && old.Tomorrow.Date == dayKey(now.AddDate(0, 0, 1)) {
			s.Tomorrow = old.Tomorrow
		}
	}
	// странный график помечаем
	checkPlausible(s.Today)
	checkPlausible(s.Tomorrow)
	// изменения графика — по каждому адресу в этом городе; тексты копятся за всю загрузку
	n := 0
	for _, p := range cfg.Places {
		if cityID(p.City) != city || p.Queue == "" {
			continue
		}
		if ch := schedChanges(old, s, p.Queue, now); len(ch) > 0 {
			where := cityLabel(city)
			if len(cfg.Places) > 1 {
				where = tr(p.Name) + " · " + where
			}
			title, body := changeText(ch, p.Queue, where)
			if pendN == 0 {
				pendTitle, pendBody = title, body
			} else {
				pendTitle, pendBody = tr("График изменён по нескольким адресам"), pendBody+"\n"+body
			}
			pendN++
			n++
		}
	}
	if n > 0 && !cfg.NoTomorrow {
		flags |= dataChanged
	}
	// новый график на завтра (сообщаем один раз на дату)
	if s.Tomorrow != nil {
		if cfg.SeenTomorrow == nil {
			cfg.SeenTomorrow = map[string]string{}
		}
		if cfg.SeenTomorrow[city] != s.Tomorrow.Date {
			if old != nil { // при первом запуске не шумим
				flags |= dataTomorrow
				tomCity = city
			}
			cfg.SeenTomorrow[city] = s.Tomorrow.Date
			saveJSON("config.json", cfg)
		}
	}
	scheds[city] = s
	return flags
}

// tomorrowText — текст о графике на завтра для всех адресов в городе (под mu).
func tomorrowText(city string) string {
	s := scheds[city]
	if s == nil || s.Tomorrow == nil {
		return tr("Откройте окошко, чтобы посмотреть.")
	}
	var parts []string
	for _, p := range cfg.Places {
		if cityID(p.City) != city || p.Queue == "" {
			continue
		}
		name := cityLabel(city)
		if len(cfg.Places) > 1 {
			name = tr(p.Name)
		}
		parts = append(parts, trf("%s, очередь %s: %s", name, p.Queue, ivText(s.Tomorrow.Q[p.Queue])))
	}
	if len(parts) == 0 {
		return tr("Откройте окошко, чтобы посмотреть.")
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += "; " + p
	}
	return out
}

// placeStatus — короткий статус адреса для меню и подсказки: «через 2 ч 10 мин», «света нет».
func placeStatus(p Place, now time.Time) (string, string) {
	mu.Lock()
	s := scheds[cityID(p.City)]
	mu.Unlock()
	if p.Queue == "" {
		return tr("очередь не выбрана"), "gray"
	}
	st := statusAt(s, p.Queue, now)
	switch {
	case s == nil || !st.Known:
		return tr("графика нет"), "gray"
	case st.Off:
		return tr("света нет · ещё ") + durText(st.Until.Sub(now)), "red"
	case st.HasUntil:
		return tr("отключение через ") + durText(st.Until.Sub(now)), "green"
	}
	return tr("свет есть весь день"), "green"
}

// normalizeDays — кэш мог пролежать ночь: вчерашнее «завтра» стало «сегодня».
// Без этого до первой загрузки окно писало бы «графика на сегодня нет» (под mu).
func normalizeDays(now time.Time) {
	today := dayKey(now)
	for _, s := range scheds {
		if s.Today != nil && s.Today.Date == today {
			continue
		}
		if s.Tomorrow != nil && s.Tomorrow.Date == today {
			s.Today, s.Tomorrow = s.Tomorrow, nil
		}
	}
}
