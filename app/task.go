package main

// Автозапуск через Планировщик задач Windows: надёжнее Run-ключа — Диспетчер
// задач его не выключает, и Windows не снимает элемент после сбоя программы.
// Задачу создаём из XML-описания (schtasks /Create /XML): так задаём
// «без ограничения времени работы» (PT0S), иначе Планировщик убил бы вечный
// виджет через стандартные 3 дня. Тот же XML читает svetprotect.dll, когда
// восстанавливает удалённую задачу.

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

const taskSchedName = "SvetUzhgorod"

// taskXMLPath — где лежит XML-описание задачи. Его наличие = «автозапуск нужен».
func taskXMLPath() string { return filepath.Join(cfgDir, "svettask.xml") }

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

// createLogonTask пишет XML-описание и регистрирует задачу. Возвращает true, если
// задача на месте (создана или уже была).
func createLogonTask(exe string) bool {
	if cfgDir == "" {
		return false
	}
	if err := writeUTF16File(taskXMLPath(), buildTaskXML(exe)); err != nil {
		return false
	}
	return runSchtasks("/Create", "/TN", taskSchedName, "/XML", taskXMLPath(), "/F")
}

func deleteLogonTask() {
	runSchtasks("/Delete", "/TN", taskSchedName, "/F")
	_ = os.Remove(taskXMLPath())
}
