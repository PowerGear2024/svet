package main

// Минимальные привязки к WinAPI без сторонних библиотек — только syscall.
// Отдельный лёгкий виджет-монитор в стиле «Світло».

import (
	"math"
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	pRegisterClassEx          = user32.NewProc("RegisterClassExW")
	pCreateWindowEx           = user32.NewProc("CreateWindowExW")
	pDefWindowProc            = user32.NewProc("DefWindowProcW")
	pGetMessage               = user32.NewProc("GetMessageW")
	pPeekMessage              = user32.NewProc("PeekMessageW")
	pMsgWaitEx                = user32.NewProc("MsgWaitForMultipleObjectsEx")
	pKillTimer                = user32.NewProc("KillTimer")
	pGetDC                    = user32.NewProc("GetDC")
	pReleaseDC                = user32.NewProc("ReleaseDC")
	pTranslateMessage         = user32.NewProc("TranslateMessage")
	pDispatchMessage          = user32.NewProc("DispatchMessageW")
	pPostQuitMessage          = user32.NewProc("PostQuitMessage")
	pShowWindow               = user32.NewProc("ShowWindow")
	pSetWindowPos             = user32.NewProc("SetWindowPos")
	pLoadCursor               = user32.NewProc("LoadCursorW")
	pSetCursor                = user32.NewProc("SetCursor")
	pCreateIconIndirect       = user32.NewProc("CreateIconIndirect")
	pDestroyCursor            = user32.NewProc("DestroyCursor")
	pSetTimer                 = user32.NewProc("SetTimer")
	pGetCursorPos             = user32.NewProc("GetCursorPos")
	pSetCapture               = user32.NewProc("SetCapture")
	pReleaseCapture           = user32.NewProc("ReleaseCapture")
	pUpdateLayeredWin         = user32.NewProc("UpdateLayeredWindow")
	pDrawText                 = user32.NewProc("DrawTextW")
	pGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	pMonitorFromPoint         = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfo           = user32.NewProc("GetMonitorInfoW")
	pSetDpiCtx                = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForSystem          = user32.NewProc("GetDpiForSystem")
	pCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	pAppendMenu               = user32.NewProc("AppendMenuW")
	pTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	pDestroyMenu              = user32.NewProc("DestroyMenu")
	pSetForegroundWin         = user32.NewProc("SetForegroundWindow")
	pSysParamInfo             = user32.NewProc("SystemParametersInfoW")
	pMessageBox               = user32.NewProc("MessageBoxW")
	pEnumWindows              = user32.NewProc("EnumWindows")
	pGetClassName             = user32.NewProc("GetClassNameW")
	pGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")

	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pSetTextColor       = gdi32.NewProc("SetTextColor")
	pSetBkMode          = gdi32.NewProc("SetBkMode")
	pCreateFont         = gdi32.NewProc("CreateFontW")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pCreateBitmap       = gdi32.NewProc("CreateBitmap")
	pGdiFlush           = gdi32.NewProc("GdiFlush")
	pIntersectClipRect  = gdi32.NewProc("IntersectClipRect")
	pSelectClipRgn      = gdi32.NewProc("SelectClipRgn")
	pGetDeviceCaps      = gdi32.NewProc("GetDeviceCaps")

	pDwmFlush = dwmapi.NewProc("DwmFlush")

	pGetModuleHandle     = kernel32.NewProc("GetModuleHandleW")
	pCreateMutex         = kernel32.NewProc("CreateMutexW")
	pCloseHandle         = kernel32.NewProc("CloseHandle")
	pOpenProcess         = kernel32.NewProc("OpenProcess")
	pTerminateProcess    = kernel32.NewProc("TerminateProcess")
	pQueryImageName      = kernel32.NewProc("QueryFullProcessImageNameW")
	pCreateToolhelp      = kernel32.NewProc("CreateToolhelp32Snapshot")
	pProcess32First      = kernel32.NewProc("Process32FirstW")
	pProcess32Next       = kernel32.NewProc("Process32NextW")
	pGetCurrentProcessId = kernel32.NewProc("GetCurrentProcessId")
	pGetLogicalDrives    = kernel32.NewProc("GetLogicalDrives")
	pGetDriveType        = kernel32.NewProc("GetDriveTypeW")
	pGetCurrentThread    = kernel32.NewProc("GetCurrentThread")
	pSetThreadPriority   = kernel32.NewProc("SetThreadPriority")
	pSetFileAttributes   = kernel32.NewProc("SetFileAttributesW")
)

// call: адреса Go-переменных передаются в WinAPI как uintptr. Без uintptrescapes
// они лежат на стеке горутины, а стек может переехать прямо во время вызова —
// и Windows запишет результат по старому адресу. Директива переносит их в кучу.
//
//go:uintptrescapes
func call(p *syscall.LazyProc, a ...uintptr) uintptr {
	r, _, _ := p.Call(a...)
	return r
}

