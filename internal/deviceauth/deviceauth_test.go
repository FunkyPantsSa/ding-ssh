package deviceauth

import (
	"testing"

	"ding-ssh/internal/appdir"
)

func TestIsolatedProfileNeverUsesDevice(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	if QuickAvailable() || Available() {
		t.Fatal("device available in isolated profile")
	}
	if Verify("check") != errUnavailable || Store(make([]byte, shortcutSize)) != errUnavailable || Delete() != errUnavailable {
		t.Fatal("attempted to reach personal system credentials")
	}
	if secret, err := Load("check"); err != errUnavailable || secret != nil {
		t.Fatal("isolated profile accessed a shortcut")
	}
}

func TestInvalidNativeRequestsFailBeforePrompt(t *testing.T) {
	for _, reason := range []string{"", " ", "x\x00y", "\xff"} {
		if Verify(reason) != errUnavailable {
			t.Fatal("invalid reason accepted")
		}
		if secret, err := Load(reason); err != errUnavailable || secret != nil {
			t.Fatal("invalid reason accepted for unlock")
		}
	}
	if Store(nil) != errUnavailable || Store(make([]byte, shortcutSize-1)) != errUnavailable {
		t.Fatal("invalid shortcut accepted")
	}
	if !operation.TryLock() {
		t.Fatal("operation leaked lock")
	}
	defer operation.Unlock()
	if Verify("check") != errUnavailable || Store(make([]byte, shortcutSize)) != errUnavailable {
		t.Fatal("concurrent request not rejected")
	}
	if secret, err := Load("check"); err != errUnavailable || secret != nil {
		t.Fatal("concurrent unlock not rejected")
	}
}
