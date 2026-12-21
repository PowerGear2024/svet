package main

// Минимальные привязки к WinAPI без сторонних библиотек.

import (
	"sync"
	"unsafe"
)

var (
	user32   = newLazyDLL("user32.dll")
	gdi32    = newLazyDLL("gdi32.dll")
	shell32  = newLazyDLL("shell32.dll")
	kernel32 = newLazyDLL("kernel32.dll")
	advapi32 = newLazyDLL("advapi32.dll")

	pRegisterClassEx       = user32.NewProc("RegisterClassExW")
	pCreateWindowEx        = user32.NewProc("CreateWindowExW")
	pDefWindowProc         = user32.NewProc("DefWindowProcW")
	pGetMessage            = user32.NewProc("GetMessageW")
	pTranslateMessage      = user32.NewProc("TranslateMessage")
	pDispatchMessage       = user32.NewProc("DispatchMessageW")
	pPostQuitMessage       = user32.NewProc("PostQuitMessage")
	pShowWindow            = user32.NewProc("ShowWindow")
	pSetWindowPos          = user32.NewProc("SetWindowPos")
	pBeginPaint            = user32.NewProc("BeginPaint")
	pEndPaint              = user32.NewProc("EndPaint")
	pLoadCursor            = user32.NewProc("LoadCursorW")
	pSetCursor             = user32.NewProc("SetCursor")
	pSetTimer              = user32.NewProc("SetTimer")
	pPostMessage           = user32.NewProc("PostMessageW")
	pSystemParametersInfo  = user32.NewProc("SystemParametersInfoW")
	pSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	pCreatePopupMenu       = user32.NewProc("CreatePopupMenu")
	pAppendMenu            = user32.NewProc("AppendMenuW")
	pTrackPopupMenu        = user32.NewProc("TrackPopupMenu")
	pDestroyMenu           = user32.NewProc("DestroyMenu")
	pGetCursorPos          = user32.NewProc("GetCursorPos")
	pRegisterWindowMessage = user32.NewProc("RegisterWindowMessageW")
	pMessageBeep           = user32.NewProc("MessageBeep")
	pTrackMouseEvent       = user32.NewProc("TrackMouseEvent")
	pDrawText              = user32.NewProc("DrawTextW")
	pSetDpiCtx             = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForSystem       = user32.NewProc("GetDpiForSystem")
	pCreateIconIndirect    = user32.NewProc("CreateIconIndirect")
	pDestroyIcon           = user32.NewProc("DestroyIcon")

	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pSetTextColor       = gdi32.NewProc("SetTextColor")
	pSetBkMode          = gdi32.NewProc("SetBkMode")
	pCreateFont         = gdi32.NewProc("CreateFontW")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pCreateBitmap       = gdi32.NewProc("CreateBitmap")

	pShellNotifyIcon = shell32.NewProc("Shell_NotifyIconW")

	pGetModuleHandle      = kernel32.NewProc("GetModuleHandleW")
	pCreateMutex          = kernel32.NewProc("CreateMutexW")
	pOpenMutex            = kernel32.NewProc("OpenMutexW")
	pGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
	pSetPriorityClass     = kernel32.NewProc("SetPriorityClass")

	pRegCreateKeyEx = advapi32.NewProc("RegCreateKeyExW")
	pRegSetValueEx  = advapi32.NewProc("RegSetValueExW")
	pRegDeleteValue = advapi32.NewProc("RegDeleteValueW")
	pRegQueryValue  = advapi32.NewProc("RegQueryValueExW")
	pRegOpenKeyEx   = advapi32.NewProc("RegOpenKeyExW")
	pRegCloseKey    = advapi32.NewProc("RegCloseKey")
)

// call: адреса Go-переменных уходят в WinAPI как uintptr. Директива держит их
// в куче: иначе стек горутины может переехать прямо во время вызова.
//
//go:uintptrescapes
func call(p *lazyProc, a ...uintptr) uintptr {
	r, _, _ := p.Call(a...)
	return r
}

func wstr(s string) *uint16 { p, _ := utf16PtrFromString(s); return p }

// wptr держит UTF-16 живым до следующих вызовов: иначе сборщик мусора может
// забрать буфер сразу после превращения указателя в uintptr, ещё до syscall.
var (
	wpinMu sync.Mutex
	wpin   [48]unsafe.Pointer
	wpinN  int
)

