//go:build windows && !server

package deviceauth

import (
	"runtime"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Model WinRT completion without an interactive desktop, an enrolled Hello
// identity or any access to the runner's user credentials.
func TestHelloRequiresCompletedVerifiedResult(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, tc := range []struct {
		name            string
		status, verdict int32
		resultHR        uintptr
		allow           bool
	}{
		{"verified", 1, 0, 0, true},
		{"canceled", 2, 0, 0, false},
		{"failed", 3, 0, 0, false},
		{"busy", 1, 4, 0, false},
		{"unavailable", 1, 1, 0, false},
		{"user refused", 1, 6, 0, false},
		{"result error", 1, 0, 0x80004005, false},
	} {
		count := 0
		release := windows.NewCallback(func(*inspectable) uintptr { count++; return 0 })
		info := &inspectable{methods: &[11]uintptr{
			2: release,
			7: windows.NewCallback(func(_ *inspectable, out *int32) uintptr {
				*out = tc.status
				return 0
			}),
		}}
		op := inspectable{methods: &[11]uintptr{
			0: windows.NewCallback(func(_ *inspectable, _ *windows.GUID, out **inspectable) uintptr {
				*out = info
				return 0
			}),
			2: release,
			8: windows.NewCallback(func(_ *inspectable, out *int32) uintptr {
				*out = tc.verdict
				return tc.resultHR
			}),
		}}
		if op.completed(time.Second) != tc.allow || count != 2 {
			t.Errorf("incorrect verification result or release count for %s", tc.name)
		}
	}
}
