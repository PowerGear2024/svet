package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// Дополнительные DLL (тревоги, сторож) качаются по подписанному latest.json
// и обновляются отдельно от Свет.exe. svetstat по-прежнему описан и полем dll_*,
// чтобы клиенты 2.9/2.10 понимали манифест.

type updModule struct {
	Filename string            `json:"filename"`
	Version  string            `json:"version"`
	SHA256   string            `json:"sha256"`
	URL      string            `json:"url"`
	Size     int64             `json:"size,omitempty"`
	Notes    map[string]string `json:"notes,omitempty"`
}

func (p updPayload) mod(id string) (updModule, bool) {
	if p.Modules != nil {
		if m, ok := p.Modules[id]; ok && len(m.SHA256) == 64 && m.Filename != "" {
			if m.URL == "" && id == "svetstat" {
				m.URL = p.DLLURL
			}
			if m.Size == 0 && id == "svetstat" {
				m.Size = p.DLLSize
			}
			return m, true
		}
	}
	if id == "svetstat" && len(p.DLLSHA) == 64 {
		return updModule{Filename: "svetstat.dll", SHA256: p.DLLSHA, URL: p.DLLURL, Size: p.DLLSize}, true
	}
	return updModule{}, false
}

// modulePlan — нужно ли скачивать файл и считать ли это обновлением уже стоящей DLL.
// Пустой файл — установка без плашки «обновлено». Другой хеш или более новая версия — обновление.
func modulePlan(manSHA, manVer, localSHA, localVer string, exists bool) (download, update bool) {
	if len(manSHA) != 64 {
		return false, false
	}
	if !exists || len(localSHA) != 64 {
		return true, false
	}
	if !strings.EqualFold(manSHA, localSHA) {
		return true, true
	}
	if manVer != "" && localVer != "" && verNewer(manVer, localVer) {
		return false, true
	}
	return false, false
}

func noteText(n map[string]string) string {
	if len(n) == 0 {
		return ""
	}
	s := strings.TrimSpace(n[curLang()])
	if s == "" {
		s = strings.TrimSpace(n["uk"])
	}
	if s == "" {
		s = strings.TrimSpace(n["ru"])
	}
	if s == "" {
		s = strings.TrimSpace(n["en"])
	}
	return s
}

// formatUpdateNotice — заголовок, текст и бейдж «было → стало». Текст не бывает пустым.
func formatUpdateNotice(title, from, to string, notes map[string]string) (string, string, string) {
	if strings.TrimSpace(from) == "" {
		from = "—"
	}
	if strings.TrimSpace(to) == "" {
		to = "—"
	}
	body := noteText(notes)
	if body == "" {
		body = tr("Исправления и улучшения.")
	}
	return tr(title), body, from + " → " + to
}

func moduleURLAllowed(url, name string) bool {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return false
	}
	prefix := "https://github.com/" + updRepo + "/releases/download/"
	return strings.HasPrefix(url, prefix) && strings.HasSuffix(url, "/"+name)
}

func cfgJoin(name string) string { return filepath.Join(cfgDir, name) }

func svetDataDir() string {
	d := os.Getenv("LOCALAPPDATA")
	if d == "" {
		d = cfgDir
	}
	p := filepath.Join(d, "Svet")
	if p != "" && p != string(filepath.Separator) {
		os.MkdirAll(p, 0755)
	}
	return p
}

func dllOKPath() string { return filepath.Join(cfgDir, "dllok.json") }

func dllReadOK() map[string]string {
	m := map[string]string{}
	if !readJSONFile(dllOKPath(), &m) {
		return map[string]string{}
	}
	return m
}

func dllApproveFile(name, hexSHA string) {
	if cfgDir == "" || name == "" || len(hexSHA) != 64 {
		return
	}
	m := dllReadOK()
	m[strings.ToLower(name)] = strings.ToLower(hexSHA)
	writeJSONFile(dllOKPath(), m)
	if strings.EqualFold(name, "svetstat.dll") {
		dllApprove(hexSHA)
	}
}

func dllTrustedFile(name string, sum []byte) bool {
	if strings.EqualFold(name, "svetstat.dll") && dllTrusted(sum) {
		return true
	}
	if h, ok := dllReadOK()[strings.ToLower(name)]; ok {
		if b, err := hex.DecodeString(strings.TrimSpace(h)); err == nil && bytes.Equal(sum, b) {
			return true
		}
	}
	return false
}

type modState struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

func modStatePath() string { return filepath.Join(cfgDir, "modules.json") }

func modStates() map[string]modState {
	m := map[string]modState{}
	if !readJSONFile(modStatePath(), &m) {
		return map[string]modState{}
	}
	return m
}

