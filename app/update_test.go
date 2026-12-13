package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestVerNewer(t *testing.T) {
	cases := []struct {
		a, b  string
		newer bool
	}{
		{"2.9", "2.8", true},
		{"2.8", "2.9", false},
		{"2.9", "2.9", false},
		{"2.10", "2.9", true},
		{"2.9.1", "2.9", true},
		{"2.9", "2.9.1", false},
		{"v2.9", "2.8", false}, // нечисловой кусок — не новее
	}
	for _, c := range cases {
		if got := verNewer(c.a, c.b); got != c.newer {
			t.Errorf("verNewer(%q, %q)=%v, ждали %v", c.a, c.b, got, c.newer)
		}
	}
}

func TestDLLNeedsUpdate(t *testing.T) {
	old := strings.Repeat("ab", 32)
	neu := strings.Repeat("cd", 32)
	if !dllNeedsUpdate(neu, old) {
		t.Fatal("другой хеш должен обновляться")
	}
	if dllNeedsUpdate(strings.ToUpper(old), old) {
		t.Fatal("регистр хеша не должен считаться другой библиотекой")
	}
	if dllNeedsUpdate(old, old) || dllNeedsUpdate("", old) || dllNeedsUpdate(neu, "") || dllNeedsUpdate("abc", old) {
		t.Fatal("пустой или короткий хеш — не обновление")
	}
}

