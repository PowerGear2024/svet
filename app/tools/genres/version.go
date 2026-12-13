package main

// Сведения о версии (вкладка «Подробно» в свойствах файла и имя в диспетчере задач).

import (
	"bytes"
	"encoding/binary"
	"unicode/utf16"
)

// Версия — держать равной appVer в ui.go.
const (
	verMajor, verMinor = 2, 15
	verText            = "2.15"
)

var verStrings = [][2]string{
	{"FileDescription", "Свет — графики отключений"},
	{"ProductName", "Свет · графики отключений света"},
	{"CompanyName", "Проект «Свет»"},
	{"LegalCopyright", "© 2026 Проект «Свет». Данные — Закарпатьеоблэнерго и Харьковоблэнерго"},
	{"Comments", "Ужгород и Харьков: отсчёт до отключения и включения, предупреждения, мини-виджет, учёт реальных отключений по ноутбуку и статистика"},
	{"FileVersion", verText + ".0.0"},
	{"ProductVersion", verText},
	{"InternalName", "Svet"},
	{"OriginalFilename", "Свет.exe"},
}

// node — узел VS_VERSIONINFO: длина, длина значения, тип, ключ, значение, дети (всё по 4 байта).
func node(key string, value []byte, valueLen uint16, text bool, children ...[]byte) []byte {
	le := binary.LittleEndian
	var b bytes.Buffer
	b.Write([]byte{0, 0}) // длина — позже
	binary.Write(&b, le, valueLen)
	typ := uint16(0)
	if text {
		typ = 1
	}
	binary.Write(&b, le, typ)
	b.Write(wz(key))
	pad4(&b)
	b.Write(value)
	for _, c := range children {
		pad4(&b)
		b.Write(c)
	}
	out := b.Bytes()
	le.PutUint16(out, uint16(len(out)))
	return out
}

func wz(s string) []byte {
	u := append(utf16.Encode([]rune(s)), 0)
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b
}

func pad4(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

func versionInfo() []byte {
	le := binary.LittleEndian
	var fixed bytes.Buffer
	ms := uint32(verMajor)<<16 | verMinor
	binary.Write(&fixed, le, []uint32{
		0xFEEF04BD, 0x00010000, // подпись, версия структуры
		ms, 0, ms, 0, // версия файла и продукта
		0x3F, 0, // маска флагов, флаги
		0x40004, 1, 0, // Windows NT, приложение
		0, 0, // дата
	})
	var strs [][]byte
	for _, kv := range verStrings {
		strs = append(strs, node(kv[0], wz(kv[1]), uint16(len(utf16.Encode([]rune(kv[1])))+1), true))
	}
	table := node("041904B0", nil, 0, true, strs...) // русский, Юникод
	sfi := node("StringFileInfo", nil, 0, true, table)
	tr := make([]byte, 4)
	le.PutUint16(tr, 0x0419)
	le.PutUint16(tr[2:], 0x04B0)
	vfi := node("VarFileInfo", nil, 0, true, node("Translation", tr, 4, false))
	return node("VS_VERSION_INFO", fixed.Bytes(), uint16(fixed.Len()), false, sfi, vfi)
}
