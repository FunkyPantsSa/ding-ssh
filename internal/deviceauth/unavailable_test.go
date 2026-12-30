//go:build server || (!windows && (!darwin || !cgo || !macauth))

package deviceauth

import (
	"testing"

	"ding-ssh/internal/appdir"
)

func TestNoNativeBackendDoesNotStoreOrReveal(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, "")
	if Available() || QuickAvailable() || Verify("view secret") == nil {
		t.Fatal("absent native verifier allowed an operation")
	}
	if Store(make([]byte, shortcutSize)) == nil || Delete() == nil {
		t.Fatal("absent native store claimed success")
	}
	if secret, err := Load("unlock"); secret != nil || err == nil {
		t.Fatal("absent native store returned secret material")
	}
}
