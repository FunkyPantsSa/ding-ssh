package serialterm

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"ding-ssh/internal/models"
	"ding-ssh/internal/recording"
	"ding-ssh/internal/store"
	"github.com/google/uuid"
)

type testDriver struct {
	ports []models.SerialPortInfo
	open  func(models.SerialPortInfo) (Port, error)
}

func (d testDriver) Enumerate() ([]models.SerialPortInfo, error) {
	return append([]models.SerialPortInfo{}, d.ports...), nil
}
func (d testDriver) Open(port models.SerialPortInfo, _ models.SerialOptions) (Port, error) {
	return d.open(port)
}

type readResult struct {
	data []byte
	err  error
}
type testPort struct {
	input  chan readResult
	closed chan struct{}
	count  atomic.Int32
	write  func([]byte) (int, error)
}

func fakePort() *testPort {
	return &testPort{input: make(chan readResult, 256), closed: make(chan struct{})}
}
func (p *testPort) Read(data []byte) (int, error) {
	select {
	case <-p.closed:
		return 0, io.EOF
	case read := <-p.input:
		return copy(data, read.data), read.err
	}
}
func (p *testPort) Write(data []byte) (int, error) {
	if p.write != nil {
		return p.write(data)
	}
	return len(data), nil
}
func (p *testPort) SetReadTimeout(time.Duration) error { return nil }
func (p *testPort) Close() error {
	if p.count.Add(1) == 1 {
		close(p.closed)
	}
	return nil
}

func fixture(second bool) (models.SerialPortInfo, models.SerialOpenRequest) {
	names := map[string][2]string{
		"darwin":  {"/dev/cu.serial-test", "/dev/cu.serial-other"},
		"windows": {"COM10", "COM12"},
		"linux":   {"/dev/ttyUSB23", "/dev/ttyUSB24"},
	}
	index := 0
	if second {
		index = 1
	}
	name := names[runtime.GOOS][index]
	return models.SerialPortInfo{PortName: name, Key: name}, models.SerialOpenRequest{
		SessionID: "serial-" + uuid.NewString(),
		Options:   models.SerialOptions{PortName: name, BaudRate: 115200, DataBits: 8, StopBits: 1, Parity: "none", EnterMode: "cr"},
	}
}

