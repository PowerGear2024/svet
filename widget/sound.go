package main

// Звук тревоги. siren.wav — фрагмент записи сирены гражданской обороны
// «Civil-defense-siren-waver.ogg» (автор Techtonic, Wikimedia Commons),
// общественное достояние.

import (
	_ "embed"
	"syscall"
	"unsafe"
)

//go:embed siren.wav
var sirenWav []byte

var pPlaySound = syscall.NewLazyDLL("winmm.dll").NewProc("PlaySoundW")

// playSiren играет сирену один раз, не задерживая окно.
func playSiren() {
	const async, nodefault, memory = 1, 2, 4
	call(pPlaySound, uintptr(unsafe.Pointer(&sirenWav[0])), 0, async|nodefault|memory)
}

func stopSound() { call(pPlaySound, 0, 0, 0) }
