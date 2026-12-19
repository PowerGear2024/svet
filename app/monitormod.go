package main

// Виджет «Монітор системи» — отдельная программа Монітор.exe рядом со Свет.
// Запускается и останавливается самим Свет по галочке в настройках, поэтому
// отдельный автозапуск ему не нужен — он живёт вместе со Свет.
// Отдельный процесс (а не DLL): если виджет упадёт, Свет не пострадает.

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

var (
	monMu  sync.Mutex
	monCmd *exec.Cmd
)

func monitorOn() bool { return cfg.MonitorOn }

func monitorExe() string {
	return filepath.Join(filepath.Dir(exePath), "Монітор.exe")
}

// monitorRunning — запущен ли нами дочерний процесс виджета.
func monitorRunning() bool {
	monMu.Lock()
	defer monMu.Unlock()
	return monCmd != nil && monCmd.Process != nil
}

func monitorStart() {
	monMu.Lock()
	defer monMu.Unlock()
	if monCmd != nil && monCmd.Process != nil {
		return
	}
	exe := monitorExe()
	if _, err := os.Stat(exe); err != nil {
		return // рядом нет Монітор.exe — тихо выходим
	}
	cmd := exec.Command(exe)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return
	}
	monCmd = cmd
	go func() {
		cmd.Wait()
		monMu.Lock()
		if monCmd == cmd {
			monCmd = nil
		}
		monMu.Unlock()
	}()
}

func monitorStop() {
	monMu.Lock()
	defer monMu.Unlock()
	if monCmd != nil && monCmd.Process != nil {
		monCmd.Process.Kill()
		monCmd = nil
	}
}

// monitorSync приводит виджет к настройке: включён — запустить, выключен — закрыть.
func monitorSync() {
	if cfg.MonitorOn {
		monitorStart()
	} else {
		monitorStop()
	}
}
