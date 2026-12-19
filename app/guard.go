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
	"strconv"
	"strings"
	"time"
)

// accelGiveUp — после скольких вылетов ускорения (0xC0000005) на машине безопасный
// режим закрепляется навсегда (ускорение тут считается сломанным — обычно драйвер GPU).
const accelGiveUp = 3

// readInt / writeInt — маленький счётчик в файле (для истории вылетов ускорения).
func readInt(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return n
}

func writeInt(path string, n int) {
	os.WriteFile(path, []byte(strconv.Itoa(n)), 0644)
}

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
	cfgDir = filepath.Join(base, "SvetUzhgorod") // чтобы телеметрия сторожа знала, куда писать
	logPath := filepath.Join(base, "SvetUzhgorod", "crash.log")
	safeFlag := filepath.Join(base, "SvetUzhgorod", "safe.flag")
	accelFlag := filepath.Join(base, "SvetUzhgorod", "accelfails")
	dumpPath := filepath.Join(base, "SvetUzhgorod", "crash.dmp")
	call(pSetPriorityClass, ^uintptr(0), 0x4000) // сторожу хватит малого: BELOW_NORMAL

	// Если эта версия уже падала в режиме ускорения — сразу стартуем безопасно и
	// тихо (без повторного сбоя и пугающего уведомления). Новая версия в файле не
	// записана, поэтому ускорение пробуется заново — вдруг гонка уже исправлена.
	if data, err := os.ReadFile(safeFlag); err == nil && strings.TrimSpace(string(data)) == appVer {
		safeMode = true
	}
	// Если ускорение падало на этой машине много раз (в т.ч. в прошлых версиях) —
	// значит оно тут сломано (обычно драйвер видеокарты). Закрепляем безопасный режим
	// навсегда, не пробуя ускорение даже после обновления. Сбросить — удалить accelfails.
	if n := readInt(accelFlag); n >= accelGiveUp {
		safeMode = true
	}

	args := []string{exe, "--child"}
	if autoStart {
		args = append(args, "--autostart")
	}
	if safeMode {
		args = append(args, "--safe") // первый запуск сразу безопасный, но без --restarted (тихо)
	}
	var crashes []time.Time
	for {
		childStarted := time.Now()
		p, err := os.StartProcess(exe, args, &os.ProcAttr{Files: []*os.File{nil, nil, nil}})
		if err != nil {
			return false // не вышло — работаем как раньше, одним процессом
		}
		// Ждём выхода рабочего процесса, но параллельно следим, не зависло ли его
		// окно: у зависшего процесса нет кода выхода, поэтому обычная проверка его
		// не ловит. Если окно не отвечает дольше 20 секунд — убиваем, и дальше это
		// считается сбоем с перезапуском.
		exited := make(chan int, 1)
		go func() {
			st, _ := p.Wait()
			c := -1
			if st != nil {
				c = st.ExitCode()
			}
			exited <- c
		}()
		code := -1
		var hungSince time.Time
	watch:
		for {
			select {
			case code = <-exited:
				break watch
			case <-time.After(2 * time.Second):
				if childHung(uint32(p.Pid)) {
					if hungSince.IsZero() {
						hungSince = time.Now()
					} else if time.Since(hungSince) > 20*time.Second {
						if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
							fmt.Fprintf(f, "%s сторож: окно не отвечает более 20 с — перезапуск\n", time.Now().Format(time.RFC3339))
							f.Close()
						}
						p.Kill()
						code = <-exited
						break watch
					}
				} else {
					hungSince = time.Time{}
				}
			}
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
		// телеметрия сбоя: код, сколько прожил, был ли режим безопасным, есть ли дамп
		dump := false
		if st, e := os.Stat(dumpPath); e == nil && st.Size() > 0 {
			dump = true
		}
		telemetryEvent("crash", fmt.Sprintf(`,"code":"0x%X","alive_s":%d,"safe":%t,"dump":%t`,
			uint32(code), int(now.Sub(childStarted).Seconds()), safeMode, dump))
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
		if uint32(code) == 0xC0000005 {
			// считаем вылеты ускорения по всей истории машины; после нескольких —
			// безопасный режим закрепляется навсегда (см. чтение accelFlag при старте)
			if !safeMode {
				writeInt(accelFlag, readInt(accelFlag)+1)
			}
			safeMode = true // сбой внутри Windows — дальше в безопасном режиме
		}
		if safeMode {
			args = append(args, "--safe")
			// запомнить, чтобы следующие загрузки стартовали безопасно без повторного сбоя
			os.WriteFile(safeFlag, []byte(appVer), 0644)
		}
	}
}
