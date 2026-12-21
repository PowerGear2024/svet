package main

// Уникальный идентификатор этого ПК (установки) и скрытая защищённая метка.
//
// ВАЖНО: идентификатор используется ТОЛЬКО локально. Он НИКУДА не отправляется —
// ни в запросах обновления, ни куда-либо ещё; это локальная метка установки.
//
// «Защищённость» достигается избыточностью и самовосстановлением:
//   • значение дублируется в реестре HKCU и в двух скрытых системных файлах
//     (%APPDATA% и %LOCALAPPDATA%);
//   • к значению прикладывается контрольная метка (sha256), подделку/битость видно;
//   • при запуске недостающие/битые копии восстанавливаются из уцелевшей.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

const (
	midSubkey = `Software\SvetWidget`
	midValue  = "InstallId"
	midSalt   = "svet-widget-local-mark-v1"

	// атрибуты скрытого защищённого файла
	faReadonly = 0x1
	faHidden   = 0x2
	faSystem   = 0x4
)

var (
	midOnce sync.Once
	midVal  string
)

// machineID — устойчивый локальный идентификатор установки (НЕ отправляется наружу).
func machineID() string {
	midOnce.Do(loadMachineID)
	return midVal
}

func midTag(id string) string {
	h := sha256.Sum256([]byte(id + midSalt))
	return hex.EncodeToString(h[:])[:16]
}

// validMID проверяет формат «<32 hex>:<16 hex tag>» и целостность метки.
func validMID(s string) bool {
	p := strings.SplitN(strings.TrimSpace(s), ":", 2)
	if len(p) != 2 || len(p[0]) != 32 {
		return false
	}
	if _, err := hex.DecodeString(p[0]); err != nil {
		return false
	}
	return p[1] == midTag(p[0])
}

func idOf(s string) string { return strings.SplitN(strings.TrimSpace(s), ":", 2)[0] }

func genMID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	id := hex.EncodeToString(b[:])
	return id + ":" + midTag(id)
}

func midFiles() []string {
	var out []string
	for _, env := range []string{"APPDATA", "LOCALAPPDATA"} {
		if base := os.Getenv(env); base != "" {
			out = append(out, filepath.Join(base, "SvetUzhgorod", ".wid"))
		}
	}
	return out
}

func loadMachineID() {
	rec := regReadMID()
	if !validMID(rec) {
		rec = ""
	}
	if rec == "" {
		for _, f := range midFiles() {
			if b, err := os.ReadFile(f); err == nil && validMID(string(b)) {
				rec = strings.TrimSpace(string(b))
				break
			}
		}
	}
	if rec == "" {
		rec = genMID()
	}
	midVal = idOf(rec)
	saveMachineID(rec)
}

// saveMachineID раскладывает метку по всем хранилищам (самовосстановление).
func saveMachineID(rec string) {
	regWriteMID(rec)
	for _, f := range midFiles() {
		if os.MkdirAll(filepath.Dir(f), 0o755) != nil {
			continue
		}
		// снять «только чтение» перед записью, затем выставить скрытый+системный+RO
		call(pSetFileAttributes, uintptr(unsafe.Pointer(wstr(f))), faHidden|faSystem)
		if os.WriteFile(f, []byte(rec), 0o644) == nil {
			call(pSetFileAttributes, uintptr(unsafe.Pointer(wstr(f))), faHidden|faSystem|faReadonly)
		}
	}
}

func regWriteMID(rec string) {
	var h uintptr
	if call(pRegCreateKeyEx, hkeyCurrentUser,
		uintptr(unsafe.Pointer(wstr(midSubkey))), 0, 0, 0, keyRead|keyWrite, 0,
		uintptr(unsafe.Pointer(&h)), 0) != 0 {
		return
	}
	defer call(pRegCloseKey, h)
	b, _ := syscall.UTF16FromString(rec)
	call(pRegSetValueEx, h, uintptr(unsafe.Pointer(wstr(midValue))), 0, regSZ,
		uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)*2))
}

func regReadMID() string {
	var h uintptr
	if call(pRegCreateKeyEx, hkeyCurrentUser,
		uintptr(unsafe.Pointer(wstr(midSubkey))), 0, 0, 0, keyRead, 0,
		uintptr(unsafe.Pointer(&h)), 0) != 0 {
		return ""
	}
	defer call(pRegCloseKey, h)
	var typ uint32
	sz := uint32(2048)
	buf := make([]uint16, 1024)
	r := call(pRegQueryValueEx, h, uintptr(unsafe.Pointer(wstr(midValue))), 0,
		uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)))
	if r != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}