// callErr возвращает код ошибки именно этого вызова. Отдельный GetLastError
// в Go ненадёжен: между вызовами ошибку может сменить другой системный вызов.
//
//go:uintptrescapes
func callErr(p *syscall.LazyProc, a ...uintptr) (uintptr, uintptr) {
	r, _, e := p.Call(a...)
	return r, uintptr(e.(syscall.Errno))
}

// wptr держит UTF-16 живым до вызова syscall (иначе GC заберёт буфер).
var (
	wpinMu sync.Mutex
	wpin   [48]unsafe.Pointer
	wpinN  int
)

func wptr(s string) uintptr {
	p, _ := syscall.UTF16PtrFromString(s)
	wpinMu.Lock()
	wpin[wpinN%len(wpin)] = unsafe.Pointer(p)
	wpinN++
	wpinMu.Unlock()
	return uintptr(unsafe.Pointer(p))
}

// ---------- масштаб DPI ----------

var scale = 1.0    // итоговый множитель = DPI × пользовательский размер
var dpiScale = 1.0 // только DPI монитора

func S(v float64) int      { return int(math.Round(v * scale)) }
func px(v float64) float64 { return v * scale }

func setupDPI() {
	call(pSetDpiCtx, ^uintptr(3)) // -4 = PER_MONITOR_AWARE_V2
	if d := call(pGetDpiForSystem); d >= 72 {
		dpiScale = float64(d) / 96
	}
	scale = dpiScale
}

// sizeMuls — множитель размера по cfg.Scale (1..5), 3 = обычный (1.0).
var sizeMuls = [6]float64{0, 0.85, 0.92, 1.0, 1.18, 1.4}

func sizeMul(s int) float64 {
	if s >= 1 && s <= 5 {
		return sizeMuls[s]
	}
	return 1.0
}

// applyUIScale — пересчитать итоговый scale из DPI и выбранного пользователем размера.
func applyUIScale() { scale = dpiScale * sizeMul(cfg.Scale) }

// ---------- константы ----------

const (
	WM_DESTROY       = 0x0002
	WM_PAINT         = 0x000F
	WM_CLOSE         = 0x0010
	WM_QUIT          = 0x0012
	WM_SETCURSOR     = 0x0020
	WM_DISPLAYCHANGE = 0x007E
	WM_TIMER         = 0x0113
	WM_MOUSEMOVE     = 0x0200
	WM_LBUTTONDN     = 0x0201
	WM_LBUTTONUP     = 0x0202
	WM_RBUTTONUP     = 0x0205
	WM_COMMAND       = 0x0111

	WS_POPUP         = 0x80000000
	WS_EX_LAYERED    = 0x00080000
	WS_EX_TOOLWINDOW = 0x00000080
	WS_EX_TOPMOST     = 0x00000008
	WS_EX_NOACTIVATE  = 0x08000000
	WS_EX_TRANSPARENT = 0x00000020 // клики проходят насквозь (окно тени)

	SW_HIDE           = 0
	SW_SHOWNOACTIVATE = 4

	QS_ALLINPUT         = 0x04FF // любой ввод/сообщение будит ожидание
	MWMO_INPUTAVAILABLE = 0x0004 // вернуться сразу, если сообщение уже есть

	SWP_NOSIZE     = 0x0001
	SWP_NOMOVE     = 0x0002
	SWP_NOZORDER   = 0x0004
	SWP_NOACTIVATE = 0x0010
	SWP_SHOWWINDOW = 0x0040

	DT_LEFT         = 0x0
	DT_CENTER       = 0x1
	DT_RIGHT        = 0x2
	DT_VCENTER      = 0x4
	DT_SINGLELINE   = 0x20
	DT_END_ELLIPSIS = 0x8000
	DT_NOPREFIX     = 0x800
	DT_CALCRECT     = 0x400

	TPM_RIGHTBUTTON = 0x0002
	MF_STRING       = 0x0000

	PM_REMOVE = 0x0001
	VREFRESH  = 116

	SM_CXSCREEN = 0
	SM_CYSCREEN = 1
	SM_CXCURSOR = 13
	SM_CYCURSOR = 14

	idExit = 1
)

var HWND_TOPMOST = ^uintptr(0) // (HWND)-1

type POINT struct{ X, Y int32 }
type RECT struct{ Left, Top, Right, Bottom int32 }
type SIZE struct{ CX, CY int32 }
type blendFn struct{ Op, Flags, Alpha, Format byte }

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
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
}

type ICONINFO struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	_        uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type processEntry32 struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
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
