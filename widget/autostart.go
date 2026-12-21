package main

// Сильная автозагрузка: основной способ — Планировщик задач Windows (как у Свет:
// Диспетчер задач его не выключает, вход в систему надёжно запускает), плюс
// дублирование ключом реестра HKCU\...\Run. «С проверкой»: после записи сразу
// опрашиваем оба источника. Прав админа не нужно.

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	u16 "unicode/utf16"
	"unsafe"
)

const (
	runSubkey = `Software\Microsoft\Windows\CurrentVersion\Run`
	runName   = "SvetWidget"
	taskName  = "SvetWidget"
)

func selfExe() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return p
}

func taskXMLPath() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = os.Getenv("APPDATA")
	}
	dir := filepath.Join(base, "SvetUzhgorod")
	os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "widgettask.xml")
}

func currentUserID() string {
	if u, err := user.Current(); err == nil && u.Uid != "" {
		return u.Uid
	}
	d, n := os.Getenv("USERDOMAIN"), os.Getenv("USERNAME")
	if d != "" && n != "" {
		return d + `\` + n
	}
	return n
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;").Replace(s)
}

// Задача запуска при входе: без ограничения времени (PT0S) — виджет работает постоянно.
func buildTaskXML(exe string) string {
	sid := xmlEscape(currentUserID())
	return `<?xml version="1.0" encoding="UTF-16"?>` + "\n" +
		`<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">` + "\n" +
		`  <RegistrationInfo><Description>Запуск виджета «Світло» при входе в систему</Description></RegistrationInfo>` + "\n" +
		`  <Triggers><LogonTrigger><Enabled>true</Enabled><UserId>` + sid + `</UserId></LogonTrigger></Triggers>` + "\n" +
		`  <Principals><Principal id="Author"><UserId>` + sid + `</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>` + "\n" +
		`  <Settings>` + "\n" +
		`    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>` + "\n" +
		`    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>` + "\n" +
		`    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>` + "\n" +
		`    <StartWhenAvailable>true</StartWhenAvailable>` + "\n" +
		`    <AllowStartOnDemand>true</AllowStartOnDemand>` + "\n" +
		`    <Enabled>true</Enabled>` + "\n" +
		`    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>` + "\n" +
		`    <Priority>7</Priority>` + "\n" +
		`  </Settings>` + "\n" +
		`  <Actions Context="Author"><Exec><Command>` + xmlEscape(exe) + `</Command></Exec></Actions>` + "\n" +
		`</Task>` + "\n"
}

func writeUTF16File(path, s string) error {
	u := u16.Encode([]rune(s))
	b := make([]byte, 0, len(u)*2+2)
	b = append(b, 0xFF, 0xFE)
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	return os.WriteFile(path, b, 0o644)
}

func runSchtasks(args ...string) bool {
	cmd := exec.Command("schtasks", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd.Run() == nil
}

// autostartSet включает/выключает автозапуск и возвращает true, если проверка подтвердила.
func autostartSet(on bool, exe string) bool {
	if on {
		if err := writeUTF16File(taskXMLPath(), buildTaskXML(exe)); err == nil {
			runSchtasks("/Create", "/TN", taskName, "/XML", taskXMLPath(), "/F")
		}
		regRunSet(true, exe)
	} else {
		runSchtasks("/Delete", "/TN", taskName, "/F")
		regRunSet(false, exe)
		os.Remove(taskXMLPath())
	}
	return autostartEnabled() == on
}

// autostartEnabled — проверка: задача в Планировщике ИЛИ запись в реестре.
func autostartEnabled() bool {
	return regRunEnabled() || taskExists()
}

func taskExists() bool {
	return runSchtasks("/Query", "/TN", taskName)
}

// ---------- запасной способ: ключ реестра Run ----------

func regRunSet(on bool, exe string) {
	var h uintptr
	if call(pRegCreateKeyEx, hkeyCurrentUser,
		uintptr(unsafe.Pointer(wstr(runSubkey))), 0, 0, 0, keyRead|keyWrite, 0,
		uintptr(unsafe.Pointer(&h)), 0) != 0 {
		return
	}
	defer call(pRegCloseKey, h)
	if on {
		v := `"` + exe + `"`
		b, _ := syscall.UTF16FromString(v)
		call(pRegSetValueEx, h, uintptr(unsafe.Pointer(wstr(runName))), 0, regSZ,
			uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)*2))
	} else {
		call(pRegDeleteValue, h, uintptr(unsafe.Pointer(wstr(runName))))
	}
}

func regRunEnabled() bool {
	var h uintptr
	if call(pRegCreateKeyEx, hkeyCurrentUser,
		uintptr(unsafe.Pointer(wstr(runSubkey))), 0, 0, 0, keyRead, 0,
		uintptr(unsafe.Pointer(&h)), 0) != 0 {
		return false
	}
	defer call(pRegCloseKey, h)
	var typ uint32
	sz := uint32(2048)
	buf := make([]uint16, 1024)
	r := call(pRegQueryValueEx, h, uintptr(unsafe.Pointer(wstr(runName))), 0,
		uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)))
	return r == 0 && syscall.UTF16ToString(buf) != ""
}
