package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"unicode/utf8"
)

// Файлы данных на диске: 8 байт «SVETENC1» и блоб DPAPI (на Windows) либо
// тестовый блоб (остальные ОС). Открытый JSON в блокноте не виден. Правка
// блоба ломает расшифровку — такой файл не принимаем. Старый открытый JSON
// или TSV читаем один раз и сразу переписываем уже в конверте.

const sealMagic = "SVETENC1"

var errTampered = errors.New("файл данных изменён вручную")

type storeKind int

const (
	kindJSON storeKind = iota
	kindTSV
	kindText
)

func sealBytes(plain []byte) ([]byte, error) {
	blob, err := protect(plain)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(sealMagic)+len(blob))
	out = append(out, sealMagic...)
	out = append(out, blob...)
	return out, nil
}

func openSeal(data []byte) ([]byte, error) {
	if len(data) < len(sealMagic) || string(data[:len(sealMagic)]) != sealMagic {
		return nil, errTampered
	}
	return unprotect(data[len(sealMagic):])
}

// writeSecure пишет атомарно: соседний «.tmp», затем переименование поверх.
func writeSecure(path string, plain []byte) error {
	sealed, err := sealBytes(plain)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dirOf(path), 0755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			if i == 0 {
				return path[:1]
			}
			return path[:i]
		}
	}
	return "."
}

// readSecure возвращает открытый текст. legacy — файл ещё без конверта,
// его нужно сразу переписать. Ошибка — файла нет, либо конверт повреждён
// (тогда открытый текст не отдаём).
func readSecure(path string, kind storeKind) (plain []byte, legacy bool, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	if bytes.HasPrefix(b, []byte(sealMagic)) {
		p, uerr := unprotect(b[len(sealMagic):])
		if uerr != nil {
			return nil, false, errTampered
		}
		return p, false, nil
	}
	if !legacyPlain(b, kind) {
		return nil, false, errTampered
	}
	return b, true, nil
}

func legacyPlain(b []byte, kind storeKind) bool {
	if len(b) == 0 || bytes.Contains(b, []byte{0}) || !utf8.Valid(b) {
		return false
	}
	t := bytes.TrimSpace(b)
	if len(t) == 0 {
		return false
	}
	switch kind {
	case kindJSON:
		return t[0] == '{' || t[0] == '['
	case kindTSV:
		return looksUsageTSV(t)
	case kindText:
		return true
	default:
		return false
	}
}

func looksUsageTSV(t []byte) bool {
	line := t
	if i := bytes.IndexByte(t, '\n'); i >= 0 {
		line = t[:i]
	}
	line = bytes.TrimRight(line, "\r")
	if bytes.HasPrefix(line, []byte("#\t")) {
		return true
	}
	return len(line) >= 2 && (line[0] == 'a' || line[0] == 'g' || line[0] == 's') && line[1] == '\t'
}

func readJSONFile(path string, v any) bool {
	b, legacy, err := readSecure(path, kindJSON)
	if err != nil || json.Unmarshal(b, v) != nil {
		return false
	}
	if legacy {
		writeJSONFile(path, v)
	}
	return true
}

func writeJSONFile(path string, v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return
	}
	_ = writeSecure(path, b)
}

// readUsageFile читает день статистики. Битый конверт — пусто, без паники.
// Старый TSV сразу переписывается в SVETENC1.
func readUsageFile(path string) []byte {
	b, legacy, err := readSecure(path, kindTSV)
	if err != nil {
		return nil
	}
	if legacy {
		_ = writeSecure(path, b)
	}
	return b
}
