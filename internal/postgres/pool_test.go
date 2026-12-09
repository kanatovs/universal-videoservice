package postgres

import (
	"context"
	"strings"
	"testing"
)

func TestOpenRejectsInvalidConfigurationWithoutCredentials(t *testing.T) {
	_, err := Open(context.Background(), "postgres://user:private-password%zz@localhost/video")
	if err == nil || strings.Contains(err.Error(), "private-password") {
		t.Fatalf("expected a safe configuration error, got %v", err)
	}
}

func TestPoolHonorsCancellationAndCloses(t *testing.T) {
	pool, err := Open(context.Background(), "postgres://video:synthetic-password@127.0.0.1:1/video?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := pool.Ping(ctx); err == nil {
		t.Fatal("expected canceled ping to fail")
	}
	pool.Close()
	if err := pool.Ping(context.Background()); err == nil {
		t.Fatal("closed pool accepted a ping")
	}
}
