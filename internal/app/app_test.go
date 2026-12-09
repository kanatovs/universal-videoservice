package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/config"
)

func TestRunReportsOccupiedAddress(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	err = Run(context.Background(), config.Config{HTTPAddr: listener.Addr().String()}, quietLogger())
	if err == nil {
		t.Fatal("expected startup error for an occupied address")
	}
}

func TestRunWithCanceledContextDoesNotListen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, config.Config{HTTPAddr: "invalid"}, quietLogger()); err != nil {
		t.Fatalf("already canceled application should not start: %v", err)
	}
}

func TestShutdownDrainsActiveRequest(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-release:
			_, _ = w.Write([]byte("finished"))
		case <-r.Context().Done():
		}
	})
	cancel, done, url := startServer(t, handler, 2*time.Second)
	clientDone := make(chan error, 1)
	go func() {
		client := loopbackClient()
		defer client.CloseIdleConnections()
		resp, err := client.Get(url)
		if err != nil {
			clientDone <- err
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err == nil && string(body) != "finished" {
			err = errors.New("active response was not drained")
		}
		clientDone <- err
	}()
	waitRequestStarted(t, started, clientDone)
	cancel()
	select {
	case err := <-done:
		t.Fatalf("shutdown returned before the active request completed: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	if err := waitResult(t, clientDone); err != nil {
		t.Fatal(err)
	}
	if err := waitResult(t, done); err != nil {
		t.Fatal(err)
	}
}

func TestShutdownDeadlineClosesActiveRequest(t *testing.T) {
	started, closed := make(chan struct{}), make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(closed)
	})
	cancel, done, url := startServer(t, handler, 30*time.Millisecond)
	clientDone := make(chan error, 1)
	go func() {
		client := loopbackClient()
		defer client.CloseIdleConnections()
		resp, err := client.Get(url)
		if resp != nil {
			resp.Body.Close()
		}
		clientDone <- err
	}()
	waitRequestStarted(t, started, clientDone)
	cancel()
	if err := waitResult(t, done); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected shutdown deadline error, got %v", err)
	}
	waitStarted(t, closed)
	if err := waitResult(t, clientDone); err == nil {
		t.Fatal("expected the unfinished connection to be closed")
	}
}

func startServer(t *testing.T, handler http.Handler, timeout time.Duration) (context.CancelFunc, <-chan error, string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		server.Close()
	})
	done := make(chan error, 1)
	go func() { done <- serve(ctx, server, listener, timeout, quietLogger()) }()
	return cancel, done, "http://" + listener.Addr().String()
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func loopbackClient() *http.Client {
	return &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
}

func waitRequestStarted(t *testing.T, started <-chan struct{}, clientDone <-chan error) {
	t.Helper()
	select {
	case <-started:
	case err := <-clientDone:
		t.Fatalf("request failed before reaching the handler: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the request to reach the handler")
	}
}

func waitStarted(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the handler")
	}
}

func waitResult(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server/client completion")
		return nil
	}
}
