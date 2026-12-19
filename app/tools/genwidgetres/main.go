// genwidgetres — значок в стиле виджета и ресурс Windows для установщика монитора.
//
//	go run ./tools/genwidgetres
//
// Создаёт ../installer/rsrc_windows_amd64.syso (значок-молния + сведения о версии,
// линковщик Go вшивает его в exe установщика) и ../installer/assets/icon.ico —
// тот же значок отдельным файлом, установщик кладёт его рядом с виджетом, чтобы
// ярлык на рабочем столе был красивым. Внешние утилиты не нужны.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"unicode/utf16"

	"svet/boltart"
)

var sizes = []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}

// сведения о версии установщика.
var verStrings = [][2]string{
	{"FileDescription", "Свет — встановлення"},
	{"ProductName", "Свет · графіки відключень світла"},
	{"CompanyName", "Проект «Свет»"},
	{"LegalCopyright", "© 2026 Проект «Свет»"},
	{"Comments", "Встановлення програми «Свет»: графіки відключень світла, віджет-монітор системи"},
	{"FileVersion", "2.27.0.0"},
	{"ProductVersion", "2.27"},
	{"InternalName", "SvetSetup"},
	{"OriginalFilename", "Свет-Setup.exe"},
}

const verMajor, verMinor = 2, 27

func main() {
	var imgs [][]byte
	for _, s := range sizes {
		var b bytes.Buffer
		if err := png.Encode(&b, boltart.Mon(s)); err != nil {
			panic(err)
		}
		imgs = append(imgs, b.Bytes())
	}
	outDir := filepath.Join("..", "installer")
	must(os.MkdirAll(outDir, 0755))
	must(os.WriteFile(filepath.Join(outDir, "rsrc_windows_amd64.syso"), coff(imgs), 0644))

	// значок для ярлыка «Свет» — настоящий значок программы (как у Свет.exe),
	// отдельным .ico, чтобы ярлык всегда отображался чётко и сразу.
	var app [][]byte
	for _, s := range sizes {
		var b bytes.Buffer
		if err := png.Encode(&b, boltart.App(s)); err != nil {
			panic(err)
		}
		app = append(app, b.Bytes())
	}
	assets := filepath.Join(outDir, "assets")
	must(os.MkdirAll(assets, 0755))
	must(os.WriteFile(filepath.Join(assets, "svet.ico"), icoFile(app), 0644))
	fmt.Println("ok: installer/rsrc_windows_amd64.syso, installer/assets/svet.ico")
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func dim(s int) byte {
	if s >= 256 {
		return 0
	}
	return byte(s)
}

// icoFile — обычный .ico с PNG-кадрами.
func icoFile(imgs [][]byte) []byte {
	var b bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&b, le, [3]uint16{0, 1, uint16(len(imgs))})
	off := 6 + 16*len(imgs)
	for i, d := range imgs {
		b.Write([]byte{dim(sizes[i]), dim(sizes[i]), 0, 0})
		binary.Write(&b, le, [2]uint16{1, 32})
		binary.Write(&b, le, [2]uint32{uint32(len(d)), uint32(off)})
		off += len(d)
	}
	for _, d := range imgs {
		b.Write(d)
	}
	return b.Bytes()
}

// ---------- сведения о версии (VS_VERSIONINFO) ----------

func node(key string, value []byte, valueLen uint16, text bool, children ...[]byte) []byte {
	le := binary.LittleEndian
	var b bytes.Buffer
	b.Write([]byte{0, 0})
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
		0xFEEF04BD, 0x00010000,
		ms, 0, ms, 0,
		0x3F, 0,
		0x40004, 1, 0,
		0, 0,
	})
	var strs [][]byte
	for _, kv := range verStrings {
		strs = append(strs, node(kv[0], wz(kv[1]), uint16(len(utf16.Encode([]rune(kv[1])))+1), true))
	}
	table := node("041904B0", nil, 0, true, strs...) // русский/укр, Юникод
	sfi := node("StringFileInfo", nil, 0, true, table)
	tr := make([]byte, 4)
	le.PutUint16(tr, 0x0419)
	le.PutUint16(tr[2:], 0x04B0)
	vfi := node("VarFileInfo", nil, 0, true, node("Translation", tr, 4, false))
	return node("VS_VERSION_INFO", fixed.Bytes(), uint16(fixed.Len()), false, sfi, vfi)
}

// ---------- COFF-объект с секцией .rsrc ----------

