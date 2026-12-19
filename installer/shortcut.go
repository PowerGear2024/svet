package main

// Ярлыки (.lnk) через COM IShellLink и запись в автозагрузку — только syscall.

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	ole32   = syscall.NewLazyDLL("ole32.dll")
	shell32 = syscall.NewLazyDLL("shell32.dll")
	advapi  = syscall.NewLazyDLL("advapi32.dll")

	pCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	pCoUninitialize   = ole32.NewProc("CoUninitialize")
	pCoCreateInstance = ole32.NewProc("CoCreateInstance")

	pSHGetFolderPath = shell32.NewProc("SHGetFolderPathW")
	pSHChangeNotify  = shell32.NewProc("SHChangeNotify")

	pRegCreateKeyEx = advapi.NewProc("RegCreateKeyExW")
	pRegSetValueEx  = advapi.NewProc("RegSetValueExW")
	pRegDeleteValue = advapi.NewProc("RegDeleteValueW")
	pRegCloseKey    = advapi.NewProc("RegCloseKey")
)

type guid struct {
	D1 uint32
	D2 uint16
	D3 uint16
	D4 [8]byte
}

var (
	clsidShellLink  = guid{0x00021401, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLinkW   = guid{0x000214F9, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile  = guid{0x0000010B, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

const (
	cslDesktop  = 0x10 // CSIDL_DESKTOPDIRECTORY
	cslPrograms = 0x02 // CSIDL_PROGRAMS (меню «Пуск» → Программы)

	hkeyCurrentUser = 0x80000001
	keySetValue     = 0x0002
	regSZ           = 1

	runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
)

func comCall(obj uintptr, idx int, a ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, a...)...)
	return r
}

// specialFolder — путь к системной папке по CSIDL.
func specialFolder(csidl int) (string, error) {
	buf := make([]uint16, 260)
	r := call(pSHGetFolderPath, 0, uintptr(csidl), 0, 0, uintptr(unsafe.Pointer(&buf[0])))
	if r != 0 {
		return "", fmt.Errorf("SHGetFolderPath(%d)=0x%x", csidl, r)
	}
	return syscall.UTF16ToString(buf), nil
}

// createShortcut создаёт .lnk на target со значком iconPath (индекс iconIdx).
func createShortcut(lnk, target, workdir, desc, iconPath string, iconIdx int32) error {
	call(pCoInitializeEx, 0, 2) // COINIT_APARTMENTTHREADED
	defer call(pCoUninitialize)

	var psl uintptr
	r := call(pCoCreateInstance,
		uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&psl)))
	if r != 0 || psl == 0 {
		return fmt.Errorf("CoCreateInstance=0x%x", r)
	}
	defer comCall(psl, 2) // Release

	tp := utf16(target)
	comCall(psl, 20, uintptr(unsafe.Pointer(tp))) // SetPath
	if workdir != "" {
		wp := utf16(workdir)
		comCall(psl, 9, uintptr(unsafe.Pointer(wp))) // SetWorkingDirectory
	}
	if desc != "" {
		dp := utf16(desc)
		comCall(psl, 7, uintptr(unsafe.Pointer(dp))) // SetDescription
	}
	if iconPath != "" {
		ip := utf16(iconPath)
		comCall(psl, 17, uintptr(unsafe.Pointer(ip)), uintptr(iconIdx)) // SetIconLocation
	}

	var ppf uintptr
	r = comCall(psl, 0, uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&ppf))) // QueryInterface
	if r != 0 || ppf == 0 {
		return fmt.Errorf("QueryInterface(IPersistFile)=0x%x", r)
	}
	defer comCall(ppf, 2) // Release

	lp := utf16(lnk)
	r = comCall(ppf, 6, uintptr(unsafe.Pointer(lp)), 1) // Save(path, TRUE)
	if r != 0 {
		return fmt.Errorf("Save=0x%x", r)
	}
	return nil
}

// refreshIcons просит проводник перечитать значки (чтобы новый ярлык показал свой
// значок сразу, без перезахода в систему).
func refreshIcons() {
	const SHCNE_ASSOCCHANGED = 0x08000000
	const SHCNF_IDLIST = 0
	call(pSHChangeNotify, SHCNE_ASSOCCHANGED, SHCNF_IDLIST, 0, 0)
}

// setAutostart добавляет (или убирает) запись автозагрузки для текущего пользователя.
func setAutostart(name, exe string, on bool) error {
	var hkey uintptr
	r := call(pRegCreateKeyEx, hkeyCurrentUser, wptr(runKeyPath), 0, 0, 0, keySetValue, 0,
		uintptr(unsafe.Pointer(&hkey)), 0)
	if r != 0 {
		return fmt.Errorf("RegCreateKeyEx=0x%x", r)
	}
	defer call(pRegCloseKey, hkey)
	n := utf16(name)
	if !on {
		call(pRegDeleteValue, hkey, uintptr(unsafe.Pointer(n)))
		return nil
	}
	v, _ := syscall.UTF16FromString(exe)
	r = call(pRegSetValueEx, hkey, uintptr(unsafe.Pointer(n)), 0, regSZ,
		uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2))
	if r != 0 {
		return fmt.Errorf("RegSetValueEx=0x%x", r)
	}
	return nil
}
