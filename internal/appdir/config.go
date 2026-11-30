// Package appdir centralizes the application's writable data directory.
package appdir

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// EnvDevConfigDir is an explicit development/test-only override. The value
// must be an absolute path so a typo cannot redirect writes into the repo.
const EnvDevConfigDir = "DING_SSH_DEV_CONFIG_DIR"

var serverConfig struct {
	sync.RWMutex
	dir string
}

// ConfigureServer selects a production server profile without changing the
// desktop profile or accessing its system keychain. Call before startup.
func ConfigureServer(dir string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("server data directory must be absolute")
	}
	serverConfig.Lock()
	serverConfig.dir = filepath.Clean(dir)
	serverConfig.Unlock()
	return nil
}

func IsServer() bool {
	serverConfig.RLock()
	defer serverConfig.RUnlock()
	return serverConfig.dir != ""
}

// ConfigDir returns the directory containing the database, settings, keys,
// logs and debug discovery file.
func ConfigDir() string {
	serverConfig.RLock()
	dirOverride := serverConfig.dir
	serverConfig.RUnlock()
	if dirOverride != "" {
		return dirOverride
	}
	if override := strings.TrimSpace(os.Getenv(EnvDevConfigDir)); filepath.IsAbs(override) {
		return filepath.Clean(override)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "."
	}
	return filepath.Join(dir, "ding-ssh")
}

// IsDevOverride reports whether an absolute development override is active.
func IsDevOverride() bool {
	if IsServer() {
		return false
	}
	return filepath.IsAbs(strings.TrimSpace(os.Getenv(EnvDevConfigDir)))
}
