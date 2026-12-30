//go:build darwin && cgo && macauth && !server

package deviceauth

/*
#cgo LDFLAGS: -ldingdeviceauth -L/usr/lib/swift -framework CryptoKit -framework Security -framework LocalAuthentication -framework Foundation -framework AppKit
#include <stdbool.h>
#include <stdlib.h>
bool dingCanVerify(bool quick);
bool dingVerify(const char *reason);
bool dingStore(const unsigned char *secret, const char *reason);
bool dingLoad(unsigned char *out, const char *reason);
bool dingRemove(void);
*/
import "C"

import (
	_ "embed"
	"unsafe"
)

// Include the bridge source in Go's build cache key when the library changes.
//
//go:embed DeviceAuth.swift
var _ string

func available() bool      { return bool(C.dingCanVerify(false)) }
func quickAvailable() bool { return bool(C.dingCanVerify(true)) }
func remove() bool         { return bool(C.dingRemove()) }

func verify(reason string) bool {
	msg := C.CString(reason)
	defer C.free(unsafe.Pointer(msg))
	return bool(C.dingVerify(msg))
}

func store(secret []byte, reason string) bool {
	msg := C.CString(reason)
	defer C.free(unsafe.Pointer(msg))
	return bool(C.dingStore((*C.uchar)(&secret[0]), msg))
}

func load(secret []byte, reason string) bool {
	msg := C.CString(reason)
	defer C.free(unsafe.Pointer(msg))
	return bool(C.dingLoad((*C.uchar)(&secret[0]), msg))
}
