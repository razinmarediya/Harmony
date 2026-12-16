package main

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---- CORS -----------------------------------------------------------------

// corsPolicy allows cross-origin calls from the frontend. With no allowed
// origins configured it permits any origin, which is safe here because the
// API takes no credentials (no cookies, no auth headers); in production set
// ALLOWED_ORIGINS to the frontend's origin(s) so other sites can't use the
// API from users' browsers.
type corsPolicy struct {
	allowed map[string]bool // nil/empty means any origin
}

func newCORSPolicy(origins string) corsPolicy {
	p := corsPolicy{}
	for _, o := range strings.Split(origins, ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" && o != "*" {
			if p.allowed == nil {
				p.allowed = map[string]bool{}
			}
			p.allowed[o] = true
		}
	}
	return p
}

func (p corsPolicy) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if len(p.allowed) == 0 {
			h.Set("Access-Control-Allow-Origin", "*")
		} else {
			h.Add("Vary", "Origin")
			if origin := r.Header.Get("Origin"); p.allowed[origin] {
				h.Set("Access-Control-Allow-Origin", origin)
			}
		}
		h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Content-Type")
		h.Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- Security headers -----------------------------------------------------

// securityHeaders sets headers appropriate for a JSON API that is never
// meant to be rendered or framed by a browser.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// ---- Client IP ------------------------------------------------------------

// clientIPFunc extracts the address rate limiting is keyed on. Behind a
// reverse proxy every request's RemoteAddr is the proxy, so set
// CLIENT_IP_HEADER to the header the proxy writes the real client address
// into. For X-Forwarded-For the right-most entry is used: it is the one
// appended by the proxy in front of this server, while entries to its left
// are whatever the client chose to send and can't be trusted.
func clientIPFunc(header string) func(*http.Request) string {
	header = http.CanonicalHeaderKey(strings.TrimSpace(header))
	return func(r *http.Request) string {
		if header != "" {
			if v := r.Header.Get(header); v != "" {
				if header == "X-Forwarded-For" {
					parts := strings.Split(v, ",")
					v = parts[len(parts)-1]
				}
				if ip := net.ParseIP(strings.TrimSpace(v)); ip != nil {
					return ip.String()
				}
			}
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return r.RemoteAddr
		}
		return host
	}
}

// ---- Rate limiting --------------------------------------------------------

// rateLimiter is a per-client token bucket: each client gets `burst` tokens
// that refill at `rate` per second, and a request costs one token. The
// client table is bounded (maxClients) and idle entries are swept, so a
// flood of distinct or spoofed addresses can't grow memory without limit;
// when the table is full, unseen clients share one overflow bucket.
type rateLimiter struct {
	rate     float64
	burst    float64
	clientIP func(*http.Request) string

	mu       sync.Mutex
	clients  map[string]*bucket
	overflow bucket
	now      func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

const (
	maxRateLimitClients = 100_000
	rateLimitIdleTTL    = 10 * time.Minute
)

func newRateLimiter(rate, burst float64, clientIP func(*http.Request) string) *rateLimiter {
	return &rateLimiter{
		rate:     rate,
		burst:    burst,
		clientIP: clientIP,
		clients:  map[string]*bucket{},
		now:      time.Now,
	}
}

// allow reports whether a request from key may proceed and, if not, how
// long until it could.
func (l *rateLimiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()

	b, ok := l.clients[key]
	if !ok {
		if len(l.clients) >= maxRateLimitClients {
			l.sweepLocked(now)
		}
		if len(l.clients) >= maxRateLimitClients {
			b = &l.overflow
		} else {
			b = &bucket{tokens: l.burst, last: now}
			l.clients[key] = b
		}
	}

	b.tokens = min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
	return false, wait
}

func (l *rateLimiter) sweepLocked(now time.Time) {
	for k, b := range l.clients {
		if now.Sub(b.last) > rateLimitIdleTTL {
			delete(l.clients, k)
		}
	}
}

// sweepLoop periodically drops idle clients until stop is closed.
func (l *rateLimiter) sweepLoop(stop <-chan struct{}) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			l.mu.Lock()
			l.sweepLocked(l.now())
			l.mu.Unlock()
		}
	}
}

func (l *rateLimiter) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, wait := l.allow(l.clientIP(r))
		if !ok {
			secs := int(wait/time.Second) + 1
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- Scan concurrency -----------------------------------------------------

// scanPaths are the endpoints that scan the whole catalog per request.
var scanPaths = map[string]bool{"/similar": true, "/recommend": true, "/mood": true, "/search": true}

// scanLimiter bounds how many full-catalog scans run at once. Each k-NN
// scan already uses every core, so piling more on only adds latency and
// memory; past the limit a request waits briefly for a slot and then gets
// a 503 instead of joining an unbounded queue.
type scanLimiter struct {
	slots   chan struct{}
	maxWait time.Duration
}

func newScanLimiter(n int, maxWait time.Duration) *scanLimiter {
	return &scanLimiter{slots: make(chan struct{}, n), maxWait: maxWait}
}

func (s *scanLimiter) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !scanPaths[r.URL.Path] {
			next.ServeHTTP(w, r)
			return
		}
		timer := time.NewTimer(s.maxWait)
		defer timer.Stop()
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
			next.ServeHTTP(w, r)
		case <-timer.C:
			w.Header().Set("Retry-After", "1")
			http.Error(w, "server busy, try again shortly", http.StatusServiceUnavailable)
		case <-r.Context().Done():
		}
	})
}
