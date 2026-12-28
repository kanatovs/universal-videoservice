package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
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
	meetingStore := postgres.NewMeetingStore(pool)
	meetings := meeting.NewService(meetingStore)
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
		cleanupCtx, stopCleanup := context.WithCancel(ctx)
		var cleanup sync.WaitGroup
		cleanup.Go(func() { meeting.NewCleaner(meetingStore, client, logger).Run(cleanupCtx) })
		// Runs before the pool closes. Interrupted work continues after a restart.
		defer func() {
			stopCleanup()
			cleanup.Wait()
		}()
	}
	handler := httpapi.NewHandler(pool.Ping, authenticator.Authenticate, meetings, sessions, checkMedia, mediaAccess)
	if cfg.WebDir != "" {
		mediaURL := ""
		if cfg.LiveKit.Enabled() {
			mediaURL = cfg.LiveKit.BrowserURL()
		}
		if handler, err = httpapi.WithWebClient(handler, os.DirFS(cfg.WebDir), mediaURL); err != nil {
			listener.Close()
			return err
		}
	}
	server := &http.Server{
		Handler:           handler,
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
