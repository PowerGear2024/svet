package main

// Фоновая телеметрия для анализа вылетов — ЛОКАЛЬНЫЙ журнал telemetry.jsonl рядом с
// настройками. Ничего никуда не отправляется: строки читаются при разборе на самом ПК.
// По одной JSON-строке на событие: запуск (с контекстом), сбой (из сторожа), выход.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

var (
	pEnumDisplayDevicesW = user32.NewProc("EnumDisplayDevicesW")
	pGetTickCount64      = kernel32.NewProc("GetTickCount64")
)

type displayDeviceW struct {
	cb           uint32
	DeviceName   [32]uint16
	DeviceString [128]uint16
	StateFlags   uint32
	DeviceID     [128]uint16
	DeviceKey    [128]uint16
}

// gpuNames — названия видеоадаптеров. На ноутбуках их два (встроенный + дискретный),
// и сам факт гибридной связки важен для анализа сбоев рисования.
func gpuNames() []string {
	var out []string
	seen := map[string]bool{}
	for i := uint32(0); i < 16; i++ {
		var d displayDeviceW
		d.cb = uint32(unsafe.Sizeof(d))
		if call(pEnumDisplayDevicesW, 0, uintptr(i), uintptr(unsafe.Pointer(&d)), 0) == 0 {
			break
		}
		s := strings.TrimSpace(utf16ToString(d.DeviceString[:]))
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// jsonStr — строка в JSON с экранированием.
func jsonStr(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return `"` + s + `"`
}

// telemetryAppend — дописать строку в telemetry.jsonl, не давая файлу разрастаться.
func telemetryAppend(line string) {
	if cfgDir == "" {
		return
	}
	p := filepath.Join(cfgDir, "telemetry.jsonl")
	if st, err := os.Stat(p); err == nil && st.Size() > 512*1024 {
		os.Remove(p) // телеметрия должна оставаться компактной
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	f.WriteString(line + "\n")
	f.Close()
}

// telemetryStart — строка телеметрии при запуске рабочего процесса: версия, режим
// (безопасный или с ускорением), масштаб, число ядер, аптайм системы, видеокарты.
func telemetryStart() {
	var upS uint64
	if r := call(pGetTickCount64); r != 0 {
		upS = uint64(r) / 1000
	}
	gpus := make([]string, 0, 2)
	for _, g := range gpuNames() {
		gpus = append(gpus, jsonStr(g))
	}
	line := fmt.Sprintf(`{"ts":%q,"ev":"start","ver":%q,"safe":%t,"scale":%.2f,"cpu":%d,"boot_s":%d,"gpu":[%s]}`,
		time.Now().Format(time.RFC3339), appVer, safeMode, scale, runtime.NumCPU(), upS, strings.Join(gpus, ","))
	telemetryAppend(line)
}

// telemetryEvent — произвольное событие телеметрии (сбой из сторожа, штатный выход).
func telemetryEvent(ev string, extra string) {
	line := fmt.Sprintf(`{"ts":%q,"ev":%q,"ver":%q%s}`,
		time.Now().Format(time.RFC3339), ev, appVer, extra)
	telemetryAppend(line)
}
