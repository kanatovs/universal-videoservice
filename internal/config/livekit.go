package config

import (
	"errors"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

type LiveKit struct {
	URL       string
	APIKey    string
	APISecret string
	PublicURL string
}

func (c LiveKit) Enabled() bool {
	return c.URL != ""
}

// Validate permits a fully disabled configuration, but never a partial one.
func (c LiveKit) Validate() error {
	if c == (LiveKit{}) {
		return nil
	}
	if !validOrigin(c.URL, "http", "https") {
		return errors.New("LIVEKIT_URL must be an HTTP(S) origin with a valid port and without credentials, query or fragment")
	}
	if c.PublicURL != "" && !validOrigin(c.PublicURL, "ws", "wss") {
		return errors.New("LIVEKIT_PUBLIC_URL must be a WS(S) origin with a valid port and without credentials, query or fragment")
	}
	if !liveKitCredential(c.APIKey, 1, 128) || !liveKitCredential(c.APISecret, 32, 256) {
		return errors.New("LIVEKIT_API_KEY and LIVEKIT_API_SECRET must be configured together; use alphanumeric, underscore or hyphen values and a secret of at least 32 characters")
	}
	return nil
}

// BrowserURL is the signaling endpoint returned to browsers. Without an explicit
// public URL it uses the server-side origin with a WebSocket scheme.
func (c LiveKit) BrowserURL() string {
	if c.PublicURL != "" {
		return c.PublicURL
	}
	return "ws" + strings.TrimPrefix(c.URL, "http")
}

func validOrigin(value string, schemes ...string) bool {
	u, err := url.Parse(value)
	if err != nil || !slices.Contains(schemes, u.Scheme) ||
		u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if u.Port() == "" {
		return true
	}
	port, err := strconv.Atoi(u.Port())
	return err == nil && port >= 1 && port <= 65535
}

func loadLiveKit() (LiveKit, error) {
	cfg := LiveKit{URL: os.Getenv("LIVEKIT_URL"), APIKey: os.Getenv("LIVEKIT_API_KEY"), APISecret: os.Getenv("LIVEKIT_API_SECRET"), PublicURL: os.Getenv("LIVEKIT_PUBLIC_URL")}
	if err := cfg.Validate(); err != nil {
		return LiveKit{}, err
	}
	return cfg, nil
}

func liveKitCredential(value string, min, max int) bool {
	if len(value) < min || len(value) > max {
		return false
	}
	for _, character := range value {
		if !(character >= 'a' && character <= 'z') && !(character >= 'A' && character <= 'Z') &&
			!(character >= '0' && character <= '9') && character != '_' && character != '-' {
			return false
		}
	}
	return true
}
