//go:build !linux && !darwin

package servercli

import "errors"

// AcquireLock is intentionally unsupported where the server mode's flock
// implementation is not available. Desktop builds remain portable.
func AcquireLock(dataDir string) (func(), error) {
	return nil, errors.New("server mode data-directory locking is unsupported on this platform")
}
