package main

// Автообновление через GitHub Releases (режим «гибрид»).
//
//  1. Проверка: через 2 мин после запуска (3 — при старте Windows), потом раз в 6 часов,
//     и кнопкой в настройках. Нет сети — просто в следующий раз.
//  2. latest.json релиза = {payload, sig}: подпись Ed25519 над payload, открытый ключ вшит ниже.
//     Без верной подписи ничему из файла не верим (версия, ссылка, размер, SHA-256).
//  3. Скачивание exe в %APPDATA%\SvetUzhgorod\update, сверка размера и SHA-256.
//  4. Пробный запуск: новый exe с --selftest (без окон) должен завершиться с кодом 0.
//  5. Когда ставить: обычное — ночью (23:00–07:00) или сразу после запуска вместе с Windows;
//     важное (mandatory) — в ближайший тихий момент. «Тихо» — окно и уведомления закрыты,
//     виджет не тащат, до отключения по графику больше 20 минут.
//     Автообновление выключено — только сообщаем и ставим кнопкой в настройках.
//  6. Установка: работающий exe → «.old», новый — на его место (тот же путь: автозапуск
//     и настройки не меняются), запускаем его; он сам закрывает эту копию (replaceRunning).
//  7. Откат: новая копия не поднялась за 25 с — эта копия возвращает старый exe и работает
//     дальше; новая падает 3 раза за 3 минуты — сторож возвращает старый exe (guard.go).
//     Версия, которая не прошла, больше не предлагается (update\bad.txt).
//  8. Новая версия проработала 90 с — показываем «Обновлено до X» с тем, что нового.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	updRepo   = "PowerGear2024/svet"                           // владелец/репозиторий на GitHub; пусто — обновления не подключены
	updPubKey = "9BCIVb+y62NZdR/WUlupA2GpkRkpbSIW43/QL1sbDqk=" // открытый ключ подписи (release/main.go)
	updMaxExe = 64 << 20
)

type updPayload struct {
	Version   string            `json:"version"`
	URL       string            `json:"url"`
	Size      int64             `json:"size"`
	SHA256    string            `json:"sha256"`
	Mandatory bool              `json:"mandatory"`
	Notes     map[string]string `json:"notes"`
	// Библиотека статистики — отдельно от exe. Её SHA-256 здесь подписан тем же
	// ключом, поэтому DLL можно обновить, не пересобирая exe (и наоборот).
	DLLURL  string `json:"dll_url,omitempty"`
	DLLSHA  string `json:"dll_sha256,omitempty"`
	DLLSize int64  `json:"dll_size,omitempty"`
	// Модули качаются по отдельности. Старые клиенты поле не знают и пропускают.
	Modules map[string]updModule `json:"modules,omitempty"`
	// Виджет-монитор (Монітор.exe). Ассет релиза — ASCII Monitor.exe; кладём рядом с exe.
	MonURL  string `json:"mon_url,omitempty"`
	MonSHA  string `json:"mon_sha256,omitempty"`
	MonSize int64  `json:"mon_size,omitempty"`
}

// updPending — запись о только что поставленной версии (для отката и «Обновлено до»).
type updPending struct {
	From  string            `json:"from"`
	To    string            `json:"to"`
	At    time.Time         `json:"at"`
	Notes map[string]string `json:"notes"`
}

var (
	updMu      sync.Mutex
	updState   string // "", check, download, test, latest, ready, error
	updPay     updPayload
	updFile    string // проверенный новый exe
	updErr     string
	updNext    time.Time // следующая проверка
	updApplyAt time.Time // когда запустили новую копию (ждём, что она нас сменит)
	updProc    *os.Process
	updHealthy bool

	updDllReady bool   // скачана и проверена новая библиотека (отдельно от exe)
	updDllBody  []byte // её содержимое
	updDllSHA   string // её SHA-256 (из подписанного манифеста)
	updDllFrom  string
	updDllTo    string
	updDllNotes map[string]string
	updDllAfter time.Time // не раньше: повтор, если прошлый swap не удался
)