func modRemember(id, ver, sha string) {
	if cfgDir == "" || id == "" {
		return
	}
	m := modStates()
	m[id] = modState{Version: ver, SHA256: strings.ToLower(sha)}
	writeJSONFile(modStatePath(), m)
}

func modLocalVer(id string) string { return modStates()[id].Version }

func moduleEnabled(id string) bool {
	switch id {
	case "svetalert":
		return alertOn()
	case "svetguard":
		return guardOn()
	case "svetprotect":
		return protectOn()
	case "svetstat":
		return usageOn()
	}
	return false
}

func moduleRunning(id string) bool {
	switch id {
	case "svetalert":
		return alertOK
	case "svetguard":
		return guardOK
	case "svetprotect":
		return protectOK
	case "svetstat":
		return usageOK
	}
	return false
}

var modUI = struct {
	sync.Mutex
	busy map[string]bool
	err  map[string]string
	ver  map[string]string
	load map[string]bool
}{busy: map[string]bool{}, err: map[string]string{}, ver: map[string]string{}, load: map[string]bool{}}

func modSetBusy(id string, on bool) {
	modUI.Lock()
	modUI.busy[id] = on
	modUI.Unlock()
}

func modBusy(id string) bool {
	modUI.Lock()
	defer modUI.Unlock()
	return modUI.busy[id]
}

func modSetErr(id, msg string) {
	modUI.Lock()
	modUI.err[id] = msg
	modUI.Unlock()
}

func modErr(id string) string {
	modUI.Lock()
	defer modUI.Unlock()
	return modUI.err[id]
}

func modSetVer(id, ver string) {
	modUI.Lock()
	modUI.ver[id] = ver
	modUI.Unlock()
}

func modVer(id string) string {
	modUI.Lock()
	v := modUI.ver[id]
	modUI.Unlock()
	if v != "" {
		return v
	}
	return modLocalVer(id)
}

func modRequestLoad(id string) {
	modUI.Lock()
	modUI.load[id] = true
	modUI.Unlock()
}

func modTakeLoad(id string) bool {
	modUI.Lock()
	defer modUI.Unlock()
	on := modUI.load[id]
	modUI.load[id] = false
	return on
}

func moduleStatusLine(id string) string {
	if modBusy(id) {
		return tr("Загрузка модуля…")
	}
	if e := modErr(id); e != "" {
		return e
	}
	if v := modVer(id); v != "" {
		return trf("установлена %s", v)
	}
	return tr("скачается при включении")
}

type stagedMod struct {
	id     string
	body   []byte
	meta   updModule
	notify bool
	from   string
	after  time.Time // повтор после неудачной установки, раньше чем через 6 часов
}

// stagedRetry — пауза перед повтором, если замену DLL не удалось довести до конца.
var stagedRetry = 45 * time.Second

// stageInstall подменяет библиотеку. Тесты подменяют функцию, не трогая Windows.
var stageInstall = func(id string, body []byte) (handled, ok bool) {
	switch id {
	case "svetalert":
		return true, alertInstall(body)
	case "svetguard":
		return true, guardInstall(body)
	case "svetprotect":
		return true, protectInstall(body)
	default:
		return false, false
	}
}

var (
	stageMu sync.Mutex
	stageQ  []stagedMod
	noteMu  sync.Mutex
	noteQ   [][3]string
	manMu   sync.Mutex
	manPay  updPayload
	manAt   time.Time
	fetchMu sync.Mutex
)

func stageModule(s stagedMod) {
	stageMu.Lock()
	replaced := false
	for i := range stageQ {
		if stageQ[i].id == s.id {
			stageQ[i] = s
			replaced = true
		}
	}
	if !replaced {
		stageQ = append(stageQ, s)
	}
	stageMu.Unlock()
}

func takeStaged() []stagedMod {
	stageMu.Lock()
	defer stageMu.Unlock()
	out := stageQ
	stageQ = nil
	return out
}

func queueNotice(title, body, badge string) {
	noteMu.Lock()
	noteQ = append(noteQ, [3]string{title, body, badge})
	noteMu.Unlock()
}

func flushNotice() {
	if view == "alert" {
		return
	}
	noteMu.Lock()
	if len(noteQ) == 0 {
		noteMu.Unlock()
		return
	}
	n := noteQ[0]
	noteQ = noteQ[1:]
	noteMu.Unlock()
	showUpdateNotice(n[0], n[1], n[2])
}

func showUpdateNotice(title, body, badge string) {
	showAlert(cAccent, icSparkles, title, body, 45*time.Second)
	alertBadge = badge
	alertActs = nil
	if popL != nil && popL.vis {
		popL.relayout()
	}
}

