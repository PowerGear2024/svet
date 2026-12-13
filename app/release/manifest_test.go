package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestManifestKeepsLegacyDLLFields(t *testing.T) {
	exe := []byte("exe-bytes")
	stat := []byte("stat-dll")
	alert := []byte("alert-dll")
	notes := map[string]string{"uk": "Тривоги", "ru": "Тревоги", "en": "Alerts"}
	sum := sha256.Sum256(stat)
	exeSum := sha256.Sum256(exe)
	alertSum := sha256.Sum256(alert)
	guardSum := sha256.Sum256([]byte("g"))
	p := Payload{
		Version: "2.11", Size: int64(len(exe)), SHA256: hex.EncodeToString(exeSum[:]),
		URL:    "https://github.com/PowerGear2024/svet/releases/download/v2.11/Svet.exe",
		DLLURL: "https://github.com/PowerGear2024/svet/releases/download/v2.11/svetstat.dll",
		DLLSHA: hex.EncodeToString(sum[:]), DLLSize: int64(len(stat)),
		Notes: notes,
		Modules: map[string]Module{
			"svetstat":  {Filename: "svetstat.dll", Version: "2.9", SHA256: hex.EncodeToString(sum[:]), URL: "https://github.com/PowerGear2024/svet/releases/download/v2.11/svetstat.dll", Notes: notes},
			"svetalert": {Filename: "svetalert.dll", Version: "1.0.0", SHA256: hex.EncodeToString(alertSum[:]), URL: "https://github.com/PowerGear2024/svet/releases/download/v2.11/svetalert.dll", Notes: notes},
			"svetguard": {Filename: "svetguard.dll", Version: "1.0.0", SHA256: hex.EncodeToString(guardSum[:]), URL: "https://github.com/PowerGear2024/svet/releases/download/v2.11/svetguard.dll"},
		},
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		t.Fatal("json")
	}
	for _, k := range []string{"version", "url", "size", "sha256", "dll_url", "dll_sha256", "dll_size", "notes", "modules"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("нет поля %s", k)
		}
	}
	mods := m["modules"].(map[string]any)
	for _, id := range []string{"svetstat", "svetalert", "svetguard"} {
		mod := mods[id].(map[string]any)
		for _, k := range []string{"filename", "version", "sha256", "url"} {
			if mod[k] == "" || mod[k] == nil {
				t.Fatalf("%s без %s", id, k)
			}
		}
	}
	if mods["svetstat"].(map[string]any)["sha256"] != p.DLLSHA {
		t.Fatal("dll_sha256 и modules.svetstat разошлись")
	}
}

func TestRCVersion(t *testing.T) {
	if rcVersion("svetalert.dll", ".") == "" {
		t.Fatal("empty")
	}
	if got := rcVersion("nope.dll", "."); got != "1.0.0" {
		t.Fatal(got)
	}
}
