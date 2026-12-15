//go:build !server

package serialterm

import (
	"errors"
	"io"
	"os"
	"sync"
	"time"
	"unsafe"

	"ding-ssh/internal/models"
	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
	"golang.org/x/sys/windows"
)

func passivePortNames() ([]string, error)       { return serial.GetPortsList() }
func physicalPortKey(_, fallback string) string { return fallback }

func passivePortDetails(_ []string) []*enumerator.PortDetails {
	details, _ := enumerator.GetDetailedPortsList()
	return details
}

type windowsSerialPort struct {
	mu     sync.RWMutex
	handle windows.Handle
}

func openNative(info models.SerialPortInfo, options models.SerialOptions) (Port, error) {
	name, err := windows.UTF16PtrFromString(`\\.\` + info.PortName)
	if err != nil {
		return nil, failure("port_not_found")
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		switch {
		case errors.Is(err, windows.ERROR_FILE_NOT_FOUND), errors.Is(err, windows.ERROR_PATH_NOT_FOUND):
			return nil, failure("port_not_found")
		case errors.Is(err, windows.ERROR_SHARING_VIOLATION):
			return nil, failure("port_busy")
		default:
			// ACCESS_DENIED can indicate either exclusive use or a permissions error.
			return nil, failure("open_failed")
		}
	}
	state := windows.DCB{DCBlength: uint32(unsafe.Sizeof(windows.DCB{}))}
	if err = windows.GetCommState(handle, &state); err == nil {
		const binaryMode, checkParity = 1, 2
		state.Flags = binaryMode
		state.BaudRate = uint32(options.BaudRate)
		state.ByteSize = uint8(options.DataBits)
		state.Parity, state.StopBits = 0, 0
		switch options.Parity {
		case "odd":
			state.Parity = 1
			state.Flags |= checkParity
		case "even":
			state.Parity = 2
			state.Flags |= checkParity
		}
		if options.StopBits == 2 {
			state.StopBits = 2
		}
		err = windows.SetCommState(handle, &state)
	}
	if err != nil {
		windows.CloseHandle(handle)
		return nil, failure("unsupported_mode")
	}
	return &windowsSerialPort{handle: handle}, nil
}

func (p *windowsSerialPort) SetReadTimeout(timeout time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	// With both interval and multiplier at MAXDWORD, reads return
	// immediately when buffered input arrives or at the constant timeout.
	const maxDWORD = ^uint32(0)
	return windows.SetCommTimeouts(p.handle, &windows.CommTimeouts{
		ReadIntervalTimeout: maxDWORD, ReadTotalTimeoutMultiplier: maxDWORD,
		ReadTotalTimeoutConstant: uint32(timeout.Milliseconds()), WriteTotalTimeoutConstant: 1500,
	})
}

func (p *windowsSerialPort) io(data []byte, write bool) (int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.handle == 0 {
		return 0, io.ErrClosedPipe
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(event)
	request := &windows.Overlapped{HEvent: event}
	var n uint32
	if write {
		err = windows.WriteFile(p.handle, data, &n, request)
	} else {
		err = windows.ReadFile(p.handle, data, &n, request)
	}
	if errors.Is(err, windows.ERROR_IO_PENDING) {
		err = windows.GetOverlappedResult(p.handle, request, &n, true)
	}
	if write && err == nil && n == 0 {
		err = os.ErrDeadlineExceeded
	}
	return int(n), err
}

func (p *windowsSerialPort) Read(data []byte) (int, error)  { return p.io(data, false) }
func (p *windowsSerialPort) Write(data []byte) (int, error) { return p.io(data, true) }

func (p *windowsSerialPort) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.handle == 0 {
		return nil
	}
	err := windows.CloseHandle(p.handle)
	p.handle = 0
	return err
}
