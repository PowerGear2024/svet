package main

// Загрузка svetstat.dll с проверкой подлинности.
//
// Программа поставляется без библиотеки. При первом запуске она скачивает svetstat.dll
// нужной версии в свою открытую папку %APPDATA%\SvetUzhgorod\ и там же её держит —
// ничего не прячется. Библиотека считается подлинной, только если её SHA-256 совпадает
// с контрольной суммой, встроенной в саму программу при сборке (dllSHA, см. dllhash.go).
// Эта сумма — часть подписанного exe, поэтому подменить библиотеку нельзя:
//
//  1. Ищем библиотеку: уже в папке → у программы рядом (для разработки) → скачиваем из
//     релиза на GitHub (svetstat.dll той же версии, что и программа).
//  2. Файл открывается только на чтение с запретом записи и удаления для остальных —
//     пока открыт, подменить нельзя. SHA-256 сверяется по этому же открытому файлу.
//  3. LoadLibraryEx по полному пути; зависимости — только из System32. Проверяем, что
//     загрузился именно наш файл и что версия API подходит (svet_usage_version).
//  4. Нет сети — статистика просто подождёт до следующего запуска; остальное работает.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

const usageAPI = 2 // какую версию svet_usage_version мы ждём

var (
	pLoadLibraryEx            = kernel32.NewProc("LoadLibraryExW")
	pFreeLibrary              = kernel32.NewProc("FreeLibrary")
	pGetModuleFileName        = kernel32.NewProc("GetModuleFileNameW")
	pSetDefaultDllDirectory   = kernel32.NewProc("SetDefaultDllDirectories")
	pCreateToolhelp32Snapshot = kernel32.NewProc("CreateToolhelp32Snapshot")
	pThread32First            = kernel32.NewProc("Thread32First")
	pThread32Next             = kernel32.NewProc("Thread32Next")
	pOpenThread               = kernel32.NewProc("OpenThread")
	pGetCurrentProcessId      = kernel32.NewProc("GetCurrentProcessId")
	pGetModuleInformation     = newLazyDLL("psapi.dll").NewProc("GetModuleInformation")
	pNtQueryInformationThread = newLazyDLL("ntdll.dll").NewProc("NtQueryInformationThread")

	usageMod  uintptr    // загруженная библиотека
	usageFns  [4]uintptr // start, flush, stop, version
	usageLock winHandle  // открытый файл библиотеки: держим, чтобы его не подменили
	usageOK   bool       // библиотека загружена и считает
	usageErr  string     // почему не получилось
)

// hardenDllSearch — DLL для всего процесса ищутся только в System32.
func hardenDllSearch() {
	const LOAD_LIBRARY_SEARCH_SYSTEM32 = 0x800
	if pSetDefaultDllDirectory.Find() == nil {
		pSetDefaultDllDirectory.Call(LOAD_LIBRARY_SEARCH_SYSTEM32)
	}
}

// dllApprovedPath — файл с SHA-256 библиотеки, одобренной подписанным манифестом
// обновления (в дополнение к встроенной dllSHA). Пишется только после проверки подписи.
func dllApprovedPath() string { return filepath.Join(cfgDir, "dllok.txt") }

// dllApprove запоминает хеш DLL из подписанного манифеста как доверенный.
func dllApprove(hexSHA string) {
	if cfgDir == "" || hexSHA == "" {
		return
	}
	_ = writeSecure(dllApprovedPath(), []byte(strings.ToLower(strings.TrimSpace(hexSHA))))
}

// dllTrusted — подлинна ли библиотека: её SHA-256 совпадает либо со встроенной в exe
// суммой (dllSHA), либо с суммой из подписанного манифеста обновления (одобренной).
// Так DLL можно обновлять отдельно от exe, не ослабляя защиту: источник доверия —
// подпись разработчика, а не только встроенный хеш.
func dllTrusted(sum []byte) bool {
	if b, err := hex.DecodeString(dllSHA); err == nil && bytes.Equal(sum, b) {
		return true
	}
	if d, legacy, err := readSecure(dllApprovedPath(), kindText); err == nil {
		if legacy {
			dllApprove(string(d))
		}
		if b, err := hex.DecodeString(strings.TrimSpace(string(d))); err == nil && bytes.Equal(sum, b) {
			return true
		}
	}
	return false
}

// dllVerifyFile — SHA-256 файла совпадает с доверенным (встроенным или одобренным)?
func dllVerifyFile(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return false
	}
	return dllTrusted(sum.Sum(nil))
}