// updSource — откуда брать latest.json и exe: GitHub или (для проверки) локальная папка.
func updSource() (latest string, ok bool) {
	if d := os.Getenv("SVET_UPDATE_DIR"); d != "" {
		return filepath.Join(d, "latest.json"), true
	}
	if updRepo == "" {
		return "", false
	}
	return "https://github.com/" + updRepo + "/releases/latest/download/latest.json", true
}

func updFetch(url string) ([]byte, error) {
	if !strings.HasPrefix(url, "https://") {
		return os.ReadFile(url) // локальная проверка (SVET_UPDATE_DIR)
	}
	return httpGet(url, "")
}

func updDir() string { return filepath.Join(cfgDir, "update") }

// verNewer — a новее b («2.10» > «2.9»).
func verNewer(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// updVerify проверяет подпись latest.json и возвращает его содержимое.
func updVerify(raw []byte) (updPayload, error) {
	var env struct{ Payload, Sig string }
	var p updPayload
	if err := json.Unmarshal(raw, &env); err != nil {
		return p, fmt.Errorf("latest.json: %v", err)
	}
	pj, err1 := base64.StdEncoding.DecodeString(env.Payload)
	sig, err2 := base64.StdEncoding.DecodeString(env.Sig)
	pub, _ := base64.StdEncoding.DecodeString(updPubKey)
	if err1 != nil || err2 != nil || len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, pj, sig) {
		return p, fmt.Errorf("подпись обновления неверна")
	}
	if err := json.Unmarshal(pj, &p); err != nil {
		return p, err
	}
	if p.Version == "" || p.Size <= 0 || p.Size > updMaxExe || len(p.SHA256) != 64 {
		return p, fmt.Errorf("latest.json: неполные данные")
	}
	return p, nil
}

func updBad() []string {
	b, _ := os.ReadFile(filepath.Join(updDir(), "bad.txt"))
	return strings.Fields(string(b))
}

func updMarkBad(ver string) {
	if ver == "" || slices.Contains(updBad(), ver) {
		return
	}
	os.MkdirAll(updDir(), 0755)
	f, err := os.OpenFile(filepath.Join(updDir(), "bad.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err == nil {
		fmt.Fprintln(f, ver)
		f.Close()
	}
}

func fileSHA(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func updSet(state, errText string) {
	updMu.Lock()
	updState, updErr = state, errText
	updMu.Unlock()
}

// updCheck — проверить, скачать, проверить подлинность и запустить пробно (в фоне).
func updCheck() {
	updMu.Lock()
	if updState == "check" || updState == "download" || updState == "test" || !updApplyAt.IsZero() {
		updMu.Unlock()
		return
	}
	updState, updErr = "check", ""
	updMu.Unlock()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				updSet("error", fmt.Sprint(r))
			}
		}()
		src, ok := updSource()
		if !ok {
			updSet("", "")
			return
		}
		raw, err := updFetch(src)
		if err != nil {
			updSet("error", tr("нет связи с GitHub"))
			return
		}
		p, err := updVerify(raw)
		if err != nil {
			updSet("error", err.Error())
			return
		}
		manMu.Lock()
		manPay, manAt = p, time.Now()
		manMu.Unlock()
		updStageExtras(p)
		updEnsureMonitor(p)
		if err := updCheckDLL(p); err != nil && !verNewer(p.Version, appVer) {
			updSet("error", err.Error()) // exe тот же, а библиотеку скачать не вышло
			return
		}
		if !verNewer(p.Version, appVer) || slices.Contains(updBad(), p.Version) {
			updSet("latest", "")
			return
		}
		if d := os.Getenv("SVET_UPDATE_DIR"); d != "" {
			p.URL = filepath.Join(d, "Svet.exe")
		} else if !strings.HasPrefix(p.URL, "https://github.com/"+updRepo+"/releases/download/") {
			updSet("error", "чужая ссылка в latest.json")
			return
		}
		os.MkdirAll(updDir(), 0755)
		dst := filepath.Join(updDir(), "Svet-"+p.Version+".exe")
		if fileSHA(dst) != p.SHA256 {
			updMu.Lock()
			updState, updPay = "download", p
			updMu.Unlock()
			body, err := updFetch(p.URL)
			if err != nil {
				updSet("error", tr("не удалось скачать"))
				return
			}
			sum := sha256.Sum256(body)
			if int64(len(body)) != p.Size || hex.EncodeToString(sum[:]) != p.SHA256 {
				updSet("error", "файл обновления повреждён или подменён")
				return
			}
			tmp := dst + ".part"
			if os.WriteFile(tmp, body, 0644) != nil || os.Rename(tmp, dst) != nil {
				os.Remove(tmp)
				updSet("error", "не удалось сохранить обновление")
				return
			}
		}
		updMu.Lock()
		updState, updPay = "test", p
		updMu.Unlock()
		if err := updSelfTestRun(dst); err != nil {
			updMarkBad(p.Version)
			os.Remove(dst)
			updSet("error", "новая версия не прошла проверку: "+err.Error())
			return
		}
		updMu.Lock()
		updState, updFile, updPay = "ready", dst, p
		updMu.Unlock()
	}()
}

