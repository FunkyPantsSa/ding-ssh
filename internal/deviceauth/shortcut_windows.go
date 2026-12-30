//go:build windows && !server

package deviceauth

import (
	"encoding/base64"
	"errors"
	"unsafe"

	"github.com/zalando/go-keyring"
	"golang.org/x/sys/windows"
)

// Keep only an RSA-OAEP ciphertext in Credential Manager. The decrypt-only
// key stays with the Windows Hello provider, which must require a fresh
// gesture. Never fall back to the software provider or a plaintext credential.
const (
	service        = "com.funkypantssa.ding-ssh.quick-unlock.v1"
	account        = "device"
	passport       = "Microsoft Passport Key Storage Provider"
	encryptedSize  = 256
	allowDecrypt   = 1
	requireGesture = 1
	oaep           = 4
	silent         = 0x40 // NCRYPT_SILENT_FLAG
)

var (
	cng          = windows.NewLazySystemDLL("ncrypt.dll")
	openProvider = cng.NewProc("NCryptOpenStorageProvider")
	openKey      = cng.NewProc("NCryptOpenKey")
	createKey    = cng.NewProc("NCryptCreatePersistedKey")
	finalizeKey  = cng.NewProc("NCryptFinalizeKey")
	deleteKey    = cng.NewProc("NCryptDeleteKey")
	freeObject   = cng.NewProc("NCryptFreeObject")
	getProperty  = cng.NewProc("NCryptGetProperty")
	setProperty  = cng.NewProc("NCryptSetProperty")
	encrypt      = cng.NewProc("NCryptEncrypt")
	decrypt      = cng.NewProc("NCryptDecrypt")
)

func wide(s string) *uint16 {
	ptr, _ := windows.UTF16PtrFromString(s) // fixed identifiers only
	return ptr
}

func provider() uintptr {
	for _, proc := range []*windows.LazyProc{openProvider, openKey, createKey, finalizeKey, deleteKey, freeObject,
		getProperty, setProperty, encrypt, decrypt} {
		if proc.Find() != nil {
			return 0
		}
	}
	var p uintptr
	code, _, _ := openProvider.Call(uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(wide(passport))), 0)
	if code != 0 {
		return 0
	}
	return p
}

func quickAvailable() bool {
	p := provider()
	if p == 0 {
		return false
	}
	defer freeObject.Call(p)
	return hello("", false)
}

func keyName() *uint16 {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil
	}
	return wide(user.User.Sid.String() + "//DING-SSH//quick-unlock-v1")
}

func setDWORD(key uintptr, name string, value uint32) bool {
	rc, _, _ := setProperty.Call(key, uintptr(unsafe.Pointer(wide(name))), uintptr(unsafe.Pointer(&value)), 4, 0)
	return rc == 0
}

func checkDWORD(key uintptr, name string, expected uint32) bool {
	var value, n uint32
	rc, _, _ := getProperty.Call(key, uintptr(unsafe.Pointer(wide(name))), uintptr(unsafe.Pointer(&value)), 4, uintptr(unsafe.Pointer(&n)), 0)
	return rc == 0 && n == 4 && value == expected
}

func protected(key uintptr) bool {
	return checkDWORD(key, "Key Usage", allowDecrypt) && checkDWORD(key, "NgcCacheType", requireGesture)
}

func parentWindow(key uintptr, reason string) bool {
	hwnd := foreground()
	msg, err := windows.UTF16FromString(reason)
	if err != nil || hwnd == 0 {
		return false
	}
	rc, _, _ := setProperty.Call(key, uintptr(unsafe.Pointer(wide("HWND Handle"))), uintptr(unsafe.Pointer(&hwnd)), unsafe.Sizeof(hwnd), 0)
	if rc != 0 {
		return false
	}
	rc, _, _ = setProperty.Call(key, uintptr(unsafe.Pointer(wide("Use Context"))), uintptr(unsafe.Pointer(&msg[0])), uintptr(len(msg)*2), 0)
	return rc == 0
}

func transform(proc *windows.LazyProc, key uintptr, input, output []byte, expected uint32) bool {
	// BCRYPT_OAEP_PADDING_INFO
	info := struct {
		hash  *uint16
		label *byte
		size  uint32
	}{hash: wide("SHA256")}
	var written uint32
	rc, _, _ := proc.Call(key, uintptr(unsafe.Pointer(&input[0])), uintptr(len(input)), uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Pointer(&output[0])), uintptr(len(output)), uintptr(unsafe.Pointer(&written)), oaep)
	return rc == 0 && written == expected
}

func store(secret []byte, reason string) (stored bool) {
	p := provider()
	if p == 0 {
		return false
	}
	defer freeObject.Call(p)
	name := keyName()
	if name == nil {
		return false
	}
	var key uintptr
	const overwriteOrphan = 0x80 // enrollment only when no shortcut is enabled
	rc, _, _ := createKey.Call(p, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(wide("RSA"))), uintptr(unsafe.Pointer(name)), 0, overwriteOrphan)
	if rc != 0 || key == 0 {
		return false
	}
	defer func() {
		if !stored {
			if code, _, _ := deleteKey.Call(key, silent); code == 0 {
				return // NCryptDeleteKey consumes the handle on success.
			}
		}
		freeObject.Call(key)
	}()
	if !setDWORD(key, "Length", encryptedSize*8) || !setDWORD(key, "Key Usage", allowDecrypt) ||
		!setDWORD(key, "NgcCacheType", requireGesture) || !parentWindow(key, reason) {
		return false
	}
	rc, _, _ = finalizeKey.Call(key, 0)
	if rc != 0 || !protected(key) {
		return false
	}
	ciphertext := make([]byte, encryptedSize)
	if !transform(encrypt, key, secret, ciphertext, encryptedSize) {
		return false
	}
	return keyring.Set(service, account, base64.StdEncoding.EncodeToString(ciphertext)) == nil
}

func existing(p, flags uintptr) (uintptr, uint32) {
	name := keyName()
	if name == nil {
		return 0, 1
	}
	var key uintptr
	rc, _, _ := openKey.Call(p, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(name)), 0, flags)
	return key, uint32(rc)
}

func load(secret []byte, reason string) bool {
	encoded, err := keyring.Get(service, account)
	if err != nil {
		return false
	}
	ciphertext, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(ciphertext) != encryptedSize {
		return false
	}
	p := provider()
	if p == 0 {
		return false
	}
	defer freeObject.Call(p)
	key, rc := existing(p, 0)
	if rc != 0 || key == 0 {
		return false
	}
	defer freeObject.Call(key)
	if !protected(key) || !parentWindow(key, reason) || !setDWORD(key, "PinCacheIsGestureRequired", requireGesture) {
		return false
	}
	plain := make([]byte, encryptedSize)
	defer clear(plain)
	if !transform(decrypt, key, ciphertext, plain, shortcutSize) {
		return false
	}
	copy(secret, plain)
	return true
}

func remove() bool {
	err := keyring.Delete(service, account)
	removed := err == nil || errors.Is(err, keyring.ErrNotFound)
	p := provider()
	if p == 0 {
		return false
	}
	defer freeObject.Call(p)
	// Recovery must not trigger a Windows Hello prompt, even during cleanup.
	key, rc := existing(p, silent)
	if rc != 0 || key == 0 {
		return removed && (rc == 0x8009000d || rc == 0x80090016) // NTE_NO_KEY, NTE_BAD_KEYSET
	}
	if code, _, _ := deleteKey.Call(key, silent); code != 0 {
		freeObject.Call(key)
		return false
	}
	return removed // NCryptDeleteKey frees its handle on success
}