func wptr(s string) uintptr {
	p := wstr(s)
	wpinMu.Lock()
	wpin[wpinN%len(wpin)] = unsafe.Pointer(p)
	wpinN++
	wpinMu.Unlock()
	return uintptr(unsafe.Pointer(p))
}

const (
	WM_ACTIVATE       = 0x0006
	WM_PAINT          = 0x000F
	WM_CLOSE          = 0x0010
	WM_ERASEBKGND     = 0x0014
	WM_SETCURSOR      = 0x0020
	WM_TIMER          = 0x0113
	WM_MOUSEMOVE      = 0x0200
	WM_LBUTTONUP      = 0x0202
	WM_RBUTTONUP      = 0x0205
	WM_MOUSELEAVE     = 0x02A3
	WM_POWERBROADCAST = 0x0218
	WM_APP            = 0x8000

	WS_POPUP         = 0x80000000
	WS_EX_TOOLWINDOW = 0x00000080
	WS_EX_TOPMOST    = 0x00000008
	WS_EX_NOACTIVATE = 0x08000000

	SW_HIDE = 0

	SWP_NOSIZE     = 0x0001
	SWP_NOMOVE     = 0x0002
	SWP_NOACTIVATE = 0x0010
	SWP_SHOWWINDOW = 0x0040

	NIM_ADD     = 0
	NIM_MODIFY  = 1
	NIM_DELETE  = 2
	NIF_MESSAGE = 1
	NIF_ICON    = 2
	NIF_TIP     = 4

	DT_CENTER       = 0x1
	DT_RIGHT        = 0x2
	DT_VCENTER      = 0x4
	DT_WORDBREAK    = 0x10
	DT_SINGLELINE   = 0x20
	DT_NOPREFIX     = 0x800
	DT_END_ELLIPSIS = 0x8000
)

var HWND_TOPMOST = ^uintptr(0) // (HWND)-1

type POINT struct{ X, Y int32 }
type RECT struct{ Left, Top, Right, Bottom int32 }

type WNDCLASSEX struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type MSG struct {
	Hwnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       POINT
	LPrivate uint32
}

type PAINTSTRUCT struct {
	Hdc       uintptr
	Erase     int32
	RcPaint   RECT
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

type NOTIFYICONDATA struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GuidItem        [16]byte
	BalloonIcon     uintptr
}

type TRACKMOUSEEVENT struct {
	Size      uint32
	Flags     uint32
	Track     uintptr
	HoverTime uint32
}

type SYSTEM_POWER_STATUS struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

type ICONINFO struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type BITMAPINFOHEADER struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// ---------- реестр: автозапуск ----------

const HKEY_CURRENT_USER = 0x80000001
const HKEY_LOCAL_MACHINE = 0x80000002
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// Диспетчер задач хранит здесь отметку «включено/отключено» для элементов Run.
// Если пользователь (или «оптимизатор») отключил запуск, запись в Run остаётся,
// но Windows её игнорирует. При включении автозапуска снимаем эту отметку.
const runApprovedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
const runName = "SvetUzhgorod"

func openRunKey() (uintptr, bool) {
	var h uintptr
	r := call(pRegCreateKeyEx, HKEY_CURRENT_USER, wptr(runKey), 0, 0, 0, 0xF003F /*KEY_ALL_ACCESS*/, 0, uintptr(unsafe.Pointer(&h)), 0)
	return h, r == 0
}

// clearStartupDisabled помечает автозапуск как включённый в StartupApproved\Run
// (первый байт 0x02 = включено; 0x03 и т.п. = отключено).
func clearStartupDisabled() {
	var h uintptr
	if call(pRegCreateKeyEx, HKEY_CURRENT_USER, wptr(runApprovedKey), 0, 0, 0, 0xF003F, 0, uintptr(unsafe.Pointer(&h)), 0) != 0 {
		return
	}
	defer call(pRegCloseKey, h)
	v := [12]byte{0x02} // 02 00 00 … — Windows считает элемент включённым
	call(pRegSetValueEx, h, wptr(runName), 0, 3 /*REG_BINARY*/, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)))
}

// setAutostart включает/выключает автозапуск. Основной способ — задача в
// Планировщике (createLogonTask): её не отключает Диспетчер задач и не снимает
// Windows после сбоя. Run-ключ оставлен лишь как запасной путь, если задачу
// создать не удалось; при успехе задачи Run-ключ убираем, чтобы не запускалось дважды.
func setAutostart(on bool, exe string) bool {
	if !on {
		removeAutostartTasks()
		delRunValue()
		return true
	}
	if installLogonTask(exe) {
		installWatchdogTask(exe) // дополнительный сторож; не критично, если не выйдет
		delRunValue()
	} else {
		setRunValue(exe)
	}
	return true
}

