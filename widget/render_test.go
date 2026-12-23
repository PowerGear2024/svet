package main

import (
	"fmt"
	"testing"
)

func TestAllThemesRender(t *testing.T) {
	gdipStart()
	setupDPI()
	cfg.City, cfg.Queue, cfg.Layout, cfg.Scale, cfg.Opacity = "uzh", "4.2", 2, 2, 100
	sched = &Sched{City: "uzh", Today: &Day{Date: "2026-12-20", Q: map[string][]Interval{
		"4.2": {{A: 8 * 60, B: 11 * 60}, {A: 16 * 60, B: 19 * 60}},
	}}}
	defer func() { cfg.Theme, cfg.PanelStyle = 1, 0; applyTheme() }()
	for theme := 1; theme <= len(palettes); theme++ {
		cfg.Theme = theme
		applyTheme()
		for scaleN := 1; scaleN <= 5; scaleN++ {
			cfg.Scale = scaleN
			for layout := 1; layout <= 6; layout++ {
				cfg.Layout = layout
				styles := []int{0}
				if layout == 6 {
					styles = []int{0, 1, 2, 3, 4, 5}
				}
				for _, st := range styles {
					cfg.PanelStyle = st
					w, h := layoutSize(layout)
					if err := renderPNG(S(w), S(h), "snap/theme_probe.png"); err != nil {
						t.Fatal(theme, scaleN, layout, st, err)
					}
				}
			}
		}
	}
}

func TestParseAlertFeed(t *testing.T) {
	body := []byte(`{"states":{
		"Закарпатська область":{"alertnow":true,"changed":"x"},
		"Харківська область":{"alertnow":false,"changed":"y"},
		"м. Київ":"active",
		"Сумська область":{"alertnow":true},
		"Черкаська область":"no_alert"
	}}`)
	on := parseAlertFeed(body)
	if !on["uzh"] || !on["kyiv"] || !on["sumy"] {
		t.Fatalf("active = %#v kyiv=%q", on, oblastCityID("м. Київ"))
	}
	if on["kharkiv"] || on["cherkasy"] {
		t.Fatalf("quiet marked active: %#v", on)
	}
	for _, name := range []string{
		"Дніпропетровська область", "Харківська область", "м. Київ", "Київська область",
		"Хмельницька область", "Запорізька область", "Миколаївська область", "Севастополь",
	} {
		if oblastCityID(name) == "" {
			t.Fatalf("no region for %s (%s)", name, foldCity(name))
		}
	}
}

func TestBoltCursorPreview(t *testing.T) {
	for theme := 1; theme <= len(palettes); theme++ {
		path := fmt.Sprintf("snap/cursor_theme%d.png", theme)
		if err := writeBoltPreview(path, paletteOf(theme).on); err != nil {
			t.Fatal(theme, err)
		}
	}
	cur := makeBoltCursor(0, paletteOf(5).on)
	if cur == 0 {
		t.Fatal("CreateIconIndirect failed")
	}
	call(pDestroyCursor, cur)
}
