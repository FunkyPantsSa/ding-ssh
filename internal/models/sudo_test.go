package models

import "testing"

func TestNormalizeSudoAutoSubmitDelaySeconds(t *testing.T) {
	for _, tc := range []struct {
		name        string
		input, want int
	}{
		{name: "legacy missing", input: 0, want: 5},
		{name: "negative", input: -1, want: 5},
		{name: "minimum", input: 1, want: 1},
		{name: "default", input: 5, want: 5},
		{name: "custom", input: 12, want: 12},
		{name: "maximum", input: 20, want: 20},
		{name: "above maximum", input: 21, want: 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeSudoAutoSubmitDelaySeconds(tc.input); got != tc.want {
				t.Fatalf("NormalizeSudoAutoSubmitDelaySeconds(%d) = %d, want %d", tc.input, got, tc.want)
			}
		})
	}
}
