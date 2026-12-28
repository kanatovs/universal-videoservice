package config

import (
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

func cleanEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{"HTTP_ADDR", "HTTP_SHUTDOWN_TIMEOUT", "LOG_LEVEL", "DATABASE_URL", "LIVEKIT_URL", "LIVEKIT_API_KEY", "LIVEKIT_API_SECRET", "LIVEKIT_PUBLIC_URL", "WEB_DIR", "PUBLIC_URL"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DATABASE_URL", "postgres://video:synthetic-password@127.0.0.1:15432/video?sslmode=disable")
}

func TestLoadDefaults(t *testing.T) {
	cleanEnvironment(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:8080" || cfg.ShutdownTimeout != 10*time.Second || cfg.LogLevel != slog.LevelInfo {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadOverrides(t *testing.T) {
	cleanEnvironment(t)
	t.Setenv("HTTP_ADDR", "[::1]:9090")
	t.Setenv("HTTP_SHUTDOWN_TIMEOUT", "250ms")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("DATABASE_URL", "postgresql://demo:synthetic-password@localhost:5432/example?sslmode=require")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "[::1]:9090" || cfg.ShutdownTimeout != 250*time.Millisecond || cfg.LogLevel != slog.LevelDebug ||
		cfg.DatabaseURL != "postgresql://demo:synthetic-password@localhost:5432/example?sslmode=require" {
		t.Fatalf("unexpected overrides: %+v", cfg)
	}
}

func TestLoadPublicURL(t *testing.T) {
	for value, want := range map[string]string{
		"":                            "http://127.0.0.1:8080",
		"https://meet.example.test/":  "https://meet.example.test",
		"http://127.0.0.1:18080":      "http://127.0.0.1:18080",
		"ftp://meet.example.test":     "",
		"https://meet.example.test/a": "",
		"https://user@example.test":   "",
	} {
		t.Setenv("PUBLIC_URL", value)
		got, err := LoadPublicURL("")
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: got %q %v", value, got, err)
		}
	}
	t.Setenv("PUBLIC_URL", "https://meet.example.test")
	if got, err := LoadPublicURL("http://localhost:9000"); err != nil || got != "http://localhost:9000" {
		t.Errorf("override: got %q %v", got, err)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"HTTP_ADDR", ""}, {"HTTP_ADDR", "localhost"}, {"HTTP_ADDR", ":0"},
		{"HTTP_ADDR", ":65536"}, {"HTTP_ADDR", ":http"},
		{"HTTP_SHUTDOWN_TIMEOUT", ""}, {"HTTP_SHUTDOWN_TIMEOUT", "0s"},
		{"HTTP_SHUTDOWN_TIMEOUT", "-1s"}, {"HTTP_SHUTDOWN_TIMEOUT", "not-a-duration"},
		{"LOG_LEVEL", ""}, {"LOG_LEVEL", "secret-invalid-level"},
		{"DATABASE_URL", ""}, {"DATABASE_URL", "https://localhost/video"},
		{"DATABASE_URL", "postgres://localhost/"}, {"DATABASE_URL", "postgres:///video"},
		{"DATABASE_URL", "postgres://user:secret-invalid-password%zz@localhost/video"},
	} {
		t.Run(tc.key+"/"+tc.value, func(t *testing.T) {
			cleanEnvironment(t)
			t.Setenv(tc.key, tc.value)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("expected error naming %s, got %v", tc.key, err)
			}
			if strings.Contains(err.Error(), "secret-invalid-") {
				t.Fatal("configuration error leaked the raw value")
			}
		})
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	cleanEnvironment(t)
	if err := os.Unsetenv("DATABASE_URL"); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("expected an error for missing DATABASE_URL")
	}
}

func TestDatabaseConfigurationDoesNotRequireHTTPSettings(t *testing.T) {
	cleanEnvironment(t)
	t.Setenv("HTTP_ADDR", "invalid")
	t.Setenv("LOG_LEVEL", "invalid")
	value, err := LoadDatabaseURL()
	if err != nil || value != os.Getenv("DATABASE_URL") {
		t.Fatal("database-only configuration depended on HTTP settings")
	}
}
