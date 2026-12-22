package main

// Личные ключи API тревог. В код и в exe они не попадают: репозиторий открыт, и
// спрятать ключ рядом с расшифровщиком нельзя; по той же причине здесь нет и ссылки
// на файл с ними. Владелец копирует сами ключи (или открытую ссылку на файл) и выбирает в
// меню «Ключи тревог из буфера», либо запускает:
//   Widget.exe --import-alert-keys <файл или ссылка>
// Дальше они лежат зашифрованными DPAPI — открыть может только эта учётная запись
// Windows на этом ПК, а расшифровываются в момент запроса.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type alertKeys struct {
	AlertsInUa string `json:"alerts_in_ua,omitempty"`
	UaAlarm    string `json:"ukrainealarm,omitempty"`
}

var (
	crypt32          = syscall.NewLazyDLL("crypt32.dll")
	pProtectData     = crypt32.NewProc("CryptProtectData")
	pUnprotectData   = crypt32.NewProc("CryptUnprotectData")
	pLocalFree       = kernel32.NewProc("LocalFree")
	alertKeysEntropy = []byte("SvetWidget.AlertKeys.v1")
)

type dataBlob struct {
	n uint32
	p *byte
}

func dpapi(p *syscall.LazyProc, in []byte) ([]byte, error) {
	if len(in) == 0 {
		return nil, errors.New("пусто")
	}
	src, ent := dataBlob{uint32(len(in)), &in[0]}, dataBlob{uint32(len(alertKeysEntropy)), &alertKeysEntropy[0]}
	var out dataBlob
	if call(p, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&ent)), 0, 0, 1 /*UI_FORBIDDEN*/, uintptr(unsafe.Pointer(&out))) == 0 || out.p == nil {
		return nil, errors.New("DPAPI отказал")
	}
	b := append([]byte(nil), unsafe.Slice(out.p, out.n)...)
	call(pLocalFree, uintptr(unsafe.Pointer(out.p)))
	return b, nil
}

func alertKeysPath() string { return filepath.Join(filepath.Dir(cfgPath()), "alertkeys.bin") }

func loadAlertKeys() (k alertKeys) {
	b, err := os.ReadFile(alertKeysPath())
	if err != nil {
		return
	}
	if b, err = dpapi(pUnprotectData, b); err == nil {
		_ = json.Unmarshal(b, &k)
	}
	return
}

var (
	reUaAlarm    = regexp.MustCompile(`(?m)^Authorization:\s*([0-9a-fA-F]{8}:[0-9a-fA-F]{32})\s*$|\b([0-9a-fA-F]{8}:[0-9a-fA-F]{32})\b`)
	reAlertsInUa = regexp.MustCompile(`(?:Bearer\s+|token=)([0-9a-fA-F]{40,64})\b`)
)

func parseAlertKeys(text string) (k alertKeys) {
	if m := reUaAlarm.FindStringSubmatch(text); m != nil {
		k.UaAlarm = m[1] + m[2]
	}
	if m := reAlertsInUa.FindStringSubmatch(text); m != nil {
		k.AlertsInUa = m[1]
	}
	return
}

var reDriveFile = regexp.MustCompile(`^https://drive\.google\.com/(?:file/d/|open\?id=|uc\?(?:export=download&)?id=)([\w-]{20,})`)

// keysText достаёт текст с ключами: сам текст, ссылка https (в том числе «Поделиться»
// Google Диска) или путь к файлу.
func keysText(src string) (string, error) {
	src = strings.TrimSpace(src)
	switch {
	case src == "":
		return "", errors.New("скопируйте текст ключей")
	case parseAlertKeys(src) != alertKeys{}:
		return src, nil
	case strings.HasPrefix(src, "https://") && !strings.ContainsAny(src, " \r\n"):
		if m := reDriveFile.FindStringSubmatch(src); m != nil {
			src = "https://drive.google.com/uc?export=download&id=" + m[1]
		}
		b, err := httpGet(src, "")
		if err != nil {
			return "", errors.New("ссылка недоступна")
		}
		return string(b), nil
	case strings.ContainsAny(src, "\r\n"):
		return "", errors.New("в тексте нет ключей")
	}
	b, err := os.ReadFile(strings.Trim(src, `"`))
	if err != nil {
		return "", errors.New("файл не найден")
	}
	return string(b), nil
}

func importAlertKeys(src string) error {
	text, err := keysText(src)
	if err != nil {
		return err
	}
	k := parseAlertKeys(text)
	if k == (alertKeys{}) {
		if s := strings.TrimSpace(src); strings.HasPrefix(s, "http") {
			return errors.New("ссылка закрыта, откройте файл") // приватный доступ → страница входа
		}
		return errors.New("в тексте нет ключей")
	}
	j, _ := json.Marshal(k)
	if j, err = dpapi(pProtectData, j); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(alertKeysPath()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(alertKeysPath(), j, 0o600)
}

// keysFromClipboard — пункт меню: скопировали ссылку или сами ключи — и добавили.
func keysFromClipboard() {
	text := clipboardText()
	setNotice("Загрузка ключей…")
	go func() {
		if err := importAlertKeys(text); err != nil {
			setNotice("Ключи: " + err.Error())
			return
		}
		setNotice("Ключи сохранены")
		alertMu.Lock()
		alertNext = time.Time{} // сразу опросить свой источник
		alertMu.Unlock()
	}()
}

var (
	pOpenClipboard    = user32.NewProc("OpenClipboard")
	pCloseClipboard   = user32.NewProc("CloseClipboard")
	pGetClipboardData = user32.NewProc("GetClipboardData")
	pGlobalLock       = kernel32.NewProc("GlobalLock")
	pGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	pGlobalSize       = kernel32.NewProc("GlobalSize")
	pRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
)

func clipboardText() string {
	if call(pOpenClipboard, winHwnd) == 0 {
		return ""
	}
	defer call(pCloseClipboard)
	h := call(pGetClipboardData, 13 /*CF_UNICODETEXT*/)
	n := call(pGlobalSize, h) / 2
	if h == 0 || n == 0 || n > 1<<16 {
		return ""
	}
	p := call(pGlobalLock, h)
	if p == 0 {
		return ""
	}
	defer call(pGlobalUnlock, h)
	buf := make([]uint16, n)
	call(pRtlMoveMemory, uintptr(unsafe.Pointer(&buf[0])), p, n*2)
	return syscall.UTF16ToString(buf)
}