// dllSources — откуда взять библиотеку, кроме папки настроек: рядом с программой
// (для разработки), из SVET_UPDATE_DIR (для проверки) и из релиза на GitHub.
func dllSources() []string {
	var src []string
	if exePath != "" {
		src = append(src, filepath.Join(filepath.Dir(exePath), "svetstat.dll"))
	}
	// Уже установленная библиотека в основной папке данных: пробный запуск --selftest
	// идёт в update\selftest, где её нет, а рядом со скачанным Svet-X.exe её тоже нет.
	// Без этого самопроверка зависела от скачивания с GitHub (и падала, если релиза
	// с этой версией ещё нет или нет сети). Подлинность всё равно проверяется по хешу.
	if base, err := os.UserConfigDir(); err == nil {
		src = append(src, filepath.Join(base, "SvetUzhgorod", "svetstat.dll"))
	}
	if d := os.Getenv("SVET_UPDATE_DIR"); d != "" {
		src = append(src, filepath.Join(d, "svetstat.dll"))
	}
	if updRepo != "" {
		src = append(src, "https://github.com/"+updRepo+"/releases/download/v"+appVer+"/svetstat.dll")
	}
	return src
}

// ensureDLL кладёт подлинную библиотеку в p (папка настроек). true — файл на месте и проверен.
func ensureDLL(p string) bool {
	if dllVerifyFile(p) {
		return true
	}
	for _, s := range dllSources() {
		var body []byte
		var err error
		if strings.HasPrefix(s, "https://") {
			body, err = httpGet(s, "")
		} else {
			body, err = os.ReadFile(s)
		}
		if err != nil {
			continue
		}
		sum := sha256.Sum256(body)
		if !dllTrusted(sum[:]) {
			continue // не та версия или подмена — пропускаем
		}
		tmp := p + ".new"
		if os.WriteFile(tmp, body, 0644) == nil && os.Rename(tmp, p) == nil {
			return true
		}
		os.Remove(tmp)
	}
	return dllVerifyFile(p)
}

// lockDLL открывает файл так, что другие могут только читать, и сверяет SHA-256
// по этому же дескриптору. os.NewFile здесь нельзя: его финализатор закрыл бы
// дескриптор ещё раз (или раньше, чем мы его отпустим) — файл переставал быть
// залочен, а повторное закрытие могло задеть чужой хендл.
func lockDLL(p string) (winHandle, bool) {
	name, err := utf16PtrFromString(p)
	if err != nil {
		return 0, false
	}
	h, err := createFile(name)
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
	if !dllTrusted(sum.Sum(nil)) {
		closeHandle(h)
		return 0, false
	}
	return h, true // дескриптор держим открытым (его закроет usageStop)
}

// usageFail отпускает загруженную библиотеку и замок на файл.
func usageFail(msg string, mod uintptr) {
	usageErr = msg
	usageOK = false
	if mod != 0 {
		pFreeLibrary.Call(mod)
	}
	usageMod = 0
	usageFns = [4]uintptr{}
	if usageLock != 0 {
		closeHandle(usageLock)
		usageLock = 0
	}
}

