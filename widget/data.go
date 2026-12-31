package main

// Загрузка и разбор графика Закарпаттяобленерго (Харьков — в kharkiv.go).
// Источник — тот же JSON-API, из которого берёт данные сайт outage.zakarpat.energy:
//   pw_gpv_nek_comand      — фактические команды за сегодня (текст «В 16:00 відключаємо … ГПВ 3.1, 4.1 чергу»)
//   pw_gpv_image_today     — прогнозный график на сегодня (PNG-таблица 12 подочередей × 48 получасов)
//   pw_gpv_image_tomorrow  — то же на завтра (пусто, пока не опубликован)

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const apiBase = "https://api-outage-zakarpat-energy.inneti.net"

var Queues = []string{"1.1", "1.2", "2.1", "2.2", "3.1", "3.2", "4.1", "4.2", "5.1", "5.2", "6.1", "6.2"}

// Interval — отключение в минутах от начала суток [A, B).
type Interval struct {
	A int `json:"a"`
	B int `json:"b"`
}

type Day struct {
	Date string                `json:"date"` // 2006-01-02
	Q    map[string][]Interval `json:"q"`
	// Maybe — возможное отключение (energy-ua «yellow», YASNO Possible/Probable).
	// Минуты, которые источник уже считает отключением, лежат и в Q: «Шкала»,
	// минуты и предупреждения от этого не меняются. «Коло» красит Maybe янтарём.
	Maybe  map[string][]Interval `json:"maybe,omitempty"`
	Source string                `json:"source"`
	// Changed — когда облэнерго поменяло этот день, по очередям.
	Changed map[string]time.Time `json:"changed,omitempty"`
	// Odd — облэнерго выложило неправдоподобный график (см. plausible).
	Odd bool `json:"odd,omitempty"`
}

type Sched struct {
	Today    *Day      `json:"today"`
	Tomorrow *Day      `json:"tomorrow"`
	Updated  time.Time `json:"updated"`
	City     string    `json:"city"`
}

func dayKey(t time.Time) string { return t.Format("2006-01-02") }

type option struct {
	Value string `json:"value"`
	Data  string `json:"data"`
	Date  string `json:"date"`
}