type res struct {
	typ, id uint32
	lang    uint32
	data    []byte
}

func coff(imgs [][]byte) []byte {
	le := binary.LittleEndian
	n := len(imgs)

	var grp bytes.Buffer
	binary.Write(&grp, le, [3]uint16{0, 1, uint16(n)})
	for i, d := range imgs {
		grp.Write([]byte{dim(sizes[i]), dim(sizes[i]), 0, 0})
		binary.Write(&grp, le, [2]uint16{1, 32})
		binary.Write(&grp, le, uint32(len(d)))
		binary.Write(&grp, le, uint16(i+1))
	}
	var rs []res
	for i, d := range imgs {
		rs = append(rs, res{3, uint32(i + 1), 0x0409, d})
	}
	rs = append(rs, res{14, 1, 0x0409, grp.Bytes()}, res{16, 1, 0x0419, versionInfo()})

	var types []uint32
	byType := map[uint32][]res{}
	for _, r := range rs {
		if byType[r.typ] == nil {
			types = append(types, r.typ)
		}
		byType[r.typ] = append(byType[r.typ], r)
	}

	const dirH, ent, dataE = 16, 8, 16
	root := 0
	o := root + dirH + len(types)*ent
	typeDir := map[uint32]int{}
	for _, t := range types {
		typeDir[t] = o
		o += dirH + len(byType[t])*ent
	}
	lang0 := o
	o += len(rs) * (dirH + ent)
	data0 := o
	o += len(rs) * dataE
	blobOff := make([]int, len(rs))
	for i, r := range rs {
		o = (o + 7) &^ 7
		blobOff[i] = o
		o += len(r.data)
	}
	sec := make([]byte, (o+7)&^7)
	dir := func(at, ids int) { le.PutUint16(sec[at+14:], uint16(ids)) }
	entry := func(at int, id uint32, off int, sub bool) {
		le.PutUint32(sec[at:], id)
		v := uint32(off)
		if sub {
			v |= 0x80000000
		}
		le.PutUint32(sec[at+4:], v)
	}
	dir(root, len(types))
	for i, t := range types {
		entry(root+dirH+i*ent, t, typeDir[t], true)
	}
	var relocs []int
	k := 0
	for _, t := range types {
		td := typeDir[t]
		dir(td, len(byType[t]))
		for j, r := range byType[t] {
			ld := lang0 + k*(dirH+ent)
			entry(td+dirH+j*ent, r.id, ld, true)
			dir(ld, 1)
			entry(ld+dirH, r.lang, data0+k*dataE, false)
			de := data0 + k*dataE
			le.PutUint32(sec[de:], uint32(blobOff[k]))
			le.PutUint32(sec[de+4:], uint32(len(r.data)))
			relocs = append(relocs, de)
			copy(sec[blobOff[k]:], r.data)
			k++
		}
	}

	var b bytes.Buffer
	const fileH, secH = 20, 40
	rawPtr := fileH + secH
	relPtr := rawPtr + len(sec)
	symPtr := relPtr + len(relocs)*10
	binary.Write(&b, le, uint16(0x8664)) // AMD64
	binary.Write(&b, le, uint16(1))
	binary.Write(&b, le, uint32(0))
	binary.Write(&b, le, uint32(symPtr))
	binary.Write(&b, le, uint32(1))
	binary.Write(&b, le, uint16(0))
	binary.Write(&b, le, uint16(0))
	b.Write([]byte(".rsrc\x00\x00\x00"))
	binary.Write(&b, le, [4]uint32{0, 0, uint32(len(sec)), uint32(rawPtr)})
	binary.Write(&b, le, [2]uint32{uint32(relPtr), 0})
	binary.Write(&b, le, [2]uint16{uint16(len(relocs)), 0})
	binary.Write(&b, le, uint32(0x40000040))
	b.Write(sec)
	for _, r := range relocs {
		binary.Write(&b, le, uint32(r))
		binary.Write(&b, le, uint32(0))
		binary.Write(&b, le, uint16(3)) // IMAGE_REL_AMD64_ADDR32NB
	}
	b.Write([]byte(".rsrc\x00\x00\x00"))
	binary.Write(&b, le, uint32(0))
	binary.Write(&b, le, int16(1))
	binary.Write(&b, le, uint16(0))
	b.Write([]byte{3, 0})
	binary.Write(&b, le, uint32(4))
	return b.Bytes()
}
