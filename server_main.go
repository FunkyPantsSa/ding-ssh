//go:build server

package main

import (
	"context"
	"crypto/rand"
	"ding-ssh/internal/appdir"
	"ding-ssh/internal/apphost"
	"ding-ssh/internal/servercli"
	"ding-ssh/internal/webserver"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var serverAssets embed.FS

func main() {
	if err := runServer(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ding-ssh-server:", err)
		os.Exit(1)
	}
}

func runServer(args []string) error {
	if helpRequested(args) {
		servercli.Usage(os.Stdout)
		return nil
	}
	opts, err := servercli.Parse(args)
	if err != nil {
		return err
	}
	if opts.Command == "admin-init" || opts.Command == "admin-reset" {
		release, err := servercli.AcquireLock(opts.DataDir)
		if err != nil {
			return fmt.Errorf("lock server data directory: %w", err)
		}
		defer release()

		password, err := servercli.ReadAdminPassword(opts.PasswordFile, os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		if opts.Command == "admin-init" {
			err = webserver.InitAdmin(opts.DataDir, password)
		} else {
			err = webserver.ResetAdmin(opts.DataDir, password)
		}
		if err != nil {
			return err
		}
		if opts.Command == "admin-init" {
			fmt.Fprintln(os.Stdout, "Administrator initialized. Keep this data directory private.")
		} else {
			fmt.Fprintln(os.Stdout, "Administrator password reset. Keep this data directory private.")
		}
		return nil
	}
	if runtime.GOOS != "linux" {
		return errors.New("the ding-ssh-server build runs only on Linux")
	}
	if err = appdir.ConfigureServer(opts.DataDir); err != nil {
		return err
	}
	if err = privateServerDir(opts.DataDir); err != nil {
		return err
	}
	release, err := servercli.AcquireLock(opts.DataDir)
	if err != nil {
		return err
	}
	defer release()
	if opts.TLSCert != "" {
		if _, err = os.Stat(opts.TLSCert); err != nil {
			return fmt.Errorf("read TLS certificate: %w", err)
		}
		if _, err = os.Stat(opts.TLSKey); err != nil {
			return fmt.Errorf("read TLS key: %w", err)
		}
	}

	upstreamPort, err := freePort()
	if err != nil {
		return err
	}
	upstream, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(upstreamPort))
	secret := make([]byte, 48)
	if _, err = rand.Read(secret); err != nil {
		return err
	}
	upstreamSecret := hex.EncodeToString(secret)

	boot := apphost.ReadDebugBoot()
	host := apphost.NewApp(boot)
	facade := apphost.NewWebFacade(host, opts.AllowServerTerminal)
	app := application.New(application.Options{
		Name:        "ding-ssh-server",
		Description: "Browser SSH workstation",
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(serverAssets),
			Middleware: func(next http.Handler) http.Handler {
				return webserver.UpstreamAuth(upstreamSecret, next)
			},
		},
		Server: application.ServerOptions{
			Host: "127.0.0.1", Port: upstreamPort,
			WebSocketOriginPatterns: publicOriginPatterns(opts.PublicOrigin),
		},
		Services: []application.Service{application.NewService(facade)},
	})
	apphost.ConfigureWeb(host, app)

	gateway, err := webserver.New(webserver.Options{
		DataDir: opts.DataDir, Upstream: upstream, UpstreamSecret: upstreamSecret,
		PublicOrigin: opts.PublicOrigin, AllowServerTerminal: opts.AllowServerTerminal,
		SessionTTL: opts.SessionTTL, Extra: apphost.WebFileHandler(facade),
	})
	if err != nil {
		return err
	}
	defer gateway.Close()

	publicListener, err := net.Listen("tcp", net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port)))
	if err != nil {
		return fmt.Errorf("listen on %s:%d: %w", opts.Host, opts.Port, err)
	}
	defer publicListener.Close()

	oldHost, hadHost := os.LookupEnv("WAILS_SERVER_HOST")
	oldPort, hadPort := os.LookupEnv("WAILS_SERVER_PORT")
	_ = os.Setenv("WAILS_SERVER_HOST", "127.0.0.1")
	_ = os.Setenv("WAILS_SERVER_PORT", strconv.Itoa(upstreamPort))
	defer func() {
		if hadHost {
			_ = os.Setenv("WAILS_SERVER_HOST", oldHost)
		} else {
			_ = os.Unsetenv("WAILS_SERVER_HOST")
		}
		if hadPort {
			_ = os.Setenv("WAILS_SERVER_PORT", oldPort)
		} else {
			_ = os.Unsetenv("WAILS_SERVER_PORT")
		}
	}()

	appErr := make(chan error, 1)
	appDone := make(chan struct{})
	server := &http.Server{Handler: gateway, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 1 << 20}
	// Revoke sessions before draining HTTP: active transfers and upgraded
	// sockets must observe cancellation rather than hold shutdown open.
	defer stopServer(server, gateway, app.Quit, appDone)
	go func() { defer close(appDone); appErr <- app.Run() }()
	if err = waitInternalServer(appErr, upstreamPort, 15*time.Second); err != nil {
		return err
	}

	publicURL := "http://" + publicListener.Addr().String()
	if opts.TLSCert != "" {
		publicURL = "https://" + publicListener.Addr().String()
	}
	fmt.Fprintf(os.Stdout, "ding-ssh-server listening on %s (mode=web, platform=%s)\n", publicURL, runtime.GOARCH)

	serveErr := make(chan error, 1)
	go func() {
		var serve error
		if opts.TLSCert != "" {
			serve = server.ServeTLS(publicListener, opts.TLSCert, opts.TLSKey)
		} else {
			serve = server.Serve(publicListener)
		}
		if !errors.Is(serve, http.ErrServerClosed) {
			serveErr <- serve
		} else {
			serveErr <- nil
		}
	}()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	select {
	case err = <-appErr:
	case err = <-serveErr:
		if err == nil {
			err = errors.New("web listener stopped unexpectedly")
		}
	case <-ctx.Done():
		err = nil
	}
	return err
}

func stopServer(server *http.Server, gateway io.Closer, quit func(), appDone <-chan struct{}) {
	_ = gateway.Close()
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		_ = server.Close()
	}
	quit()
	select {
	case <-appDone:
	case <-time.After(5 * time.Second):
	}
}

func helpRequested(args []string) bool {
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			return true
		}
	}
	return false
}

func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func waitInternalServer(appErr <-chan error, port int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case err := <-appErr:
			if err == nil {
				return errors.New("Wails server stopped before startup")
			}
			return fmt.Errorf("start Wails server: %w", err)
		default:
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 150*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("timed out waiting for the internal Wails server")
}

func privateServerDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("server data directory must be a real directory")
	}
	return os.Chmod(dir, 0o700)
}

func publicOriginPatterns(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	origin, err := webserver.CanonicalOrigin(value)
	if err != nil {
		return nil
	}
	return []string{origin}
}
