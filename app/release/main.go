// Утилита выпуска обновлений программы «Свет» (сама программа её не содержит).
//
//	go run ./release keygen
//	    один раз: создаёт ключ подписи в %USERPROFILE%\.svet-release\ed25519.key
//	    и печатает открытый ключ — его вписывают в update.go (updPubKey).
//	    СЕКРЕТНЫЙ КЛЮЧ НЕ ТЕРЯТЬ И НИКОМУ НЕ ДАВАТЬ: без него не выпустить обновление,
//	    с ним — можно подсунуть любой exe всем пользователям.
//
//	go run ./release sign -repo владелец/репозиторий [-mandatory] -ru "…" -uk "…" -en "…" Свет.exe
//	    кладёт в dist\ Svet.exe и подписанный latest.json; версию берёт у самого exe (--version).
//	    Потом: gh release create vX.Y dist\Svet.exe dist\latest.json --title "Свет X.Y" --notes "…"
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Payload — то, что подписывается; программа сверяет подпись до того, как чему-то верить.
type Payload struct {
	Version   string            `json:"version"`
	URL       string            `json:"url"`
	Size      int64             `json:"size"`
	SHA256    string            `json:"sha256"`
	Mandatory bool              `json:"mandatory"`
	Notes     map[string]string `json:"notes"`
	DLLURL    string            `json:"dll_url,omitempty"`
	DLLSHA    string            `json:"dll_sha256,omitempty"`
	DLLSize   int64             `json:"dll_size,omitempty"`
	Modules   map[string]Module `json:"modules,omitempty"`
	// Виджет-монитор (Монітор.exe). Ассет релиза называется ASCII-именем Monitor.exe
	// (без кириллицы в URL); программа кладёт его рядом с собой как Монітор.exe.
	MonURL  string `json:"mon_url,omitempty"`
	MonSHA  string `json:"mon_sha256,omitempty"`
	MonSize int64  `json:"mon_size,omitempty"`
}

// Module — одна DLL в манифесте. Старые клиенты смотрят только dll_* (это svetstat).
type Module struct {
	Filename string            `json:"filename"`
	Version  string            `json:"version"`
	SHA256   string            `json:"sha256"`
	URL      string            `json:"url"`
	Size     int64             `json:"size,omitempty"`
	Notes    map[string]string `json:"notes,omitempty"`
}

func keyPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".svet-release", "ed25519.key")
}

