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
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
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
	DLLURL   string            `json:"dll_url,omitempty"`
	DLLSHA   string            `json:"dll_sha256,omitempty"`
	DLLSize  int64             `json:"dll_size,omitempty"`
	DLLNotes map[string]string `json:"dll_notes,omitempty"` // отдельные заметки модуля; пусто — берём notes
}

// updPending — запись о только что поставленной версии (для отката и «Обновлено до»).
type updPending struct {
	From     string            `json:"from"`
	To       string            `json:"to"`
	At       time.Time         `json:"at"`
	Notes    map[string]string `json:"notes"`
	DLL      bool              `json:"dll,omitempty"`
	DLLFrom  string            `json:"dll_from,omitempty"`
	DLLTo    string            `json:"dll_to,omitempty"`
	DLLSHA   string            `json:"dll_sha,omitempty"`
	DLLNotes map[string]string `json:"dll_notes,omitempty"`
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

	// что изменилось в svetstat.dll с прошлой успешной подмены — для карточки обновления
	updDLLChanged        bool
	updDLLFrom, updDLLTo string
	updDLLSHANoted       string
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

// curDLLHash — SHA-256 установленной библиотеки статистики (hex), или "".
func curDLLHash() string { return fileSHA(filepath.Join(cfgDir, "svetstat.dll")) }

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
	if !dllNeedsUpdate(p.DLLSHA, curDLLHash()) {
		return nil
	}
	url := p.DLLURL
	if d := os.Getenv("SVET_UPDATE_DIR"); d != "" {
		url = filepath.Join(d, "svetstat.dll")
	} else if !strings.HasPrefix(url, "https://github.com/"+updRepo+"/releases/download/") {
		return fmt.Errorf("чужая ссылка на библиотеку")
	}
	body, err := updFetch(url)
	if err != nil {
		logLine("не удалось скачать svetstat.dll: " + err.Error())
		return fmt.Errorf("%s", tr("не удалось скачать"))
	}
	sum := sha256.Sum256(body)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), p.DLLSHA) || (p.DLLSize > 0 && int64(len(body)) != p.DLLSize) {
		logLine("svetstat.dll не совпала с подписью")
		return fmt.Errorf("файл библиотеки повреждён или подменён")
	}
	updMu.Lock()
	updDllReady, updDllBody, updDllSHA = true, body, strings.ToLower(p.DLLSHA)
	updMu.Unlock()
	return nil
}

// updApplyDLL ставит проверенную новую библиотеку (поток окон). Если статистика
// загружена — перезагружает её на лету; если выключена — просто обновляет файл.
func updApplyDLL() {
	updMu.Lock()
	body, sha := updDllBody, updDllSHA
	notes, dllNotes := updPay.Notes, updPay.DLLNotes
	updDllReady, updDllBody = false, nil
	updMu.Unlock()
	if len(body) == 0 {
		return
	}
	from := installedDLLVersion()
	to := peFileVersion(body)
	dllApprove(sha) // доверять новому хешу (он из подписанного манифеста)
	if usageOn() && usageMod != 0 {
		if usageReload(body) {
			logLine("библиотека статистики обновлена (" + sha[:8] + ")")
			finishDLLUpdate(from, to, sha, notes, dllNotes, true)
		} else {
			logLine("не удалось обновить библиотеку статистики: " + usageErr)
		}
		return
	}
	p := filepath.Join(cfgDir, "svetstat.dll") // статистика выключена — обновим файл на диске
	tmp := p + ".new"
	if os.WriteFile(tmp, body, 0644) == nil && os.Rename(tmp, p) == nil {
		logLine("библиотека статистики обновлена на диске (" + sha[:8] + ")")
		finishDLLUpdate(from, to, sha, notes, dllNotes, false)
	} else {
		os.Remove(tmp)
	}
}

// finishDLLUpdate запоминает переход версии библиотеки. Карточку показываем сразу,
// только если это отдельное обновление DLL: вместе с exe она войдёт в «Обновлено до».
func finishDLLUpdate(from, to, sha string, notes, dllNotes map[string]string, announce bool) {
	updMu.Lock()
	updDLLFrom, updDLLTo, updDLLSHANoted = from, to, sha
	updDLLChanged = true
	deferCard := updState == "ready" && verNewer(updPay.Version, appVer)
	updMu.Unlock()
	if deferCard {
		return // карточка «Обновлено до» после перезапуска скажет и про библиотеку
	}
	updMu.Lock()
	updDLLChanged = false
	updMu.Unlock()
	if announce {
		showUpdateNotice(dllUpdateNotice(from, to, sha, notes, dllNotes), 20*time.Second)
	}
}

