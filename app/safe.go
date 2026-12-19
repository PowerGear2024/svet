package main

// Защита от вылетов: любая ошибка в обработке окна записывается в crash.log
// рядом с настройками, а программа продолжает работать. Фатальные ошибки рантайма
// (их не перехватить) тоже попадают в этот файл.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"syscall"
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
	pGetModuleHandleExW          = kernel32.NewProc("GetModuleHandleExW")
	pGetModuleFileNameW          = kernel32.NewProc("GetModuleFileNameW")
	pGetCurrentThreadId          = kernel32.NewProc("GetCurrentThreadId")
	pCreateFileW                 = kernel32.NewProc("CreateFileW")
	dbghelp                      = newLazyDLL("dbghelp.dll")
	pMiniDumpWriteDump           = dbghelp.NewProc("MiniDumpWriteDump")
	dumpPathW                    []uint16 // путь к crash.dmp в UTF-16 (заготовлен заранее)

	lastMsg   uintptr // последнее сообщение окна (что делала программа)
	lastClick string  // последнее нажатие
	lastView  string  // что было на экране (вкладка/раздел)
	uiThread  uintptr
)

// miniDumpExcInfo — MINIDUMP_EXCEPTION_INFORMATION (выравнивание как в WinAPI на amd64).
type miniDumpExcInfo struct {
	threadID   uint32
	_          uint32
	pointers   uintptr
	clientPtrs int32
	_          int32
}

// writeMiniDump — минидамп на момент сбоя. Почти без кода Go (одни системные вызовы),
// чтобы надёжно отработать на упавшем чужом потоке. По дампу виден сбойный модуль.
func writeMiniDump(ep *exceptionPointers) {
	if dumpPathW == nil || ep == nil {
		return
	}
	h := call(pCreateFileW, uintptr(unsafe.Pointer(&dumpPathW[0])),
		0x40000000 /*GENERIC_WRITE*/, 0, 0, 2 /*CREATE_ALWAYS*/, 0x80 /*NORMAL*/, 0)
	if h == 0 || h == ^uintptr(0) {
		return
	}
	mei := miniDumpExcInfo{threadID: uint32(call(pGetCurrentThreadId)), pointers: uintptr(unsafe.Pointer(ep))}
	// 0x1061 = Normal | WithThreadInfo | WithUnloadedModules | WithProcessThreadData
	call(pMiniDumpWriteDump, ^uintptr(0) /*GetCurrentProcess*/, call(pGetCurrentProcessId), h,
		0x1061, uintptr(unsafe.Pointer(&mei)), 0, 0)
	call(pCloseHandle, h)
}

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
	if p, err := syscall.UTF16FromString(filepath.Join(cfgDir, "crash.dmp")); err == nil {
		dumpPathW = p // путь к дампу готовим заранее — в момент сбоя ничего не выделяем
	}
	// Только фильтр НЕобработанных исключений (последний шанс, когда процесс уже
	// всё равно падает). Не ставим перехватчик на все исключения (vectored):
	// он срабатывал бы и на штатные «первой руки» исключения — в т.ч. при
	// горячей замене DLL — и выполнение кода Go в контексте исключения
	// намертво вешало поток окон (зависание вместо падения).
	call(pSetUnhandledExceptionFilter, newCallback(func(ep *exceptionPointers) uintptr {
		// Минидамп — ПЕРВЫМ делом: это почти чистые системные вызовы, им проще
		// отработать на упавшем потоке, чем форматированию строк ниже.
		writeMiniDump(ep)
		if crashFile != nil && ep != nil && ep.Record != nil {
			r := ep.Record
			th := "другой поток"
			if call(pGetCurrentThreadId) == uiThread {
				th = "поток окон"
			}
			fmt.Fprintf(crashFile, "%s %s СБОЙ WINDOWS 0x%08X в %s (%s); доступ %d к 0x%X; сообщение 0x%X, нажатие %q, экран %q\n",
				time.Now().Format(time.RFC3339), appVer, r.Code, moduleOf(r.Address), th, r.Info[0], r.Info[1], lastMsg, lastClick, lastView)
			crashFile.Sync()
		}
		return 0 // EXCEPTION_CONTINUE_SEARCH: дальше — сторож перезапустит
	}))
}