// monURLAllowed — ссылка на виджет должна быть ассетом Monitor.exe нашего релиза.
func monURLAllowed(url string) bool {
	prefix := "https://github.com/" + updRepo + "/releases/download/"
	return strings.HasPrefix(url, prefix) && strings.HasSuffix(url, "/Monitor.exe")
}

// updEnsureMonitor держит Монітор.exe рядом с программой актуальным. Если манифест
// его объявляет, а локальной копии нет или её SHA-256 не совпадает с подписанным —
// скачивает ассет Monitor.exe, проверяет по хешу и кладёт рядом как Монітор.exe.
// Работает и когда версия программы не менялась — поэтому на свежей установке виджет
// появляется сам, без ручного копирования. exe при этом не трогаем.
func updEnsureMonitor(p updPayload) {
	if len(p.MonSHA) != 64 || p.MonSize <= 0 || p.MonSize > updMaxExe {
		return
	}
	local := monitorExe()
	if strings.EqualFold(fileSHA(local), p.MonSHA) {
		return // уже актуальная копия рядом
	}
	url := p.MonURL
	if d := os.Getenv("SVET_UPDATE_DIR"); d != "" {
		url = filepath.Join(d, "Monitor.exe")
	} else if !monURLAllowed(url) {
		return
	}
	body, err := updFetch(url)
	if err != nil {
		logLine("не удалось скачать Monitor.exe: " + err.Error())
		return
	}
	sum := sha256.Sum256(body)
	if int64(len(body)) != p.MonSize || !strings.EqualFold(hex.EncodeToString(sum[:]), p.MonSHA) {
		logLine("Monitor.exe не совпал с подписью")
		return
	}
	// Работающий exe заменить нельзя — если виджет запущен, остановим на время замены.
	running := monitorRunning()
	if running {
		monitorStop()
		time.Sleep(400 * time.Millisecond)
	}
	tmp := local + ".part"
	if werr := os.WriteFile(tmp, body, 0755); werr != nil || os.Rename(tmp, local) != nil {
		os.Remove(tmp)
		logLine("не удалось сохранить Монітор.exe")
		if running && monitorOn() {
			monitorStart()
		}
		return
	}
	logLine("виджет-монитор обновлён (" + strings.ToLower(p.MonSHA)[:8] + ")")
	if monitorOn() {
		monitorStart()
	}
}

