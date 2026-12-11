//go:build integration

package livekit_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/app"
	"github.com/kanatovs/universal-videoservice/internal/config"
	"github.com/kanatovs/universal-videoservice/internal/media"
	medialivekit "github.com/kanatovs/universal-videoservice/internal/media/livekit"
)

func TestLiveKitRoomAPIAndApplicationProbeIntegration(t *testing.T) {
	cfg := config.LiveKit{URL: os.Getenv("TEST_LIVEKIT_URL"), APIKey: os.Getenv("TEST_LIVEKIT_API_KEY"), APISecret: os.Getenv("TEST_LIVEKIT_API_SECRET")}
	if !cfg.Enabled() || cfg.Validate() != nil {
		t.Fatal("explicit TEST_LIVEKIT_URL/TEST_LIVEKIT_API_KEY/TEST_LIVEKIT_API_SECRET are required")
	}
	client, err := medialivekit.New(cfg)
	if err != nil {
		t.Fatal("cannot configure integration media client")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := client.Check(ctx); err != nil {
		t.Fatal("authenticated LiveKit probe failed")
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	name := "v08_test_" + hex.EncodeToString(random[:])
	room, err := client.CreateRoom(ctx, name)
	if err != nil || room.Name != name || room.ID == "" {
		t.Fatal("LiveKit room creation failed")
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if !strings.HasPrefix(name, "v08_test_") {
			t.Error("refusing cleanup outside the test room namespace")
			return
		}
		if err := client.DeleteRoom(cleanupCtx, name); err != nil && !errors.Is(err, media.ErrNotFound) {
			t.Error("cannot clean up the test-owned LiveKit room")
		}
	})
	got, err := client.GetRoom(ctx, name)
	if err != nil || got != room {
		t.Fatal("LiveKit room retrieval lost identity")
	}
	if err := client.DeleteRoom(ctx, name); err != nil {
		t.Fatal("LiveKit room deletion failed")
	}
	if _, err := client.GetRoom(ctx, name); !errors.Is(err, media.ErrNotFound) {
		t.Fatal("deleted room was not reported absent")
	}
	wrong := cfg
	wrong.APISecret = "invalid-" + cfg.APISecret
	wrongClient, _ := medialivekit.New(wrong)
	if err := wrongClient.Check(ctx); !errors.Is(err, media.ErrAuthentication) {
		t.Fatal("real LiveKit did not reject the wrong credential safely")
	}
	closed := httptestAddress(t)
	offline := cfg
	offline.URL = "http://" + closed
	offlineClient, _ := medialivekit.New(offline)
	if err := offlineClient.Check(ctx); !errors.Is(err, media.ErrUnavailable) {
		t.Fatal("unavailable media was not distinguishable from rejected credentials")
	}
	// The real application wires this adapter into the independent media probe.
	address := httptestAddress(t)
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("TEST_DATABASE_URL is required for application wiring")
	}
	serverCtx, stop := context.WithCancel(context.Background())
	var logs bytes.Buffer
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- app.Run(serverCtx, config.Config{HTTPAddr: address, DatabaseURL: databaseURL, ShutdownTimeout: 3 * time.Second, LiveKit: cfg}, slog.New(slog.NewTextHandler(&logs, nil)))
	}()
	t.Cleanup(func() {
		stop()
		select {
		case err := <-done:
			if err != nil {
				t.Error("media application did not stop cleanly")
			}
		case <-time.After(5 * time.Second):
			t.Error("media application shutdown timed out")
		}
	})
	httpClient := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 3 * time.Second}
	t.Cleanup(httpClient.CloseIdleConnections)
	ready := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		response, err := httpClient.Get("http://" + address + "/readyz/media")
		if err == nil {
			body, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode != 200 || readErr != nil || string(body) != "{\"status\":\"ok\"}\n" {
				t.Fatal("application media readiness was not authenticated and healthy")
			}
			ready = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !ready {
		t.Fatal("media application did not start")
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal("media application shutdown failed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("media application shutdown timed out")
	}
	for _, value := range []string{cfg.APIKey, cfg.APISecret, databaseURL} {
		if strings.Contains(logs.String(), value) {
			t.Fatal("application logs exposed media credentials or database configuration")
		}
	}
}

func httptestAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	return address
}
