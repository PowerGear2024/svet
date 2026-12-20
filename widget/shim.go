package main

// Мелкие заглушки, чтобы переиспользовать слой данных Свет без полного UI.
// tr/dict — перевод названий городов (в лёгком виджете показываем как есть,
// поиск города всё равно работает через foldCity). plausible — флаг «странного»
// графика в приложении; виджету он не нужен. durText — длительность по-русски.

import (
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"
)

func itoa(n int) string { return strconv.Itoa(n) }

// Кэш расписаний по городам (kyiv.go ждёт эти символы из UI-слоя Свет).
var (
	mu     sync.Mutex
	scheds = map[string]*Sched{}
)

func hhmm(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

func tr(s string) string                   { return s }
func trf(format string, a ...any) string   { return fmt.Sprintf(tr(format), a...) }
func plausible(d *Day) bool                 { return true }

// dict — переводы (укр/англ) названий. В виджете пуст: поиск города идёт по
// русским названиям с учётом свёртки букв (foldCity), этого достаточно.
var dict = map[string][2]string{}

func durText(d time.Duration) string {
	m := int(math.Ceil(d.Minutes()))
	if m < 1 {
		return "меньше минуты"
	}
	if m < 60 {
		return fmt.Sprintf("%d мин", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d ч", m/60)
	}
	return fmt.Sprintf("%d ч %d мин", m/60, m%60)
}
