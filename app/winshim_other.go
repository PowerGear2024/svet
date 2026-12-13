//go:build !windows

package main

import (
	"errors"
	"os/exec"
)

// Заглушки WinAPI: go test на Linux собирает пакет и гоняет логику,
// которая не рисует окна. Вызовы ничего не делают.

type lazyDLL struct{}
type lazyProc struct{}
type winHandle = uintptr

func newLazyDLL(string) *lazyDLL { return &lazyDLL{} }

func (d *lazyDLL) NewProc(string) *lazyProc { return &lazyProc{} }

func (p *lazyProc) Call(...uintptr) (uintptr, uintptr, error) { return 0, 0, nil }
func (p *lazyProc) Find() error                               { return errors.New("winapi") }

func newCallback(any) uintptr { return 0 }

func utf16PtrFromString(s string) (*uint16, error) {
	u := make([]uint16, len(s)+1)
	for i, r := range []rune(s) {
		if i >= len(u)-1 {
			break
		}
		u[i] = uint16(r)
	}
	return &u[0], nil
}

func utf16ToString(s []uint16) string {
	n := 0
	for n < len(s) && s[n] != 0 {
		n++
	}
	r := make([]rune, n)
	for i := 0; i < n; i++ {
		r[i] = rune(s[i])
	}
	return string(r)
}

func utf16FromString(s string) ([]uint16, error) {
	p, err := utf16PtrFromString(s)
	if err != nil || p == nil {
		return nil, err
	}
	out := make([]uint16, 0, len(s)+1)
	// utf16PtrFromString returns a slice-backed pointer; rebuild from the string.
	for _, r := range s {
		out = append(out, uint16(r))
	}
	out = append(out, 0)
	return out, nil
}

func syscallN(uintptr, ...uintptr) (uintptr, uintptr, error) { return 0, 0, nil }

func getProcAddress(winHandle, string) (uintptr, error) { return 0, errors.New("winapi") }

func createFile(*uint16) (winHandle, error) { return 0, errors.New("winapi") }

func readFile(winHandle, []byte, *uint32) error { return errors.New("winapi") }

func closeHandle(winHandle) {}

func hideWindow(*exec.Cmd) {}
