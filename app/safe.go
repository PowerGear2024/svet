package main

// Защита от вылетов: любая ошибка в обработке окна записывается в crash.log
// рядом с настройками, а программа продолжает работать. Фатальные ошибки рантайма
// (их не перехватить) тоже попадают в этот файл.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"
	"unsafe"
)

var crashFile *os.File

// crashLogInit направляет аварийный вывод Go в crash.log.
func crashLogInit() {
	f, err := os.OpenFile(filepath.Join(cfgDir, "crash.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	crashFile = f
	debug.SetCrashOutput(f, debug.CrashOptions{})
	// у оконной программы нет консоли: всё, что Go пишет в stderr (в том числе сбои
	// внутри Windows-вызовов), тоже направляем в журнал
	call(pSetStdHandle, ^uintptr(11), f.Fd()) // STD_ERROR_HANDLE = -12 (^11)
	os.Stderr = f
	installExceptionLog()
}

var pSetStdHandle = kernel32.NewProc("SetStdHandle")

// logLine — строка в crash.log (журнал событий: сбои, обновления).
func logLine(s string) {
	if crashFile != nil {
		fmt.Fprintf(crashFile, "%s %s %s\n", time.Now().Format(time.RFC3339), appVer, s)
	}
}

func logCrash(where string, r any) {
	if crashFile != nil {
		fmt.Fprintf(crashFile, "%s %s %s: %v\n%s\n", time.Now().Format(time.RFC3339), appVer, where, r, debug.Stack())
	}
}

// safeWndProc — оконная процедура, которая не роняет программу.
func safeWndProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("wndProc", r)
			ret = 0
		}
	}()
	lastMsg = msg
	return wndProc(hwnd, msg, wp, lp)
}

// ---------- сбои внутри Windows ----------
//
// Если ошибка доступа к памяти случилась не в коде Go, а внутри системной
// библиотеки на чужом потоке, Go её не видит и процесс молча завершается с
// кодом 0xC0000005. Фильтр необработанных исключений успевает записать, где
// именно это произошло и что программа в тот момент делала.

var (
	pSetUnhandledExceptionFilter = kernel32.NewProc("SetUnhandledExceptionFilter")
	pAddVectoredExceptionHandler = kernel32.NewProc("AddVectoredExceptionHandler")
	pGetModuleHandleExW          = kernel32.NewProc("GetModuleHandleExW")
	pGetModuleFileNameW          = kernel32.NewProc("GetModuleFileNameW")
	pGetCurrentThreadId          = kernel32.NewProc("GetCurrentThreadId")

	lastMsg   uintptr // последнее сообщение окна (что делала программа)
	lastClick string  // последнее нажатие
	uiThread  uintptr
	vehLogged bool // сбой уже записан перехватчиком (чтобы не дублировать)
)

type exceptionRecord struct {
	Code    uint32
	Flags   uint32
	Next    uintptr
	Address uintptr
	NParams uint32
	_       uint32
	Info    [15]uintptr
}

type exceptionPointers struct {
	Record  *exceptionRecord
	Context uintptr
}

func moduleOf(addr uintptr) string {
	var h uintptr
	if call(pGetModuleHandleExW, 4|2, addr, uintptr(unsafe.Pointer(&h))) == 0 || h == 0 {
		return "?"
	}
	buf := make([]uint16, 260)
	n := call(pGetModuleFileNameW, h, uintptr(unsafe.Pointer(&buf[0])), 260)
	return filepath.Base(utf16ToString(buf[:n])) + fmt.Sprintf("+0x%X", addr-h)
}

func installExceptionLog() {
	uiThread = call(pGetCurrentThreadId)
	// Перехватчик на все потоки, срабатывает раньше фильтра необработанных исключений,
	// — ловит сбои доступа к памяти даже на чужом потоке и в самом начале запуска.
	call(pAddVectoredExceptionHandler, 1, newCallback(func(ep *exceptionPointers) uintptr {
		if !vehLogged && crashFile != nil && ep != nil && ep.Record != nil && ep.Record.Code == 0xC0000005 {
			vehLogged = true
			r := ep.Record
			th := "другой поток"
			if call(pGetCurrentThreadId) == uiThread {
				th = "поток окон"
			}
			fmt.Fprintf(crashFile, "%s %s СБОЙ 0x%08X в %s (%s); доступ %d к 0x%X; последнее сообщение 0x%X, нажатие %q\n",
				time.Now().Format(time.RFC3339), appVer, r.Code, moduleOf(r.Address), th, r.Info[0], r.Info[1], lastMsg, lastClick)
			crashFile.Sync()
		}
		return 0 // EXCEPTION_CONTINUE_SEARCH: пусть обработка идёт дальше
	}))
	call(pSetUnhandledExceptionFilter, newCallback(func(ep *exceptionPointers) uintptr {
		if crashFile != nil && ep != nil && ep.Record != nil {
			r := ep.Record
			th := "другой поток"
			if call(pGetCurrentThreadId) == uiThread {
				th = "поток окон"
			}
			fmt.Fprintf(crashFile, "%s %s СБОЙ WINDOWS 0x%08X в %s (%s); доступ %d к 0x%X; последнее сообщение 0x%X, нажатие %q\n",
				time.Now().Format(time.RFC3339), appVer, r.Code, moduleOf(r.Address), th, r.Info[0], r.Info[1], lastMsg, lastClick)
			crashFile.Sync()
		}
		return 0 // EXCEPTION_CONTINUE_SEARCH: дальше — сторож перезапустит
	}))
}
