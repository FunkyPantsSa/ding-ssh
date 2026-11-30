//go:build windows

package resourcemonitor

import (
	"context"
	"errors"
)

func platformProcessSource(rootPID int) ProcessSource {
	return func(context.Context) ([]Process, error) {
		return nil, errors.New("process sampling is not supported on windows yet")
	}
}
