package main

// Минимальные привязки к WinAPI без сторонних библиотек — только syscall.
// Установщик виджета-монитора в стиле «Світло».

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

	pRegisterClassEx  = user32.NewProc("RegisterClassExW")
	pCreateWindowEx   = user32.NewProc("CreateWindowExW")
	pDefWindowProc    = user32.NewProc("DefWindowProcW")
	pGetMessage       = user32.NewProc("GetMessageW")
	pTranslateMessage = user32.NewProc("TranslateMessage")
	pDispatchMessage  = user32.NewProc("DispatchMessageW")
	pPostQuitMessage  = user32.NewProc("PostQuitMessage")
	pShowWindow       = user32.NewProc("ShowWindow")
	pSetWindowPos     = user32.NewProc("SetWindowPos")
	pLoadCursor       = user32.NewProc("LoadCursorW")
	pLoadIcon         = user32.NewProc("LoadIconW")
	pSetCursor        = user32.NewProc("SetCursor")
	pGetCursorPos     = user32.NewProc("GetCursorPos")
	pSetCapture       = user32.NewProc("SetCapture")
	pReleaseCapture   = user32.NewProc("ReleaseCapture")
	pUpdateLayeredWin = user32.NewProc("UpdateLayeredWindow")
	pDrawText         = user32.NewProc("DrawTextW")
	pGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	pSetDpiCtx        = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForSystem  = user32.NewProc("GetDpiForSystem")
	pSetForegroundWin = user32.NewProc("SetForegroundWindow")

	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pSetTextColor       = gdi32.NewProc("SetTextColor")
	pSetBkMode          = gdi32.NewProc("SetBkMode")
	pCreateFont         = gdi32.NewProc("CreateFontW")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pGdiFlush           = gdi32.NewProc("GdiFlush")

	pGetModuleHandle = kernel32.NewProc("GetModuleHandleW")
)

// call: адреса Go-переменных уходят в WinAPI как uintptr. Директива держит их
// в куче: иначе стек горутины может переехать прямо во время вызова.
//
//go:uintptrescapes
func call(p *syscall.LazyProc, a ...uintptr) uintptr {
	r, _, _ := p.Call(a...)
	return r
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

func utf16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

// ---------- масштаб DPI ----------

var scale = 1.0

func S(v float64) int       { return int(math.Round(v * scale)) }
func px(v float64) float64  { return v * scale }

func setupDPI() {
	call(pSetDpiCtx, ^uintptr(3)) // -4 = PER_MONITOR_AWARE_V2
	if d := call(pGetDpiForSystem); d >= 72 {
		scale = float64(d) / 96
	}
}

// ---------- константы ----------

const (
	WM_DESTROY   = 0x0002
	WM_CLOSE     = 0x0010
	WM_SETCURSOR = 0x0020
	WM_KEYDOWN   = 0x0100
	WM_MOUSEMOVE = 0x0200
	WM_LBUTTONDN = 0x0201
	WM_LBUTTONUP = 0x0202

	WS_POPUP      = 0x80000000
	WS_EX_LAYERED = 0x00080000
	WS_EX_APPWIN  = 0x00040000

	SW_SHOW = 5

	SWP_NOSIZE     = 0x0001
	SWP_NOMOVE     = 0x0002
	SWP_NOACTIVATE = 0x0010
	SWP_SHOWWINDOW = 0x0040

	DT_LEFT       = 0x0
	DT_CENTER     = 0x1
	DT_RIGHT      = 0x2
	DT_VCENTER    = 0x4
	DT_WORDBREAK  = 0x10
	DT_SINGLELINE = 0x20
	DT_NOPREFIX   = 0x800
	DT_CALCRECT   = 0x400
	DT_END_ELLIPSIS = 0x8000

	SM_CXSCREEN = 0
	SM_CYSCREEN = 1

	IDC_ARROW = 32512
	IDC_HAND  = 32649

	VK_ESCAPE = 0x1B
	VK_RETURN = 0x0D
)

var HWND_TOP = uintptr(0)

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