// curDLLHash — SHA-256 установленной библиотеки статистики (hex), или "".
func curDLLHash() string { return fileSHA(resolveDLLPath("svetstat", "svetstat.dll")) }

// dllNeedsUpdate — манифест называет другую библиотеку, чем уже стоит на диске.
// Пустой установленный хеш — библиотеки ещё нет, её поставит usageStart.
func dllNeedsUpdate(manifestSHA, installedSHA string) bool {
	if len(manifestSHA) != 64 || len(installedSHA) != 64 {
		return false
	}
	return !strings.EqualFold(manifestSHA, installedSHA)
}

// updCheckDLL — есть ли отдельное обновление библиотеки. Если подписанный манифест
// называет другую (по SHA-256) DLL, чем стоит сейчас, — скачиваем и проверяем её по
// этому подписанному хешу. exe при этом не трогаем. Первую установку (DLL ещё нет)
// делает usageStart по встроенному хешу — здесь только обновление уже стоящей.
func updCheckDLL(p updPayload) error {
	m, ok := p.mod("svetstat")
	if !ok || !dllNeedsUpdate(m.SHA256, curDLLHash()) {
		return nil
	}
	url := m.URL
	if d := os.Getenv("SVET_UPDATE_DIR"); d != "" {
		url = filepath.Join(d, "svetstat.dll")
	} else if !moduleURLAllowed(url, m.Filename) {
		return fmt.Errorf("чужая ссылка на библиотеку")
	}
	body, err := updFetch(url)
	if err != nil {
		logLine("не удалось скачать svetstat.dll: " + err.Error())
		return fmt.Errorf("%s", tr("не удалось скачать"))
	}
	sum := sha256.Sum256(body)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), m.SHA256) || (m.Size > 0 && int64(len(body)) != m.Size) {
		logLine("svetstat.dll не совпала с подписью")
		return fmt.Errorf("файл библиотеки повреждён или подменён")
	}
	updMu.Lock()
	updDllReady, updDllBody, updDllSHA = true, body, strings.ToLower(m.SHA256)
	updDllFrom, updDllTo, updDllNotes = modLocalVer("svetstat"), m.Version, m.Notes
	updDllAfter = time.Time{}
	updMu.Unlock()
	return nil
}

// updApplyDLL ставит проверенную новую библиотеку (поток окон). Если статистика
// загружена — перезагружает её на лету; если выключена — просто обновляет файл.
func updApplyDLL() {
	updMu.Lock()
	body, sha := updDllBody, updDllSHA
	from, to, notes := updDllFrom, updDllTo, updDllNotes
	updDllReady = false
	updMu.Unlock()
	if len(body) == 0 {
		return
	}
	title, text, badge := formatUpdateNotice("Модуль статистики обновлён", from, to, notes)
	ok := false
	if usageOn() && usageMod != 0 {
		if usageReload(body) {
			ok = true
			logLine("библиотека статистики обновлена (" + sha[:8] + ")")
		} else {
			logLine("не удалось обновить библиотеку статистики: " + usageErr)
		}
	} else {
		// Модуль не загружен: кладём версию рядом, канонический svetstat.dll не затираем под загруженным файлом.
		if path, got, err := writeVersionedDLL("svetstat", body); err == nil {
			setActiveDLL("svetstat", filepath.Base(path))
			ok = true
			sha = got
			logLine("библиотека статистики обновлена на диске (" + sha[:8] + ")")
		}
	}
	if !ok {
		// файл не сменился — хеш не записываем и пробуем снова намного раньше 6 часов
		updMu.Lock()
		updDllReady, updDllBody, updDllSHA = true, body, sha
		updDllFrom, updDllTo, updDllNotes = from, to, notes
		updDllAfter = time.Now().Add(stagedRetry)
		updMu.Unlock()
		return
	}
	dllApprove(sha)
	dllApproveFile("svetstat.dll", sha)
	modRemember("svetstat", to, sha)
	showUpdateNotice(title, text, badge)
}

