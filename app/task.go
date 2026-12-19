package main

// Автозапуск через Планировщик задач Windows — надёжнее Run-ключа: Диспетчер
// задач его не выключает, и Windows не снимает элемент после сбоя программы.
//
// Две задачи, обе создаются из XML (schtasks /Create /XML):
//   1. «SvetUzhgorod» — запуск при входе в систему; у неё нет ограничения времени
//      работы (PT0S), иначе Планировщик убил бы вечный виджет через стандартные 3 дня.
//   2. «SvetUzhgorodWatch» — сторож: раз в 5 минут запускает короткоживущий режим
//      --watchdog, который поднимает программу, ТОЛЬКО если она не запущена. Это
//      подстраховка на случай, если основная задача не сработала (её удалили, а
//      программа была выключена). Сам режим --watchdog сразу выходит, чтобы задача
//      освобождалась для следующего повтора.
//
// Те же XML читает svetprotect.dll, когда восстанавливает удалённую задачу.

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

const (
	taskSchedName  = "SvetUzhgorod"
	watchSchedName = "SvetUzhgorodWatch"
)

func taskXMLPath() string  { return filepath.Join(cfgDir, "svettask.xml") }
func watchXMLPath() string { return filepath.Join(cfgDir, "svetwatch.xml") }

// taskWanted — нужен ли автозапуск (по намерению): наличие XML-шаблона задачи.
func taskWanted() bool {
	_, err := os.Stat(taskXMLPath())
	return err == nil
}

// currentUserID — SID текущего пользователя (устойчив к переименованию учётки);
// при неудаче — ДОМЕН\имя.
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
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}

// buildTaskXML — задача запуска при входе (программа работает постоянно, PT0S).
func buildTaskXML(exe string) string {
	sid := xmlEscape(currentUserID())
	return `<?xml version="1.0" encoding="UTF-16"?>` + "\n" +
		`<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">` + "\n" +
		`  <RegistrationInfo><Description>Запуск виджета «Свет» при входе в систему</Description></RegistrationInfo>` + "\n" +
		`  <Triggers><LogonTrigger><Enabled>true</Enabled><UserId>` + sid + `</UserId></LogonTrigger></Triggers>` + "\n" +
		`  <Principals><Principal id="Author"><UserId>` + sid + `</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>` + "\n" +
		`  <Settings>` + "\n" +
		`    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>` + "\n" +
		`    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>` + "\n" +
		`    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>` + "\n" +
		`    <AllowHardTerminate>true</AllowHardTerminate>` + "\n" +
		`    <StartWhenAvailable>true</StartWhenAvailable>` + "\n" +
		`    <IdleSettings><StopOnIdleEnd>false</StopOnIdleEnd><RestartOnIdle>false</RestartOnIdle></IdleSettings>` + "\n" +
		`    <AllowStartOnDemand>true</AllowStartOnDemand>` + "\n" +
		`    <Enabled>true</Enabled>` + "\n" +
		`    <Hidden>false</Hidden>` + "\n" +
		`    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>` + "\n" +
		`    <Priority>7</Priority>` + "\n" +
		`  </Settings>` + "\n" +
		`  <Actions Context="Author"><Exec><Command>` + xmlEscape(exe) + `</Command><Arguments>--autostart</Arguments></Exec></Actions>` + "\n" +
		`</Task>` + "\n"
}

// buildWatchXML — сторож: раз в 5 минут короткий запуск --watchdog. Действие
// короткоживущее, поэтому ограничение времени PT1M безопасно.
func buildWatchXML(exe string) string {
	sid := xmlEscape(currentUserID())
	return `<?xml version="1.0" encoding="UTF-16"?>` + "\n" +
		`<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">` + "\n" +
		`  <RegistrationInfo><Description>Свет: сторож автозапуска (поднимает программу, если она не запущена)</Description></RegistrationInfo>` + "\n" +
		`  <Triggers>` + "\n" +
		`    <TimeTrigger><StartBoundary>2024-01-01T00:00:00</StartBoundary><Enabled>true</Enabled>` +
		`<Repetition><Interval>PT5M</Interval><StopAtDurationEnd>false</StopAtDurationEnd></Repetition></TimeTrigger>` + "\n" +
		`  </Triggers>` + "\n" +
		`  <Principals><Principal id="Author"><UserId>` + sid + `</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>` + "\n" +
		`  <Settings>` + "\n" +
		`    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>` + "\n" +
		`    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>` + "\n" +
		`    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>` + "\n" +
		`    <AllowHardTerminate>true</AllowHardTerminate>` + "\n" +
		`    <StartWhenAvailable>false</StartWhenAvailable>` + "\n" +
		`    <IdleSettings><StopOnIdleEnd>false</StopOnIdleEnd><RestartOnIdle>false</RestartOnIdle></IdleSettings>` + "\n" +
		`    <AllowStartOnDemand>true</AllowStartOnDemand>` + "\n" +
		`    <Enabled>true</Enabled>` + "\n" +
		`    <Hidden>true</Hidden>` + "\n" +
		`    <ExecutionTimeLimit>PT1M</ExecutionTimeLimit>` + "\n" +
		`    <Priority>7</Priority>` + "\n" +
		`  </Settings>` + "\n" +
		`  <Actions Context="Author"><Exec><Command>` + xmlEscape(exe) + `</Command><Arguments>--watchdog</Arguments></Exec></Actions>` + "\n" +
		`</Task>` + "\n"
}

// writeUTF16File пишет текст как UTF-16LE с BOM — schtasks /XML ждёт такой файл,
// иначе кириллический путь к exe читается неверно.
func writeUTF16File(path, s string) error {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 0, len(u)*2+2)
	b = append(b, 0xFF, 0xFE) // BOM little-endian
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	return os.WriteFile(path, b, 0644)
}

func runSchtasks(args ...string) bool {
	cmd := exec.Command("schtasks", args...)
	hideWindow(cmd)
	return cmd.Run() == nil
}

// installLogonTask регистрирует задачу входа. true — задача на месте.
func installLogonTask(exe string) bool {
	if cfgDir == "" {
		return false
	}
	if err := writeUTF16File(taskXMLPath(), buildTaskXML(exe)); err != nil {
		return false
	}
	return runSchtasks("/Create", "/TN", taskSchedName, "/XML", taskXMLPath(), "/F")
}

// installWatchdogTask регистрирует задачу-сторож. true — задача на месте.
func installWatchdogTask(exe string) bool {
	if cfgDir == "" {
		return false
	}
	if err := writeUTF16File(watchXMLPath(), buildWatchXML(exe)); err != nil {
		return false
	}
	return runSchtasks("/Create", "/TN", watchSchedName, "/XML", watchXMLPath(), "/F")
}

func removeAutostartTasks() {
	runSchtasks("/Delete", "/TN", taskSchedName, "/F")
	runSchtasks("/Delete", "/TN", watchSchedName, "/F")
	_ = os.Remove(taskXMLPath())
	_ = os.Remove(watchXMLPath())
}

// runWatchdog — режим --watchdog: если программа ещё не запущена, поднимает её и
// сразу выходит. Запускается задачей-сторожем раз в 5 минут. Короткоживущий.
func runWatchdog() {
	if instanceRunning() {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	p, err := os.StartProcess(exe, []string{exe, "--autostart"}, &os.ProcAttr{Files: []*os.File{nil, nil, nil}})
	if err == nil {
		_ = p.Release()
	}
}
