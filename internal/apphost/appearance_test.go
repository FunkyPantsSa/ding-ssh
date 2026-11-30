package apphost

import (
	"testing"

	"ding-ssh/internal/models"
)

func TestNativeGlassEnabled(t *testing.T) {
	for _, tc := range []struct {
		name       string
		appearance models.UIAppearance
		want       bool
	}{
		{"solid overrides legacy enabled", models.UIAppearance{MaterialMode: "solid", GlassEnabled: true}, false},
		{"soft overrides legacy disabled", models.UIAppearance{MaterialMode: "soft"}, true},
		{"clear overrides legacy disabled", models.UIAppearance{MaterialMode: "clear"}, true},
		{"legacy glass enabled", models.UIAppearance{GlassEnabled: true}, true},
		{"legacy glass disabled", models.UIAppearance{}, false},
		{"invalid mode uses legacy enabled", models.UIAppearance{MaterialMode: "invalid", GlassEnabled: true}, true},
		{"invalid mode uses legacy disabled", models.UIAppearance{MaterialMode: "invalid"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := nativeGlassEnabled(tc.appearance); got != tc.want {
				t.Fatalf("nativeGlassEnabled() = %v, want %v", got, tc.want)
			}
		})
	}
}
