package main

// График Харківобленерго. Отдельного API нет: график публикуется текстом
// в новостях сайта (RSS) и в Telegram-канале, строками вида
//   «1.1 07:00—10:30; 14:00—21:00», «Черга 1.1: …», «1 черга — …».
// Берём оба источника. День — из объявления («у суботу, 12 грудня»),
// на один день побеждает самая свежая публикация.
// Пустой день («отключений нет») ставим только по явной фразе про ГПВ без строк очередей,
// а не просто потому, что строки не разобрались.

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	khRSS = "https://oblenergo.kharkiv.ua/uk/rss.xml"
	khTG  = "https://t.me/s/kharkivenergy"
)

const khMonthRe = `(січня|лютого|березня|квітня|травня|червня|липня|серпня|вересня|жовтня|листопада|грудня)`

var (
	khItemRe   = regexp.MustCompile(`(?s)<item>(.*?)</item>`)
	khDescRe   = regexp.MustCompile(`(?s)<description>(.*?)</description>`)
	khPubRe    = regexp.MustCompile(`<pubDate>(.*?)</pubDate>`)
	khMsgRe    = regexp.MustCompile(`(?s)<div class="tgme_widget_message_text[^>]*>(.*?)</div>.*?<time datetime="([^"]+)"`)
	khBrRe     = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</div>|</li>`)
	khGpvRe    = regexp.MustCompile(`(?i)(графік\S{0,3}\s+погодинних\s+відключень|ГПВ)`)
	khNoneRe   = regexp.MustCompile(`(?i)(графік\S{0,3}\s+погодинних\s+відключень|ГПВ)[^.!\n]{0,160}?не\s+(застосовуват|діятим|будуть\s+(застосов|діят))|не\s+(застосовуват|діятим|будуть\s+(застосов|діят))[^.!\n]{0,160}?(графік\S{0,3}\s+погодинних|ГПВ)|відключень\s+не\s+(буде|передбачено)`)
	khDayRe    = regexp.MustCompile(`(\d{1,2})\s+` + khMonthRe)
	khDayAnnRe = regexp.MustCompile(`(?i)(понеділок|вівторок|середу|четвер|п.ятницю|суботу|неділю|(?:^|\s)на)\s*,?\s*(\d{1,2})\s+` + khMonthRe)
	khSpanRe   = regexp.MustCompile(`(\d{1,2})[:.](\d{2})\s*(?:[—–\-−]|до)\s*(\d{1,2})[:.](\d{2})`)
	khPrefRe   = regexp.MustCompile(`(?i)^(?:№\s*|черг[аиі]\s*|підчерг[аиі]\s*|груп[аи]\s*|[•\-–—*]\s*)+`)
	khMonths   = map[string]time.Month{"січня": 1, "лютого": 2, "березня": 3, "квітня": 4, "травня": 5, "червня": 6, "липня": 7, "серпня": 8, "вересня": 9, "жовтня": 10, "листопада": 11, "грудня": 12}
)

type khPost struct {
	pub  time.Time
	text string
}

func khText(s string) string {
	s = html.UnescapeString(s)
	s = khBrRe.ReplaceAllString(s, "\n")
	s = tagRe.ReplaceAllString(s, "")
	return html.UnescapeString(s)
}

func khPubTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, f := range []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", time.RFC3339} {
		if t, err := time.Parse(f, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func khFromRSS(body string) []khPost {
	var out []khPost
	for _, m := range khItemRe.FindAllStringSubmatch(body, -1) {
		d, p := khDescRe.FindStringSubmatch(m[1]), khPubRe.FindStringSubmatch(m[1])
		if d == nil || p == nil {
			continue
		}
		if t, ok := khPubTime(p[1]); ok {
			out = append(out, khPost{t, khText(d[1])})
		}
	}
	return out
}

func khFromTG(body string) []khPost {
	var out []khPost
	for _, m := range khMsgRe.FindAllStringSubmatch(body, -1) {
		if t, err := time.Parse(time.RFC3339, m[2]); err == nil {
			out = append(out, khPost{t, khText(m[1])})
		}
	}
	return out
}

// khQueue распознаёт начало строки очереди: «1.1», «Черга 1.1:», «1 черга», «Група 2.2 —».
// Возвращает подочереди и остаток строки.
func khQueue(line string) ([]string, string, bool) {
	s := khPrefRe.ReplaceAllString(strings.TrimSpace(line), "")
	if s == "" || s[0] < '1' || s[0] > '6' {
		return nil, "", false
	}
	q, rest := s[:1], s[1:]
	sub := ""
	if len(rest) >= 2 && rest[0] == '.' && (rest[1] == '1' || rest[1] == '2') {
		sub, rest = rest[1:2], rest[2:]
	}
	if rest != "" && (rest[0] >= '0' && rest[0] <= '9' || rest[0] == '.' ||
		rest[0] == ':' && len(rest) > 1 && rest[1] >= '0' && rest[1] <= '9') {
		return nil, "", false // «12 грудня», «10:00», «1.5» — не очередь
	}
	rest = khPrefRe.ReplaceAllString(strings.TrimLeft(rest, " \t"), "")
	rest = strings.TrimLeft(rest, " \t:–—-")
	if sub != "" {
		return []string{q + "." + sub}, rest, true
	}
	return []string{q + ".1", q + ".2"}, rest, true
}

// khSpans — интервалы из строки; переход через полночь (22:00—02:00) делится на сегодня и завтра.
func khSpans(s string) (today, next []Interval) {
	for _, m := range khSpanRe.FindAllStringSubmatch(s, -1) {
		n := make([]int, 4)
		for i := range n {
			n[i], _ = strconv.Atoi(m[i+1])
		}
		if n[0] > 24 || n[2] > 24 || n[1] > 59 || n[3] > 59 {
			continue
		}
		a, b := n[0]*60+n[1], n[2]*60+n[3]
		switch {
		case a >= 1440: // «24:00—02:00» — это уже следующий день
			if b > 0 && b < 1440 {
				next = append(next, Interval{0, b})
			}
		case b > a:
			today = append(today, Interval{a, min(b, 1440)})
		case b < a: // через полночь
			today = append(today, Interval{a, 1440})
			if b > 0 {
				next = append(next, Interval{0, b})
			}
		}
	}
	return
}

// khDate — день, к которому относится объявление.
func khDate(text string, pub time.Time) (time.Time, bool) {
	mk := func(d, mon string) time.Time {
		dd, _ := strconv.Atoi(d)
		day := time.Date(pub.Year(), khMonths[mon], dd, 0, 0, 0, 0, time.Local)
		if day.Sub(pub) < -60*24*time.Hour { // в декабре объявили январь
			day = day.AddDate(1, 0, 0)
		} else if day.Sub(pub) > 300*24*time.Hour {
			day = day.AddDate(-1, 0, 0)
		}
		return day
	}
	if m := khDayAnnRe.FindStringSubmatch(text); m != nil {
		return mk(m[2], strings.ToLower(m[3])), true
	}
	// иначе — упомянутая дата, ближайшая к публикации (от «вчера» до «через 2 дня»)
	pd := time.Date(pub.Year(), pub.Month(), pub.Day(), 0, 0, 0, 0, time.Local)
	var best time.Time
	for _, m := range khDayRe.FindAllStringSubmatch(text, -1) {
		d := mk(m[1], m[2])
		if diff := d.Sub(pd); diff >= -24*time.Hour && diff <= 48*time.Hour && (best.IsZero() || d.After(best)) {
			best = d
		}
	}
	return best, !best.IsZero()
}

// khParse разбирает одну публикацию: день, отключения по очередям и «хвосты» на следующий день.
func khParse(p khPost) (string, map[string][]Interval, map[string][]Interval, bool) {
	if !khGpvRe.MatchString(p.text) {
		return "", nil, nil, false
	}
	day, ok := khDate(p.text, p.pub.Local())
	if !ok {
		return "", nil, nil, false
	}
	q, carry := map[string][]Interval{}, map[string][]Interval{}
	lines := strings.Split(p.text, "\n")
	for i := 0; i < len(lines); i++ {
		names, rest, ok := khQueue(lines[i])
		if !ok {
			continue
		}
		t, n := khSpans(rest)
		if len(t) == 0 && len(n) == 0 && strings.TrimSpace(rest) == "" && i+1 < len(lines) {
			if _, _, isQ := khQueue(lines[i+1]); !isQ { // время на следующей строке
				t, n = khSpans(lines[i+1])
			}
		}
		if len(t) == 0 && len(n) == 0 && !strings.Contains(strings.ToLower(rest), "без відключ") {
			continue
		}
		for _, name := range names {
			q[name] = mergeIv(append(q[name], t...))
			if len(n) > 0 {
				carry[name] = mergeIv(append(carry[name], n...))
			}
		}
	}
	if len(q) == 0 {
		if !khNoneRe.MatchString(p.text) {
			return "", nil, nil, false // не разобрали — не выдумываем «отключений нет»
		}
	} else if len(q) < 6 {
		return "", nil, nil, false // похоже на частичное сообщение, а не на график дня
	}
	for _, name := range Queues {
		if _, ok := q[name]; !ok {
			q[name] = nil
		}
	}
	return dayKey(day), q, carry, true
}

// khBuild собирает сегодня и завтра из публикаций.
func khBuild(posts []khPost, now time.Time) *Sched {
	best := map[string]time.Time{}
	days := map[string]map[string][]Interval{}
	carries := map[string]map[string][]Interval{} // хвосты, перешедшие на этот день
	for _, p := range posts {
		d, q, carry, ok := khParse(p)
		if !ok {
			continue
		}
		if b, seen := best[d]; seen && !p.pub.After(b) {
			continue
		}
		best[d], days[d] = p.pub, q
		t, _ := time.ParseInLocation("2006-01-02", d, time.Local)
		carries[dayKey(t.AddDate(0, 0, 1))] = carry
	}
	s := &Sched{Updated: now}
	mk := func(key string) *Day {
		q, ok := days[key]
		c := carries[key]
		if !ok && len(c) == 0 {
			return nil
		}
		out := map[string][]Interval{}
		for _, name := range Queues {
			out[name] = mergeIv(append(append([]Interval{}, q[name]...), c[name]...))
		}
		return &Day{Date: key, Q: out, Source: "график Харківобленерго"}
	}
	s.Today = mk(dayKey(now))
	s.Tomorrow = mk(dayKey(now.AddDate(0, 0, 1)))
	return s
}

func fetchKharkiv(now time.Time) (*Sched, error) {
	var posts []khPost
	rss, errR := httpGet(khRSS, "Accept: application/rss+xml, application/xml\r\n")
	if errR == nil {
		posts = append(posts, khFromRSS(string(rss))...)
	}
	tg, errT := httpGet(khTG, "")
	if errT == nil {
		posts = append(posts, khFromTG(string(tg))...)
	}
	if errR != nil && errT != nil {
		return nil, errR
	}
	s := khBuild(posts, now)
	// Источники достигнуты, но ничего не разобралось (сменился формат постов) —
	// это «графика нет», а не пустой безошибочный ответ: иначе непустой, но пустой
	// по данным Sched глушил бы запасной источник в withFallback.
	if s.Today == nil && s.Tomorrow == nil {
		return nil, noDataErr{fmt.Errorf("Харьков: график не опубликован")}
	}
	return s, nil
}
