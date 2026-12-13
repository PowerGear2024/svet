package main

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPayloadModulesBackwardCompatible(t *testing.T) {
	old := []byte(`{
		"version":"2.9","url":"https://github.com/PowerGear2024/svet/releases/download/v2.9/Svet.exe",
		"size":10,"sha256":"` + strings.Repeat("ab", 32) + `",
		"dll_url":"https://github.com/PowerGear2024/svet/releases/download/v2.9/svetstat.dll",
		"dll_sha256":"` + strings.Repeat("cd", 32) + `","dll_size":4
	}`)
	var p updPayload
	if err := json.Unmarshal(old, &p); err != nil {
		t.Fatal(err)
	}
	if p.Version != "2.9" || p.DLLSHA == "" {
		t.Fatalf("старые поля потерялись: %+v", p)
	}
	m, ok := p.mod("svetstat")
	if !ok || m.Filename != "svetstat.dll" || m.SHA256 != p.DLLSHA {
		t.Fatalf("svetstat из dll_*: %+v %v", m, ok)
	}
	if _, ok := p.mod("svetalert"); ok {
		t.Fatal("без modules тревог быть не должно")
	}

	sha := strings.Repeat("ef", 32)
	neu := []byte(`{
		"version":"2.11","url":"https://github.com/PowerGear2024/svet/releases/download/v2.11/Svet.exe",
		"size":10,"sha256":"` + strings.Repeat("ab", 32) + `",
		"dll_url":"https://github.com/PowerGear2024/svet/releases/download/v2.11/svetstat.dll",
		"dll_sha256":"` + sha + `",
		"modules":{
			"svetstat":{"filename":"svetstat.dll","version":"2.9","sha256":"` + sha + `","url":"https://github.com/PowerGear2024/svet/releases/download/v2.11/svetstat.dll"},
			"svetalert":{"filename":"svetalert.dll","version":"1.0.0","sha256":"` + strings.Repeat("11", 32) + `","url":"https://github.com/PowerGear2024/svet/releases/download/v2.11/svetalert.dll","notes":{"uk":"Тривоги"}},
			"svetguard":{"filename":"svetguard.dll","version":"1.0.1","sha256":"` + strings.Repeat("22", 32) + `","url":"https://github.com/PowerGear2024/svet/releases/download/v2.11/svetguard.dll"}
		}
	}`)
	if err := json.Unmarshal(neu, &p); err != nil {
		t.Fatal(err)
	}
	if p.Version != "2.11" || p.DLLURL == "" || len(p.Modules) != 3 {
		t.Fatalf("новый манифест: %+v", p)
	}
	a, ok := p.mod("svetalert")
	if !ok || a.Version != "1.0.0" || a.Notes["uk"] != "Тривоги" {
		t.Fatalf("alert: %+v", a)
	}
}

func TestModulePlan(t *testing.T) {
	old, neu := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	dl, upd := modulePlan(neu, "1.0.1", old, "1.0.0", true)
	if !dl || !upd {
		t.Fatalf("другой хеш: download=%v update=%v", dl, upd)
	}
	dl, upd = modulePlan(old, "1.0.1", old, "1.0.0", true)
	if dl || !upd {
		t.Fatalf("только версия: download=%v update=%v", dl, upd)
	}
	dl, upd = modulePlan(old, "1.0.0", "", "", false)
	if !dl || upd {
		t.Fatalf("установка: download=%v update=%v", dl, upd)
	}
	dl, upd = modulePlan(strings.ToUpper(old), "1.0.0", old, "1.0.0", true)
	if dl || upd {
		t.Fatal("тот же хеш")
	}
	if moduleURLAllowed("https://evil.example/svetalert.dll", "svetalert.dll") {
		t.Fatal("чужой адрес")
	}
	if !moduleURLAllowed("https://github.com/PowerGear2024/svet/releases/download/v2.11/svetalert.dll", "svetalert.dll") {
		t.Fatal("адрес релиза")
	}
}