func die(f string, a ...any) {
	fmt.Fprintf(os.Stderr, f+"\n", a...)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 2 {
		die("команды: keygen | sign")
	}
	switch os.Args[1] {
	case "keygen":
		p := keyPath()
		if b, err := os.ReadFile(p); err == nil {
			k := ed25519.PrivateKey(b)
			fmt.Println("ключ уже есть:", p)
			fmt.Println("открытый ключ:", base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey)))
			return
		}
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			die("%v", err)
		}
		os.MkdirAll(filepath.Dir(p), 0700)
		if err := os.WriteFile(p, priv, 0600); err != nil {
			die("%v", err)
		}
		fmt.Println("секретный ключ:", p)
		fmt.Println("открытый ключ:", base64.StdEncoding.EncodeToString(pub))
	case "sign":
		fs := flag.NewFlagSet("sign", flag.ExitOnError)
		repo := fs.String("repo", "", "владелец/репозиторий на GitHub")
		mand := fs.Bool("mandatory", false, "важное обновление — ставить сразу")
		ru, uk, en := fs.String("ru", "", "что нового (рус)"), fs.String("uk", "", "що нового (укр)"), fs.String("en", "", "what's new")
		tag := fs.String("tag", "", "тег релиза (по умолчанию v<версия>); для отдельного обновления DLL")
		dllPath := fs.String("dll", "", "путь к svetstat.dll (пусто — найти рядом)")
		monPath := fs.String("monitor", "", "путь к Монітор.exe (пусто — найти рядом; не найден — пропустить)")
		alertPath := fs.String("alert", "", "путь к svetalert.dll")
		guardPath := fs.String("guard", "", "путь к svetguard.dll")
		protectPath := fs.String("protect", "", "путь к svetprotect.dll")
		fs.Parse(os.Args[2:])
		if fs.NArg() != 1 || *repo == "" {
			die("нужно: sign -repo владелец/репозиторий [флаги] Свет.exe")
		}
		priv, err := os.ReadFile(keyPath())
		if err != nil || len(priv) != ed25519.PrivateKeySize {
			die("нет ключа подписи (%s) — сначала keygen", keyPath())
		}
		exe := fs.Arg(0)
		if abs, e := filepath.Abs(exe); e == nil {
			exe = abs // exec не ищет exe в текущей папке — берём полный путь
		}
		out, err := exec.Command(exe, "--version").Output()
		ver := strings.TrimSpace(string(out))
		if err != nil || ver == "" {
			die("exe не сказал свою версию (--version): %v", err)
		}
		body, err := os.ReadFile(exe)
		if err != nil {
			die("%v", err)
		}
		t := *tag
		if t == "" {
			t = "v" + ver
		}
		notes := map[string]string{"ru": *ru, "uk": *uk, "en": *en}
		want := []struct{ id, flag, file string }{
			{"svetstat", *dllPath, "svetstat.dll"},
			{"svetalert", *alertPath, "svetalert.dll"},
			{"svetguard", *guardPath, "svetguard.dll"},
			{"svetprotect", *protectPath, "svetprotect.dll"},
		}
		found := map[string][]byte{}
		for _, w := range want {
			p := locateDLL(w.file, w.flag, exe)
			if p == "" {
				if w.id == "svetstat" {
					die("нет svetstat.dll — положите рядом с exe или укажите -dll")
				}
				continue
			}
			b, err := os.ReadFile(p)
			if err != nil {
				die("%s: %v", w.file, err)
			}
			found[w.id] = b
		}
		sum := sha256.Sum256(body)
		p := Payload{
			Version: ver, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]), Mandatory: *mand,
			URL:   fmt.Sprintf("https://github.com/%s/releases/download/%s/Svet.exe", *repo, t),
			Notes: notes, Modules: map[string]Module{},
		}
		if b, ok := found["svetstat"]; ok {
			dsum := sha256.Sum256(b)
			p.DLLURL = fmt.Sprintf("https://github.com/%s/releases/download/%s/svetstat.dll", *repo, t)
			p.DLLSHA = hex.EncodeToString(dsum[:])
			p.DLLSize = int64(len(b))
		}
		var names []string
		for _, w := range want {
			b, ok := found[w.id]
			if !ok {
				continue
			}
			dsum := sha256.Sum256(b)
			p.Modules[w.id] = Module{
				Filename: w.file, Version: rcVersion(w.file, filepath.Dir(exe)), SHA256: hex.EncodeToString(dsum[:]),
				URL:  fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", *repo, t, w.file),
				Size: int64(len(b)), Notes: notes,
			}
			names = append(names, w.file)
		}
		// Виджет-монитор: если Монітор.exe лежит рядом (или указан -monitor), включаем
		// его в манифест и кладём в dist под ASCII-именем Monitor.exe.
		var monBody []byte
		if mp := locateDLL("Монітор.exe", *monPath, exe); mp != "" {
			mb, err := os.ReadFile(mp)
			if err != nil {
				die("Монітор.exe: %v", err)
			}
			msum := sha256.Sum256(mb)
			p.MonURL = fmt.Sprintf("https://github.com/%s/releases/download/%s/Monitor.exe", *repo, t)
			p.MonSHA = hex.EncodeToString(msum[:])
			p.MonSize = int64(len(mb))
			monBody = mb
		}
		pj, _ := json.Marshal(p)
		sig := ed25519.Sign(ed25519.PrivateKey(priv), pj)
		lj, _ := json.MarshalIndent(map[string]string{
			"payload": base64.StdEncoding.EncodeToString(pj),
			"sig":     base64.StdEncoding.EncodeToString(sig),
		}, "", "  ")
		os.MkdirAll("dist", 0755)
		if err := os.WriteFile(filepath.Join("dist", "Svet.exe"), body, 0644); err != nil {
			die("%v", err)
		}
		for id, b := range found {
			name := id + ".dll"
			if err := os.WriteFile(filepath.Join("dist", name), b, 0644); err != nil {
				die("%v", err)
			}
			if !bytes.Equal(b, mustRead(filepath.Join("dist", name))) {
				die("dist/%s записался не так", name)
			}
		}
		if monBody != nil {
			if err := os.WriteFile(filepath.Join("dist", "Monitor.exe"), monBody, 0644); err != nil {
				die("%v", err)
			}
			if !bytes.Equal(monBody, mustRead(filepath.Join("dist", "Monitor.exe"))) {
				die("dist/Monitor.exe записался не так")
			}
		}
		os.WriteFile(filepath.Join("dist", "latest.json"), lj, 0644)
		if !bytes.Equal(body, mustRead(filepath.Join("dist", "Svet.exe"))) {
			die("dist записался не так")
		}
		mon := "нет"
		if monBody != nil {
			mon = fmt.Sprintf("%d Б sha %s", len(monBody), p.MonSHA[:16])
		}
		fmt.Printf("готово: версия %s, тег %s, exe %d Б sha %s, модули %s, монитор %s\n", ver, t, len(body), p.SHA256[:16], strings.Join(names, ", "), mon)
		fmt.Printf("выложить: gh release create %s dist\\Svet.exe dist\\svetstat.dll dist\\svetalert.dll dist\\svetguard.dll dist\\svetprotect.dll dist\\latest.json --repo %s --title \"Свет %s\" --notes %q\n", t, *repo, ver, *ru)
	case "widget":
		// Независимый выпуск лёгкого виджета «Світло». Подписывает widget.json и
		// кладёт его рядом с Widget.exe в dist-widget. Тег фиксированный («widget»),
		// чтобы URL манифеста не зависел от релизов Свет: обновления развязаны.
		fs := flag.NewFlagSet("widget", flag.ExitOnError)
		repo := fs.String("repo", "PowerGear2024/svet", "владелец/репозиторий на GitHub")
		tag := fs.String("tag", "widget", "фиксированный тег релиза виджета")
		ru, uk, en := fs.String("ru", "", "что нового (рус)"), fs.String("uk", "", "що нового (укр)"), fs.String("en", "", "what's new")
		fs.Parse(os.Args[2:])
		if fs.NArg() != 1 {
			die("нужно: widget -repo владелец/репозиторий [флаги] Widget.exe")
		}
		priv, err := os.ReadFile(keyPath())
		if err != nil || len(priv) != ed25519.PrivateKeySize {
			die("нет ключа подписи (%s) — сначала keygen", keyPath())
		}
		exe := fs.Arg(0)
		if abs, e := filepath.Abs(exe); e == nil {
			exe = abs
		}
		out, err := exec.Command(exe, "--version").Output()
		ver := strings.TrimSpace(string(out))
		if err != nil || ver == "" {
			die("Widget.exe не сказал версию (--version): %v", err)
		}
		body, err := os.ReadFile(exe)
		if err != nil {
			die("%v", err)
		}
		sum := sha256.Sum256(body)
		wp := struct {
			Version string            `json:"version"`
			URL     string            `json:"url"`
			Size    int64             `json:"size"`
			SHA256  string            `json:"sha256"`
			Notes   map[string]string `json:"notes"`
		}{
			Version: ver, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]),
			URL:   fmt.Sprintf("https://github.com/%s/releases/download/%s/Widget.exe", *repo, *tag),
			Notes: map[string]string{"ru": *ru, "uk": *uk, "en": *en},
		}
		pj, _ := json.Marshal(wp)
		sig := ed25519.Sign(ed25519.PrivateKey(priv), pj)
		lj, _ := json.MarshalIndent(map[string]string{
			"payload": base64.StdEncoding.EncodeToString(pj),
			"sig":     base64.StdEncoding.EncodeToString(sig),
		}, "", "  ")
		os.MkdirAll("dist-widget", 0755)
		if err := os.WriteFile(filepath.Join("dist-widget", "Widget.exe"), body, 0644); err != nil {
			die("%v", err)
		}
		if !bytes.Equal(body, mustRead(filepath.Join("dist-widget", "Widget.exe"))) {
			die("dist-widget/Widget.exe записался не так")
		}
		os.WriteFile(filepath.Join("dist-widget", "widget.json"), lj, 0644)
		fmt.Printf("готово: виджет %s, тег %s, exe %d Б sha %s\n", ver, *tag, len(body), wp.SHA256[:16])
		fmt.Printf("выложить: gh release create %s dist-widget\\Widget.exe dist-widget\\widget.json --repo %s --title \"Світло · Віджет %s\" --notes %q\n", *tag, *repo, ver, *ru)
	default:
		die("команды: keygen | sign | widget")
	}
}

func mustRead(p string) []byte {
	b, _ := os.ReadFile(p)
	return b
}

func locateDLL(name, explicit, exe string) string {
	if explicit != "" {
		if st, err := os.Stat(explicit); err == nil && !st.IsDir() {
			return explicit
		}
		return ""
	}
	dir := filepath.Dir(exe)
	for _, p := range []string{name, filepath.Join(dir, name), filepath.Join("dist", name)} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func rcVersion(dllName, exeDir string) string {
	base := strings.TrimSuffix(dllName, ".dll")
	cands := []string{
		filepath.Join(base, base+".rc"),
		filepath.Join(exeDir, base+".rc"),
		filepath.Join(exeDir, base, base+".rc"),
		base + ".rc",
	}
	for _, p := range cands {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		s := string(b)
		const key = `VALUE "FileVersion", "`
		if i := strings.Index(s, key); i >= 0 {
			rest := s[i+len(key):]
			if j := strings.Index(rest, `"`); j > 0 {
				return rest[:j]
			}
		}
	}
	return "1.0.0"
}
