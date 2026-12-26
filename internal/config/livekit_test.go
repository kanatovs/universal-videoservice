package config

import (
	"strings"
	"testing"
)

func TestLiveKitConfigurationIsOptionalButAtomic(t *testing.T) {
	cleanEnvironment(t)
	cfg, err := Load()
	if err != nil || cfg.LiveKit.Enabled() {
		t.Fatal("LiveKit should be disabled when all its settings are absent")
	}
	t.Setenv("LIVEKIT_URL", "http://127.0.0.1:7880")
	if _, err := Load(); err == nil {
		t.Fatal("partial LiveKit configuration was accepted")
	}
	t.Setenv("LIVEKIT_API_KEY", "synthetic-key")
	t.Setenv("LIVEKIT_API_SECRET", strings.Repeat("a", 64))
	cfg, err = Load()
	if err != nil || !cfg.LiveKit.Enabled() {
		t.Fatal("complete LiveKit configuration was rejected")
	}
}

func TestLiveKitRejectsUnsafeOriginsAndCredentials(t *testing.T) {
	valid := LiveKit{URL: "http://127.0.0.1:7880", APIKey: "synthetic-key", APISecret: strings.Repeat("a", 64)}
	for _, change := range []func(*LiveKit){
		func(c *LiveKit) { c.URL = "ws://localhost:7880" },
		func(c *LiveKit) { c.URL = "http://user:private-value@localhost:7880" },
		func(c *LiveKit) { c.URL = "http://localhost:7880?token=private-value" },
		func(c *LiveKit) { c.URL = "http://localhost:7880/path" },
		func(c *LiveKit) { c.URL = "http://localhost:65536" },
		func(c *LiveKit) { c.APISecret = "private-value" },
		func(c *LiveKit) { c.APISecret = strings.Repeat("a", 32) + "\nprivate-value" },
		func(c *LiveKit) { c.APIKey = "private-value: injection" },
	} {
		cfg := valid
		change(&cfg)
		err := cfg.Validate()
		if err == nil || strings.Contains(err.Error(), "private-value") {
			t.Fatal("invalid LiveKit configuration was accepted or exposed")
		}
	}
}

func TestLiveKitBrowserURL(t *testing.T) {
	valid := LiveKit{URL: "http://127.0.0.1:7880", APIKey: "synthetic-key", APISecret: strings.Repeat("a", 64)}
	if got := valid.BrowserURL(); got != "ws://127.0.0.1:7880" {
		t.Fatalf("derived browser URL = %q", got)
	}
	secure := valid
	secure.URL = "https://media.example"
	if got := secure.BrowserURL(); got != "wss://media.example" {
		t.Fatalf("derived secure browser URL = %q", got)
	}
	valid.PublicURL = "wss://media.example"
	if valid.Validate() != nil || valid.BrowserURL() != "wss://media.example" {
		t.Fatal("explicit public URL was not used")
	}
	for _, value := range []string{"https://media.example", "wss://user:private-value@media.example", "wss://media.example/path", "wss://media.example?token=private-value"} {
		valid.PublicURL = value
		if err := valid.Validate(); err == nil || strings.Contains(err.Error(), "private-value") {
			t.Fatal("invalid public URL was accepted or exposed")
		}
	}
	if (LiveKit{PublicURL: "wss://media.example"}).Validate() == nil {
		t.Fatal("public URL alone enabled partial configuration")
	}
}
