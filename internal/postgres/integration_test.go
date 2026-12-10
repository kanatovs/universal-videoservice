//go:build integration

package postgres_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kanatovs/universal-videoservice/internal/app"
	"github.com/kanatovs/universal-videoservice/internal/config"
	"github.com/kanatovs/universal-videoservice/internal/postgres"
)

func TestMigrationsAndPoolIntegration(t *testing.T) {
	_, databaseURL, _ := testDatabase(t)
	goose(t, databaseURL, "up")
	goose(t, databaseURL, "up")
	pool, err := postgres.Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatal("cannot open test pool")
	}
	t.Cleanup(pool.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := pool.Ping(ctx); err != nil {
		t.Fatal("cannot ping test database")
	}
	var applied int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM goose_db_version WHERE version_id = 1 AND is_applied").Scan(&applied); err != nil || applied != 1 {
		t.Fatalf("migration must apply exactly once, count=%d", applied)
	}
	assertSchema(t, pool, true)
	pool.Close()
	if err := pool.Ping(ctx); err == nil {
		t.Fatal("closed pool still accepts work")
	}
	goose(t, databaseURL, "down-to", "0")
	checkPool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal("cannot reopen test pool")
	}
	t.Cleanup(checkPool.Close)
	assertSchema(t, checkPool, false)
	checkPool.Close()
	goose(t, databaseURL, "up")
	reappliedPool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal("cannot open pool after reapplying migration")
	}
	t.Cleanup(reappliedPool.Close)
	assertSchema(t, reappliedPool, true)
}

func TestReadinessDatabaseOutageIntegration(t *testing.T) {
	admin, databaseURL, name := testDatabase(t)
	operationCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(operationCtx, "ALTER DATABASE "+quoted+" ALLOW_CONNECTIONS false"); err != nil {
		t.Fatal("cannot simulate unavailable database at startup")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- app.Run(ctx, config.Config{HTTPAddr: address, ShutdownTimeout: 2 * time.Second, DatabaseURL: databaseURL},
			slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error("application did not shut down cleanly")
			}
		case <-time.After(5 * time.Second):
			t.Error("application shutdown timed out")
		}
	})
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 4 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	waitResponse(t, client, address, "/healthz", 200, "{\"status\":\"ok\"}\n")
	waitResponse(t, client, address, "/readyz", 503, "{\"status\":\"unavailable\"}\n")
	if _, err := admin.Exec(operationCtx, "ALTER DATABASE "+quoted+" ALLOW_CONNECTIONS true"); err != nil {
		t.Fatal("cannot enable scratch database connections")
	}
	waitResponse(t, client, address, "/readyz", 200, "{\"status\":\"ok\"}\n")
	if _, err := admin.Exec(operationCtx, "ALTER DATABASE "+quoted+" ALLOW_CONNECTIONS false"); err != nil {
		t.Fatal("cannot temporarily disable scratch database connections")
	}
	if _, err := admin.Exec(operationCtx, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()", name); err != nil {
		t.Fatal("cannot disconnect scratch database clients")
	}
	waitResponse(t, client, address, "/readyz", 503, "{\"status\":\"unavailable\"}\n")
	waitResponse(t, client, address, "/healthz", 200, "{\"status\":\"ok\"}\n")
	if _, err := admin.Exec(operationCtx, "ALTER DATABASE "+quoted+" ALLOW_CONNECTIONS true"); err != nil {
		t.Fatal("cannot restore scratch database connections")
	}
	waitResponse(t, client, address, "/readyz", 200, "{\"status\":\"ok\"}\n")
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal("application shutdown failed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("application shutdown timed out")
	}
	var remaining int
	if err := admin.QueryRow(operationCtx, "SELECT count(*) FROM pg_stat_activity WHERE datname = $1", name).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("application left database connections open: %d", remaining)
	}
}

func testDatabase(t *testing.T) (*pgx.Conn, string, string) {
	t.Helper()
	baseURL := os.Getenv("TEST_DATABASE_URL")
	if baseURL == "" {
		t.Fatal("TEST_DATABASE_URL is required; use a dedicated local PostgreSQL instance with CREATEDB rights")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal("invalid TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, baseURL)
	if err != nil {
		t.Fatal("cannot connect to integration database")
	}
	var suffix [12]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	name := "video_v03_test_" + hex.EncodeToString(suffix[:])
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		admin.Close(ctx)
		t.Fatal("cannot create isolated scratch database")
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		defer admin.Close(cleanupCtx)
		// Only the randomly named database created by this test is removed.
		if !strings.HasPrefix(name, "video_v03_test_") {
			t.Error("refusing cleanup outside scratch database namespace")
			return
		}
		if _, err := admin.Exec(cleanupCtx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Error("cannot clean up scratch database")
		}
	})
	parsed.Path = "/" + name
	parsed.RawPath = ""
	return admin, parsed.String(), name
}

func goose(t *testing.T, databaseURL string, command ...string) {
	t.Helper()
	binary := os.Getenv("GOOSE_BIN")
	if binary == "" {
		t.Fatal("GOOSE_BIN must point to the pinned Goose executable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	args := append([]string{"-env", "none", "-dir", dir}, command...)
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = append(os.Environ(), "GOOSE_DRIVER=postgres", "GOOSE_DBSTRING="+databaseURL)
	if output, err := cmd.CombinedOutput(); err != nil {
		safeOutput := strings.ReplaceAll(string(output), databaseURL, "[redacted]")
		if parsed, parseErr := url.Parse(databaseURL); parseErr == nil && parsed.User != nil {
			if password, ok := parsed.User.Password(); ok && password != "" {
				safeOutput = strings.ReplaceAll(safeOutput, password, "[redacted]")
			}
		}
		t.Fatalf("goose %v failed: %v; %s", command, err, safeOutput)
	}
}

func assertSchema(t *testing.T, pool *pgxpool.Pool, want bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var exists bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)", "app").Scan(&exists); err != nil || exists != want {
		t.Fatalf("application schema exists=%v, want %v", exists, want)
	}
}

func waitResponse(t *testing.T, client *http.Client, address, path string, status int, body string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get("http://" + address + path)
		if err == nil {
			data, readErr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == status && readErr == nil && string(data) == body {
				return
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("%s did not return expected status %d and safe body", path, status)
}
