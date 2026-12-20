package main

// Доп-привязки WinAPI поверх базовых (win32.go от монітора): реестр для
// автозагрузки, подменю, и wstr (нужен winhttp.go из слоя данных Свет).

import (
	"syscall"
	"unsafe"
)

var (
	pRegCreateKeyEx  = advapi32.NewProc("RegCreateKeyExW")
	pRegSetValueEx   = advapi32.NewProc("RegSetValueExW")
	pRegQueryValueEx = advapi32.NewProc("RegQueryValueExW")
	pRegDeleteValue  = advapi32.NewProc("RegDeleteValueW")
	pRegCloseKey     = advapi32.NewProc("RegCloseKey")

	pCreateMenu  = user32.NewProc("CreateMenu")
	pGetCursorP2 = user32.NewProc("GetCursorPos")
)

const (
	hkeyCurrentUser = 0x80000001
	keyRead         = 0x20019
	keyWrite        = 0x20006
	regSZ           = 1

	MF_POPUP     = 0x0010
	MF_CHECKED   = 0x0008
	MF_SEPARATOR = 0x0800
	MF_GRAYED    = 0x0001
)

// wstr — UTF-16 указатель (винхттп слоя данных Свет зовёт именно wstr).
func wstr(s string) *uint16 { return utf16(s) }

// menuItem добавляет пункт с текстом.
func menuItem(menu, flags, id uintptr, text string) {
	call(pAppendMenu, menu, flags, id, uintptr(unsafe.Pointer(wstr(text))))
}

// subMenu — новое всплывающее подменю.
func subMenu() uintptr { return call(pCreatePopupMenu) }

var _ = syscall.UTF16FromString
