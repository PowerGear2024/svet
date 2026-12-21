package main

// Авто-обновление виджета через GitHub — НЕЗАВИСИМО от основной программы «Свет».
// Отдельный подписанный манифест widget.json на фиксированном теге «widget»
// (собственный URL, свои версии). Проверяем подпись Ed25519 тем же открытым
// ключом проекта, затем SHA-256 файла, и подменяем exe с перезапуском.
// Приватный ключ здесь не нужен и никогда не хранится.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var updMu sync.Mutex

// trustedHost — ссылку на файл принимаем только с доменов GitHub (куда ведёт
// подписанный манифест и его редиректы). Защита от подмены адреса загрузки.
func trustedHost(u string) bool {
	for _, p := range []string{
		"https://github.com/",
		"https://objects.githubusercontent.com/",
		"https://release-assets.githubusercontent.com/",
		"https://raw.githubusercontent.com/",
	} {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}

const (
	wgtVer    = "1.1.5"
	updRepo   = "PowerGear2024/svet"
	updPubKey = "9BCIVb+y62NZdR/WUlupA2GpkRkpbSIW43/QL1sbDqk="
	updMaxExe = 64 << 20
	// Фиксированный URL манифеста виджета — не зависит от релизов Свет.
	widgetManifest = "https://github.com/" + updRepo + "/releases/download/widget/widget.json"
)

type wpayload struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
}

func verNewer(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func checkUpdate(manual bool) {
	defer func() { _ = recover() }()
	if !updMu.TryLock() { // одно обновление за раз (старт + таймер не пересекаются)
		return
	}
	defer updMu.Unlock()
	if manual {
		setNotice("Проверка обновлений…")
	}
	fail := func(msg string) {
		if manual {
			setNotice(msg)
		}
	}
	raw, err := httpGet(widgetManifest, "")
	if err != nil {
		fail("Нет связи с сервером")
		return
	}
	var env struct{ Payload, Sig string }
	if json.Unmarshal(raw, &env) != nil {
		fail("Ошибка проверки")
		return
	}
	pj, e1 := base64.StdEncoding.DecodeString(env.Payload)
	sig, e2 := base64.StdEncoding.DecodeString(env.Sig)
	pub, _ := base64.StdEncoding.DecodeString(updPubKey)
	if e1 != nil || e2 != nil || len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, pj, sig) {
		fail("Подпись неверна")
		return
	}
	var p wpayload
	if json.Unmarshal(pj, &p) != nil {
		fail("Ошибка проверки")
		return
	}
	if !verNewer(p.Version, wgtVer) {
		fail("Последняя версия: " + wgtVer)
		return
	}
	if len(p.SHA256) != 64 || p.Size <= 0 || p.Size > updMaxExe || !trustedHost(p.URL) {
		fail("Обновление недоступно")
		return
	}
	if manual {
		setNotice("Загрузка " + p.Version + "…")
	}
	body, err := httpGet(p.URL, "")
	if err != nil {
		fail("Не удалось скачать")
		return
	}
	sum := sha256.Sum256(body)
	if int64(len(body)) != p.Size || !strings.EqualFold(hex.EncodeToString(sum[:]), p.SHA256) {
		fail("Файл повреждён")
		return
	}
	swapSelf(body)
}

// swapSelf заменяет текущий exe проверенным новым и перезапускает его.
func swapSelf(body []byte) {
	exe := selfExe()
	if exe == "" {
		return
	}
	nw, old := exe+".new", exe+".old"
	if os.WriteFile(nw, body, 0o755) != nil {
		return
	}
	os.Remove(old)
	if os.Rename(exe, old) != nil { // работающий exe переименовать можно
		os.Remove(nw)
		return
	}
	if os.Rename(nw, exe) != nil {
		os.Rename(old, exe)
		return
	}
	_, _ = os.StartProcess(exe, []string{exe, "--relaunch"}, &os.ProcAttr{Files: []*os.File{nil, nil, nil}})
	time.Sleep(200 * time.Millisecond)
	os.Exit(0)
}
