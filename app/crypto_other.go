//go:build !windows

package main

import "encoding/binary"

// Не-Windows замена DPAPI — только чтобы go test гонял конверт, отказ от
// подмены и перенос старых файлов. На Windows этот файл не собирается:
// там CryptProtectData, та же энтропия и тот же заголовок SVETENC1.
//
// Внутренний блоб (после заголовка):
//
//	SVST | mac uint32le | len uint32le | plain[i] XOR entropy[i%n] XOR byte(i)
//
// mac — FNV-1a от открытого текста. Любая правка байта ломает mac.

func protect(plain []byte) ([]byte, error) {
	mac := stubMAC(plain)
	out := make([]byte, 12+len(plain))
	copy(out, []byte("SVST"))
	binary.LittleEndian.PutUint32(out[4:], mac)
	binary.LittleEndian.PutUint32(out[8:], uint32(len(plain)))
	key := []byte("SvetUzhgorod-DPAPI-v1")
	for i, b := range plain {
		out[12+i] = b ^ key[i%len(key)] ^ byte(i)
	}
	return out, nil
}

func unprotect(blob []byte) ([]byte, error) {
	if len(blob) < 12 || string(blob[:4]) != "SVST" {
		return nil, errTampered
	}
	want := binary.LittleEndian.Uint32(blob[4:])
	n := binary.LittleEndian.Uint32(blob[8:])
	if uint32(len(blob)-12) != n {
		return nil, errTampered
	}
	key := []byte("SvetUzhgorod-DPAPI-v1")
	plain := make([]byte, n)
	for i := range plain {
		plain[i] = blob[12+i] ^ key[i%len(key)] ^ byte(i)
	}
	if stubMAC(plain) != want {
		return nil, errTampered
	}
	return plain, nil
}

func stubMAC(p []byte) uint32 {
	h := uint32(0x811c9dc5)
	for _, b := range p {
		h ^= uint32(b)
		h *= 0x01000193
	}
	return h
}
