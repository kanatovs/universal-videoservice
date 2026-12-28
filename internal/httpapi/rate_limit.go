package httpapi

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// Public exchange routes accept credentials from anyone, and every successful guest
// exchange adds a participant. The burst leaves room for people behind one address.
const (
	exchangeBurst    = 30
	exchangeInterval = 2 * time.Second
)

// rateLimiter is a token bucket per client network, kept in this process only.
type rateLimiter struct {
	burst    float64
	interval time.Duration // Time to regain one request.
	now      func() time.Time

	mu        sync.Mutex
	clients   map[netip.Prefix]bucket
	lastSweep time.Time
}

type bucket struct {
	tokens  float64
	updated time.Time
}

func newRateLimiter(burst int, interval time.Duration) *rateLimiter {
	return &rateLimiter{burst: float64(burst), interval: interval, now: time.Now, clients: make(map[netip.Prefix]bucket)}
}

// allow spends one request, or returns how long the client must wait for the next one.
func (l *rateLimiter) allow(client netip.Prefix) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	// A client idle for this long has a full bucket again, so forgetting it changes nothing.
	refill := time.Duration(l.burst) * l.interval
	if now.Sub(l.lastSweep) >= refill {
		for key, value := range l.clients {
			if now.Sub(value.updated) >= refill {
				delete(l.clients, key)
			}
		}
		l.lastSweep = now
	}
	current, ok := l.clients[client]
	if !ok {
		current = bucket{tokens: l.burst, updated: now}
	}
	current.tokens = min(l.burst, current.tokens+float64(now.Sub(current.updated))/float64(l.interval))
	current.updated = now
	allowed := current.tokens >= 1
	var wait time.Duration
	if allowed {
		current.tokens--
	} else {
		wait = time.Duration((1 - current.tokens) * float64(l.interval))
	}
	l.clients[client] = current
	return wait, allowed
}

func (l *rateLimiter) limit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if wait, ok := l.allow(clientNetwork(r.RemoteAddr)); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(wait.Seconds())))))
			w.Header().Set("Referrer-Policy", "no-referrer")
			writeAPIError(w, http.StatusTooManyRequests, "rate_limited", "Too many requests. Try again later.")
			return
		}
		next(w, r)
	}
}

// clientNetwork uses the peer address. Forwarding headers are ignored, because any
// client can send them. One IPv6 customer usually controls a whole /64.
func clientNetwork(remoteAddr string) netip.Prefix {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return netip.Prefix{}
	}
	address, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Prefix{}
	}
	address = address.Unmap().WithZone("")
	bits := 32
	if address.Is6() {
		bits = 64
	}
	prefix, _ := address.Prefix(bits)
	return prefix
}
