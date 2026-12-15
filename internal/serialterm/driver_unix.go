//go:build !server && (darwin || linux)

package serialterm

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"ding-ssh/internal/models"
	"golang.org/x/sys/unix"
)

// The library's Unix enumeration opens ttyS/ttyHS ports to filter placeholders.
// Directory and OS metadata reads keep refresh and presence checks passive.
func passivePortNames() ([]string, error) {
	entries, err := os.ReadDir("/dev")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name := filepath.Join("/dev", entry.Name())
		if NormalizePort(runtime.GOOS, name) != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

type unixSerialPort struct {
	mu      sync.RWMutex
	fd      int
	timeout int
}

func openNative(info models.SerialPortInfo, options models.SerialOptions) (Port, error) {
	fd, err := unix.Open(info.PortName, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		switch {
		case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENODEV), errors.Is(err, unix.ENXIO), errors.Is(err, unix.ELOOP):
			return nil, failure("port_not_found")
		case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM):
			return nil, failure("permission_denied")
		case errors.Is(err, unix.EBUSY):
			return nil, failure("port_busy")
		default:
			return nil, failure("open_failed")
		}
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFCHR || !matchesOpenedDevice(info.Key, stat) {
		unix.Close(fd)
		return nil, failure("port_not_found")
	}
	if err := unix.IoctlSetInt(fd, unix.TIOCEXCL, 0); err != nil {
		unix.Close(fd)
		return nil, failure("open_failed")
	}
	if err := configureUnixPort(fd, options); err != nil {
		_ = unix.IoctlSetInt(fd, unix.TIOCNXCL, 0)
		unix.Close(fd)
		return nil, failure("unsupported_mode")
	}
	return &unixSerialPort{fd: fd, timeout: 200}, nil
}

func configureUnixPort(fd int, options models.SerialOptions) error {
	settings, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return err
	}
	settings.Iflag = 0
	settings.Oflag = 0
	settings.Lflag = 0
	settings.Cflag = unix.CREAD | unix.CLOCAL
	settings.Cc[unix.VMIN] = 1
	settings.Cc[unix.VTIME] = 0
	if options.DataBits == 7 {
		settings.Cflag |= unix.CS7
	} else {
		settings.Cflag |= unix.CS8
	}
	if options.StopBits == 2 {
		settings.Cflag |= unix.CSTOPB
	}
	if options.Parity != "none" {
		settings.Cflag |= unix.PARENB
		settings.Iflag |= unix.INPCK
		if options.Parity == "odd" {
			settings.Cflag |= unix.PARODD
		}
	}
	// Some USB console endpoints omit modem-control lines entirely.
	err = unix.IoctlSetPointerInt(fd, unix.TIOCMBIC, unix.TIOCM_DTR|unix.TIOCM_RTS)
	if err != nil && !errors.Is(err, unix.ENOTTY) && !errors.Is(err, unix.EINVAL) {
		return err
	}
	return setUnixMode(fd, settings, options.BaudRate)
}

func (p *unixSerialPort) SetReadTimeout(timeout time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.timeout = max(1, int(timeout.Milliseconds()))
	return nil
}

func (p *unixSerialPort) Read(data []byte) (int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.fd < 0 {
		return 0, io.ErrClosedPipe
	}
	polls := []unix.PollFd{{Fd: int32(p.fd), Events: unix.POLLIN}}
	n, err := unix.Poll(polls, p.timeout)
	if errors.Is(err, unix.EINTR) || err == nil && n == 0 {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if polls[0].Revents&unix.POLLIN == 0 {
		return 0, io.EOF
	}
	n, err = unix.Read(p.fd, data)
	if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
		return 0, nil
	}
	if n == 0 && err == nil {
		err = io.EOF
	}
	return max(0, n), err
}

func (p *unixSerialPort) Write(data []byte) (int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.fd < 0 {
		return 0, io.ErrClosedPipe
	}
	polls := []unix.PollFd{{Fd: int32(p.fd), Events: unix.POLLOUT}}
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		n, err := unix.Poll(polls, max(1, int(time.Until(deadline).Milliseconds())))
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return 0, os.ErrDeadlineExceeded
		}
		if polls[0].Revents&unix.POLLOUT == 0 {
			return 0, io.ErrClosedPipe
		}
		n, err = unix.Write(p.fd, data)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			continue
		}
		return max(0, n), err
	}
	return 0, os.ErrDeadlineExceeded
}

func (p *unixSerialPort) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fd < 0 {
		return nil
	}
	_ = unix.IoctlSetInt(p.fd, unix.TIOCNXCL, 0)
	err := unix.Close(p.fd)
	p.fd = -1
	return err
}