func TestVersions(t *testing.T) {
	if appVer != "2.10" {
		t.Fatal("app", appVer)
	}
	b, err := os.ReadFile("svetstat/svetstat.rc")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"FILEVERSION 2,9,0,0",
		"PRODUCTVERSION 2,9,0,0",
		`VALUE "FileVersion", "2.9"`,
		`VALUE "ProductVersion", "2.9"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("в svetstat.rc нет %s", want)
		}
	}
	g, err := os.ReadFile("tools/genres/version.go")
	if err != nil {
		t.Fatal(err)
	}
	gs := string(g)
	if !strings.Contains(gs, `verText            = "2.10"`) && !strings.Contains(gs, `verText = "2.10"`) {
		t.Fatal("genres version.go не 2.10")
	}
	dll, err := os.ReadFile("dist/svetstat.dll")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(dll)
	if hex.EncodeToString(sum[:]) != dllSHA {
		t.Fatalf("dllhash.go не совпал с dist/svetstat.dll")
	}
	if peFileVersion(dll) != "2.9" {
		t.Fatalf("FileVersion dist/svetstat.dll = %q", peFileVersion(dll))
	}
}

func TestPEFileVersionSynthetic(t *testing.T) {
	if got := peFileVersion(versionString("FileVersion", "2.10.0.0")); got != "2.10" {
		t.Fatal(got)
	}
	if got := peFileVersion(versionString("FileVersion", "2.9")); got != "2.9" {
		t.Fatal(got)
	}
	if peFileVersion(nil) != "" || peFileVersion([]byte("nope")) != "" {
		t.Fatal("мусор не версия")
	}
}

// versionString — узел String из VS_VERSIONINFO, как его пишет компоновщик.
func versionString(key, value string) []byte {
	le := binary.LittleEndian
	u16 := func(s string) []byte {
		u := append(utf16.Encode([]rune(s)), 0)
		b := make([]byte, 2*len(u))
		for i, c := range u {
			le.PutUint16(b[2*i:], c)
		}
		return b
	}
	val := u16(value)
	var b []byte
	b = append(b, 0, 0)
	tmp := make([]byte, 2)
	le.PutUint16(tmp, uint16(len(utf16.Encode([]rune(value)))+1))
	b = append(b, tmp...)
	le.PutUint16(tmp, 1)
	b = append(b, tmp...)
	b = append(b, u16(key)...)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	b = append(b, val...)
	le.PutUint16(b[:2], uint16(len(b)))
	return b
}

func TestFormatNotes(t *testing.T) {
	raw := "2.9: новий вибір міста з пошуком, графіки energy-ua.info для 17 областей, 24г шкала й коло, сповіщення всередині віджета, оновлена svetstat.dll Було 2.7."
	lines := formatNotes(raw, "2.9")
	if len(lines) != 5 {
		t.Fatalf("%d: %q", len(lines), lines)
	}
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "2.9:") || strings.Contains(joined, "Було") || strings.Contains(joined, "Было") {
		t.Fatal(joined)
	}
	if lines[0] != "новий вибір міста з пошуком" || lines[4] != "оновлена svetstat.dll" {
		t.Fatal(lines)
	}
	if got := formatNotes("v2.10: one, two, three", "2.10"); len(got) != 3 || got[0] != "one" {
		t.Fatal(got)
	}
	if got := formatNotes("2.8: оставить префикс", "2.9"); len(got) != 1 || !strings.HasPrefix(got[0], "2.8:") {
		t.Fatal(got)
	}
	if got := formatNotes("a\nb\n\nc"); len(got) != 3 || got[2] != "c" {
		t.Fatal(got)
	}
	if got := formatNotes("• first\n- second"); len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Fatal(got)
	}
	if got := formatNotes("alpha; beta; gamma"); len(got) != 3 {
		t.Fatal(got)
	}
	if got := formatNotes("світло є, відключень немає"); len(got) != 1 {
		t.Fatal(got)
	}
	if got := formatNotes("Done. Was 2.7."); len(got) != 1 || got[0] != "Done." {
		t.Fatal(got)
	}
	if got := formatNotes("Готово. Было 2.7."); len(got) != 1 || strings.Contains(got[0], "Было") {
		t.Fatal(got)
	}
}

func TestUpdateNoticeCopy(t *testing.T) {
	defer setLang("ru")
	notes := map[string]string{
		"uk": "2.9: новий вибір міста з пошуком, графіки energy-ua.info для 17 областей, 24г шкала й коло, сповіщення всередині віджета, оновлена svetstat.dll Було 2.7.",
		"ru": "2.9: новый выбор города, графики energy-ua.info, шкала и круг, уведомления Было 2.7.",
		"en": "v2.9: city search, energy-ua.info charts, 24h bar and dial, in-widget alerts Was 2.7.",
	}
	setLang("uk")
	app := appUpdateNotice(updPending{From: "2.7", To: "2.9", Notes: notes, DLL: true, DLLFrom: "2.7", DLLTo: "2.9"})
	if app.Title != "Оновлено до 2.9" || app.Badges[0] != "Програма: 2.7 → 2.9" {
		t.Fatal(app.Title, app.Badges)
	}
	if app.Badges[1] != "Модуль статистики (svetstat.dll): 2.7 → 2.9" {
		t.Fatal(app.Badges[1])
	}
	if strings.Contains(strings.Join(app.Lines, "\n"), "Було") || strings.Contains(app.Lines[0], "2.9:") {
		t.Fatal(app.Lines)
	}
	if len(app.Lines) < 4 {
		t.Fatal(app.Lines)
	}
	dll := dllUpdateNotice("2.7", "2.9", "", nil, nil)
	if dll.Title != "Модуль статистики оновлено" || dll.Badges[0] != "svetstat.dll · 2.7 → 2.9" {
		t.Fatal(dll.Title, dll.Badges)
	}
	if len(dll.Lines) != 1 || dll.Lines[0] == "" {
		t.Fatal(dll.Lines)
	}
	only := dllUpdateNotice("", "2.9", "", notes, nil)
	if only.Badges[0] != "svetstat.dll · v2.9" || len(only.Lines) < 4 {
		t.Fatal(only.Badges, only.Lines)
	}
	hash := dllUpdateNotice("", "", "ABCDEF1234567890", nil, nil)
	if hash.Badges[0] != "svetstat.dll · sha abcdef12" || len(hash.Lines) == 0 {
		t.Fatal(hash)
	}

	setLang("ru")
	ru := dllUpdateNotice("2.7", "2.9", "", nil, nil)
	if ru.Title != "Модуль статистики обновлён" {
		t.Fatal(ru.Title)
	}
	ruApp := appUpdateNotice(updPending{From: "2.7", To: "2.9", Notes: notes})
	if ruApp.Badges[0] != "Программа: 2.7 → 2.9" || strings.Contains(strings.Join(ruApp.Lines, " "), "Было") {
		t.Fatal(ruApp.Badges, ruApp.Lines)
	}

	setLang("en")
	en := dllUpdateNotice("", "2.9", "", nil, nil)
	if en.Title != "Stats module updated" || en.Badges[0] != "svetstat.dll · v2.9" {
		t.Fatal(en.Title, en.Badges)
	}
	enApp := appUpdateNotice(updPending{From: "2.7", To: "2.9", Notes: notes, DLL: true, DLLFrom: "2.8", DLLTo: "2.9"})
	if enApp.Title != "Updated to 2.9" || enApp.Badges[0] != "App: 2.7 → 2.9" {
		t.Fatal(enApp.Title, enApp.Badges)
	}
	if enApp.Badges[1] != "Stats module (svetstat.dll): 2.8 → 2.9" {
		t.Fatal(enApp.Badges[1])
	}
	if strings.Contains(strings.Join(enApp.Lines, " "), "Was 2.7") || strings.HasPrefix(enApp.Lines[0], "v2.9") {
		t.Fatal(enApp.Lines)
	}
}

func TestNoticeHeightFitsContent(t *testing.T) {
	defer setLang("uk")
	setLang("uk")
	dll := dllUpdateNotice("", "2.9", "", nil, nil)
	one := layoutNotice(popupW, dll.Badges, dll.Lines, "")
	if len(one.lineY) != 1 || one.buttonY < one.lineY[0]+one.lineH[0]+14 {
		t.Fatalf("padding %v lines %v", one.buttonY-(one.lineY[0]+one.lineH[0]), one.lineH)
	}
	if one.H != one.buttonY+noticeBtnH+noticeBtnBottom {
		t.Fatalf("пустота под кнопкой: H %v button %v", one.H, one.buttonY)
	}
	gap := one.buttonY - (one.lineY[0] + one.lineH[0])
	if gap < 14 || gap > 20 {
		t.Fatalf("зазор над кнопкой %v", gap)
	}
	notes := formatNotes("2.9: новий вибір міста з пошуком, графіки energy-ua.info для 17 областей, 24г шкала й коло, сповіщення всередині віджета, оновлена svetstat.dll Було 2.7.", "2.9")
	many := layoutNotice(popupW, []string{"Програма: 2.7 → 2.9", "Модуль статистики (svetstat.dll): оновлено"}, notes, "")
	if many.H <= one.H {
		t.Fatalf("п'ять рядків %v не вище одного %v", many.H, one.H)
	}
	last := len(many.lineY) - 1
	mg := many.buttonY - (many.lineY[last] + many.lineH[last])
	if mg < 14 || mg > 20 {
		t.Fatalf("зазор багаторядкової картки %v", mg)
	}
	bare := layoutNotice(popupW, nil, nil, "")
	if bare.H >= one.H {
		t.Fatalf("порожня картка %v не нижча за DLL %v", bare.H, one.H)
	}
	// висота вікна — та сама розкладка, тож морф їде до неї
	prevB, prevL, prevBody := alertBadges, alertLines, alertBody
	defer func() { alertBadges, alertLines, alertBody = prevB, prevL, prevBody }()
	alertBadges, alertLines, alertBody = dll.Badges, dll.Lines, ""
	if h := noticeHeight(); h > one.H+0.5 {
		t.Fatalf("noticeHeight %v роздуло layout %v", h, one.H)
	}
}
