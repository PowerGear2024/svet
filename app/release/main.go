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
		dllPath := fs.String("dll", "svetstat.dll", "путь к svetstat.dll")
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
		dllBody, err := os.ReadFile(*dllPath)
		if err != nil {
			die("нет svetstat.dll (%s): %v", *dllPath, err)
		}
		t := *tag
		if t == "" {
			t = "v" + ver
		}
		sum := sha256.Sum256(body)
		dsum := sha256.Sum256(dllBody)
		p := Payload{
			Version: ver, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]), Mandatory: *mand,
			URL:     fmt.Sprintf("https://github.com/%s/releases/download/%s/Svet.exe", *repo, t),
			DLLURL:  fmt.Sprintf("https://github.com/%s/releases/download/%s/svetstat.dll", *repo, t),
			DLLSHA:  hex.EncodeToString(dsum[:]), DLLSize: int64(len(dllBody)),
			Notes: map[string]string{"ru": *ru, "uk": *uk, "en": *en},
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
		os.WriteFile(filepath.Join("dist", "svetstat.dll"), dllBody, 0644)
		os.WriteFile(filepath.Join("dist", "latest.json"), lj, 0644)
		if !bytes.Equal(body, mustRead(filepath.Join("dist", "Svet.exe"))) || !bytes.Equal(dllBody, mustRead(filepath.Join("dist", "svetstat.dll"))) {
			die("dist записался не так")
		}
		fmt.Printf("готово: версия %s, тег %s, exe %d Б sha %s, dll %d Б sha %s\n", ver, t, len(body), p.SHA256[:16], len(dllBody), p.DLLSHA[:16])
		fmt.Printf("выложить: gh release create %s dist\\Svet.exe dist\\svetstat.dll dist\\latest.json --repo %s --title \"Свет %s\" --notes %q\n", t, *repo, ver, *ru)
	default:
		die("команды: keygen | sign")
	}
}

func mustRead(p string) []byte {
	b, _ := os.ReadFile(p)
	return b
}