func getOption(key string) (option, error) {
	body, err := httpGet(apiBase+"/api/options?option_key="+key, "Accept: application/ld+json\r\n")
	if err != nil {
		return option{}, err
	}
	var raw json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return option{}, err
	}
	// API отвечает то объектом Hydra ({"hydra:member":[...]}), то просто массивом.
	var list []option
	if t := strings.TrimSpace(string(raw)); strings.HasPrefix(t, "[") {
		if err := json.Unmarshal(raw, &list); err != nil {
			return option{}, err
		}
	} else {
		var res struct {
			M []option `json:"hydra:member"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return option{}, err
		}
		list = res.M
	}
	if len(list) == 0 {
		return option{}, fmt.Errorf("пустой ответ")
	}
	return list[0], nil
}

// ---------- команды НЭК ----------

var cmdRe = regexp.MustCompile(`В\s+(\d{1,2}):(\d{2})\s+(відключаємо|включаємо)[^0-9]*?ГПВ\s+([\d\.,\s]+?)\s*черг`)
var tagRe = regexp.MustCompile(`<[^>]+>`)

// parseCommands возвращает интервалы по очередям (B = -1, если ещё не включили)
// и время последней команды.
func parseCommands(html string) (map[string][]Interval, int) {
	text := tagRe.ReplaceAllString(html, "\n")
	type ev struct {
		m   int
		off bool
		q   string
	}
	var evs []ev
	last := -1
	for _, m := range cmdRe.FindAllStringSubmatch(text, -1) {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		t := h*60 + mi
		if t > last {
			last = t
		}
		for _, q := range strings.Split(m[4], ",") {
			if q = strings.TrimSpace(q); q != "" {
				evs = append(evs, ev{t, m[3] == "відключаємо", q})
			}
		}
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].m < evs[j].m })
	res := map[string][]Interval{}
	start := map[string]int{}
	for _, e := range evs {
		if e.off {
			if _, open := start[e.q]; !open {
				start[e.q] = e.m
			}
		} else if s, ok := start[e.q]; ok {
			res[e.q] = append(res[e.q], Interval{s, e.m})
			delete(start, e.q)
		}
	}
	for q, s := range start {
		res[q] = append(res[q], Interval{s, -1})
	}
	return res, last
}

// ---------- прогнозная картинка ----------

func lum(c color.Color) uint32  { r, g, b, _ := c.RGBA(); return (r + g + b) / 3 }
func isDark(c color.Color) bool { return lum(c) < 0x5000 }
func isWhite(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return r > 0xE800 && g > 0xE800 && b > 0xE800
}

func iabs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// parseImage находит часовую сетку (24 равных промежутка между вертикальными линиями)
// и 12 строк подочередей, затем читает цвет каждой получасовой клетки.
func parseImage(img image.Image) (map[string][]Interval, error) {
	bd := img.Bounds()
	W, H := bd.Dx(), bd.Dy()
	at := func(x, y int) color.Color { return img.At(bd.Min.X+x, bd.Min.Y+y) }

	var vl []int
	for x := 0; x < W; x++ {
		n := 0
		for y := H / 3; y < H; y++ {
			if isDark(at(x, y)) {
				n++
			}
		}
		if n > (H-H/3)*6/10 && (len(vl) == 0 || x-vl[len(vl)-1] > 3) {
			vl = append(vl, x)
		}
	}
	bs, bl := -1, 0
	for i := 0; i+1 < len(vl); i++ {
		g := vl[i+1] - vl[i]
		if g < 20 {
			continue
		}
		j := i + 1
		for j+1 < len(vl) && iabs(vl[j+1]-vl[j]-g) <= 4 {
			j++
		}
		if j-i > bl {
			bs, bl = i, j-i
		}
	}
	if bl != 24 {
		return nil, fmt.Errorf("часовая сетка не найдена (%d)", bl)
	}
	x0, x1 := vl[bs], vl[bs+24]

	var hl []int
	for y := 0; y < H; y++ {
		n := 0
		for x := x0; x < x1; x++ {
			if isDark(at(x, y)) {
				n++
			}
		}
		if n > (x1-x0)*9/10 && (len(hl) == 0 || y-hl[len(hl)-1] > 3) {
			hl = append(hl, y)
		}
	}
	type band struct{ y0, y1 int }
	var rows []band
	for i := 1; i < len(hl); i++ {
		if h := hl[i] - hl[i-1]; h > 12 && h < 60 {
			rows = append(rows, band{hl[i-1], hl[i]})
		}
	}
	if len(rows) < 12 {
		return nil, fmt.Errorf("найдено строк: %d из 12", len(rows))
	}
	rows = rows[len(rows)-12:]
	res := map[string][]Interval{}
	cw := float64(x1-x0) / 48
	for i, b := range rows {
		var half [48]bool
		y := (b.y0 + b.y1) / 2
		for k := 0; k < 48; k++ {
			c := at(x0+int(cw*(float64(k)+0.5)), y)
			half[k] = !isWhite(c) && !isDark(c)
		}
		res[Queues[i]] = halvesToIntervals(half)
	}
	return res, nil
}

func halvesToIntervals(h [48]bool) []Interval {
	var out []Interval
	for k := 0; k < 48; {
		if !h[k] {
			k++
			continue
		}
		j := k
		for j < 48 && h[j] {
			j++
		}
		out = append(out, Interval{k * 30, j * 30})
		k = j
	}
	return out
}

// imgCache — разбор картинки по адресу и дате её обновления; тот же адрес с новым файлом
// перечитывается (только из горутины загрузки).
type imgEntry struct {
	q  map[string][]Interval
	at time.Time
}

var imgCache = map[string]imgEntry{}

// imgTTL — даже при том же адресе и дате картинка перечитывается не реже этого.
const imgTTL = 30 * time.Minute

// parseErr — данные скачались, но не разобрались (в отличие от ошибки сети).
type parseErr struct{ error }

func isParseErr(err error) bool { _, ok := err.(parseErr); return ok }

// noDataErr — сайт ответил, но графика на сегодня/завтра ещё нет
// (это не обрыв сети и не сбой разбора).
type noDataErr struct{ error }

func isNoData(err error) bool { _, ok := err.(noDataErr); return ok }

// catch помечает err паникой, если горутина разбора чужих данных упала, —
// чтобы паника в дочерней горутине не роняла процесс (safeFetch ловит только
// свою горутину).
func catch(err *error) {
	if r := recover(); r != nil && err != nil {
		*err = fmt.Errorf("разбор: %v", r)
	}
}

func loadImage(path, ver string) (map[string][]Interval, error) {
	key := path + "|" + ver
	if e, ok := imgCache[key]; ok && time.Since(e.at) < imgTTL {
		return e.q, nil
	}
	if len(imgCache) > 8 {
		imgCache = map[string]imgEntry{}
	}
	body, err := httpGet(apiBase+path, "")
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, parseErr{err}
	}
	r, err := parseImage(img)
	if err != nil {
		return nil, parseErr{err}
	}
	imgCache[key] = imgEntry{r, time.Now()}
	return r, nil
}

// ---------- объединение факта и прогноза ----------

func mergeIv(iv []Interval) []Interval {
	sort.Slice(iv, func(i, j int) bool { return iv[i].A < iv[j].A })
	var out []Interval
	for _, x := range iv {
		if n := len(out); n > 0 && x.A <= out[n-1].B {
			if x.B > out[n-1].B {
				out[n-1].B = x.B
			}
			continue
		}
		out = append(out, x)
	}
	return out
}

// combine: до момента последней команды верим фактическим командам,
// после него — прогнозу. Незакрытое отключение продлеваем до конца
// прогнозного блока (или хотя бы до «сейчас»).
func combine(cmds map[string][]Interval, lastCmd int, fc map[string][]Interval, nowMin int) map[string][]Interval {
	out := map[string][]Interval{}
	for _, q := range Queues {
		var res []Interval
		for _, iv := range cmds[q] {
			if iv.B < 0 {
				end := -1
				for _, f := range fc[q] {
					if f.B > iv.A && f.A <= iv.A+60 {
						end = f.B
						break
					}
				}
				if end < 0 {
					end = max(nowMin, iv.A+30)
				}
				iv.B = min(end, 1440)
			}
			res = append(res, iv)
		}
		for _, f := range fc[q] {
			if f.A > lastCmd {
				res = append(res, f)
			}
		}
		out[q] = mergeIv(res)
	}
	return out
}

// fetchSched загружает график выбранного города.
// Прямой источник облэнерго остаётся основным. Запасной (OE_OUTAGE_DATA, а если
// его нет — energy-ua.info) подхватывает день, которого у прямого источника нет,
// и целиком заменяет его, если тот не ответил. Города без своего API читаются
// только с запасного источника.
func fetchSched(city string, now time.Time) (*Sched, error) {
	id := cityID(city)
	var primary *Sched
	var perr error
	if fn := directFetch[id]; fn != nil {
		primary, perr = fn(now)
	}
	var fb *Sched
	var ferr error
	needFB := energyHost(id) != "" && (primary == nil || perr != nil || (sameQueues(id) && (primary.Today == nil || primary.Tomorrow == nil)))
	if needFB {
		fb, ferr = energyFetch(id, now)
	}
	s, err := withFallback(id, primary, perr, fb, ferr)
	if s != nil {
		s.City = id
	}
	return s, err
}

func fetchUzh(now time.Time) (*Sched, error) {
	today, tom := dayKey(now), dayKey(now.AddDate(0, 0, 1))
	nowMin := now.Hour()*60 + now.Minute()

	var cmdOpt, tOpt, mOpt option
	var errC, errT, errM error
	var wg sync.WaitGroup
	wg.Add(3)
	// Разбор чужого JSON — под recover: паника в дочерней горутине (safeFetch её
	// не ловит — другая горутина) становится ошибкой, а не крахом процесса.
	go func() { defer wg.Done(); defer catch(&errC); cmdOpt, errC = getOption("pw_gpv_nek_comand") }()
	go func() { defer wg.Done(); defer catch(&errT); tOpt, errT = getOption("pw_gpv_image_today") }()
	go func() { defer wg.Done(); defer catch(&errM); mOpt, errM = getOption("pw_gpv_image_tomorrow") }()
	wg.Wait()
	_ = errM
	if errC != nil && errT != nil {
		return nil, errT
	}

	var fcToday map[string][]Interval
	var errImg error
	if errT == nil && tOpt.Value != "" {
		fcToday, errImg = loadImage(tOpt.Value, tOpt.Date)
	}
	var cmds map[string][]Interval
	lastCmd := -1
	if errC == nil && strings.TrimSpace(cmdOpt.Data) != "" {
		if d, err := time.Parse(time.RFC3339, cmdOpt.Date); err == nil && dayKey(d.Local()) == today {
			cmds, lastCmd = parseCommands(cmdOpt.Data)
		}
	}

	if fcToday == nil && cmds == nil && errImg != nil {
		return nil, errImg // не подменяем график пустым
	}
	s := &Sched{Updated: now}
	if fcToday != nil || cmds != nil {
		src := "прогноз облэнерго"
		switch {
		case cmds != nil && fcToday != nil:
			src = fmt.Sprintf("НЭК до %s, дальше прогноз", hhmm(lastCmd))
		case cmds != nil:
			src = "только команды НЭК, прогноз не разобран"
		}
		s.Today = &Day{Date: today, Q: combine(cmds, lastCmd, fcToday, nowMin), Source: src}
	}
	if mOpt.Value != "" && mOpt.Value != tOpt.Value {
		if fc, err := loadImage(mOpt.Value, mOpt.Date); err == nil {
			s.Tomorrow = &Day{Date: tom, Q: fc, Source: "прогноз облэнерго"}
		}
	}
	// API ответил, но ни сегодня, ни завтра графика нет — это «нет данных», а не
	// пустой безошибочный Sched: иначе виджет (sameQueues) показал бы «Свет есть
	// весь день», и запасной источник (OE Zakarpattia) не подхватился бы.
	if s.Today == nil && s.Tomorrow == nil {
		return nil, noDataErr{fmt.Errorf("Ужгород: график не опубликован")}
	}
	return s, nil
}

// ---------- статус для выбранной очереди ----------

type Block struct{ Start, End time.Time }

// timeline — отключения очереди за сегодня и завтра в абсолютном времени, склеенные через полночь.
func timeline(s *Sched, q string, now time.Time) []Block {
	if s == nil || q == "" {
		return nil
	}
	var bl []Block
	add := func(d *Day, base time.Time) {
		if d == nil {
			return
		}
		for _, iv := range d.Q[q] {
			bl = append(bl, Block{base.Add(time.Duration(iv.A) * time.Minute), base.Add(time.Duration(iv.B) * time.Minute)})
		}
	}
	mid := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, d := range []*Day{s.Today, s.Tomorrow} {
		if d == nil {
			continue
		}
		switch d.Date {
		case dayKey(now):
			add(d, mid)
		case dayKey(now.AddDate(0, 0, 1)):
			add(d, mid.AddDate(0, 0, 1))
		}
	}
	sort.Slice(bl, func(i, j int) bool { return bl[i].Start.Before(bl[j].Start) })
	var out []Block
	for _, b := range bl {
		if n := len(out); n > 0 && !b.Start.After(out[n-1].End) {
			if b.End.After(out[n-1].End) {
				out[n-1].End = b.End
			}
			continue
		}
		out = append(out, b)
	}
	return out
}

type Status struct {
	Known    bool // есть график на сегодня
	Off      bool
	HasUntil bool
	Until    time.Time
}

func statusAt(s *Sched, q string, now time.Time) Status {
	st := Status{Known: s != nil && s.Today != nil && s.Today.Date == dayKey(now)}
	for _, b := range timeline(s, q, now) {
		if !now.Before(b.Start) && now.Before(b.End) {
			st.Off, st.HasUntil, st.Until = true, true, b.End
			return st
		}
		if b.Start.After(now) {
			st.HasUntil, st.Until = true, b.Start
			return st
		}
	}
	return st
}

// scheduledOffNear — по графику свет должен отсутствовать в момент now (с допуском tol).
func scheduledOffNear(s *Sched, q string, now time.Time, tol time.Duration) (bool, Block) {
	for _, b := range timeline(s, q, now) {
		if !now.Before(b.Start.Add(-tol)) && now.Before(b.End.Add(tol)) {
			return true, b
		}
	}
	return false, Block{}
}
