package main

import (
	"errors"
	"net"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

const runTestTimeout = 10 * time.Second

// startRun calls app.run in the background and returns the channel that receives its result.
func startRun(app *App) <-chan error {
	done := make(chan error, 1)
	go func() { done <- app.run(&cobra.Command{}, nil) }()
	return done
}

// waitForRun returns the result of run, or fails the test when run does not return in time.
func waitForRun(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(runTestTimeout):
		t.Fatal("run() did not return")
		return nil
	}
}

// listenLoopback listens on a free loopback port.
func listenLoopback(t *testing.T) (listener net.Listener, port int) {
	t.Helper()
	var lc net.ListenConfig
	listener, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener, listener.Addr().(*net.TCPAddr).Port
}

func TestRun_ReturnsErrorWhenItCannotListen(t *testing.T) {
	tests := []struct {
		name string
		host string
	}{
		{name: "port already in use", host: "127.0.0.1"},
		{name: "malformed host", host: "localhost:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateHAEnv(t)
			_, port := listenLoopback(t)

			app := &App{haURL: "http://127.0.0.1:1", host: tt.host, port: port}
			err := waitForRun(t, startRun(app))

			var opErr *net.OpError
			if !errors.As(err, &opErr) || opErr.Op != "listen" {
				t.Errorf("run() error = %v, want a listen error", err)
			}
		})
	}
}

func TestRun_ReturnsNilOnSignal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a process cannot send itself SIGTERM on Windows")
	}
	isolateHAEnv(t)
	listener, port := listenLoopback(t)
	if err := listener.Close(); err != nil {
		t.Fatalf("closing listener: %v", err)
	}

	done := startRun(&App{haURL: "http://127.0.0.1:1", host: "127.0.0.1", port: port})

	// The signal handler is installed before the server listens, so a successful
	// connection means SIGTERM no longer kills the test process.
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	dialer := net.Dialer{Timeout: time.Second}
	deadline := time.Now().Add(runTestTimeout)
	for {
		conn, err := dialer.DialContext(t.Context(), "tcp", addr)
		if err == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not listen on %s: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatalf("os.FindProcess() error = %v", err)
	}
	if err := self.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("sending SIGTERM: %v", err)
	}

	if err := waitForRun(t, done); err != nil {
		t.Errorf("run() error = %v, want nil after SIGTERM", err)
	}
}
