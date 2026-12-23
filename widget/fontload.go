package main

import (
	_ "embed"
	"syscall"
	"unsafe"
)

// Tektur, SIL OFL 1.1. В сборку входят только SemiBold и Bold, урезанные
// до цифр, знаков времени и кириллицы отсчёта. Полный текст лицензии —
// fonts/OFL.txt.

//go:embed fonts/Tektur-SemiBold.ttf
var tekturSemi []byte

//go:embed fonts/Tektur-Bold.ttf
var tekturBold []byte

var (
	pAddFontMem = gdi32.NewProc("AddFontMemResourceEx")
	tekturOK    bool
	tekturHold  [][]byte
)

func loadDisplayFonts() {
	if tekturOK || len(tekturSemi) == 0 || len(tekturBold) == 0 {
		return
	}
	tekturHold = [][]byte{tekturSemi, tekturBold}
	ok := true
	for _, blob := range tekturHold {
		var n uint32
		r, _, _ := pAddFontMem.Call(uintptr(unsafe.Pointer(&blob[0])), uintptr(len(blob)), 0, uintptr(unsafe.Pointer(&n)))
		if r == 0 || n == 0 {
			ok = false
		}
	}
	tekturOK = ok
	_ = syscall.EINVAL
}

func displayFace() string {
	if themeLook() == lookTechno && tekturOK {
		return "Tektur"
	}
	return uiFace
}
