//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// Тонкие имена поверх syscall, чтобы тот же код собирался и на Linux (тесты).
// На Windows это прямые вызовы, поведение не меняется.

type lazyDLL = syscall.LazyDLL
type lazyProc = syscall.LazyProc
type winHandle = syscall.Handle

func newLazyDLL(name string) *lazyDLL { return syscall.NewLazyDLL(name) }

func newCallback(fn any) uintptr { return syscall.NewCallback(fn) }

func utf16PtrFromString(s string) (*uint16, error) { return syscall.UTF16PtrFromString(s) }
func utf16ToString(s []uint16) string              { return syscall.UTF16ToString(s) }
func utf16FromString(s string) ([]uint16, error)   { return syscall.UTF16FromString(s) }

func syscallN(p uintptr, args ...uintptr) (uintptr, uintptr, error) {
	return syscall.SyscallN(p, args...)
}

func getProcAddress(module winHandle, name string) (uintptr, error) {
	return syscall.GetProcAddress(module, name)
}

func createFile(name *uint16) (winHandle, error) {
	return syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
}

func readFile(h winHandle, buf []byte, n *uint32) error {
	return syscall.ReadFile(h, buf, n, nil)
}

func closeHandle(h winHandle) { _ = syscall.CloseHandle(h) }

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
