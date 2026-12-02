package sshx

import (
	"strings"
	"testing"
)

func TestSudoAssistantOffersSavedPasswordAfterReturningToLoginUser(t *testing.T) {
	for _, command := range []string{"exit", "su operator", "su - operator", "su -l operator", "su --login operator", "/bin/su operator", "/usr/bin/su operator"} {
		t.Run(command, func(t *testing.T) {
			s, input, events := sudoFixture()
			firstID := armSudo(t, s)
			if err := s.submitSudoPassword(firstID, "stored-secret", true); err != nil {
				t.Fatal(err)
			}
			s.observeSudoOutput([]byte("\r\nroot@test:~# "))

			if err := s.writeInteractive([]byte("\r"), command); err != nil {
				t.Fatal(err)
			}
			s.observeSudoOutput([]byte("\r\noperator@test:~$ "))
			secondID := armSudo(t, s)
			prompt := (*events)[len(*events)-1]
			if prompt.State != "prompt" || !prompt.HasSavedPassword || prompt.Retry || prompt.User != "operator" {
				t.Fatalf("second sudo did not offer the login password: %+v", prompt)
			}
			if secondID == firstID {
				t.Fatal("second sudo reused the consumed challenge")
			}
			before := input.text()
			if err := s.submitSudoPassword(firstID, "stored-secret", true); err == nil {
				t.Fatal("previous sudo challenge became valid again")
			}
			if input.text() != before {
				t.Fatal("stale challenge sent a password")
			}
			if err := s.submitSudoPassword(secondID, "stored-secret", true); err != nil {
				t.Fatal(err)
			}
			if strings.Count(input.text(), "stored-secret\r") != 2 {
				t.Fatal("second sudo did not receive its own password submission")
			}
		})
	}
}

func TestSudoAssistantOnlyAllowsManualPasswordAfterSwitchingToAnotherUser(t *testing.T) {
	s, input, events := sudoFixture()
	firstID := armSudo(t, s)
	if err := s.submitSudoPassword(firstID, "stored-secret", true); err != nil {
		t.Fatal(err)
	}
	s.observeSudoOutput([]byte("\r\nroot@test:~# "))
	if err := s.writeInteractive([]byte("\r"), "su deploy"); err != nil {
		t.Fatal(err)
	}
	s.observeSudoOutput([]byte("\r\ndeploy@test:~$ "))
	*events = nil

	if err := s.writeInteractive([]byte("\r"), "sudo -i"); err != nil {
		t.Fatal(err)
	}
	s.observeSudoOutput([]byte("\r\n[sudo] password for deploy: "))
	if len(*events) == 0 {
		t.Fatal("missing manual sudo password prompt after switching user")
	}
	prompt := (*events)[len(*events)-1]
	if prompt.State != "prompt" || prompt.HasSavedPassword || prompt.User != "deploy" || prompt.RequestID == "" {
		t.Fatalf("other user's prompt offered the wrong credential: %+v", prompt)
	}
	if prompt.RequestID == firstID {
		t.Fatal("other user's prompt reused the login user's challenge")
	}
	before := input.text()
	if err := s.submitSudoPassword(prompt.RequestID, "stored-secret", true); err == nil {
		t.Fatal("accepted the saved login password for another user")
	}
	if input.text() != before {
		t.Fatal("sent the saved login password to another user's prompt")
	}
	if err := s.submitSudoPassword(prompt.RequestID, "deploy-manual-password", false); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(input.text(), "deploy-manual-password\r") {
		t.Fatal("manual password was not submitted")
	}
	if strings.Count(input.text(), "stored-secret\r") != 1 {
		t.Fatal("saved login password was sent after switching to another user")
	}
}