func updVerified() (updPayload, error) {
	manMu.Lock()
	if !manAt.IsZero() && time.Since(manAt) < 10*time.Minute && manPay.Version != "" {
		p := manPay
		manMu.Unlock()
		return p, nil
	}
	manMu.Unlock()
	src, ok := updSource()
	if !ok {
		return updPayload{}, fmt.Errorf("updates")
	}
	raw, err := updFetch(src)
	if err != nil {
		return updPayload{}, err
	}
	p, err := updVerify(raw)
	if err != nil {
		return updPayload{}, err
	}
	manMu.Lock()
	manPay, manAt = p, time.Now()
	manMu.Unlock()
	return p, nil
}

func fetchSignedModule(m updModule) ([]byte, error) {
	url := m.URL
	if d := os.Getenv("SVET_UPDATE_DIR"); d != "" {
		url = filepath.Join(d, m.Filename)
	} else if !moduleURLAllowed(url, m.Filename) {
		return nil, fmt.Errorf("чужая ссылка на библиотеку")
	}
	fetchMu.Lock()
	defer fetchMu.Unlock()
	body, err := updFetch(url)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), m.SHA256) || (m.Size > 0 && int64(len(body)) != m.Size) {
		return nil, fmt.Errorf("файл библиотеки повреждён или подменён")
	}
	return body, nil
}