// updSelfTestRun — пробный запуск нового exe без окон.
func updSelfTestRun(exe string) error {
	cmd := exec.Command(exe, "--selftest")
	hideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%v %s", err, strings.TrimSpace(out.String()))
		}
		return nil
	case <-time.After(40 * time.Second):
		cmd.Process.Kill()
		return fmt.Errorf("не ответила за 40 с")
	}
}

// selfTest — то, что делает новый exe при --selftest: основное без окон и без сети.
func selfTest() int {
	exePath, _ = os.Executable()
	base, _ := os.UserConfigDir()
	cfgDir = filepath.Join(base, "SvetUzhgorod", "update", "selftest")
	os.MkdirAll(cfgDir, 0755)
	gdipStart()
	cfg = defaultConfig()
	placesInit()
	setLang("uk")
	cs := getSurf(201, S(popupW), S(400))
	paintSurf(cs, drawPopup, float64(S(24)), true, 0)
	ms := getSurf(202, S(miniW), S(miniH))
	paintSurf(ms, drawMini, float64(S(18)), true, 0)
	usageStart() // библиотека статистики загружается, проходит проверку и запускается
	ok := usageOK
	usageStop()
	if !ok {
		fmt.Println("svetstat.dll:", usageErr)
		return 2
	}
	fmt.Println("ok", appVer)
	return 0
}

// updQuiet — подходящий момент: пользователь ничем не занят в программе.
func updQuiet(now time.Time) bool {
	if popL.vis || alertL.vis || dragging || morph.on || now.Sub(startedAt) < 5*time.Second {
		return false
	}
	in := statusInfo(now)
	return !(in.hasUntil && !in.off && in.until.Sub(now) < 20*time.Minute)
}

// updTick — раз в секунду (поток окон): расписание проверок, установка, откат, итог.
func updTick(now time.Time) {
	if updNext.IsZero() {
		d := 2 * time.Minute
		if autoStart {
			d = 3 * time.Minute
		}
		updNext = now.Add(d)
		updStartup()
	}
	if now.After(updNext) {
		updNext = now.Add(6 * time.Hour)
		updCheck()
	}
	modulesTick(now)
	updMu.Lock()
	st, p, applyAt := updState, updPay, updApplyAt
	updMu.Unlock()

	// новая копия не сменила нас за 25 с — откат: возвращаем свой exe
	if !applyAt.IsZero() && now.Sub(applyAt) > 25*time.Second {
		updRollbackHere(p.Version)
		return
	}
	// мы — новая версия и проработали 90 с: всё хорошо
	if !updHealthy && now.Sub(startedAt) > 90*time.Second {
		updHealthy = true
		updFinish()
	}
	mu.Lock()
	auto, notified := !cfg.NoAutoUpdate, cfg.UpdNotified
	mu.Unlock()
	// отдельное обновление библиотеки — без перезапуска окна, в тихий момент
	updMu.Lock()
	dllReady := updDllReady
	dllAfter := updDllAfter
	updMu.Unlock()
	if dllReady && auto && updQuiet(now) && (dllAfter.IsZero() || !now.Before(dllAfter)) {
		updApplyDLL()
	}
	if st != "ready" {
		return
	}
	h := now.Hour()
	night := h >= 23 || h < 7
	justBooted := autoStart && now.Sub(startedAt) < 10*time.Minute
	switch {
	case auto && (p.Mandatory || night || justBooted) && updQuiet(now):
		updApply()
	case !auto && notified != p.Version:
		mu.Lock()
		cfg.UpdNotified = p.Version
		saveJSON("config.json", cfg)
		mu.Unlock()
		showAlert(cAccent, icDownload, trf("Доступна версия %s", p.Version), updNotes(p.Notes)+tr("Обновить — в настройках, раздел «Система»."), 2*time.Minute)
	}
}

