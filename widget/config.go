package main

// Настройки лёгкого виджета: город, очередь, вариант виджета (1..5),
// вариант шкалы (1..5), автозагрузка и позиция окна. JSON рядом с настройками
// Свет (%APPDATA%\SvetUzhgorod\widget.json) — отдельный файл, Свет не трогаем.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

type wconfig struct {
	City      string `json:"city"`
	Queue     string `json:"queue"`
	Layout    int    `json:"layout"`  // 1..5 — вид виджета
	Scale     int    `json:"size,omitempty"` // 1..5 — размер виджета (1 мелкий … 3 обычный … 5 огромный)
	Theme     int    `json:"theme"`   // 1..5 — цвет
	Opacity   int    `json:"opacity"` // 40..100 — непрозрачность, %
	NotifyMin int    `json:"notify"`  // 0=выкл; за сколько минут предупреждать об отключении
	Autostart bool   `json:"autostart"`
	X         int    `json:"x"` // <0 — позиция по умолчанию
	Y         int    `json:"y"`
	Mute      bool   `json:"mute"`                     // без звука тревоги
	CalmBg    bool   `json:"calm_bg,omitempty"`        // спокойный фон: огоньки замирают, ниже нагрузка на CPU
	Accent    uint32 `json:"accent,omitempty"`         // кастомный цвет (0 = пресет Theme)
	Font      string `json:"font,omitempty"`           // шрифт интерфейса (пусто = Segoe UI)
	SeenVer   string `json:"seen_version,omitempty"`   // о какой версии уже рассказали
	SeenNote  string `json:"seen_note,omitempty"`      // текст «что нового» из релиз-заметок
	Copies    string `json:"copies_checked,omitempty"` // exe, для которого поиск копий уже был
}

var cfg = wconfig{City: "uzh", Queue: "5.2", Layout: 1, Scale: 3, Theme: 1, Opacity: 100, NotifyMin: 15, X: -1, Y: -1, SeenVer: wgtVer}

func cfgPath() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = os.Getenv("APPDATA")
	}
	return filepath.Join(base, "SvetUzhgorod", "widget.json")
}

func loadConfig() {
	data, err := os.ReadFile(cfgPath())
	if err != nil {
		return
	}
	var c wconfig
	if json.Unmarshal(data, &c) != nil {
		return
	}
	if c.City != "" {
		cfg.City = cityID(c.City) // удалённый/неизвестный город (Львов/Ровно/Черновцы) → дефолт (uzh)
	}
	// Очередь переносим, только если город остался прежним; при миграции на дефолт
	// очередь старого города бессмысленна — оставляем дефолтную.
	if c.Queue != "" && cfg.City == c.City {
		cfg.Queue = c.Queue
	}
	if c.Layout >= 1 && c.Layout <= 6 {
		cfg.Layout = c.Layout
	}
	if c.Scale >= 1 && c.Scale <= 5 {
		cfg.Scale = c.Scale
	}
	if c.Theme >= 1 && c.Theme <= len(palettes) {
		cfg.Theme = c.Theme
	}
	if c.Opacity >= 40 && c.Opacity <= 100 {
		cfg.Opacity = c.Opacity
	}
	if c.NotifyMin >= 0 && c.NotifyMin <= 180 {
		cfg.NotifyMin = c.NotifyMin
	}
	cfg.Autostart = c.Autostart
	cfg.X, cfg.Y = c.X, c.Y
	cfg.Copies, cfg.Mute = c.Copies, c.Mute
	cfg.CalmBg, calmBg = c.CalmBg, c.CalmBg
	cfg.Accent = c.Accent
	if fontFaceValid(c.Font) {
		cfg.Font = c.Font
	}
	newsPending = c.SeenVer != wgtVer // настройки уже были, а версия новая — это обновление
	cfg.SeenVer = wgtVer
	cfg.SeenNote = c.SeenNote
	setWhatsNew(c.SeenNote) // «что нового» из релиз-заметок прошлого обновления
}

var saveMu sync.Mutex

// hasPos — позицию уже выбирали. Отрицательные координаты законны: монитор слева.
func (c wconfig) hasPos() bool { return c.X != -1 || c.Y != -1 }

func saveConfig() {
	saveMu.Lock()
	defer saveMu.Unlock()
	p := cfgPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	c := cfgCopy()
	if data, err := json.MarshalIndent(c, "", "  "); err == nil {
		// через временный файл: сбой посреди записи не должен стереть настройки
		tmp := p + ".tmp"
		if os.WriteFile(tmp, data, 0o644) != nil {
			os.Remove(tmp) // частичный .tmp не копим при сбое записи
			return
		}
		if os.Rename(tmp, p) != nil {
			os.Remove(tmp)
		}
	}
}
