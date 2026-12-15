//go:build !server && (darwin || linux)

package serialterm

import (
	"bytes"
	"io"
	"os"
	"testing"
	"time"

	"ding-ssh/internal/models"
	"github.com/creack/pty"
)

func TestNativePortRoundTripAndRelease(t *testing.T) {
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { master.Close(); slave.Close() })
	path := slave.Name()
	if NormalizePort("darwin", path) != "" || NormalizePort("linux", path) != "" {
		t.Fatalf("test PTY unexpectedly allowed as a saved port: %q", path)
	}
	info := models.SerialPortInfo{PortName: path, Key: physicalPortKey(path, path)}
	options := models.SerialOptions{PortName: path, BaudRate: 115200, DataBits: 8, StopBits: 1, Parity: "none", EnterMode: "cr"}
	port, err := openNative(info, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := port.SetReadTimeout(100 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { port.Close() })
	idle := make(chan error, 1)
	go func() {
		var data [32]byte
		n, err := port.Read(data[:])
		if n != 0 && err == nil {
			err = io.ErrUnexpectedEOF
		}
		idle <- err
	}()
	payload := []byte{'{', '}', '\r', 0x03, 0}
	if n, err := port.Write(payload); err != nil || n != len(payload) {
		t.Fatalf("write: %d, %v", n, err)
	}
	got := make([]byte, len(payload))
	received := make(chan error, 1)
	go func() { _, err := io.ReadFull(master, got); received <- err }()
	select {
	case err := <-received:
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("master got %q, %v", got, err)
		}
	case <-time.After(time.Second):
		t.Fatal("serial write blocked behind idle read")
	}
	if err := <-idle; err != nil {
		t.Fatal(err)
	}
	banner := []byte("console\r\nlogin: ")
	if _, err := master.Write(banner); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, len(banner))
	if _, err := io.ReadFull(port, data); err != nil || !bytes.Equal(data, banner) {
		t.Fatalf("serial read: %q, %v", data, err)
	}
	if err := port.Close(); err != nil {
		t.Fatal(err)
	}
	if err := port.Close(); err != nil {
		t.Fatal(err)
	}
	fd, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("port not released: %v", err)
	}
	fd.Close()
}
