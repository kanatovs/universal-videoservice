package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestRateLimiterRefillsAndForgetsIdleClients(t *testing.T) {
	now := time.Unix(1_000, 0)
	limiter := newRateLimiter(2, 10*time.Second)
	limiter.now = func() time.Time { return now }
	first, second := netip.MustParsePrefix("192.0.2.1/32"), netip.MustParsePrefix("192.0.2.2/32")
	expect := func(client netip.Prefix, wait time.Duration, allowed bool) {
		t.Helper()
		if gotWait, got := limiter.allow(client); got != allowed || gotWait != wait {
			t.Fatalf("got wait %v allowed %v, want %v %v", gotWait, got, wait, allowed)
		}
	}
	expect(first, 0, true)
	expect(first, 0, true)
	expect(first, 10*time.Second, false)
	expect(second, 0, true)
	now = now.Add(4 * time.Second)
	expect(first, 6*time.Second, false)
	now = now.Add(6 * time.Second)
	expect(first, 0, true)
	expect(first, 10*time.Second, false)
	now = now.Add(time.Hour)
	expect(second, 0, true)
	if len(limiter.clients) != 1 {
		t.Fatalf("idle clients were kept: %d", len(limiter.clients))
	}
}

func TestClientNetwork(t *testing.T) {
	for address, want := range map[string]string{
		"192.0.2.7:1234":              "192.0.2.7/32",
		"[::ffff:192.0.2.7]:1234":     "192.0.2.7/32",
		"[2001:db8:1:2:3:4:5:6]:1234": "2001:db8:1:2::/64",
		"[fe80::1%eth0]:1234":         "fe80::/64",
		"broken":                      "invalid Prefix",
	} {
		if got := clientNetwork(address).String(); got != want {
			t.Errorf("%s: got %s, want %s", address, got, want)
		}
	}
}

func TestExchangeRoutesAreLimitedSeparately(t *testing.T) {
	handler := NewHandler(nil, nil, nil, nil, nil, nil)
	send := func(path, address, forwarded string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, nil)
		r.RemoteAddr = address
		r.Header.Set("X-Forwarded-For", forwarded)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	const organizer, guest = "/v1/access/organizer/exchange", "/v1/access/guest/exchange"
	for range exchangeBurst {
		if w := send(guest, "192.0.2.1:1000", ""); w.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("request within the limit: got %d", w.Code)
		}
	}
	w := send(guest, "192.0.2.1:2000", "198.51.100.1")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "2" ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Request-ID") == "" {
		t.Fatalf("unexpected limited response: %d %v", w.Code, w.Header())
	}
	if w := send(organizer, "192.0.2.1:1000", ""); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("guest requests used the organizer limit: %d", w.Code)
	}
	if w := send(guest, "192.0.2.2:1000", ""); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("one client used another client's limit: %d", w.Code)
	}
}
