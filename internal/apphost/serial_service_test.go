//go:build !server && (darwin || linux || windows)

package apphost

import (
	"testing"

	"ding-ssh/internal/models"
)

func TestSerialServiceRejectsCallsWithoutMainWindow(t *testing.T) {
	app := NewApp(DebugBoot{})
	t.Setenv("DING_SSH_DISABLE_SERIAL", "")
	service := NewSerialService(app)
	if service == nil {
		t.Fatal("desktop serial registration unavailable")
	}
	ctx := t.Context()
	rejected := []bool{
		!service.InitSerialPage(ctx).OK,
		!service.ListSerialPorts(ctx, "forged").OK,
		!service.ListSerialProfiles(ctx, "forged").OK,
		!service.SaveSerialProfile(ctx, "forged", models.SerialProfile{}).OK,
		!service.DeleteSerialProfile(ctx, "forged", "missing").OK,
		!service.ConnectSerial(ctx, "forged", models.SerialOpenRequest{}).OK,
		!service.ReadSerial(ctx, "forged", "ssh", 0).OK,
		!service.WriteSerial(ctx, "forged", "ssh", "invalid data").OK,
		!service.DisconnectSerial(ctx, "forged", "ssh").OK,
	}
	for i, result := range rejected {
		if !result {
			t.Errorf("serial operation %d escaped the window guard", i)
		}
	}
}

func TestSerialNamespaceNeverFallsBackToSSHOrLocal(t *testing.T) {
	const id = "serial-00000000-0000-0000-0000-000000000001"
	app := NewApp(DebugBoot{})
	if _, err := app.Connect(id, models.ServerNode{}, 80, 25); err != errSerialSession {
		t.Errorf("SSH connect: %v", err)
	}
	if _, err := app.ConnectAuthenticated(id, models.ServerNode{}, 80, 25, nil); err != errSerialSession {
		t.Errorf("authenticated SSH connect: %v", err)
	}
	if _, err := app.ConnectLocal(id, 80, 25); err != errSerialSession {
		t.Errorf("local connect: %v", err)
	}
	if err := app.WriteRaw(id, []byte{3}); err != errSerialSession {
		t.Errorf("raw write: %v", err)
	}
	if err := app.Disconnect(id); err != errSerialSession {
		t.Errorf("generic close: %v", err)
	}
	if err := app.Resize(id, 80, 30); err != errSerialSession {
		t.Errorf("resize: %v", err)
	}
}
