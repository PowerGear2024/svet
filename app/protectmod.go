package main

import (
	"path/filepath"
	"strings"
)

// svetprotect.dll — защита: держит автозапуск и резервные копии файлов,
// восстанавливает случайно удалённые DLL/настройки. API 1. Грузится рабочим
// процессом, как другие модули. Зависания ловит сторож (guard.go), не эта DLL.

var (
	protectMod    uintptr
	protectLock   winHandle
	protectPath   string
	protectFns    struct{ arm, tick, snap, stop, ver uintptr }
	protectOK     bool
	protectArmStr string // последняя переданная строка настроек (перевзводим при смене)
)

// protectOn — защита включена, если её явно не выключили (protect_off=false).
func protectOn() bool {
	mu.Lock()
	defer mu.Unlock()
	return !cfg.ProtectOff
}

// protectFiles — что беречь: активные DLL модулей, которые есть на диске, и настройки.
func protectFiles() []string {
	var out []string
	for _, id := range []string{"svetstat", "svetalert", "svetguard", "svetprotect"} {
		p := resolveDLLPath(id, id+".dll")
		if fileSHA(p) != "" {
			out = append(out, p)
		}
	}
	if p := cfgJoin("config.json"); fileSHA(p) != "" {
		out = append(out, p)
	}
	return out
}

// protectCfgString — настройки для svetprotect_arm: exe, папка копий, автозапуск, файлы.
func protectCfgString() string {
	var b strings.Builder
	b.WriteString("exe=" + exePath + "\n")
	b.WriteString("backup=" + filepath.Join(svetDataDir(), "backup") + "\n")
	if autostartEnabled() {
		b.WriteString("autostart=1\n")
	} else {
		b.WriteString("autostart=0\n")
	}
	b.WriteString("task=" + taskSchedName + "|" + taskXMLPath() + "\n")
	b.WriteString("task=" + watchSchedName + "|" + watchXMLPath() + "\n")
	for _, f := range protectFiles() {
		b.WriteString("file=" + f + "\n")
	}
	return b.String()
}

func protectArm() {
	if protectFns.arm == 0 {
		return
	}
	s := protectCfgString()
	callWide(protectFns.arm, s)
	protectArmStr = s
}

func protectLoad() {
	if protectOK || !protectOn() {
		return
	}
	path := resolveDLLPath("svetprotect", "svetprotect.dll")
	if protectMod != 0 && samePath(protectPath, path) && protectFns.arm != 0 {
		protectOK = true
		protectArm()
		return
	} else if protectMod != 0 {
		if protectFns.stop != 0 {
			syscallN(protectFns.stop)
		}
		parkDLL(protectMod, protectLock)
		protectMod, protectLock, protectPath = 0, 0, ""
		protectFns = struct{ arm, tick, snap, stop, ver uintptr }{}
		protectOK = false
	}
	mod, fns, lock, errStr := openTrustedDLL(path, "svetprotect.dll", []string{
		"svetprotect_arm", "svetprotect_tick", "svetprotect_snap",
		"svetprotect_shutdown", "svetprotect_version",
	})
	if errStr != "" {
		modSetErr("svetprotect", errStr)
		return
	}
	if v, _, _ := syscallN(fns[4]); uint32(v) != 1 {
		pFreeLibrary.Call(mod)
		closeHandle(lock)
		modSetErr("svetprotect", tr("неподходящая версия модуля"))
		return
	}
	protectMod, protectLock, protectPath = mod, lock, path
	protectFns.arm, protectFns.tick, protectFns.snap = fns[0], fns[1], fns[2]
	protectFns.stop, protectFns.ver = fns[3], fns[4]
	protectOK = true
	protectArmStr = ""
	protectArm()
	modSetErr("svetprotect", "")
}

// protectShutdown — остановить и оставить DLL в памяти (как другие модули).
func protectShutdown() bool {
	if protectFns.stop != 0 {
		syscallN(protectFns.stop)
	}
	protectOK = false
	return true
}

func protectStop() { protectShutdown() }

func protectInstall(body []byte) bool {
	path, sha, err := writeVersionedDLL("svetprotect", body)
	if err != nil {
		return false
	}
	dllApproveFile("svetprotect.dll", sha)
	setActiveDLL("svetprotect", filepath.Base(path))
	if !protectOn() {
		return true
	}
	if protectOK && samePath(protectPath, path) {
		return true
	}
	protectOK = false
	if protectMod != 0 && !samePath(protectPath, path) {
		if protectFns.stop != 0 {
			syscallN(protectFns.stop)
		}
		parkDLL(protectMod, protectLock)
		protectMod, protectLock, protectPath = 0, 0, ""
		protectFns = struct{ arm, tick, snap, stop, ver uintptr }{}
	}
	protectLoad()
	return protectOK
}

// protectTick — перевзвести настройки, если изменились (напр. переключили автозапуск
// или появилась новая DLL), и сделать один проход защиты.
func protectTick() {
	if !protectOK {
		return
	}
	if s := protectCfgString(); s != protectArmStr {
		callWide(protectFns.arm, s)
		protectArmStr = s
	}
	if protectFns.tick != 0 {
		syscallN(protectFns.tick)
	}
}
