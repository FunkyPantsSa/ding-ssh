//go:build server

package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

type closeFunc func() error

func (f closeFunc) Close() error { return f() }

func TestStopServerCancelsSessionsBeforeDrainingRequests(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-ctx.Done():
		case <-r.Context().Done():
		}
	})}
	defer server.Close()
	go server.Serve(listener)
	requestDone := make(chan error, 1)
	go func() {
		response, err := http.Get("http://" + listener.Addr().String())
		if err == nil {
			_, _ = io.Copy(io.Discard, response.Body)
			_ = response.Body.Close()
		}
		requestDone <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("request did not start")
	}
	appDone := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		stopServer(server, closeFunc(func() error { cancel(); return nil }), func() { close(appDone) }, appDone)
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("active session delayed shutdown")
	}
	if err := <-requestDone; err != nil {
		t.Fatal(err)
	}
}

func TestPublicOriginPatternsUsesBrowserOrigin(t *testing.T) {
	patterns := publicOriginPatterns("https://ssh.example:443/")
	if len(patterns) != 1 || patterns[0] != "https://ssh.example" {
		t.Fatalf("origin patterns = %v", patterns)
	}
}