func TestFormatUpdateNotice(t *testing.T) {
	defer setLang("ru")
	setLang("uk")
	title, body, badge := formatUpdateNotice("Модуль тревог обновлён", "1.0.0", "1.0.1", nil)
	if title != "Модуль тривог оновлено" {
		t.Fatal(title)
	}
	if body == "" || !strings.Contains(body, "Виправлення") {
		t.Fatal("пустые заметки", body)
	}
	if badge != "1.0.0 → 1.0.1" {
		t.Fatal(badge)
	}
	setLang("en")
	title, body, badge = formatUpdateNotice("Модуль сторожа обновлён", "", "1.0.0", map[string]string{"en": "LAN devices."})
	if title != "Guard module updated" || body != "LAN devices." || badge != "— → 1.0.0" {
		t.Fatalf("%q %q %q", title, body, badge)
	}
}

func TestTabBarNoOverlap(t *testing.T) {
	labels := map[string][]float64{
		"ru": {62, 52, 54, 64, 58},
		"uk": {74, 54, 62, 68, 60},
		"en": {48, 78, 42, 52, 50},
	}
	for lang, base := range labels {
		for _, sc := range []float64{1, 1.25, 1.5} {
			w := make([]float64, len(base))
			for i, b := range base {
				w[i] = dpiWidth(b, sc)
			}
			left, right := 28.0, 440.0-16
			xs, ws, togX, on, _ := tabRow(w, left, right, 116, 8, 16)
			if len(xs) != len(w) {
				t.Fatalf("%s scale %v", lang, sc)
			}
			for i := range xs {
				if xs[i] < left-0.01 {
					t.Fatalf("%s %v tab %d left %v", lang, sc, i, xs[i])
				}
				if i+1 < len(xs) && xs[i]+ws[i] > xs[i+1]+0.01 {
					t.Fatalf("%s %v overlap %d", lang, sc, i)
				}
			}
			end := xs[len(xs)-1] + ws[len(ws)-1]
			limit := right
			if on {
				if end+8 > togX+0.2 || togX+116 > right+0.2 {
					t.Fatalf("%s %v toggle overlap end=%v tog=%v", lang, sc, end, togX)
				}
			} else if end > limit+0.2 {
				t.Fatalf("%s %v overflow %v > %v", lang, sc, end, limit)
			}
		}
	}
	// три вкладки и переключатель в узком окне не наезжают
	xs, ws, togX, on, _ := tabRow([]float64{52, 46, 48}, 28, 312-16, 116, 8, 16)
	if !on {
		t.Fatal("короткие подписи должны оставить переключатель")
	}
	if xs[2]+ws[2]+8 > togX+0.2 {
		t.Fatalf("наезд на переключатель: %v %v", xs[2]+ws[2], togX)
	}
	xs, ws, _, on, scale := tabRow([]float64{90, 90, 90, 90, 90}, 28, 312-16, 116, 8, 16)
	if on {
		t.Fatal("пять широких вкладок не должны держать переключатель")
	}
	end := xs[4] + ws[4]
	if end > 312-16+0.2 || scale <= 0 {
		t.Fatalf("не влезли: end=%v scale=%v", end, scale)
	}
	if math.Abs((xs[1]+ws[1])-xs[1]) < 1 {
		t.Fatal("нулевая ширина")
	}
}

