// Package servercli provides the standalone browser server's command interface.
package servercli

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ding-ssh/internal/webserver"
	"golang.org/x/term"
)

type Options struct {
	Command             string
	Host                string
	Port                int
	DataDir             string
	PublicOrigin        string
	TLSCert             string
	TLSKey              string
	AllowServerTerminal bool
	PasswordFile        string
	SessionTTL          time.Duration
}

// Parse accepts the dedicated server CLI syntax. Serving must be explicitly
// selected with --model web, and every command requires a data directory.
// It performs no startup or disk writes.
func Parse(args []string) (Options, error) {
	opts := Options{Command: "serve", Host: "127.0.0.1", Port: 20090, SessionTTL: webserver.DefaultSessionTTL}
	if len(args) > 0 {
		switch args[0] {
		case "serve":
			args = args[1:]
		case "admin-init":
			opts.Command = "admin-init"
			args = args[1:]
		case "admin-reset":
			opts.Command = "admin-reset"
			args = args[1:]
		case "admin":
			if len(args) < 2 {
				return opts, errors.New("expected admin init or reset")
			}
			switch args[1] {
			case "init":
				opts.Command = "admin-init"
			case "reset":
				opts.Command = "admin-reset"
			default:
				return opts, errors.New("expected admin init or reset")
			}
			args = args[2:]
		}
	}
	flags := flag.NewFlagSet("ding-ssh-server", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	model := ""
	var initAdmin bool
	flags.StringVar(&model, "model", "", "Select the web server mode (required to serve)")
	flags.BoolVar(&initAdmin, "init-admin", false, "Initialize administrator credentials and exit")
	flags.StringVar(&opts.Host, "host", opts.Host, "Listen address")
	flags.IntVar(&opts.Port, "port", opts.Port, "Listen port")
	flags.StringVar(&opts.DataDir, "data-dir", opts.DataDir, "Private server data directory")
	flags.StringVar(&opts.PublicOrigin, "public-origin", "", "Public HTTP(S) origin behind a reverse proxy")
	flags.StringVar(&opts.TLSCert, "tls-cert", "", "TLS certificate PEM file")
	flags.StringVar(&opts.TLSKey, "tls-key", "", "TLS private key PEM file")
	flags.BoolVar(&opts.AllowServerTerminal, "allow-server-terminal", false, "Allow a shell on the machine running the server")
	flags.StringVar(&opts.PasswordFile, "password-file", "", "Read administrator password from a private file")
	flags.DurationVar(&opts.SessionTTL, "session-ttl", opts.SessionTTL, "Absolute browser session lifetime")
	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	if flags.NArg() != 0 {
		return opts, errors.New("unexpected positional arguments; use --help")
	}
	dataDirSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "data-dir" {
			dataDirSet = true
		}
	})
	if !dataDirSet || strings.TrimSpace(opts.DataDir) == "" {
		return opts, errors.New("--data-dir is required")
	}
	if initAdmin && opts.Command != "serve" {
		return opts, errors.New("--init-admin cannot be combined with an admin command")
	}
	if initAdmin {
		opts.Command = "admin-init"
	} else if opts.Command == "serve" && model != "web" {
		return opts, errors.New("--model web is required to start the server")
	}
	if opts.Host == "" {
		return opts, errors.New("host cannot be empty")
	}
	if net.ParseIP(opts.Host) == nil && opts.Host != "localhost" {
		return opts, errors.New("host must be a literal IP address or localhost")
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return opts, errors.New("port must be between 1 and 65535")
	}
	var err error
	if opts.DataDir, err = filepath.Abs(strings.TrimSpace(opts.DataDir)); err != nil {
		return opts, err
	}
	if (opts.TLSCert == "") != (opts.TLSKey == "") {
		return opts, errors.New("--tls-cert and --tls-key must be supplied together")
	}
	if opts.PublicOrigin != "" {
		opts.PublicOrigin, err = webserver.CanonicalOrigin(opts.PublicOrigin)
		if err != nil {
			return opts, fmt.Errorf("invalid public origin: %w", err)
		}
	}
	if opts.SessionTTL <= 0 || opts.SessionTTL > 30*24*time.Hour {
		return opts, errors.New("session TTL must be positive and no more than 30 days")
	}
	if opts.PasswordFile != "" && opts.Command != "admin-init" && opts.Command != "admin-reset" {
		return opts, errors.New("--password-file is only used with admin init/reset")
	}
	return opts, nil
}

