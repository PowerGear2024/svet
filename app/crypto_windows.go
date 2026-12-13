//go:build windows

package main

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

// Windows DPAPI. Тот же конверт, что у Rust-модулей: CryptProtectData /
// CryptUnprotectData, флаг CRYPTPROTECT_UI_FORBIDDEN, энтропия
// «SvetUzhgorod-DPAPI-v1». Чужих библиотек нет — только crypt32 и kernel32.

const cryptProtectUIForbidden = 0x1

var dpapiEntropy = []byte("SvetUzhgorod-DPAPI-v1")

var (
	crypt32             = syscall.NewLazyDLL("crypt32.dll")
	pCryptProtectData   = crypt32.NewProc("CryptProtectData")
	pCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	pLocalFree          = kernel32.NewProc("LocalFree")
)

// dataBlob — DATA_BLOB. На amd64 между Size и указателем 4 байта выравнивания,
// как у структуры Windows.
type dataBlob struct {
	Size uint32
	Data *byte
}

func protect(plain []byte) ([]byte, error) {
	in := dataBlob{}
	if len(plain) > 0 {
		in.Size = uint32(len(plain))
		in.Data = &plain[0]
	}
	ent := dataBlob{Size: uint32(len(dpapiEntropy)), Data: &dpapiEntropy[0]}
	var out dataBlob
	r, _, e := pCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		uintptr(unsafe.Pointer(&ent)),
		0,
		0,
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&out)),
	)
	runtime.KeepAlive(plain)
	runtime.KeepAlive(dpapiEntropy)
	if r == 0 {
		if e != nil && e != syscall.Errno(0) {
			return nil, e
		}
		return nil, errors.New("CryptProtectData")
	}
	n := int(out.Size)
	buf := make([]byte, n)
	if n > 0 && out.Data != nil {
		copy(buf, unsafe.Slice(out.Data, n))
	}
	if out.Data != nil {
		pLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
	}
	return buf, nil
}

func unprotect(blob []byte) ([]byte, error) {
	if len(blob) == 0 {
		return nil, errTampered
	}
	in := dataBlob{Size: uint32(len(blob)), Data: &blob[0]}
	ent := dataBlob{Size: uint32(len(dpapiEntropy)), Data: &dpapiEntropy[0]}
	var out dataBlob
	r, _, e := pCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		uintptr(unsafe.Pointer(&ent)),
		0,
		0,
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&out)),
	)
	runtime.KeepAlive(blob)
	runtime.KeepAlive(dpapiEntropy)
	if r == 0 {
		if out.Data != nil {
			pLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
		}
		if e != nil && e != syscall.Errno(0) {
			return nil, errTampered
		}
		return nil, errTampered
	}
	n := int(out.Size)
	buf := make([]byte, n)
	if n > 0 && out.Data != nil {
		copy(buf, unsafe.Slice(out.Data, n))
	}
	if out.Data != nil {
		pLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
	}
	return buf, nil
}
