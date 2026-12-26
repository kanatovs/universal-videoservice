package config

import (
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr        string
	ShutdownTimeout time.Duration
	LogLevel        slog.Level
	DatabaseURL     string
	LiveKit         LiveKit
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:        "127.0.0.1:8080",
		ShutdownTimeout: 10 * time.Second,
		LogLevel:        slog.LevelInfo,
	}
	if value, ok := os.LookupEnv("HTTP_ADDR"); ok {
		cfg.HTTPAddr = strings.TrimSpace(value)
	}
	_, port, err := net.SplitHostPort(cfg.HTTPAddr)
	if err != nil {
		return Config{}, fmt.Errorf("HTTP_ADDR must be a host:port address")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return Config{}, fmt.Errorf("HTTP_ADDR must use a numeric port between 1 and 65535")
	}
	if value, ok := os.LookupEnv("HTTP_SHUTDOWN_TIMEOUT"); ok {
		cfg.ShutdownTimeout, err = time.ParseDuration(strings.TrimSpace(value))
		if err != nil || cfg.ShutdownTimeout <= 0 {
			return Config{}, fmt.Errorf("HTTP_SHUTDOWN_TIMEOUT must be a positive duration")
		}
	}
	if value, ok := os.LookupEnv("LOG_LEVEL"); ok {
		switch strings.ToUpper(strings.TrimSpace(value)) {
		case "DEBUG":
			cfg.LogLevel = slog.LevelDebug
		case "INFO":
			cfg.LogLevel = slog.LevelInfo
		case "WARN":
			cfg.LogLevel = slog.LevelWarn
		case "ERROR":
			cfg.LogLevel = slog.LevelError
		default:
			return Config{}, fmt.Errorf("LOG_LEVEL must be DEBUG, INFO, WARN, or ERROR")
		}
	}
	cfg.DatabaseURL, err = LoadDatabaseURL()
	if err != nil {
		return Config{}, err
	}
	cfg.LiveKit, err = loadLiveKit()
	if err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// LoadDatabaseURL is shared by the server and the local administrative command.
func LoadDatabaseURL() (string, error) {
	value := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	databaseURL, err := url.Parse(value)
	if err != nil || databaseURL == nil ||
		(databaseURL.Scheme != "postgres" && databaseURL.Scheme != "postgresql") ||
		databaseURL.Hostname() == "" || databaseURL.Path == "" || databaseURL.Path == "/" {
		return "", fmt.Errorf("DATABASE_URL must be a PostgreSQL URL with a host and database name")
	}
	return value, nil
}
