//go:build !server && (darwin || linux || windows)

package serialterm

import (
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"ding-ssh/internal/models"
	"go.bug.st/serial/enumerator"
)

type NativeDriver struct{}

func (NativeDriver) Enumerate() ([]models.SerialPortInfo, error) {
	names, err := passivePortNames()
	if err != nil {
		return nil, err
	}
	details := passivePortDetails(names)
	byKey := make(map[string]*enumerator.PortDetails)
	for _, detail := range details {
		byKey[PortKey(NormalizePort(runtime.GOOS, detail.Name))] = detail
	}
	byDevice := make(map[string]models.SerialPortInfo)
	for _, raw := range names {
		name := NormalizePort(runtime.GOOS, raw)
		if name == "" || !serialDevice(name) {
			continue
		}
		alias := PortKey(name)
		key := physicalPortKey(name, alias)
		if _, known := byDevice[key]; known && !(runtime.GOOS == "darwin" && name == alias) {
			continue
		}
		port := models.SerialPortInfo{PortName: name, DisplayName: name, Key: key}
		if detail := byKey[alias]; detail != nil {
			port.IsUSB = detail.IsUSB
			port.DeviceHint = models.SerialDeviceHint{VID: detail.VID, PID: detail.PID, SerialNumber: detail.SerialNumber}
		}
		port.IsUSB = port.IsUSB || strings.HasPrefix(name, "/dev/ttyUSB") || strings.HasPrefix(name, "/dev/ttyACM") ||
			strings.Contains(name, ".usb")
		byDevice[key] = port
	}
	ports := make([]models.SerialPortInfo, 0, len(byDevice))
	for _, port := range byDevice {
		ports = append(ports, port)
	}
	slices.SortFunc(ports, func(a, b models.SerialPortInfo) int {
		prefix := func(s string) string { return strings.TrimRight(s, "0123456789") }
		x, y := prefix(a.PortName), prefix(b.PortName)
		if x == y && x != a.PortName && y != b.PortName {
			n, _ := strconv.ParseUint(a.PortName[len(x):], 10, 64)
			m, _ := strconv.ParseUint(b.PortName[len(y):], 10, 64)
			if n < m {
				return -1
			}
			if n > m {
				return 1
			}
		}
		return strings.Compare(a.PortName, b.PortName)
	})
	return ports, nil
}

func serialDevice(name string) bool {
	if runtime.GOOS == "windows" {
		return true
	}
	// Lstat rejects symbolic links and ordinary files supplied by the OS or user.
	info, err := os.Lstat(name)
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func (NativeDriver) Open(info models.SerialPortInfo, options models.SerialOptions) (Port, error) {
	if !serialDevice(info.PortName) || physicalPortKey(info.PortName, PortKey(info.PortName)) != info.Key {
		return nil, &models.SerialError{Code: "port_not_found", Retryable: true}
	}
	return openNative(info, options)
}
