//go:build !server

package serialterm

import (
	"go.bug.st/serial/enumerator"
	"golang.org/x/sys/unix"
)

const getTermios = unix.TIOCGETA

func physicalPortKey(_, fallback string) string        { return fallback }
func matchesOpenedDevice(_ string, _ unix.Stat_t) bool { return true }

func passivePortDetails(_ []string) []*enumerator.PortDetails {
	details, _ := enumerator.GetDetailedPortsList()
	return details
}

func setUnixMode(fd int, settings *unix.Termios, rate int) error {
	settings.Ispeed, settings.Ospeed = uint64(rate), uint64(rate)
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, settings); err == nil {
		return nil
	}
	// IOKit accepts driver-specific rates that termios cannot represent.
	settings.Ispeed, settings.Ospeed = unix.B9600, unix.B9600
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, settings); err != nil {
		return err
	}
	const iossiospeed = 0x80045402
	return unix.IoctlSetPointerInt(fd, iossiospeed, rate)
}
