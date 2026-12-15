//go:build !server

package serialterm

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.bug.st/serial/enumerator"
	"golang.org/x/sys/unix"
)

const getTermios = unix.TCGETS

var standardBaudFlags = map[int]uint32{
	300: unix.B300, 600: unix.B600, 1200: unix.B1200, 1800: unix.B1800,
	2400: unix.B2400, 4800: unix.B4800, 9600: unix.B9600, 19200: unix.B19200,
	38400: unix.B38400, 57600: unix.B57600, 115200: unix.B115200, 230400: unix.B230400,
	460800: unix.B460800, 500000: unix.B500000, 576000: unix.B576000, 921600: unix.B921600,
	1000000: unix.B1000000, 1152000: unix.B1152000, 1500000: unix.B1500000, 2000000: unix.B2000000,
	2500000: unix.B2500000, 3000000: unix.B3000000, 3500000: unix.B3500000, 4000000: unix.B4000000,
}

func physicalPortKey(name, fallback string) string {
	var stat unix.Stat_t
	if unix.Lstat(name, &stat) != nil || stat.Mode&unix.S_IFMT != unix.S_IFCHR {
		return fallback
	}
	return linuxDeviceKey(stat)
}

func linuxDeviceKey(stat unix.Stat_t) string {
	return "device:" + strconv.FormatUint(uint64(stat.Rdev), 10)
}

func matchesOpenedDevice(key string, stat unix.Stat_t) bool {
	return key == linuxDeviceKey(stat)
}

func passivePortDetails(names []string) []*enumerator.PortDetails {
	var details []*enumerator.PortDetails
	for _, name := range names {
		device, err := filepath.EvalSymlinks(filepath.Join("/sys/class/tty", filepath.Base(name), "device"))
		if err != nil {
			continue
		}
		for path := device; strings.HasPrefix(path, "/sys/devices/"); path = filepath.Dir(path) {
			read := func(field string) string {
				data, _ := os.ReadFile(filepath.Join(path, field))
				return strings.TrimSpace(string(data))
			}
			vid, pid := read("idVendor"), read("idProduct")
			if vid != "" && pid != "" {
				details = append(details, &enumerator.PortDetails{
					Name: name, IsUSB: true, VID: strings.ToUpper(vid), PID: strings.ToUpper(pid), SerialNumber: read("serial"),
				})
				break
			}
		}
	}
	return details
}

func setUnixMode(fd int, settings *unix.Termios, rate int) error {
	if flag, ok := standardBaudFlags[rate]; ok {
		settings.Cflag |= flag
		return unix.IoctlSetTermios(fd, unix.TCSETS, settings)
	}
	// BOTHER is needed only for rates without a standard termios flag.

	settings.Cflag |= unix.BOTHER
	settings.Ispeed, settings.Ospeed = uint32(rate), uint32(rate)
	return unix.IoctlSetTermios(fd, unix.TCSETS2, settings)
}
