package apphost

import "testing"

func TestCommandCompletionDefaultOnReset(t *testing.T) {
	if ctlDefaultSettings().CompletionEnabled {
		t.Fatal("resetting settings should disable command completion")
	}
}
