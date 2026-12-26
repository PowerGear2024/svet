// genwidgetico — значок и ресурс версии для лёгкого виджета «Світло».
//
//	go run ./tools/genwidgetico   (из папки app)
//
// Рисует фирменную молнию (svet/boltart) во всех размерах и собирает
// ../widget/app.ico и ../widget/rsrc_windows_amd64.syso (линковщик Go вшивает
// его в Widget.exe). Внешние утилиты не нужны.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/png"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"svet/boltart"
)

const outDir = "../widget"

// Версия берётся из ЕДИНОГО источника — wgtVer в ../widget/update.go, чтобы
// свойства exe (FileVersion/ProductVersion) не отставали от кода (раньше ресурс
// застревал на 1.4.1, пока код шёл дальше).
var (
	verMajor, verMinor, verPatch int
	verText                      string
	manifestXML                  string
	verStrings                   [][2]string
)

// wgtVerRe — вытаскивает номер версии из строки `wgtVer = "1.4.17"`.
var wgtVerRe = regexp.MustCompile(`wgtVer\s*=\s*"([^"]+)"`)

func readWgtVer() string {
	if b, err := os.ReadFile("../widget/update.go"); err == nil {
		if m := wgtVerRe.FindSubmatch(b); m != nil {
			return string(m[1])
		}
	}
	panic("не удалось прочитать wgtVer из ../widget/update.go")
}

func setupVersion() {
	verText = readWgtVer()
	p := strings.Split(verText, ".")
	part := func(i int) int {
		if i < len(p) {
			n, _ := strconv.Atoi(p[i])
			return n
		}
		return 0
	}
	verMajor, verMinor, verPatch = part(0), part(1), part(2)
	// manifest — обычный десктоп-манифест: запуск без прав админа, Windows 8–11.
	// Делает exe «нормальной» программой и снижает ложные срабатывания антивирусов.
	// DPI тут не задаём — его ставит setupDPI() на старте (PerMonitorV2).
	manifestXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="Svet.Widget" version="` + verText + `.0" processorArchitecture="amd64"/>
  <description>Світло · Віджет — графіки відключень</description>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security><requestedPrivileges>
      <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
    </requestedPrivileges></security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
      <supportedOS Id="{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}"/>
    </application>
  </compatibility>
</assembly>`
	verStrings = [][2]string{
		{"FileDescription", "Світло · Віджет — графіки відключень"},
		{"ProductName", "Світло · Віджет"},
		{"CompanyName", "Проект «Свет»"},
		{"LegalCopyright", "© 2026 Проект «Свет»"},
		{"Comments", "Лёгкий виджет графиков отключений: статус, шкала, темы, прозрачность"},
		{"FileVersion", verText + ".0"},
		{"ProductVersion", verText},
		{"InternalName", "Widget"},
		{"OriginalFilename", "Widget.exe"},
	}
}

var sizes = []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}

func main() {
	setupVersion()
	fmt.Println("версия ресурса:", verText)
	var imgs [][]byte
	for _, s := range sizes {
		var b bytes.Buffer
		png.Encode(&b, boltart.App(s))
		imgs = append(imgs, b.Bytes())
	}
	must(os.WriteFile(outDir+"/app.ico", icoFile(imgs), 0644))
	must(os.WriteFile(outDir+"/rsrc_windows_amd64.syso", coff(imgs), 0644))
	fmt.Println("ok:", outDir+"/app.ico,", outDir+"/rsrc_windows_amd64.syso")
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
	rs = append(rs, res{14, 1, 0x0409, grp.Bytes()}, res{16, 1, 0x0409, versionInfo()},
		res{24, 1, 0x0409, []byte(manifestXML)}) // 24 = RT_MANIFEST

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
	binary.Write(&b, le, uint16(0x8664))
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
		binary.Write(&b, le, uint16(3))
	}
	b.Write([]byte(".rsrc\x00\x00\x00"))
	binary.Write(&b, le, uint32(0))
	binary.Write(&b, le, int16(1))
	binary.Write(&b, le, uint16(0))
	b.Write([]byte{3, 0})
	binary.Write(&b, le, uint32(4))
	return b.Bytes()
}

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
	ms := uint32(verMajor)<<16 | uint32(verMinor)
	ls := uint32(verPatch) << 16 // патч в младшем слове, чтобы ресурс показывал 1.4.17, а не 1.4
	binary.Write(&fixed, le, []uint32{
		0xFEEF04BD, 0x00010000,
		ms, ls, ms, ls,
		0x3F, 0,
		0x40004, 1, 0,
		0, 0,
	})
	var strs [][]byte
	for _, kv := range verStrings {
		strs = append(strs, node(kv[0], wz(kv[1]), uint16(len(utf16.Encode([]rune(kv[1])))+1), true))
	}
	st := node("040904B0", nil, 0, false, strs...)
	stringTable := node("StringFileInfo", nil, 0, false, st)
	var varChild bytes.Buffer
	binary.Write(&varChild, le, [2]uint16{0x0409, 0x04B0})
	varInfo := node("VarFileInfo", nil, 0, false, node("Translation", varChild.Bytes(), 4, false))
	return node("VS_VERSION_INFO", fixed.Bytes(), 52, false, stringTable, varInfo)
}
