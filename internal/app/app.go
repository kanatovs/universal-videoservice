package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/access"
	"github.com/kanatovs/universal-videoservice/internal/config"
	"github.com/kanatovs/universal-videoservice/internal/httpapi"
	medialivekit "github.com/kanatovs/universal-videoservice/internal/media/livekit"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
	"github.com/kanatovs/universal-videoservice/internal/postgres"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

func Run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if ctx.Err() != nil {
		return nil
	}
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen for HTTP requests: %w", err)
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		listener.Close()
		return err
	}
	defer pool.Close()
	authenticator := project.NewAuthenticator(postgres.NewProjectStore(pool))
	meetings := meeting.NewService(postgres.NewMeetingStore(pool))
	accessStore := postgres.NewAccessStore(pool)
	sessions := access.NewService(accessStore)
	var checkMedia func(context.Context) error
	var mediaAccess *access.MediaService
	if cfg.LiveKit.Enabled() {
		client, err := medialivekit.New(cfg.LiveKit)
		if err != nil {
			listener.Close()
			return err
		}
		checkMedia = client.Check
		mediaAccess = access.NewMediaService(accessStore, client, cfg.LiveKit.BrowserURL())
	}
	server := &http.Server{
		Handler:           httpapi.NewHandler(pool.Ping, authenticator.Authenticate, meetings, sessions, checkMedia, mediaAccess),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	return serve(ctx, server, listener, cfg.ShutdownTimeout, logger)
}

func serve(ctx context.Context, server *http.Server, listener net.Listener, timeout time.Duration, logger *slog.Logger) error {
	defer server.Close()
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()
	logger.Info("HTTP server started", "address", listener.Addr().String())
	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve HTTP requests: %w", err)
	case <-ctx.Done():
	}
	logger.Info("HTTP server stopping")
	// Shutdown needs its own deadline because the application context is canceled.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown HTTP server: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve HTTP requests: %w", err)
	}
	logger.Info("HTTP server stopped")
	return nil
}