func TestInstallStagedHashAfterSuccessAndRetry(t *testing.T) {
	oldDir, oldInstall := cfgDir, stageInstall
	oldQ, oldNotes := stageQ, noteQ
	defer func() {
		cfgDir, stageInstall = oldDir, oldInstall
		stageMu.Lock()
		stageQ = oldQ
		stageMu.Unlock()
		noteMu.Lock()
		noteQ = oldNotes
		noteMu.Unlock()
	}()
	cfgDir = t.TempDir()
	stageQ, noteQ = nil, nil
	sha := strings.Repeat("ab", 32)
	calls := 0
	stageInstall = func(id string, body []byte) (bool, bool) {
		if id != "svetalert" || string(body) != "dll" {
			t.Fatalf("install %s %q", id, body)
		}
		calls++
		return true, calls >= 2
	}
	it := stagedMod{
		id: "svetalert", body: []byte("dll"), notify: true, from: "1.0.0",
		meta: updModule{Filename: "svetalert.dll", Version: "1.1.0", SHA256: sha, Notes: map[string]string{"uk": "Журнал тривог"}},
	}
	if installStaged(it) {
		t.Fatal("первая установка не должна пройти")
	}
	if _, err := os.Stat(dllOKPath()); !os.IsNotExist(err) {
		m := dllReadOK()
		if m["svetalert.dll"] != "" {
			t.Fatal("хеш записан до успеха", m)
		}
	}
	setLang("uk")
	defer setLang("ru")
	if !installStaged(it) {
		t.Fatal("вторая установка")
	}
	if dllReadOK()["svetalert.dll"] != sha {
		t.Fatal(dllReadOK())
	}
	noteMu.Lock()
	got := append([][3]string(nil), noteQ...)
	noteQ = nil
	noteMu.Unlock()
	if len(got) != 1 || got[0][0] != "Модуль тривог оновлено" || got[0][1] != "Журнал тривог" || got[0][2] != "1.0.0 → 1.1.0" {
		t.Fatalf("плашка %+v", got)
	}

	calls = 0
	stageInstall = func(id string, _ []byte) (bool, bool) {
		calls++
		return id == "svetguard", false
	}
	stageMu.Lock()
	stageQ = nil
	stageMu.Unlock()
	stageModule(stagedMod{id: "svetguard", body: []byte("x"), meta: updModule{Filename: "svetguard.dll", Version: "1.2.0", SHA256: strings.Repeat("cd", 32)}})
	now := time.Now()
	applyStaged(now, true)
	if calls != 1 {
		t.Fatal("попыток", calls)
	}
	stageMu.Lock()
	if len(stageQ) != 1 || stageQ[0].after.Sub(now) < time.Second || stageQ[0].after.Sub(now) >= 6*time.Hour {
		t.Fatalf("backoff %+v", stageQ)
	}
	stageMu.Unlock()
	applyStaged(now, true)
	if calls != 1 {
		t.Fatal("повтор раньше паузы", calls)
	}
	stageMu.Lock()
	stageQ[0].after = now.Add(-time.Second)
	stageMu.Unlock()
	stageInstall = func(string, []byte) (bool, bool) { calls++; return true, true }
	applyStaged(now, true)
	if calls != 2 {
		t.Fatal("после паузы", calls)
	}
	stageMu.Lock()
	left := len(stageQ)
	stageMu.Unlock()
	if left != 0 {
		t.Fatal("очередь не пуста", left)
	}
	if stagedRetry >= 6*time.Hour {
		t.Fatal(stagedRetry)
	}
}

func TestSnapshotParsing(t *testing.T) {
	raw := []byte(`{"ok":true,"stale":false,"source":"ubilling","region":"kharkiv","oblast":"Харківська область","active":true,"elapsed_sec":125,"error":"","version":"1.0.0","api":1,"today":{"count":2,"total_sec":900,"items":[{"start":"08:12","end":"09:01","sec":2940},{"start":"12:22","end":"","sec":125}]}}`)
	s, err := parseAlertSnap(raw)
	if err != nil || !s.Active || s.Region != "kharkiv" || s.Today.Count != 2 || len(s.Today.Items) != 2 || s.Today.Items[1].End != "" {
		t.Fatalf("%+v %v", s, err)
	}
	graw := []byte(`{"ok":true,"version":"1.0.0","api":1,"cam":true,"mic":false,"error":"","access":[{"app":"Zoom","kind":"mic","start":"10:01","end":"10:20","sec":1140}],"devices":[{"ip":"192.168.1.9","mac":"3C:22:FB:00:00:09","vendor":"Apple","status":"new"}]}`)
	g, err := parseGuardSnap(graw)
	if err != nil || !g.Cam || g.Mic || len(g.Devices) != 1 || g.Devices[0].Status != "new" || g.Devices[0].Vendor != "Apple" {
		t.Fatalf("%+v %v", g, err)
	}
}