// autostartEnabled — включён ли автозапуск (по намерению). Намерение хранит сам
// факт наличия XML-шаблона задачи (его пишет createLogonTask, удаляет — выключение);
// задача в реестре и старый Run-ключ учитываются для совместимости и миграции.
func autostartEnabled() bool {
	return taskWanted() || taskExists(taskSchedName) || runValueExists()
}

func runValueExists() bool {
	h, ok := openRunKey()
	if !ok {
		return false
	}
	defer call(pRegCloseKey, h)
	return call(pRegQueryValue, h, wptr(runName), 0, 0, 0, 0) == 0
}

func delRunValue() {
	if h, ok := openRunKey(); ok {
		call(pRegDeleteValue, h, wptr(runName))
		call(pRegCloseKey, h)
	}
}

func setRunValue(exe string) bool {
	h, ok := openRunKey()
	if !ok {
		return false
	}
	defer call(pRegCloseKey, h)
	v, _ := utf16FromString(`"` + exe + `" --autostart`)
	r := call(pRegSetValueEx, h, wptr(runName), 0, 1 /*REG_SZ*/, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2))
	clearStartupDisabled() // снять отметку «отключено» в Диспетчере задач
	return r == 0
}

// taskExists — зарегистрирована ли задача в Планировщике (ветка Tree читается
// обычным пользователем, процесс не порождаем).
func taskExists(name string) bool {
	var h uintptr
	key := `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Schedule\TaskCache\Tree\` + name
	if call(pRegOpenKeyEx, HKEY_LOCAL_MACHINE, wptr(key), 0, 0x20019 /*KEY_READ*/, uintptr(unsafe.Pointer(&h))) != 0 {
		return false
	}
	call(pRegCloseKey, h)
	return true
}

// instanceRunning — работает ли уже рабочий процесс (по его mutex одиночного
// запуска). Процесс не создаём — только проверяем.
func instanceRunning() bool {
	h := call(pOpenMutex, 0x00100000 /*SYNCHRONIZE*/, 0, wptr("SvetUzhgorod.SingleInstance"))
	if h != 0 {
		call(pCloseHandle, h)
		return true
	}
	return false
}

// ---------- сторож: не отвечает ли окно рабочего процесса ----------
//
// Сторож ловит обычные сбои по коду выхода, но зависший процесс не выходит —
// у него нет кода. childHung находит верхнее окно рабочего процесса по его PID
// и спрашивает Windows, отвечает ли оно (IsHungAppWindow). Обратный вызов для
// EnumWindows создаётся один раз: syscall.NewCallback нельзя звать в цикле.

var (
	hungPID   uint32
	hungFound uintptr
	hungEnum  = newCallback(func(h, _ uintptr) uintptr {
		var wp uint32
		call(pGetWindowThreadProcessId, h, uintptr(unsafe.Pointer(&wp)))
		if wp == hungPID {
			hungFound = h
			return 0 // нашли — остановить перебор
		}
		return 1 // продолжать
	})
)

func childHung(pid uint32) bool {
	if pid == 0 || hungEnum == 0 {
		return false
	}
	hungPID = pid
	hungFound = 0
	call(pEnumWindows, hungEnum, 0)
	if hungFound == 0 {
		return false // окна ещё нет (ранний старт) — не считаем зависанием
	}
	return call(pIsHungAppWindow, hungFound) != 0
}

// ---------- питание ----------

// acOnline: 1 — от сети, 0 — от батареи, -1 — неизвестно; hasBattery — есть ли батарея вообще.
func powerStatus() (acOnline int, hasBattery bool, percent int) {
	var s SYSTEM_POWER_STATUS
	if call(pGetSystemPowerStatus, uintptr(unsafe.Pointer(&s))) == 0 {
		return -1, false, -1
	}
	hasBattery = s.BatteryFlag != 128 && s.BatteryFlag != 255
	percent = int(s.BatteryLifePercent)
	if percent == 255 {
		percent = -1
	}
	switch s.ACLineStatus {
	case 0:
		return 0, hasBattery, percent
	case 1:
		return 1, hasBattery, percent
	}
	return -1, hasBattery, percent
}
