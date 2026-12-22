package main

// Личные ключи API тревог. В код и в exe они не попадают: репозиторий открыт, и
// спрятать ключ рядом с расшифровщиком нельзя. Владелец один раз импортирует их
// из текстового файла:
//   Widget.exe --import-alert-keys "C:\путь\alerts-api-keys.txt"
// Дальше они лежат зашифрованными DPAPI — открыть может только эта учётная запись
// Windows на этом ПК, а расшифровываются в момент запроса.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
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

func importAlertKeys(file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	k := parseAlertKeys(string(b))
	if k == (alertKeys{}) {
		return errors.New("в файле не найдено ключей")
	}
	j, _ := json.Marshal(k)
	if j, err = dpapi(pProtectData, j); err != nil {
		return err
	}
	return os.WriteFile(alertKeysPath(), j, 0o600)
}