// updSelfTestRun — пробный запуск нового exe без окон.
func updSelfTestRun(exe string) error {
	cmd := exec.Command(exe, "--selftest")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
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
	paintSurf(cs, drawPopup, float64(S(24)), true)
	ms := getSurf(202, S(miniW), S(miniH))
	paintSurf(ms, drawMini, float64(S(18)), true)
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
	updMu.Unlock()
	if dllReady && auto && updQuiet(now) {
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
		lines := formatNotes(notesFor(p.Notes), p.Version)
		lines = append(lines, tr("Обновить — в настройках, раздел «Система»."))
		showUpdateNotice(updNote{Title: trf("Доступна версия %s", p.Version), Lines: lines}, 2*time.Minute)
	}
}

func notesFor(n map[string]string) string {
	if len(n) == 0 {
		return ""
	}
	if s := strings.TrimSpace(n[curLang()]); s != "" {
		return s
	}
	for _, k := range []string{"uk", "ru", "en"} {
		if s := strings.TrimSpace(n[k]); s != "" {
			return s
		}
	}
	for _, s := range n {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// updApply — поставить готовое обновление (поток окон).
func updApply() {
	updMu.Lock()
	p, file := updPay, updFile
	if updState != "ready" || file == "" {
		updMu.Unlock()
		return
	}
	dllReady := updDllReady
	updMu.Unlock()
	if dllReady { // тот же релиз — библиотека успеет попасть в карточку после перезапуска
		updApplyDLL()
	}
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
	updMu.Lock()
	dll, dFrom, dTo, dSha := updDLLChanged, updDLLFrom, updDLLTo, updDLLSHANoted
	if dll {
		updDLLChanged = false
	}
	updMu.Unlock()
	pj, _ := json.Marshal(updPending{
		From: appVer, To: p.Version, At: time.Now(), Notes: p.Notes,
		DLL: dll, DLLFrom: dFrom, DLLTo: dTo, DLLSHA: dSha, DLLNotes: p.DLLNotes,
	})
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
	if fi, err := os.Stat(exePath + ".old"); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
		if _, err := os.Stat(filepath.Join(updDir(), "pending.json")); err != nil {
			os.Remove(exePath + ".old")
		}
	}
	// скачанные файлы старых версий
	files, _ := filepath.Glob(filepath.Join(updDir(), "Svet-*.exe"))
	for _, f := range files {
		v := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "Svet-"), ".exe")
		if !verNewer(v, appVer) {
			os.Remove(f)
		}
	}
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
	showUpdateNotice(appUpdateNotice(pd), 30*time.Second)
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

// updNote — заголовок, бейджи «что обновилось» и строки заметок для карточки.
type updNote struct {
	Title  string
	Badges []string
	Lines  []string
}

var (
	reVerPrefix = regexp.MustCompile(`(?i)^\s*v?(\d+(?:\.\d+)+)\s*:\s*`)
	reWasTail   = regexp.MustCompile(`(?i)(?:^|\s)(?:было|було|was)\s+v?\d+(?:\.\d+)*\.?\s*$`)
)

// formatNotes режет текст релиза на строки: перевод строки, иначе «;», иначе
// список из 3+ пунктов через запятую. Снимает повтор «2.9:» в начале и хвост «Было X.Y.».
func formatNotes(raw string, vers ...string) []string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = stripWas(s)
	if m := reVerPrefix.FindStringSubmatch(s); m != nil && versionListed(m[1], vers) {
		s = strings.TrimSpace(s[len(m[0]):])
		s = stripWas(s)
	}
	if s == "" {
		return nil
	}
	var parts []string
	switch {
	case strings.Contains(s, "\n"):
		parts = strings.Split(s, "\n")
	case strings.Contains(s, ";"):
		parts = strings.Split(s, ";")
	default:
		chunks := strings.Split(s, ", ")
		if len(chunks) >= 3 {
			parts = chunks
		} else {
			parts = []string{s}
		}
	}
	var out []string
	for _, p := range parts {
		p = trimBullet(stripWas(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func stripWas(s string) string {
	s = strings.TrimSpace(reWasTail.ReplaceAllString(s, ""))
	return strings.TrimSpace(strings.TrimRight(s, " "))
}

func trimBullet(s string) string {
	s = strings.TrimSpace(s)
	for _, p := range []string{"•", "-", "*", "–", "—"} {
		if strings.HasPrefix(s, p) {
			s = strings.TrimSpace(strings.TrimPrefix(s, p))
		}
	}
	return strings.TrimSpace(s)
}

func versionListed(v string, vers []string) bool {
	v = strings.TrimPrefix(strings.ToLower(v), "v")
	for _, x := range vers {
		x = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(x)), "v")
		if x != "" && x == v {
			return true
		}
	}
	return false
}

// cleanVer приводит «v2.10.0.0» к «2.10».
func cleanVer(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if s == "" {
		return ""
	}
	parts := strings.Split(s, ".")
	for _, p := range parts {
		if p == "" {
			return strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "v"), "V"))
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return s
			}
		}
	}
	for len(parts) > 2 && parts[len(parts)-1] == "0" {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, ".")
}

