package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Горячая замена DLL не перезаписывает уже загруженный файл и не вызывает
// FreeLibrary: новая сборка ложится рядом как svetalert-<sha8>.dll, старый
// модуль остаётся в адресном пространстве до выхода процесса.

var versionedDLLRe = regexp.MustCompile(`^(?i)svet(stat|alert|guard|protect)-[0-9a-f]{8}\.dll$`)

type parkedMod struct {
	mod  uintptr
	lock winHandle
}

var parkedDLL []parkedMod

func parkDLL(mod uintptr, lock winHandle) {
	if mod == 0 && lock == 0 {
		return
	}
	parkedDLL = append(parkedDLL, parkedMod{mod: mod, lock: lock})
}

func versionedDLLName(id, sha string) string {
	sha = strings.ToLower(strings.TrimSpace(sha))
	if len(sha) < 8 || (id != "svetstat" && id != "svetalert" && id != "svetguard" && id != "svetprotect") {
		return ""
	}
	for _, c := range sha[:8] {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return ""
		}
	}
	return id + "-" + sha[:8] + ".dll"
}

func versionedDLLNameOK(name string) bool {
	return versionedDLLRe.MatchString(name) && !strings.ContainsAny(name, `/\`)
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func moduleLoadedPath(id string) string {
	switch id {
	case "svetalert":
		return alertPath
	case "svetguard":
		return guardPath
	case "svetstat":
		return usagePath
	case "svetprotect":
		return protectPath
	}
	return ""
}

// writeVersionedDLL кладёт тело в новый файл с коротким хешем в имени.
// Уже загруженный путь не перезаписывается. Тот же хеш на диске — успех без записи.
func writeVersionedDLL(id string, body []byte) (string, string, error) {
	sum := sha256.Sum256(body)
	sha := hex.EncodeToString(sum[:])
	name := versionedDLLName(id, sha)
	if name == "" || cfgDir == "" {
		return "", "", fmt.Errorf("модуль")
	}
	path := filepath.Join(cfgDir, name)
	if strings.EqualFold(fileSHA(path), sha) {
		return path, sha, nil
	}
	if loaded := moduleLoadedPath(id); samePath(loaded, path) {
		return "", "", fmt.Errorf("файл модуля уже загружен")
	}
	if err := swapFile(path, body); err != nil {
		return "", "", err
	}
	return path, sha, nil
}

var (
	dllActMu  sync.Mutex
	dllAct    map[string]string
	dllActDir string
)

func ensureDLLAct() {
	if dllAct != nil && dllActDir == cfgDir {
		return
	}
	dllAct = map[string]string{}
	dllActDir = cfgDir
	if cfgDir == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(cfgDir, "dllactive.json"))
	if err != nil {
		return
	}
	_ = json.Unmarshal(b, &dllAct)
	if dllAct == nil {
		dllAct = map[string]string{}
	}
}

func activeDLLName(id string) string {
	dllActMu.Lock()
	defer dllActMu.Unlock()
	ensureDLLAct()
	name := dllAct[id]
	if !versionedDLLNameOK(name) || !strings.HasPrefix(strings.ToLower(name), strings.ToLower(id)+"-") {
		return ""
	}
	return name
}

func setActiveDLL(id, name string) {
	if cfgDir == "" || !versionedDLLNameOK(name) || !strings.HasPrefix(strings.ToLower(name), strings.ToLower(id)+"-") {
		return
	}
	dllActMu.Lock()
	defer dllActMu.Unlock()
	ensureDLLAct()
	dllAct[id] = name
	b, err := json.MarshalIndent(dllAct, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(cfgDir, "dllactive.json"), b, 0644)
}

func resolveDLLPath(id, filename string) string {
	if n := activeDLLName(id); n != "" {
		p := filepath.Join(cfgDir, n)
		if fileSHA(p) != "" {
			return p
		}
	}
	return filepath.Join(cfgDir, filename)
}

// cleanupVersionedDLLs удаляет старые svet{stat,alert,guard}-*.dll, которые
// больше не записаны как активные и не загружены. Канонические имена не трогает.
func cleanupVersionedDLLs() {
	if cfgDir == "" {
		return
	}
	keep := map[string]bool{}
	for _, id := range []string{"svetstat", "svetalert", "svetguard", "svetprotect"} {
		if n := activeDLLName(id); n != "" {
			keep[strings.ToLower(n)] = true
		}
		if p := moduleLoadedPath(id); p != "" {
			keep[strings.ToLower(filepath.Base(p))] = true
		}
	}
	ents, err := os.ReadDir(cfgDir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !versionedDLLNameOK(name) || keep[strings.ToLower(name)] {
			continue
		}
		_ = os.Remove(filepath.Join(cfgDir, name))
	}
}
