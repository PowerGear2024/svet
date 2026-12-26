package main

// График Кропивницкого (Кіровоградобленерго). Отдельного API нет: погодинні відключення
// публикуются текстом в Telegram-канале городских сетей, строками вида
//   «На 13.12.2026 … ГПВ … станом на 11:21 12.12.2026:
//    Черга 1.1: 01-02, 08-10, 12-14, 16-18, 20-22»
// Диапазоны — целые часы. На один день побеждает самая свежая публикация.
// Очереди те же 12 подочередей 1.1…6.2, что и в Ужгороде (Queues).

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

const kropTG = "https://t.me/s/SvitloKropyvnytskyiMisto"

var (
	kropHeadRe  = regexp.MustCompile(`[Нн]а\s+(\d{1,2})\.(\d{1,2})\.(\d{4})`)
	kropDateRe  = regexp.MustCompile(`(\d{1,2})\.(\d{1,2})\.(\d{4})`)
	kropQueueRe = regexp.MustCompile(`(?mi)^\s*Черга\s+(\d+\.\d+)\s*:\s*(.*)$`)
	kropSpanRe  = regexp.MustCompile(`(\d{1,2})\s*[-–—]\s*(\d{1,2})`)
	kropNoneRe  = regexp.MustCompile(`(?i)(ГПВ|погодинн\S+\s+відключен\S+)[^.\n]{0,80}?(не\s+застосов|скасов|не\s+буд|відмін)|(не\s+застосов|скасов|відмін)\S*[^.\n]{0,80}?(ГПВ|погодинн\S+\s+відключен\S+)`)
)

// kropParse — разобрать один пост: дата графика и отключения по очередям.
// ok=false — это не пост с графиком. empty=true — явно сказано, что ГПВ не применяются.
func kropParse(text string) (date string, q map[string][]Interval, empty, ok bool) {
	toDate := func(dm []string) string {
		d, _ := strconv.Atoi(dm[1])
		m, _ := strconv.Atoi(dm[2])
		y, _ := strconv.Atoi(dm[3])
		return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.Local).Format("2006-01-02")
	}
	// Пост с графиком: «На DD.MM.YYYY … Черга 1.1: 16-18 …».
	if h := kropHeadRe.FindStringSubmatch(text); h != nil {
		date = toDate(h)
		q = map[string][]Interval{}
		for _, mm := range kropQueueRe.FindAllStringSubmatch(text, -1) {
			var iv []Interval
			for _, sp := range kropSpanRe.FindAllStringSubmatch(mm[2], -1) {
				a, _ := strconv.Atoi(sp[1])
				b, _ := strconv.Atoi(sp[2])
				if b <= a || a < 0 || b > 24 {
					continue
				}
				iv = append(iv, Interval{a * 60, b * 60})
			}
			q[mm[1]] = mergeIv(iv)
		}
		if len(q) > 0 {
			return date, q, false, true
		}
	}
	// Отмена ГПВ: «…ГПВ скасовано / не застосовуються…». Такой пост приходит
	// отдельным сообщением без «На DD.MM.YYYY», поэтому дату берём из любого
	// DD.MM.YYYY в тексте — иначе виджет не увидит отмену и покажет старый график.
	if kropNoneRe.MatchString(text) {
		if date == "" {
			if dm := kropDateRe.FindStringSubmatch(text); dm != nil {
				date = toDate(dm)
			}
		}
		if date != "" {
			return date, map[string][]Interval{}, true, true
		}
	}
	return "", nil, false, false
}

func fetchKrop(now time.Time) (*Sched, error) {
	body, err := httpGet(kropTG, "")
	if err != nil {
		return nil, err
	}
	posts := khFromTG(string(body)) // те же посты Telegram, что и у Харькова
	today, tom := dayKey(now), dayKey(now.AddDate(0, 0, 1))
	// на каждый день — самый свежий пост (посты идут от старых к новым)
	best := map[string]struct {
		pub   time.Time
		q     map[string][]Interval
		empty bool
	}{}
	for _, p := range posts {
		date, q, empty, ok := kropParse(p.text)
		if !ok || (date != today && date != tom) {
			continue
		}
		if b, seen := best[date]; !seen || !p.pub.Before(b.pub) {
			best[date] = struct {
				pub   time.Time
				q     map[string][]Interval
				empty bool
			}{p.pub, q, empty}
		}
	}
	if len(best) == 0 {
		return nil, noDataErr{fmt.Errorf("Кропивницкий: нет графика")}
	}
	s := &Sched{Updated: now}
	mk := func(key string) *Day {
		b, ok := best[key]
		if !ok {
			return nil
		}
		return &Day{Date: key, Q: b.q, Source: "график Кіровоградобленерго"}
	}
	s.Today, s.Tomorrow = mk(today), mk(tom)
	return s, nil
}