func dllVersionLine(from, to, sha string) string {
	from, to = cleanVer(from), cleanVer(to)
	switch {
	case from != "" && to != "" && from != to:
		return "svetstat.dll · " + from + " → " + to
	case to != "":
		return "svetstat.dll · v" + to
	case len(sha) >= 8:
		return "svetstat.dll · sha " + strings.ToLower(sha[:8])
	default:
		return "svetstat.dll"
	}
}

func dllComponentLine(from, to, sha string) string {
	from, to = cleanVer(from), cleanVer(to)
	switch {
	case from != "" && to != "" && from != to:
		return trf("Модуль статистики (svetstat.dll): %s → %s", from, to)
	case to != "":
		return tr("Модуль статистики (svetstat.dll): обновлён") + " · v" + to
	case len(sha) >= 8:
		return tr("Модуль статистики (svetstat.dll): обновлён") + " · sha " + strings.ToLower(sha[:8])
	default:
		return tr("Модуль статистики (svetstat.dll): обновлён")
	}
}

func dllFallbackLine() string {
	return tr("Обновлён подсчёт программ, игр и сайтов. Данные остаются на этом компьютере.")
}

// dllUpdateNotice — карточка отдельного обновления svetstat.dll. Тело не бывает пустым.
func dllUpdateNotice(from, to, sha string, notes, dllNotes map[string]string) updNote {
	raw := notesFor(dllNotes)
	if raw == "" {
		raw = notesFor(notes)
	}
	lines := formatNotes(raw, to, from)
	if len(lines) == 0 {
		lines = []string{dllFallbackLine()}
	}
	return updNote{
		Title:  tr("Модуль статистики обновлён"),
		Badges: []string{dllVersionLine(from, to, sha)},
		Lines:  lines,
	}
}

// appUpdateNotice — карточка обновления программы и, если в том же релизе
// сменилась библиотека, второй бейдж модуля статистики.
func appUpdateNotice(pd updPending) updNote {
	n := updNote{
		Title:  trf("Обновлено до %s", pd.To),
		Badges: []string{trf("Программа: %s → %s", cleanVer(pd.From), cleanVer(pd.To))},
		Lines:  formatNotes(notesFor(pd.Notes), pd.To, pd.From),
	}
	if pd.DLL {
		n.Badges = append(n.Badges, dllComponentLine(pd.DLLFrom, pd.DLLTo, pd.DLLSHA))
		for _, ln := range formatNotes(notesFor(pd.DLLNotes), pd.DLLTo, pd.To) {
			if !slices.Contains(n.Lines, ln) {
				n.Lines = append(n.Lines, ln)
			}
		}
	}
	return n
}

func installedDLLVersion() string {
	if cfgDir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(cfgDir, "svetstat.dll"))
	if err != nil || len(b) == 0 {
		return ""
	}
	return peFileVersion(b)
}

// peFileVersion читает FileVersion из ресурсов PE (то, что видно в свойствах файла).
func peFileVersion(b []byte) string {
	if len(b) < 16 {
		return ""
	}
	key := utf16LE("FileVersion")
	needle := append(append([]byte{}, key...), 0, 0)
	for from := 0; from+len(needle) < len(b); {
		i := bytes.Index(b[from:], needle)
		if i < 0 {
			return ""
		}
		i += from
		from = i + 2
		if i < 6 {
			continue
		}
		start := i - 6
		if start+6 > len(b) {
			continue
		}
		wLen := binary.LittleEndian.Uint16(b[start:])
		wVal := binary.LittleEndian.Uint16(b[start+2:])
		wType := binary.LittleEndian.Uint16(b[start+4:])
		if wType != 1 || wVal == 0 || wVal > 32 {
			continue
		}
		if int(wLen) < 6+len(needle) || start+int(wLen) > len(b) {
			continue
		}
		valOff := 6 + len(needle)
		if pad := valOff % 4; pad != 0 {
			valOff += 4 - pad
		}
		if start+valOff+int(wVal)*2 > len(b) {
			continue
		}
		raw := b[start+valOff : start+valOff+int(wVal)*2]
		u := make([]uint16, wVal)
		for k := range u {
			u[k] = binary.LittleEndian.Uint16(raw[k*2:])
		}
		s := strings.TrimSpace(strings.Trim(string(utf16.Decode(u)), "\x00"))
		if s == "" || !strings.ContainsAny(s, "0123456789") {
			continue
		}
		return cleanVer(s)
	}
	return ""
}

func utf16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[i*2:], c)
	}
	return b
}