func updNotes(n map[string]string) string {
	s := strings.TrimSpace(n[curLang()])
	if s == "" {
		s = strings.TrimSpace(n["uk"])
	}
	if s != "" {
		s += " "
	}
	return s
}

// updApply — поставить готовое обновление (поток окон).
func updApply() {
	updMu.Lock()
	p, file := updPay, updFile
	if updState != "ready" || file == "" {
		updMu.Unlock()
		return
	}
	updMu.Unlock()
	if fileSHA(file) != p.SHA256 { // файл могли подменить, пока ждали ночи
		os.Remove(file)
		updSet("error", "файл обновления повреждён или подменён")
		return
	}
	old := exePath + ".old"
	os.Remove(old)
	if err := os.Rename(exePath, old); err != nil {
		updSet("error", "не удалось заменить программу: "+err.Error())
		return
	}
	body, _ := os.ReadFile(file)
	if err := os.WriteFile(exePath, body, 0755); err != nil {
		os.Remove(exePath)
		os.Rename(old, exePath)
		updSet("error", "не удалось заменить программу: "+err.Error())
		return
	}
	pj, _ := json.Marshal(updPending{From: appVer, To: p.Version, At: time.Now(), Notes: p.Notes})
	os.WriteFile(filepath.Join(updDir(), "pending.json"), pj, 0644)
	args := []string{exePath}
	if autoStart {
		args = append(args, "--autostart")
	}
	proc, err := os.StartProcess(exePath, args, &os.ProcAttr{Files: []*os.File{nil, nil, nil}})
	if err != nil {
		updRollbackHere(p.Version)
		return
	}
	logLine(fmt.Sprintf("обновление %s → %s: запускаю новую версию", appVer, p.Version))
	updMu.Lock()
	updProc, updApplyAt, updState = proc, time.Now(), "apply"
	updMu.Unlock()
	// дальше новая копия пришлёт quitMsg (replaceRunning) — и мы закроемся
}

// updRollbackHere — новая копия не поднялась: возвращаем свой exe и работаем дальше.
func updRollbackHere(ver string) {
	updMu.Lock()
	proc := updProc
	updProc, updApplyAt = nil, time.Time{}
	updMu.Unlock()
	if proc != nil {
		proc.Kill()
		proc.Wait()
	}
	old := exePath + ".old"
	if _, err := os.Stat(old); err == nil {
		os.Remove(exePath)
		os.Rename(old, exePath)
	}
	os.Remove(filepath.Join(updDir(), "pending.json"))
	updMarkBad(ver)
	logLine(fmt.Sprintf("обновление до %s не запустилось — осталась %s", ver, appVer))
	updSet("error", trf("версия %s не запустилась — оставлена %s", ver, appVer))
}

// updStartup — при запуске: подчистить старое.
func updStartup() {
	os.Remove(exePath + ".bad")
	startOldExeCleanup()
	// скачанные файлы старых версий
	files, _ := filepath.Glob(filepath.Join(updDir(), "Svet-*.exe"))
	for _, f := range files {
		v := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "Svet-"), ".exe")
		if !verNewer(v, appVer) {
			os.Remove(f)
		}
	}
}

// oldExeGap / oldExeSpan — предыдущий процесс ещё держит «Свет.exe.old» несколько
// сотен миллисекунд после передачи управления. Пробуем сразу и, если файл занят,
// ещё раз в 500 мс, не дольше ~10 с.
var (
	oldExeGap  = 500 * time.Millisecond
	oldExeSpan = 10 * time.Second
	removePath = os.Remove
)

