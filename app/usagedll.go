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
	"syscall"
	"unsafe"
)

const usageAPI = 2 // какую версию svet_usage_version мы ждём

var (
	pLoadLibraryEx          = kernel32.NewProc("LoadLibraryExW")
	pGetModuleFileName      = kernel32.NewProc("GetModuleFileNameW")
	pSetDefaultDllDirectory = kernel32.NewProc("SetDefaultDllDirectories")

	usageMod  uintptr        // загруженная библиотека
	usageFns  [4]uintptr     // start, flush, stop, version
	usageLock syscall.Handle // открытый файл библиотеки: держим, чтобы его не подменили
	usageOK   bool           // библиотека загружена и считает
	usageErr  string         // почему не получилось
)

// hardenDllSearch — DLL для всего процесса ищутся только в System32.
func hardenDllSearch() {
	const LOAD_LIBRARY_SEARCH_SYSTEM32 = 0x800
	if pSetDefaultDllDirectory.Find() == nil {
		pSetDefaultDllDirectory.Call(LOAD_LIBRARY_SEARCH_SYSTEM32)
	}
}

func wantSHA() []byte {
	b, _ := hex.DecodeString(dllSHA)
	return b
}

// dllVerifyFile — SHA-256 файла совпадает со встроенным?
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
	return bytes.Equal(sum.Sum(nil), wantSHA())
}

// dllSources — откуда взять библиотеку, кроме папки настроек: рядом с программой
// (для разработки), из SVET_UPDATE_DIR (для проверки) и из релиза на GitHub.
func dllSources() []string {
	var src []string
	if exePath != "" {
		src = append(src, filepath.Join(filepath.Dir(exePath), "svetstat.dll"))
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
		if !bytes.Equal(sum[:], wantSHA()) {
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

// lockDLL открывает файл так, что другие могут только читать, и сверяет SHA-256.
func lockDLL(p string) (syscall.Handle, bool) {
	name, _ := syscall.UTF16PtrFromString(p)
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return 0, false
	}
	f := os.NewFile(uintptr(h), p)
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil || !bytes.Equal(sum.Sum(nil), wantSHA()) {
		syscall.CloseHandle(h)
		return 0, false
	}
	return h, true // дескриптор держим открытым (его закроет usageStop)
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
		name, _ := syscall.UTF16PtrFromString(p)
		m, _, err := pLoadLibraryEx.Call(uintptr(unsafe.Pointer(name)), 0, LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|LOAD_LIBRARY_SEARCH_SYSTEM32)
		if m == 0 {
			usageErr = err.Error()
			return
		}
		var buf [1024]uint16 // загрузилось именно то, что проверили
		n, _, _ := pGetModuleFileName.Call(m, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if !strings.EqualFold(filepath.Clean(syscall.UTF16ToString(buf[:n])), filepath.Clean(p)) {
			usageErr = "загружена другая библиотека"
			return
		}
		for i, fn := range []string{"svet_usage_start", "svet_usage_flush", "svet_usage_stop", "svet_usage_version"} {
			a, err := syscall.GetProcAddress(syscall.Handle(m), fn)
			if err != nil {
				usageErr = "нет функции " + fn
				return
			}
			usageFns[i] = a
		}
		if v, _, _ := syscall.SyscallN(usageFns[3]); v != usageAPI {
			usageErr = "неподходящая версия библиотеки"
			return
		}
		usageMod = m
	}
	dir, _ := syscall.UTF16PtrFromString(cfgDir)
	syscall.SyscallN(usageFns[0], uintptr(unsafe.Pointer(dir))) // 0 — уже считает, тоже хорошо
	usageOK, usageErr = true, ""
}

// usageStop — сохранить и перестать считать.
func usageStop() {
	if !usageOK {
		return
	}
	syscall.SyscallN(usageFns[2])
	usageOK = false
}

// usageFlush — досчитать текущую минуту и записать на диск.
func usageFlush() {
	if usageOK {
		syscall.SyscallN(usageFns[1])
	}
}
