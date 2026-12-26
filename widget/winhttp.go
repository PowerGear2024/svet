package main

// Загрузка по HTTPS средствами самой Windows (WinHTTP), без сетевого стека Go:
// так exe в разы меньше, а сертификаты и прокси берутся системные.

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	winhttp                 = syscall.NewLazyDLL("winhttp.dll")
	pWinHttpOpen            = winhttp.NewProc("WinHttpOpen")
	pWinHttpSetTimeouts     = winhttp.NewProc("WinHttpSetTimeouts")
	pWinHttpSetOption       = winhttp.NewProc("WinHttpSetOption")
	pWinHttpConnect         = winhttp.NewProc("WinHttpConnect")
	pWinHttpOpenRequest     = winhttp.NewProc("WinHttpOpenRequest")
	pWinHttpSendRequest     = winhttp.NewProc("WinHttpSendRequest")
	pWinHttpReceiveResponse = winhttp.NewProc("WinHttpReceiveResponse")
	pWinHttpQueryHeaders    = winhttp.NewProc("WinHttpQueryHeaders")
	pWinHttpReadData        = winhttp.NewProc("WinHttpReadData")
	pWinHttpCloseHandle     = winhttp.NewProc("WinHttpCloseHandle")
)

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) SvetApp/2.4"

// httpGet скачивает https-адрес; headers — строки «Имя: значение», разделённые \r\n.
func httpGet(url, headers string) ([]byte, error) {
	rest, ok := strings.CutPrefix(url, "https://")
	if !ok {
		return nil, fmt.Errorf("нужен https-адрес")
	}
	host, path := rest, "/"
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		host, path = rest[:i], rest[i:]
	}
	ua := wstr(userAgent)
	hostW, pathW := wstr(host), wstr(path)
	method := wstr("GET")
	var hdr *uint16
	if headers != "" {
		hdr = wstr(headers)
	}
	// буферы UTF-16 должны дожить до конца запроса: он длится секунды, и кольцо wptr
	// за это время уже перезапишут кадры окна
	defer runtime.KeepAlive(ua)
	defer runtime.KeepAlive(hostW)
	defer runtime.KeepAlive(pathW)
	defer runtime.KeepAlive(method)
	defer runtime.KeepAlive(hdr)

	s, _, err := pWinHttpOpen.Call(uintptr(unsafe.Pointer(ua)), 4 /*AUTOMATIC_PROXY*/, 0, 0, 0)
	if s == 0 {
		s, _, err = pWinHttpOpen.Call(uintptr(unsafe.Pointer(ua)), 0, 0, 0, 0)
	}
	if s == 0 {
		return nil, fmt.Errorf("WinHTTP: %v", err)
	}
	defer pWinHttpCloseHandle.Call(s)
	pWinHttpSetTimeouts.Call(s, 10000, 10000, 15000, 25000)
	dec := uint32(1) // только gzip: deflate в WinHTTP ненадёжен (часть серверов,
	// напр. open-meteo, шлёт raw deflate → «Operation aborted» при чтении)
	pWinHttpSetOption.Call(s, 118, uintptr(unsafe.Pointer(&dec)), 4)

	c, _, err := pWinHttpConnect.Call(s, uintptr(unsafe.Pointer(hostW)), 443, 0)
	if c == 0 {
		return nil, fmt.Errorf("нет связи с %s: %v", host, err)
	}
	defer pWinHttpCloseHandle.Call(c)
	r, _, err := pWinHttpOpenRequest.Call(c, uintptr(unsafe.Pointer(method)), uintptr(unsafe.Pointer(pathW)), 0, 0, 0, 0x00800000 /*SECURE*/)
	if r == 0 {
		return nil, fmt.Errorf("WinHTTP: %v", err)
	}
	defer pWinHttpCloseHandle.Call(r)
	var hp, hl uintptr
	if hdr != nil {
		hp, hl = uintptr(unsafe.Pointer(hdr)), 0xFFFFFFFF
	}
	if ok, _, err := pWinHttpSendRequest.Call(r, hp, hl, 0, 0, 0, 0); ok == 0 {
		return nil, fmt.Errorf("нет связи с %s: %v", host, err)
	}
	if ok, _, err := pWinHttpReceiveResponse.Call(r, 0); ok == 0 {
		return nil, fmt.Errorf("нет ответа от %s: %v", host, err)
	}
	var status, sz uint32 = 0, 4
	okStatus, _, _ := pWinHttpQueryHeaders.Call(r, 19|0x20000000 /*STATUS_CODE|FLAG_NUMBER*/, 0,
		uintptr(unsafe.Pointer(&status)), uintptr(unsafe.Pointer(&sz)), 0)
	var out []byte
	buf := make([]byte, 64<<10)
	for {
		var n uint32
		ok, _, err := pWinHttpReadData.Call(r, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)))
		if ok == 0 {
			return nil, fmt.Errorf("обрыв загрузки: %v", err)
		}
		if n == 0 {
			break
		}
		out = append(out, buf[:n]...)
		if len(out) > 65<<20 {
			return nil, fmt.Errorf("слишком большой ответ")
		}
	}
	// 404/410 — страницы/файла источника нет: это «графика нет» (→ погода), а не
	// обрыв связи, иначе город без источника (напр. Черновцы) показывал бы «Нет связи».
	if okStatus != 0 && (status == 404 || status == 410) {
		return out, noDataErr{fmt.Errorf("HTTP %d", status)}
	}
	// Прочие реально прочитанные не-200 — ошибка. Если статус не вычитался
	// (okStatus==0), не роняем успешно полученное тело мнимой «HTTP 0».
	if okStatus != 0 && status != 0 && status != 200 {
		return out, fmt.Errorf("HTTP %d", status)
	}
	return out, nil
}
