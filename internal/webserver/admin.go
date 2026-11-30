// Package webserver authenticates browser access to the private Wails server.
package webserver

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/crypto/argon2"
)

const adminFile = "server-auth.json"

var ErrAdminNotInitialized = errors.New("web administrator is not initialized; run ding-ssh-server admin init --data-dir DIR first")

type adminConfig struct {
	Version int    `json:"version"`
	Salt    string `json:"salt"`
	Hash    string `json:"hash"`
}

// InitAdmin creates the administrator password verifier without overwriting an
// existing identity. Passwords are never persisted or passed to the process CLI.
func InitAdmin(dataDir, password string) error {
	return writeAdmin(dataDir, password, false)
}

// ResetAdmin replaces an existing administrator password verifier. It is
// intended for the explicit `admin reset` maintenance command and refuses to
// create a new identity when administrator credentials have not been
// initialized yet.
func ResetAdmin(dataDir, password string) error {
	return writeAdmin(dataDir, password, true)
}

func writeAdmin(dataDir, password string, replace bool) error {
	if len(password) < 12 || len(password) > 1024 {
		return errors.New("administrator password must contain 12 to 1024 bytes")
	}
	if err := privateDir(dataDir); err != nil {
		return err
	}
	path := filepath.Join(dataDir, adminFile)
	if replace {
		stat, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return ErrAdminNotInitialized
		}
		if err != nil {
			return err
		}
		if !stat.Mode().IsRegular() || stat.Mode().Perm()&0o077 != 0 {
			return errors.New("administrator configuration must be a regular file with permissions 0600")
		}
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	config := adminConfig{Version: 1, Salt: base64.RawStdEncoding.EncodeToString(salt), Hash: base64.RawStdEncoding.EncodeToString(passwordHash(password, salt))}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	// Write a complete temporary file before linking it into place. For initial
	// setup, Link refuses to replace an existing destination, including
	// symlinks. Reset deliberately replaces the verified regular file.
	tmp, err := os.CreateTemp(dataDir, ".server-auth-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(append(data, '\n')); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if !replace {
		if err := os.Link(tmp.Name(), path); err != nil {
			if errors.Is(err, os.ErrExist) {
				return errors.New("web administrator already exists; initialization never overwrites credentials")
			}
			return fmt.Errorf("create administrator: %w", err)
		}
		return nil
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return fmt.Errorf("protect administrator configuration: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace administrator: %w", err)
	}
	return nil
}

func privateDir(dir string) error {
	if dir == "" {
		return errors.New("data directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	stat, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !stat.IsDir() || stat.Mode()&os.ModeSymlink != 0 {
		return errors.New("data directory must be a real directory")
	}
	return os.Chmod(dir, 0o700)
}

func readAdmin(dir string) (adminConfig, error) {
	var config adminConfig
	path := filepath.Join(dir, adminFile)
	stat, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return config, ErrAdminNotInitialized
	}
	if err != nil {
		return config, err
	}
	if !stat.Mode().IsRegular() || stat.Mode().Perm()&0o077 != 0 {
		return config, errors.New("administrator configuration must be a regular file with permissions 0600")
	}
	f, err := os.Open(path)
	if err != nil {
		return config, err
	}
	defer f.Close()
	decoder := json.NewDecoder(io.LimitReader(f, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return config, fmt.Errorf("invalid administrator configuration: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return config, errors.New("invalid administrator configuration trailing data")
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(config.Salt)
	hash, hashErr := base64.RawStdEncoding.DecodeString(config.Hash)
	if config.Version != 1 || saltErr != nil || len(salt) != 16 || hashErr != nil || len(hash) != 32 {
		return config, errors.New("invalid administrator password verifier")
	}
	return config, nil
}

func passwordHash(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, 32)
}

func (a adminConfig) verify(password string) bool {
	salt, _ := base64.RawStdEncoding.DecodeString(a.Salt)
	expected, _ := base64.RawStdEncoding.DecodeString(a.Hash)
	return subtle.ConstantTimeCompare(passwordHash(password, salt), expected) == 1
}
