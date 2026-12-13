package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestTranslations — у каждой строки из tr()/trf() есть украинский и английский перевод,
// и в переводе столько же подстановок %, сколько в оригинале.
func TestTranslations(t *testing.T) {
	re := regexp.MustCompile(`\btrf?\(("(?:[^"\\]|\\.)*")[,)]`)
	files, _ := filepath.Glob("*.go")
	extra := []string{"Дом", "Работа", "Родители", "Дача", "Офис", "Квартира", "сегодня", "завтра",
		"прогноз облэнерго", "график Харківобленерго", "только команды НЭК, прогноз не разобран",
		"график energy-ua.info", "график energy-ua.info, экстренные отключения",
		"График на сегодня изменён", "График на завтра изменён"}
	keys := map[string]bool{}
	for _, k := range extra {
		keys[k] = true
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "i18n.go" {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			s, err := strconv.Unquote(m[1])
			if err != nil {
				t.Fatal(f, m[1], err)
			}
			keys[s] = true
		}
	}
	for k := range keys {
		tt, ok := dict[k]
		if !ok {
			t.Errorf("нет перевода: %q", k)
			continue
		}
		for i, v := range tt {
			if v == "" {
				t.Errorf("пустой перевод [%d]: %q", i, k)
			}
			if strings.Count(v, "%") != strings.Count(k, "%") {
				t.Errorf("подстановки не совпадают [%d]: %q → %q", i, k, v)
			}
		}
	}
	if len(keys) < 150 {
		t.Fatalf("нашлось всего %d строк — регулярка сломалась?", len(keys))
	}
}

func TestLangSwitch(t *testing.T) {
	defer setLang("ru")
	setLang("uk")
	if tr("Сегодня") != "Сьогодні" || weekDay(1) != "пн" {
		t.Fatal("uk")
	}
	setLang("en")
	if trf("%d ч %d мин", 1, 5) != "1 h 5 min" || hoursText(90) != "1.5 h" {
		t.Fatal("en", trf("%d ч %d мин", 1, 5), hoursText(90))
	}
	if trSrc("НЭК до 18:00, дальше прогноз") != "NEC until 18:00, then forecast" {
		t.Fatal(trSrc("НЭК до 18:00, дальше прогноз"))
	}
	setLang("ru")
	if hoursText(90) != "1,5 ч" {
		t.Fatal("ru")
	}
}
