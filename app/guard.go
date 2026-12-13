package main

// Сторож. Программа запускается в двух процессах: маленький сторож без окон и
// рабочий процесс (--child) со значком и окнами. Если рабочий процесс упадёт,
// сторож запишет это в crash.log и через 3 секунды запустит его снова.
// Обычный выход (меню «Выход», замена новой версией) — код 0, сторож тоже выходит.
// Больше 5 сбоев за 10 минут — сторож сдаётся, чтобы не крутиться впустую.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

var (
	isChild   = slices.Contains(os.Args[1:], "--child")
	autoStart = slices.Contains(os.Args[1:], "--autostart")
	restarted = slices.Contains(os.Args[1:], "--restarted")
	// safeMode — после сбоя внутри Windows: без ускорений 2.3–2.4 (кадры по монитору,
	// уменьшенный фон, обработка кадра на всех ядрах) — на случай, если виноваты они.
	safeMode = slices.Contains(os.Args[1:], "--safe")
)

// runGuard — true, если этот процесс был сторожем и работа закончена.
func runGuard() bool {
	if isChild || os.Getenv("SVET_NOGUARD") != "" {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	base, _ := os.UserConfigDir()
	logPath := filepath.Join(base, "SvetUzhgorod", "crash.log")
	call(pSetPriorityClass, ^uintptr(0), 0x4000) // сторожу хватит малого: BELOW_NORMAL

	args := []string{exe, "--child"}
	if autoStart {
		args = append(args, "--autostart")
	}
	var crashes []time.Time
	for {
		p, err := os.StartProcess(exe, args, &os.ProcAttr{Files: []*os.File{nil, nil, nil}})
		if err != nil {
			return false // не вышло — работаем как раньше, одним процессом
		}
		st, _ := p.Wait()
		code := -1
		if st != nil {
			code = st.ExitCode()
		}
		if code == 0 {
			return true
		}
		now := time.Now()
		crashes = append(crashes, now)
		crashes = slices.DeleteFunc(crashes, func(t time.Time) bool { return now.Sub(t) > 10*time.Minute })
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
			fmt.Fprintf(f, "%s сторож: рабочий процесс завершился с кодом 0x%X — перезапуск\n", now.Format(time.RFC3339), uint32(code))
			f.Close()
		}
		// Только что поставленная новая версия не удержалась даже после перезапусков
		// (включая безопасный режим) — возвращаем прежнюю и запускаем её.
		// Важно: не на первом же старте, иначе исправное обновление откатится, не успев
		// запуститься; даём несколько попыток, и updGuardRollback сам проверит, что
		// обновление ещё не завершилось (pending.json на месте).
		if len(crashes) >= 3 && updGuardRollback(exe) {
			return true
		}
		if len(crashes) > 5 {
			return true
		}
		time.Sleep(3 * time.Second)
		args = []string{exe, "--child", "--restarted"}
		if uint32(code) == 0xC0000005 || safeMode {
			safeMode = true // сбой внутри Windows — дальше в безопасном режиме
			args = append(args, "--safe")
		}
	}
}