// usageStart скачивает/проверяет библиотеку, загружает её и запускает счёт.
func usageStart() {
	if usageOK || !usageOn() {
		return
	}
	p := filepath.Join(cfgDir, "svetstat.dll")
	if usageMod == 0 {
		if !ensureDLL(p) {
			usageErr = "библиотека статистики не найдена (нет сети?)"
			return
		}
		h, ok := lockDLL(p)
		if !ok {
			usageErr = "файл не прошёл проверку подлинности"
			return
		}
		usageLock = h
		const LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR, LOAD_LIBRARY_SEARCH_SYSTEM32 = 0x100, 0x800
		name, err := utf16PtrFromString(p)
		if err != nil {
			usageFail("путь к библиотеке", 0)
			return
		}
		m, _, err := pLoadLibraryEx.Call(uintptr(unsafe.Pointer(name)), 0, LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|LOAD_LIBRARY_SEARCH_SYSTEM32)
		if m == 0 {
			usageFail(err.Error(), 0)
			return
		}
		var buf [1024]uint16 // загрузилось именно то, что проверили
		n, _, _ := pGetModuleFileName.Call(m, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if !strings.EqualFold(filepath.Clean(utf16ToString(buf[:n])), filepath.Clean(p)) {
			usageFail("загружена другая библиотека", m)
			return
		}
		for i, fn := range []string{"svet_usage_start", "svet_usage_flush", "svet_usage_stop", "svet_usage_version"} {
			a, err := getProcAddress(winHandle(m), fn)
			if err != nil {
				usageFail("нет функции "+fn, m)
				return
			}
			usageFns[i] = a
		}
		if v, _, _ := syscallN(usageFns[3]); v != usageAPI {
			usageFail("неподходящая версия библиотеки", m)
			return
		}
		usageMod = m
	}
	dir, err := utf16PtrFromString(cfgDir)
	if err != nil {
		usageErr = "папка данных"
		return
	}
	if r, _, _ := syscallN(usageFns[0], uintptr(unsafe.Pointer(dir))); r == 0 {
		usageErr = "не удалось запустить подсчёт"
		usageOK = false
		return
	}
	usageOK, usageErr = true, ""
}

// usageStop — сохранить и перестать считать.
func usageStop() {
	if !usageOK {
		return
	}
	syscallN(usageFns[2])
	usageOK = false
}

// usageFlush — досчитать текущую минуту и записать на диск.
func usageFlush() {
	if usageOK {
		syscallN(usageFns[1])
	}
}

// waitDLLThreads ждёт, пока потоки, начатые внутри модуля, выйдут из него.
// Старая svetstat.dll по stop только постит WM_QUIT и сразу возвращается:
// FreeLibrary в этот момент выгружает код, на котором поток ещё стоит.
func waitDLLThreads(mod uintptr, d time.Duration) bool {
	base, size := moduleSpan(mod)
	if size == 0 {
		time.Sleep(200 * time.Millisecond)
		return true
	}
	deadline := time.Now().Add(d)
	for {
		if len(threadsInModule(base, size)) == 0 {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func moduleSpan(mod uintptr) (uintptr, uint32) {
	var mi struct {
		Base  uintptr
		Size  uint32
		Entry uintptr
	}
	r, _, _ := pGetModuleInformation.Call(^uintptr(0), mod, uintptr(unsafe.Pointer(&mi)), unsafe.Sizeof(mi))
	if r == 0 {
		return 0, 0
	}
	return mi.Base, mi.Size
}

func threadsInModule(base uintptr, size uint32) []uint32 {
	snap, _, _ := pCreateToolhelp32Snapshot.Call(4 /*TH32CS_SNAPTHREAD*/, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return nil
	}
	defer pCloseHandle.Call(snap)
	var te struct {
		Size, Usage, TID, Owner uint32
		BasePri, DeltaPri       int32
		Flags                   uint32
	}
	te.Size = uint32(unsafe.Sizeof(te))
	pid, _, _ := pGetCurrentProcessId.Call()
	me, _, _ := pGetCurrentThreadId.Call()
	var out []uint32
	r, _, _ := pThread32First.Call(snap, uintptr(unsafe.Pointer(&te)))
	for r != 0 {
		if te.Owner == uint32(pid) && te.TID != uint32(me) {
			if h, _, _ := pOpenThread.Call(0x0800 /*THREAD_QUERY_LIMITED_INFORMATION*/, 0, uintptr(te.TID)); h != 0 {
				var start uintptr
				st, _, _ := pNtQueryInformationThread.Call(h, 9 /*ThreadQuerySetWin32StartAddress*/, uintptr(unsafe.Pointer(&start)), unsafe.Sizeof(start), 0)
				pCloseHandle.Call(h)
				if st == 0 && start >= base && start < base+uintptr(size) {
					out = append(out, te.TID)
				}
			}
		}
		te.Size = uint32(unsafe.Sizeof(te))
		r, _, _ = pThread32Next.Call(snap, uintptr(unsafe.Pointer(&te)))
	}
	return out
}

// usageReload заменяет библиотеку на новую (её хеш уже одобрен подписанным манифестом)
// без перезапуска окна: останавливает счёт, дожидается её потока, выгружает,
// подменяет файл и грузит снова. Данные статистики лежат отдельным файлом в cfgDir.
// Вызывается из главного потока (updTick по таймеру), как и обычный usageStart.
func usageReload(body []byte) bool {
	p := filepath.Join(cfgDir, "svetstat.dll")
	if usageFns[2] != 0 {
		syscallN(usageFns[2]) // сохранить и остановить, в новой DLL — дождаться потока
	}
	usageOK = false
	if usageMod != 0 && !waitDLLThreads(usageMod, 2*time.Second) {
		usageErr = "поток библиотеки не завершился"
		return false // не выгружаем код, на котором поток ещё выполняется
	}
	if usageLock != 0 {
		closeHandle(usageLock) // отпустить файл, чтобы его можно было заменить
		usageLock = 0
	}
	if usageMod != 0 {
		pFreeLibrary.Call(usageMod)
		usageMod = 0
	}
	usageFns = [4]uintptr{}
	tmp := p + ".new"
	if os.WriteFile(tmp, body, 0644) != nil || os.Rename(tmp, p) != nil {
		os.Remove(tmp)
		usageStart() // файл не сменился — вернуть прежнюю библиотеку
		return false
	}
	usageStart() // заново: ensureDLL/lockDLL проверят новый файл (он уже доверенный)
	return usageOK
}