func isFileBusy(err error) bool {
	if err == nil || os.IsNotExist(err) {
		return false
	}
	if os.IsPermission(err) {
		return true
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	if errno, ok := err.(syscall.Errno); ok {
		switch errno {
		case 5, 32, 33: // ERROR_ACCESS_DENIED, ERROR_SHARING_VIOLATION, ERROR_LOCK_VIOLATION
			return true
		}
	}
	return false
}

// removeOldExe удаляет файл предыдущей версии. Имя может быть кириллическим
// («Свет.exe.old»): путь берётся как os.Executable()+".old".
func removeOldExe(path string) {
	if path == "" || path == ".old" {
		return
	}
	deadline := time.Now().Add(oldExeSpan)
	for {
		err := removePath(path)
		if err == nil || os.IsNotExist(err) {
			return
		}
		if !isFileBusy(err) || !time.Now().Before(deadline) {
			return
		}
		time.Sleep(oldExeGap)
	}
}

var oldExeOnce sync.Once

func startOldExeCleanup() {
	oldExeOnce.Do(func() {
		if exePath == "" {
			return
		}
		go removeOldExe(exePath + ".old")
	})
}

// updFinish — новая версия работает: убрать отметку и сказать, что нового.
func updFinish() {
	pp := filepath.Join(updDir(), "pending.json")
	b, err := os.ReadFile(pp)
	if err != nil {
		return
	}
	var pd updPending
	os.Remove(pp)
	if json.Unmarshal(b, &pd) != nil || pd.To != appVer {
		return
	}
	logLine(fmt.Sprintf("обновление %s → %s прошло", pd.From, pd.To))
	showAlert(cAccent, icSparkles, trf("Обновлено до %s", appVer), updNotes(pd.Notes)+trf("Было %s.", pd.From), 30*time.Second)
}

// updGuardRollback — сторож: новая версия падает раз за разом сразу после обновления.
// true — откатили и запустили прежнюю версию.
func updGuardRollback(exe string) bool {
	base, _ := os.UserConfigDir()
	dir := filepath.Join(base, "SvetUzhgorod", "update")
	b, err := os.ReadFile(filepath.Join(dir, "pending.json"))
	if err != nil {
		return false
	}
	var pd updPending
	if json.Unmarshal(b, &pd) != nil || pd.To != appVer || time.Since(pd.At) > 15*time.Minute {
		return false
	}
	if _, err := os.Stat(exe + ".old"); err != nil {
		return false
	}
	os.Remove(exe + ".bad")
	if os.Rename(exe, exe+".bad") != nil || os.Rename(exe+".old", exe) != nil {
		return false
	}
	os.Remove(filepath.Join(dir, "pending.json"))
	cfgDir = filepath.Join(base, "SvetUzhgorod")
	updMarkBad(pd.To)
	_, err = os.StartProcess(exe, []string{exe}, &os.ProcAttr{Files: []*os.File{nil, nil, nil}})
	return err == nil
}

// updStatus — строка состояния и кнопка для настроек.
func updStatus() (sub, btn, id string) {
	updMu.Lock()
	st, p, e := updState, updPay, updErr
	updMu.Unlock()
	mu.Lock()
	auto := !cfg.NoAutoUpdate
	mu.Unlock()
	if _, ok := updSource(); !ok {
		return tr("Обновления пока не подключены"), "", ""
	}
	switch st {
	case "check":
		return tr("Проверяю…"), "…", ""
	case "download":
		return trf("Скачиваю %s…", p.Version), "…", ""
	case "test":
		return trf("Проверяю %s…", p.Version), "…", ""
	case "apply":
		return trf("Ставлю %s…", p.Version), "…", ""
	case "ready":
		sub := trf("Готова %s", p.Version)
		if auto && p.Mandatory {
			sub = trf("Готова %s — важное, ставлю сейчас", p.Version)
		} else if auto {
			sub = trf("Готова %s — иначе сама ночью", p.Version)
		}
		return sub, tr("Обновить сейчас"), "upd:now"
	case "latest":
		return tr("Это последняя версия"), tr("Проверить"), "upd:check"
	case "error":
		return e, tr("Проверить"), "upd:check"
	}
	return tr("Проверка — раз в 6 часов"), tr("Проверить"), "upd:check"
}
