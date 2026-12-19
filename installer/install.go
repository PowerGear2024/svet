package main

// Установка «Свет»: папка + exe + модули (+ виджет-монитор) + ярлыки.

import (
	_ "embed"
	"os"
	"path/filepath"
)

//go:embed payload/Svet.exe
var svetExe []byte

//go:embed payload/svetstat.dll
var dllStat []byte

//go:embed payload/svetalert.dll
var dllAlert []byte

//go:embed payload/svetguard.dll
var dllGuard []byte

//go:embed payload/svetprotect.dll
var dllProtect []byte

//go:embed payload/Monitor.exe
var monExe []byte

//go:embed assets/svet.ico
var svetICO []byte

const (
	appName = "Свет"
	exeName = "Свет.exe"
	monName = "Монітор.exe"
	icoName = "Свет.ico"
)

// файлы, которые кладём рядом (имя → содержимое).
func bundle() [][2]any {
	return [][2]any{
		{exeName, svetExe},
		{"svetstat.dll", dllStat},
		{"svetalert.dll", dllAlert},
		{"svetguard.dll", dllGuard},
		{"svetprotect.dll", dllProtect},
		{monName, monExe},
	}
}

func installDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	return filepath.Join(base, "Свет")
}

// place кладёт файл; если старый занят (программа запущена) — через переименование.
func place(path string, b []byte) error {
	if err := os.WriteFile(path, b, 0755); err == nil {
		return nil
	}
	old := path + ".old"
	os.Remove(old)
	if os.Rename(path, old) == nil {
		if err := os.WriteFile(path, b, 0755); err == nil {
			os.Remove(old)
			return nil
		}
	}
	return os.WriteFile(path, b, 0755)
}

// doInstall выполняет установку. Возвращает путь папки и ошибку.
func doInstall() (string, error) {
	dir := installDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return dir, err
	}
	for _, f := range bundle() {
		name := f[0].(string)
		body := f[1].([]byte)
		if err := place(filepath.Join(dir, name), body); err != nil {
			return dir, err
		}
	}
	exe := filepath.Join(dir, exeName)
	ico := filepath.Join(dir, icoName)
	os.WriteFile(ico, svetICO, 0644) // отдельный значок для ярлыка
	// ярлыки: рабочий стол и меню «Пуск»; значок — из .ico (чётко и сразу)
	if desk, err := specialFolder(cslDesktop); err == nil {
		createShortcut(filepath.Join(desk, appName+".lnk"), exe, dir, "Свет — графіки відключень світла", ico, 0)
	}
	if progs, err := specialFolder(cslPrograms); err == nil {
		createShortcut(filepath.Join(progs, appName+".lnk"), exe, dir, "Свет — графіки відключень світла", ico, 0)
	}
	refreshIcons()
	return dir, nil
}

// launchSvet запускает установленную программу отдельно и отвязанно.
func launchSvet() {
	exe := filepath.Join(installDir(), exeName)
	os.StartProcess(exe, []string{exe}, &os.ProcAttr{
		Dir:   installDir(),
		Files: []*os.File{nil, nil, nil},
	})
}

// openFolder открывает папку установки в проводнике.
func openFolder() {
	exe := filepath.Join(os.Getenv("WINDIR"), "explorer.exe")
	if exe == "" {
		exe = "explorer.exe"
	}
	os.StartProcess(exe, []string{exe, installDir()}, &os.ProcAttr{Files: []*os.File{nil, nil, nil}})
}
