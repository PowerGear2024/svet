package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSealRoundtripTamperAndLegacy(t *testing.T) {
	plain := []byte("{\n  \"city\": \"uzh\"\n}\n")
	sealed, err := sealBytes(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(sealed, []byte(sealMagic)) {
		t.Fatalf("нет заголовка: %q", sealed[:min(8, len(sealed))])
	}
	if bytes.Contains(sealed, []byte(`"city"`)) {
		t.Fatal("открытый JSON остался в файле")
	}
	got, err := openSeal(sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("roundtrip %v %q", err, got)
	}
	sealed[len(sealed)-1] ^= 0x5a
	if _, err := openSeal(sealed); err == nil {
		t.Fatal("подмена принята")
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, []byte("{\"lang\":\"uk\",\"warn\":true}"), 0644); err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if !readJSONFile(p, &cfg) || cfg.Lang != "uk" {
		t.Fatalf("legacy %+v", cfg)
	}
	raw, _ := os.ReadFile(p)
	if !bytes.HasPrefix(raw, []byte(sealMagic)) {
		t.Fatal("старый JSON не переписан")
	}
	raw[len(raw)-1] ^= 0xff
	if err := os.WriteFile(p, raw, 0644); err != nil {
		t.Fatal(err)
	}
	var again Config
	if readJSONFile(p, &again) {
		t.Fatal("испорченный конверт прочитан")
	}

	tsv := filepath.Join(dir, "usage", "2026-12-12.tsv")
	body := []byte("#\t1\t2\na\tchrome.exe\tChrome\t0\tb\t1\n")
	if err := os.MkdirAll(filepath.Dir(tsv), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tsv, body, 0644); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readUsageFile(tsv), body) {
		t.Fatal("tsv")
	}
	enc, _ := os.ReadFile(tsv)
	if !bytes.HasPrefix(enc, []byte(sealMagic)) {
		t.Fatal("tsv не зашифрован")
	}
	enc[10] ^= 0xaa
	os.WriteFile(tsv, enc, 0644)
	if readUsageFile(tsv) != nil {
		t.Fatal("битый tsv принят")
	}

	old := cfgDir
	cfgDir = dir
	defer func() { cfgDir = old }()
	if !loadJSON("config.json", &again) {
		// файл испорчен выше — это ожидаемо
	}
	saveJSON("history.json", map[string]int{"n": 3})
	b, _ := os.ReadFile(filepath.Join(dir, "history.json"))
	if !bytes.HasPrefix(b, []byte(sealMagic)) {
		t.Fatal("saveJSON пишет открытый текст")
	}
	var hist map[string]int
	if !loadJSON("history.json", &hist) || hist["n"] != 3 {
		t.Fatal(hist)
	}
	_ = json.Unmarshal(plain, &struct{}{})
	if strings.Contains(string(b), `"n"`) {
		t.Fatal("plaintext n")
	}
}

func TestFiveTabsKeepFullLabels(t *testing.T) {
	w := []float64{74, 54, 62, 68, 60} // uk: Сьогодні Завтра Тиждень Тривоги Сторож
	left, right := 28.0, 440.0-16
	xs, ws, _, on, sc := tabRow(w, left, right, 0, 6, 18)
	if on {
		t.Fatal("переключатель не должен стоять в ряду вкладок")
	}
	if sc < 0.999 {
		t.Fatalf("подписи сжаты: %v", sc)
	}
	for i := range xs {
		if ws[i]+0.2 < w[i] {
			t.Fatalf("вкладка %d уже текста: %v < %v", i, ws[i], w[i])
		}
		if i+1 < len(xs) && xs[i]+ws[i] > xs[i+1]+0.01 {
			t.Fatal("наезд")
		}
	}
	if !chartToggleInContent(0, true, "1.1") || chartToggleInContent(3, true, "1.1") || chartToggleInContent(0, false, "1.1") {
		t.Fatal("место переключателя")
	}
	x, tw := chartToggleBox(30, 380)
	if x < 30 || x+tw > 410.1 || tw != chartToggleW {
		t.Fatalf("toggle %v %v", x, tw)
	}
}