func waitOpen(t *testing.T, m *Manager, request models.SerialOpenRequest) {
	t.Helper()
	pending, err := m.Begin(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pending.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestExclusiveOpenCancellationAndReopen(t *testing.T) {
	info, one := fixture(false)
	other, two := fixture(true)
	first := fakePort()
	firstEntered, allowReturn := make(chan struct{}), make(chan struct{})
	var opens atomic.Int32
	m := New(testDriver{ports: []models.SerialPortInfo{info, other}, open: func(info models.SerialPortInfo) (Port, error) {
		if info.Key == one.Options.PortName && opens.Add(1) == 1 {
			close(firstEntered)
			<-allowReturn
			return first, nil
		}
		return fakePort(), nil
	}})
	t.Cleanup(func() { m.Shutdown() })
	pending, err := m.Begin(one)
	if err != nil {
		t.Fatal(err)
	}
	<-firstEntered
	_, competing := fixture(false)
	p, err := m.Begin(competing)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Wait(t.Context()); err == nil || err.Code != "port_busy" || err.OwnerSessionID != one.SessionID {
		t.Fatalf("expected owner, got %+v", err)
	}
	waitOpen(t, m, two)
	m.CancelAll(false)
	if _, err := pending.Wait(t.Context()); err == nil || err.Code != "closing" {
		t.Fatalf("expected cancellation, got %+v", err)
	}
	close(allowReturn)
	if err := m.Disconnect(one.SessionID); err != nil {
		t.Fatal(err)
	}
	if first.count.Load() != 1 {
		t.Fatalf("late handle closed %d times", first.count.Load())
	}
	waitOpen(t, m, competing)
}

func TestRetryableReadAndTailWithEOF(t *testing.T) {
	info, request := fixture(false)
	port := fakePort()
	port.input <- readResult{}
	port.input <- readResult{data: []byte("login: ")}
	m := New(testDriver{ports: []models.SerialPortInfo{info}, open: func(models.SerialPortInfo) (Port, error) { return port, nil }})
	t.Cleanup(func() { m.Shutdown() })
	waitOpen(t, m, request)
	read := func(offset int64) models.SerialReadBatch {
		t.Helper()
		batch, err := m.Read(t.Context(), request.SessionID, offset)
		if err != nil {
			t.Fatal(err)
		}
		return batch
	}
	first := read(0)
	if first.DataBase64 != base64.StdEncoding.EncodeToString([]byte("login: ")) || first.NextOffset != 7 {
		t.Fatalf("first batch = %+v", first)
	}
	if got := read(0); got != first {
		t.Fatalf("retry = %+v", got)
	}
	if _, err := m.Read(t.Context(), request.SessionID, 6); err == nil || err.Code != "invalid_read" {
		t.Fatalf("accepted invalid offset: %+v", err)
	}
	port.input <- readResult{data: []byte("tail"), err: io.EOF}
	last := read(first.NextOffset)
	if last.DataBase64 != base64.StdEncoding.EncodeToString([]byte("tail")) || last.Status != "disconnected" || last.ErrorCode != "device_lost" {
		t.Fatalf("last batch = %+v", last)
	}
	if port.count.Load() != 1 {
		t.Fatal("port was not released before terminal state")
	}
}

func TestReadWaitDoesNotBlockByteWrite(t *testing.T) {
	info, request := fixture(false)
	port := fakePort()
	var actual []byte
	port.write = func(data []byte) (int, error) {
		// The fake performs short writes, including a partial failed write.
		actual = append(actual, data[0])
		if len(actual) == 3 {
			return 1, io.ErrClosedPipe
		}
		return 1, nil
	}
	m := New(testDriver{ports: []models.SerialPortInfo{info}, open: func(models.SerialPortInfo) (Port, error) { return port, nil }})
	waitOpen(t, m, request)
	read := make(chan models.SerialReadBatch)
	go func() {
		batch, _ := m.Read(t.Context(), request.SessionID, 0)
		read <- batch
	}()
	payload := []byte(`{"action":"resize"}`)
	if written, err := m.Write(t.Context(), request.SessionID, payload); written != 3 || err == nil || err.Written != 3 || !bytes.Equal(actual, payload[:3]) {
		t.Fatalf("partial write count=%d, err=%+v, writes=%q", written, err, actual)
	}
	select {
	case batch := <-read:
		if batch.ErrorCode != "write_failed" {
			t.Fatalf("batch = %+v", batch)
		}
	case <-time.After(time.Second):
		t.Fatal("pending read failed to wake after write error")
	}
}

func TestReadOverflowIsBoundedAndExplicit(t *testing.T) {
	info, request := fixture(false)
	port := fakePort()
	for i := 0; i <= bufferLimit/4096; i++ {
		port.input <- readResult{data: bytes.Repeat([]byte{'x'}, 4096)}
	}
	m := New(testDriver{ports: []models.SerialPortInfo{info}, open: func(models.SerialPortInfo) (Port, error) { return port, nil }})
	waitOpen(t, m, request)
	s := m.get(request.SessionID)
	select {
	case <-s.done:
	case <-time.After(time.Second):
		t.Fatal("expected overflow")
	}
	if cap(s.buffer) > bufferLimit {
		t.Fatalf("buffer cap = %d", cap(s.buffer))
	}
	var offset int64
	for {
		batch, err := m.Read(t.Context(), request.SessionID, offset)
		if err != nil {
			t.Fatal(err)
		}
		if batch.NextOffset <= offset {
			t.Fatal("read did not advance")
		}
		offset = batch.NextOffset
		if batch.Status != "connected" {
			if batch.ErrorCode != "rx_overflow" || offset != bufferLimit {
				t.Fatalf("overflow = %+v at %d", batch.ErrorCode, offset)
			}
			break
		}
	}
}

func TestCloseBeforeConnectAndIdentityMismatch(t *testing.T) {
	info, request := fixture(false)
	info.DeviceHint = models.SerialDeviceHint{VID: "AAAA", PID: "0001", SerialNumber: "new"}
	m := New(testDriver{ports: []models.SerialPortInfo{info}, open: func(models.SerialPortInfo) (Port, error) {
		t.Error("unexpected open")
		return nil, context.Canceled
	}})
	if err := m.Disconnect(request.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Begin(request); err == nil || err.Code != "closing" {
		t.Fatalf("late open was accepted: %+v", err)
	}
	request.SessionID = "serial-" + uuid.NewString()
	request.Options.DeviceHint = models.SerialDeviceHint{VID: "AAAA", PID: "0001", SerialNumber: "old"}
	pending, err := m.Begin(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pending.Wait(t.Context()); err == nil || err.Code != "identity_changed" {
		t.Fatalf("identity validation = %+v", err)
	}
}

func TestPortNormalization(t *testing.T) {
	for _, tc := range []struct{ platform, input, want string }{
		{"windows", "com10", "COM10"},
		{"windows", "COM0", ""},
		{"windows", `\\.\COM10`, ""},
		{"darwin", "/dev/cu.usbmodem101", "/dev/cu.usbmodem101"},
		{"darwin", "/dev/cu./../etc/passwd", ""},
		{"linux", "/dev/ttyUSB0", "/dev/ttyUSB0"},
		{"linux", "/dev/pts/0", ""},
		{"linux", "/dev/ttyUSB0\n", ""},
	} {
		if got := NormalizePort(tc.platform, tc.input); got != tc.want {
			t.Errorf("NormalizePort(%q, %q) = %q, want %q", tc.platform, tc.input, got, tc.want)
		}
	}
	if PortKey("/dev/tty.usbmodem101") != PortKey("/dev/cu.usbmodem101") {
		t.Fatal("Darwin device aliases must share an owner")
	}
}

func TestSequentialReopenReleasesEverySession(t *testing.T) {
	info, request := fixture(false)
	m := New(testDriver{ports: []models.SerialPortInfo{info}, open: func(models.SerialPortInfo) (Port, error) {
		return fakePort(), nil
	}})
	for range 150 {
		request.SessionID = "serial-" + uuid.NewString()
		waitOpen(t, m, request)
		if err := m.Disconnect(request.SessionID); err != nil {
			t.Fatal(err)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.owners) != 0 || len(m.sessions) != 0 {
		t.Fatalf("remaining owners=%d sessions=%d", len(m.owners), len(m.sessions))
	}
}

func TestSerialDeviceRecordingIsIndependentOfReadRetries(t *testing.T) {
	root := t.TempDir()
	prefs, err := store.NewRecordingStore(nil, root)
	if err != nil {
		t.Fatal(err)
	}
	recorder, err := recording.NewService(prefs, filepath.Join(root, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(recorder.Shutdown)
	const password = "serial-recording-fixture"
	cfg := recorder.Settings().Config
	cfg.Enabled, cfg.Directory = true, recording.ChooseDirectory(root)
	if err := recorder.Change(recording.Change{Config: cfg, Password: password, Confirmation: password}); err != nil {
		t.Fatal(err)
	}
	info, request := fixture(false)
	port := fakePort()
	m := New(testDriver{ports: []models.SerialPortInfo{info}, open: func(models.SerialPortInfo) (Port, error) { return port, nil }})
	m.SetRecorder(recorder)
	t.Cleanup(func() { m.Shutdown() })
	waitOpen(t, m, request)
	const output = "serial device message\r\n"
	const input = "status"
	port.input <- readResult{data: []byte(output)}
	first, serialErr := m.Read(t.Context(), request.SessionID, 0)
	if serialErr != nil || first.NextOffset != int64(len(output)) {
		t.Fatalf("device read: %+v %v", first, serialErr)
	}
	retry, serialErr := m.Read(t.Context(), request.SessionID, 0)
	if serialErr != nil || retry.DataBase64 != first.DataBase64 {
		t.Fatalf("read retry: %+v %v", retry, serialErr)
	}
	n, serialErr := m.Write(t.Context(), request.SessionID, []byte(input+"\r"))
	if serialErr != nil || n != len(input)+1 {
		t.Fatalf("device write: %d %v", n, serialErr)
	}
	if serialErr := m.Disconnect(request.SessionID); serialErr != nil {
		t.Fatal(serialErr)
	}
	deadline := time.Now().Add(2 * time.Second)
	var id string
	for time.Now().Before(deadline) {
		lib, err := recorder.Library()
		if err != nil {
			t.Fatal(err)
		}
		if len(lib.Entries) == 1 && lib.Active == 0 {
			id = lib.Entries[0].ID
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("missing serial recording")
	}
	playback, err := recorder.Open(id, password)
	if err != nil {
		t.Fatal(err)
	}
	defer recorder.ClosePlayer(playback.Token)
	page, err := recorder.Read(playback.Token, false)
	if err != nil || !page.EOF || page.Incomplete {
		t.Fatalf("serial playback: %+v %v", page, err)
	}
	var recorded []byte
	var wrote bool
	for _, event := range page.Events {
		recorded = append(recorded, event.Data...)
		wrote = wrote || (event.Kind == "input" && event.Text == input)
	}
	if string(recorded) != output || !wrote {
		t.Fatalf("serial recording mismatch: data=%q input=%t", recorded, wrote)
	}
}