func swapFile(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, body, 0644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func moduleFileTrusted(id string) bool {
	name := id + ".dll"
	return dllTrustedFile(name, fileSum(resolveDLLPath(id, name)))
}

func fileSum(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	s := sha256.Sum256(b)
	return s[:]
}

// moduleKick — включили модуль или он уже включён при старте: докачать, если файла нет.
func moduleKick(id string) {
	go func() {
		modSetBusy(id, true)
		defer modSetBusy(id, false)
		p, err := updVerified()
		if err != nil {
			if moduleFileTrusted(id) {
				modRequestLoad(id)
				return
			}
			modSetErr(id, tr("нет связи с GitHub"))
			return
		}
		m, ok := p.mod(id)
		if !ok {
			if moduleFileTrusted(id) {
				modRequestLoad(id)
				return
			}
			modSetErr(id, tr("модуль ещё не выложен"))
			return
		}
		path := resolveDLLPath(id, m.Filename)
		if !strings.EqualFold(fileSHA(path), m.SHA256) {
			body, ferr := fetchSignedModule(m)
			if ferr != nil {
				modSetErr(id, tr("не удалось скачать"))
				return
			}
			// Уже загруженный файл не перезаписываем: новую сборку ставит поток окон.
			if moduleLoadedPath(id) != "" {
				stageModule(stagedMod{id: id, body: body, meta: m, notify: fileSHA(path) != "", from: modLocalVer(id)})
				modSetErr(id, "")
				return
			}
			saved, _, err := writeVersionedDLL(id, body)
			if err != nil {
				modSetErr(id, tr("не удалось сохранить модуль"))
				return
			}
			setActiveDLL(id, filepath.Base(saved))
		}
		dllApproveFile(m.Filename, m.SHA256)
		modRemember(id, m.Version, m.SHA256)
		modSetVer(id, m.Version)
		modSetErr(id, "")
		modRequestLoad(id)
	}()
}

func updStageExtras(p updPayload) {
	for _, id := range []string{"svetalert", "svetguard", "svetprotect"} {
		if !moduleEnabled(id) {
			continue
		}
		m, ok := p.mod(id)
		if !ok {
			continue
		}
		path := resolveDLLPath(id, m.Filename)
		sha := fileSHA(path)
		dl, upd := modulePlan(m.SHA256, m.Version, sha, modLocalVer(id), sha != "")
		if !dl && !upd {
			continue
		}
		var body []byte
		if dl {
			b, err := fetchSignedModule(m)
			if err != nil {
				modSetErr(id, tr("не удалось скачать"))
				continue
			}
			body = b
		}
		stageModule(stagedMod{id: id, body: body, meta: m, notify: upd, from: modLocalVer(id)})
	}
}

func installStaged(it stagedMod) bool {
	if len(it.body) > 0 {
		handled, ok := stageInstall(it.id, it.body)
		if !handled || !ok {
			return false
		}
		// Хеш в dllok.json — только после успешной замены и повторной загрузки.
		dllApproveFile(it.meta.Filename, it.meta.SHA256)
	}
	modRemember(it.id, it.meta.Version, it.meta.SHA256)
	modSetVer(it.id, it.meta.Version)
	modSetErr(it.id, "")
	if it.notify {
		title := "Модуль тревог обновлён"
		if it.id == "svetguard" {
			title = "Модуль сторожа обновлён"
		}
		if it.id == "svetprotect" {
			title = "Модуль защиты обновлён"
		}
		t, b, badge := formatUpdateNotice(title, it.from, it.meta.Version, it.meta.Notes)
		queueNotice(t, b, badge)
	}
	return true
}

func applyStaged(now time.Time, quiet bool) {
	items := takeStaged()
	var later []stagedMod
	for _, it := range items {
		if !it.after.IsZero() && now.Before(it.after) {
			later = append(later, it)
			continue
		}
		if moduleRunning(it.id) && !quiet {
			it.after = time.Time{}
			later = append(later, it)
			continue
		}
		if !installStaged(it) {
			it.after = now.Add(stagedRetry)
			later = append(later, it)
			continue
		}
	}
	for _, it := range later {
		stageModule(it)
	}
	flushNotice()
}

func modulesStart() {
	if alertOn() {
		moduleKick("svetalert")
	}
	if guardOn() {
		moduleKick("svetguard")
	}
	if protectOn() {
		moduleKick("svetprotect")
	}
}

func modulesTick(now time.Time) {
	if modTakeLoad("svetalert") {
		alertLoad()
	}
	if modTakeLoad("svetguard") {
		guardLoad()
	}
	if modTakeLoad("svetprotect") {
		protectLoad()
	}
	applyStaged(now, updQuiet(now))
	if alertOK {
		alertTick()
	}
	if guardOK {
		guardTick()
	}
	if protectOK {
		protectTick()
	}
}

func openTrustedDLL(path, name string, exports []string) (mod uintptr, fns []uintptr, lock winHandle, errStr string) {
	if !dllVerifyNamed(path, name) {
		return 0, nil, 0, tr("файл не прошёл проверку подлинности")
	}
	h, ok := lockTrusted(path, name)
	if !ok {
		return 0, nil, 0, tr("файл не прошёл проверку подлинности")
	}
	const loadDir, sys32 = 0x100, 0x800
	wname, err := utf16PtrFromString(path)
	if err != nil {
		closeHandle(h)
		return 0, nil, 0, tr("путь к библиотеке")
	}
	m, _, e := pLoadLibraryEx.Call(uintptr(unsafe.Pointer(wname)), 0, loadDir|sys32)
	runtime.KeepAlive(wname)
	if m == 0 {
		closeHandle(h)
		return 0, nil, 0, e.Error()
	}
	var buf [1024]uint16
	n, _, _ := pGetModuleFileName.Call(m, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if !strings.EqualFold(filepath.Clean(utf16ToString(buf[:n])), filepath.Clean(path)) {
		pFreeLibrary.Call(m)
		closeHandle(h)
		return 0, nil, 0, tr("загружена другая библиотека")
	}
	fns = make([]uintptr, len(exports))
	for i, fn := range exports {
		a, err := getProcAddress(winHandle(m), fn)
		if err != nil {
			pFreeLibrary.Call(m)
			closeHandle(h)
			return 0, nil, 0, "нет функции " + fn
		}
		fns[i] = a
	}
	return m, fns, h, ""
}

func dllVerifyNamed(path, name string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := sum.Write(mustReadAll(f)); err != nil {
		return false
	}
	return dllTrustedFile(name, sum.Sum(nil))
}

func mustReadAll(f *os.File) []byte {
	b, _ := os.ReadFile(f.Name())
	return b
}

func lockTrusted(path, name string) (winHandle, bool) {
	wname, err := utf16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	h, err := createFile(wname)
	if err != nil {
		return 0, false
	}
	sum := sha256.New()
	buf := make([]byte, 64<<10)
	for {
		var n uint32
		e := readFile(h, buf, &n)
		if n > 0 {
			sum.Write(buf[:n])
		}
		if n == 0 || e != nil {
			break
		}
	}
	if !dllTrustedFile(name, sum.Sum(nil)) {
		closeHandle(h)
		return 0, false
	}
	return h, true
}

func callWide(fn uintptr, s string) uintptr {
	p, err := utf16PtrFromString(s)
	if err != nil || fn == 0 {
		return 0
	}
	r, _, _ := syscallN(fn, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
	return r
}

func readSnap(fn uintptr) []byte {
	if fn == 0 {
		return nil
	}
	n, _, _ := syscallN(fn, 0, 0)
	if n <= 0 || n > 1<<20 {
		return nil
	}
	buf := make([]byte, n)
	got, _, _ := syscallN(fn, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if got <= 0 || int(got) > len(buf) {
		return nil
	}
	return buf[:got]
}
