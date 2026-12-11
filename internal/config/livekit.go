package config

import (
	"errors"
	"net/url"
	"os"
	"strconv"
)

type LiveKit struct {
	URL       string
	APIKey    string
	APISecret string
}

func (c LiveKit) Enabled() bool {
	return c.URL != ""
}

// Validate permits a fully disabled configuration, but never a partial one.
func (c LiveKit) Validate() error {
	if c == (LiveKit{}) {
		return nil
	}
	u, err := url.Parse(c.URL)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") ||
		u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return errors.New("LIVEKIT_URL must be an HTTP(S) origin without credentials, query or fragment")
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return errors.New("LIVEKIT_URL must use a valid port")
		}
	}
	if !liveKitCredential(c.APIKey, 1, 128) || !liveKitCredential(c.APISecret, 32, 256) {
		return errors.New("LIVEKIT_API_KEY and LIVEKIT_API_SECRET must be configured together; use alphanumeric, underscore or hyphen values and a secret of at least 32 characters")
	}
	return nil
}

func loadLiveKit() (LiveKit, error) {
	cfg := LiveKit{URL: os.Getenv("LIVEKIT_URL"), APIKey: os.Getenv("LIVEKIT_API_KEY"), APISecret: os.Getenv("LIVEKIT_API_SECRET")}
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
