package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionedDLLNameAndCleanup(t *testing.T) {
	sha := strings.Repeat("ab", 32)
	if versionedDLLName("svetalert", sha) != "svetalert-abababab.dll" {
		t.Fatal(versionedDLLName("svetalert", sha))
	}
	if versionedDLLName("other", sha) != "" || versionedDLLName("svetguard", "zz") != "" {
		t.Fatal("плохое имя")
	}
	if !versionedDLLNameOK("svetstat-0123abcd.dll") || versionedDLLNameOK("svetstat.dll") || versionedDLLNameOK(`..\svetstat-0123abcd.dll`) {
		t.Fatal("шаблон")
	}

	old := cfgDir
	oldAlert := alertPath
	defer func() {
		cfgDir = old
		alertPath = oldAlert
		dllActMu.Lock()
		dllAct, dllActDir = nil, ""
		dllActMu.Unlock()
	}()
	cfgDir = t.TempDir()
	dllActMu.Lock()
	dllAct, dllActDir = nil, ""
	dllActMu.Unlock()

	keep := []byte("new-module")
	path, sum, err := writeVersionedDLL("svetalert", keep)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "svetalert-"+sum[:8]+".dll" {
		t.Fatal(path)
	}
	setActiveDLL("svetalert", filepath.Base(path))
	stale := filepath.Join(cfgDir, "svetalert-deadbeef.dll")
	canon := filepath.Join(cfgDir, "svetalert.dll")
	if err := os.WriteFile(stale, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(canon, []byte("canon"), 0644); err != nil {
		t.Fatal(err)
	}
	alertPath = path
	again, _, err := writeVersionedDLL("svetalert", keep)
	if err != nil || again != path {
		t.Fatal("тот же хеш не должен переписывать загруженный файл", err)
	}
	cleanupVersionedDLLs()
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("старая версия осталась", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("активная удалена", err)
	}
	if _, err := os.Stat(canon); err != nil {
		t.Fatal("каноническое имя трогать нельзя", err)
	}
}

func TestGuardWatchJSON(t *testing.T) {
	raw := []byte(`{"ok":true,"version":"1.3.0","api":1,"cam":false,"mic":false,"error":"","access":[],"devices":[],"power":{"ac":"battery","percent":40,"life_sec":90,"charging":false,"saver":true,"present":true},"power_log":[{"ts":10,"kind":"battery"}],"net":[{"proto":"tcp","local_addr":"10.0.0.2","local_port":50000,"remote_addr":"1.2.3.4","remote_port":443,"state":"ESTABLISHED","pid":4,"process":"svchost.exe"}],"startup":[{"source":"hkcu_run","name":"Foo","command":"C:\\Foo.exe","is_new":true}],"startup_new":1}`)
	s, err := parseGuardSnap(raw)
	if err != nil || s.Power == nil || !s.Power.Present || s.Power.Percent != 40 || s.Power.AC != "battery" {
		t.Fatalf("%+v %v", s.Power, err)
	}
	if len(s.PowerLog) != 1 || s.PowerLog[0].Kind != "battery" || s.StartupNew != 1 || !s.Startup[0].IsNew {
		t.Fatalf("%+v", s)
	}
	if len(s.Net) != 1 || s.Net[0].RemotePort != 443 || s.Net[0].Process != "svchost.exe" {
		t.Fatalf("%+v", s.Net)
	}
	old, err := parseGuardSnap([]byte(`{"ok":true,"version":"1.2.0","cam":false,"mic":false,"devices":[]}`))
	if err != nil || old.Power != nil || old.StartupNew != 0 {
		t.Fatal(err, old.Power)
	}
}