func Usage(w io.Writer) {
	fmt.Fprint(w, `ding-ssh-server — browser SSH workstation
ding-ssh-server — 浏览器 SSH 工作区

Usage:
  ding-ssh-server admin init --data-dir DIR [--password-file FILE]
  ding-ssh-server admin reset --data-dir DIR [--password-file FILE]
  ding-ssh-server serve --model web --data-dir DIR [options]

Options:
  --model web                 Select web server mode; required when serving / 启动 Web 模式时必填
  --host IP                   Listen address (default 127.0.0.1) / 监听地址
  --port PORT                 Listen port (default 20090) / 监听端口
  --data-dir DIR              Required private data directory / 必填的私有数据目录
  --public-origin URL         Public HTTP(S) origin behind a reverse proxy / 反向代理公开地址
  --tls-cert FILE --tls-key FILE  Serve HTTPS directly / 直接启用 HTTPS
  --session-ttl DURATION      Absolute session lifetime (default 12h, maximum 720h) / 会话有效期
  --allow-server-terminal     Enable a shell on the server (default disabled) / 允许服务器本机终端
  --init-admin                Initialize administrator credentials and exit / 初始化管理员
  --password-file FILE        Private password file for administrator init/reset / 管理员初始化或重置专用密码文件
  --help, -h                  Show this help / 显示此帮助

Initialize the administrator before starting the server, or use admin reset
to replace an existing password. Stop the service before resetting it, then
restart after the reset. Passwords are read without terminal echo; password
files must be regular files readable only by their owner.
启动服务前需要先初始化管理员，也可以使用 admin reset 重置密码。终端输入的密码不会回显，
重置前先停止服务并在重置后重新启动。密码文件必须是仅所有者可读写的普通文件。
`)
}

// ReadAdminPassword reads a protected password file or asks twice interactively.
// Passwords are deliberately unsupported as command-line option values.
func ReadAdminPassword(passwordFile string, input io.Reader, output io.Writer) (string, error) {
	if passwordFile != "" {
		return readPasswordFile(passwordFile)
	}
	if input == nil || output == nil {
		return "", errors.New("interactive password input and output are required")
	}
	reader := bufio.NewReader(input)
	read := func(prompt string) (string, error) {
		if _, err := fmt.Fprint(output, prompt); err != nil {
			return "", err
		}
		if file, ok := input.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
			password, err := term.ReadPassword(int(file.Fd()))
			fmt.Fprintln(output)
			return string(password), err
		}
		value, err := reader.ReadString('\n')
		if err != nil && !(err == io.EOF && value != "") {
			return "", err
		}
		return trimLineEnding(value), nil
	}
	first, err := read("Administrator password (at least 12 bytes): ")
	if err != nil {
		return "", err
	}
	second, err := read("Confirm password: ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("passwords do not match")
	}
	if len(first) < 12 || len(first) > 1024 {
		return "", errors.New("administrator password must contain 12 to 1024 bytes")
	}
	return first, nil
}

func readPasswordFile(path string) (string, error) {
	stat, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !stat.Mode().IsRegular() || stat.Mode().Perm()&0o077 != 0 {
		return "", errors.New("password file must be a regular file with permissions 0600")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1027))
	if err != nil {
		return "", err
	}
	password := trimLineEnding(string(data))
	if len(password) < 12 || len(password) > 1024 || strings.ContainsAny(password, "\r\n") {
		return "", errors.New("password file must contain one password of 12 to 1024 bytes")
	}
	return password, nil
}

func trimLineEnding(value string) string {
	return strings.TrimSuffix(strings.TrimSuffix(value, "\n"), "\r")
}
