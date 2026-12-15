package serialterm

import (
	"regexp"
	"runtime"
	"strings"
	"unicode"

	"ding-ssh/internal/models"
	"github.com/google/uuid"
)

var portPatterns = map[string]*regexp.Regexp{
	"windows": regexp.MustCompile(`^COM[1-9][0-9]{0,8}$`),
	"darwin":  regexp.MustCompile(`^/dev/(cu|tty)\.[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`),
	"linux":   regexp.MustCompile(`^/dev/tty(USB|ACM|S|HS|mxc|AMA|THS|XRUSB|AP|MI|MAX|O|SC|PS|STM|GS|RPMSG|LP|SIF|VSC)[0-9]+$`),
}

func NormalizePort(platform, name string) string {
	if platform == "windows" {
		name = strings.ToUpper(name)
	}
	if pattern := portPatterns[platform]; pattern != nil && len(name) <= 128 && pattern.MatchString(name) {
		return name
	}
	return ""
}

// PortKey maps Darwin's dial-in and callout names to the same interface.
func PortKey(name string) string {
	return strings.Replace(name, "/dev/tty.", "/dev/cu.", 1)
}

func ValidSessionID(id string) bool {
	raw, ok := strings.CutPrefix(id, "serial-")
	parsed, err := uuid.Parse(raw)
	return ok && err == nil && parsed.String() == raw && parsed != uuid.Nil
}

func Invalid(field string) *models.SerialError {
	return &models.SerialError{Code: "invalid_options", Field: field, Retryable: true}
}

func Validate(options models.SerialOptions) (models.SerialOptions, *models.SerialError) {
	options.PortName = NormalizePort(runtime.GOOS, strings.TrimSpace(options.PortName))
	switch {
	case options.PortName == "":
		return options, Invalid("portName")
	case options.BaudRate < 300 || options.BaudRate > 4000000:
		return options, Invalid("baudRate")
	case options.DataBits != 7 && options.DataBits != 8:
		return options, Invalid("dataBits")
	case options.Parity != "none" && options.Parity != "even" && options.Parity != "odd":
		return options, Invalid("parity")
	case options.StopBits != 1 && options.StopBits != 2:
		return options, Invalid("stopBits")
	case options.EnterMode != "cr" && options.EnterMode != "lf" && options.EnterMode != "crlf":
		return options, Invalid("enterMode")
	}
	for _, field := range []string{options.DeviceHint.VID, options.DeviceHint.PID, options.DeviceHint.SerialNumber} {
		if len(field) > 256 || strings.ContainsFunc(field, unicode.IsControl) {
			return options, Invalid("portName")
		}
	}
	return options, nil
}

func identityChanged(a, b models.SerialDeviceHint) bool {
	conflict := func(left, right string) bool { return left != "" && right != "" && !strings.EqualFold(left, right) }
	return conflict(a.VID, b.VID) || conflict(a.PID, b.PID) ||
		(a.SerialNumber != "" && b.SerialNumber != "" && a.SerialNumber != b.SerialNumber)
}
