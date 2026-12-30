//go:build windows && !server

package deviceauth

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 applications must use IUserConsentVerifierInterop with an HWND. A
// successful API call by itself never counts as successful verification.
var (
	winrt        = windows.NewLazySystemDLL("combase.dll")
	initialize   = winrt.NewProc("RoInitialize")
	uninitialize = winrt.NewProc("RoUninitialize")
	factory      = winrt.NewProc("RoGetActivationFactory")
	newString    = winrt.NewProc("WindowsCreateString")
	dropString   = winrt.NewProc("WindowsDeleteString")
)

// Interface IDs from the Windows SDK's UserConsentVerifierInterop.h,
// windows.security.credentials.ui.h and asyncinfo.h.
const (
	iidInterop   = "{39E050C3-4E74-441A-8DC0-B81104DF949C}"
	iidStatics   = "{AF4F3F91-564C-4DDC-B8B5-973447627C65}"
	iidResult    = "{FD596FFD-2318-558F-9DBE-D21DF43764A5}" // IAsyncOperation<UserConsentVerificationResult>
	iidAsyncInfo = "{00000036-0000-0000-C000-000000000046}"
)

func foreground() windows.HWND {
	hwnd := windows.GetForegroundWindow()
	var owner uint32
	if hwnd == 0 {
		return 0
	}
	if _, err := windows.GetWindowThreadProcessId(hwnd, &owner); err != nil || owner != windows.GetCurrentProcessId() {
		return 0
	}
	return hwnd
}

// Both WinRT interfaces inherit IInspectable. The first six entries belong
// to IUnknown and IInspectable.
type inspectable struct{ methods *[11]uintptr }

func (i *inspectable) release() {
	syscall.SyscallN(i.methods[2], uintptr(unsafe.Pointer(i)))
}

func hstring(s string) uintptr {
	data, err := windows.UTF16FromString(s)
	if err != nil {
		return 0
	}
	var h uintptr
	hr, _, _ := newString.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)-1), uintptr(unsafe.Pointer(&h)))
	if int32(hr) < 0 {
		return 0
	}
	return h
}

func verifierFactory(name uintptr, iid string) *inspectable {
	id, err := windows.GUIDFromString(iid)
	if err != nil {
		return nil
	}
	var ptr *inspectable
	hr, _, _ := factory.Call(name, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&ptr)))
	if int32(hr) < 0 {
		return nil
	}
	return ptr
}

// The operation and its IAsyncInfo stay on one initialized OS thread. A
// bounded wait on the binding worker leaves the Wails window responsive.
func (op *inspectable) completed(timeout time.Duration) bool {
	defer op.release()
	id, err := windows.GUIDFromString(iidAsyncInfo)
	if err != nil {
		return false
	}
	var info *inspectable
	hr, _, _ := syscall.SyscallN(op.methods[0], uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&info)))
	if int32(hr) < 0 || info == nil {
		return false
	}
	defer info.release()
	until := time.Now().Add(timeout)
	for time.Now().Before(until) {
		status := int32(-1)
		hr, _, _ = syscall.SyscallN(info.methods[7], uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&status)))
		if int32(hr) < 0 {
			return false
		}
		switch status {
		case 0: // Started
			time.Sleep(15 * time.Millisecond)
		case 1: // Completed
			result := int32(-1)
			hr, _, _ = syscall.SyscallN(op.methods[8], uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(&result)))
			// Both UserConsentVerifierAvailability.Available and
			// UserConsentVerificationResult.Verified have value zero.
			return hr == 0 && result == 0
		default: // Canceled, Error or unknown
			return false
		}
	}
	syscall.SyscallN(info.methods[9], uintptr(unsafe.Pointer(info))) // Cancel
	return false
}

func hello(reason string, requireInterop bool) bool {
	for _, proc := range []*windows.LazyProc{initialize, uninitialize, factory, newString, dropString} {
		if proc.Find() != nil {
			return false
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := initialize.Call(1) // RO_INIT_MULTITHREADED
	if int32(hr) < 0 {
		return false
	}
	defer uninitialize.Call()
	name := hstring("Windows.Security.Credentials.UI.UserConsentVerifier")
	if name == 0 {
		return false
	}
	defer dropString.Call(name)
	var interop *inspectable
	if requireInterop {
		interop = verifierFactory(name, iidInterop)
		if interop == nil {
			return false
		}
		defer interop.release()
	}
	var op *inspectable
	if reason == "" {
		statics := verifierFactory(name, iidStatics)
		if statics == nil {
			return false
		}
		defer statics.release()
		hr, _, _ = syscall.SyscallN(statics.methods[6], uintptr(unsafe.Pointer(statics)), uintptr(unsafe.Pointer(&op)))
		return hr == 0 && op != nil && op.completed(3*time.Second)
	}
	hwnd := foreground()
	result, err := windows.GUIDFromString(iidResult)
	if err != nil || interop == nil || hwnd == 0 {
		return false
	}
	message := hstring(reason)
	if message == 0 {
		return false
	}
	defer dropString.Call(message)
	hr, _, _ = syscall.SyscallN(interop.methods[6], uintptr(unsafe.Pointer(interop)), uintptr(hwnd), message,
		uintptr(unsafe.Pointer(&result)), uintptr(unsafe.Pointer(&op)))
	return hr == 0 && op != nil && op.completed(2*time.Minute)
}

func available() bool           { return hello("", true) }
func verify(reason string) bool { return hello(reason, true) }
