package api

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	maxRateLimiterBuckets = 4096
	maxSSEConnections     = 20
)

type rateBucket struct {
	count   int
	resetAt time.Time
}

// ipRateLimiter enforces a fixed-window per-IP request limit with bounded memory.
type ipRateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]*rateBucket
	lastGC  time.Time
}

func newIPRateLimiter(limit int, window time.Duration) *ipRateLimiter {
	if limit <= 0 {
		limit = 60
	}
	if window <= 0 {
		window = time.Minute
	}
	return &ipRateLimiter{
		limit:   limit,
		window:  window,
		buckets: make(map[string]*rateBucket),
		lastGC:  time.Now(),
	}
}

func (l *ipRateLimiter) Allow(ip string) (bool, int) {
	if l == nil {
		return true, 0
	}
	if ip == "" {
		ip = "unknown"
	}
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	// Periodically evict expired entries so memory stays bounded under IP-spray traffic.
	if now.Sub(l.lastGC) >= l.window || len(l.buckets) >= maxRateLimiterBuckets {
		for k, b := range l.buckets {
			if !now.Before(b.resetAt) {
				delete(l.buckets, k)
			}
		}
		// Hard safety cap if an attacker sprays >4096 distinct IPs within a single window.
		if len(l.buckets) >= maxRateLimiterBuckets {
			l.buckets = make(map[string]*rateBucket)
		}
		l.lastGC = now
	}

	b, ok := l.buckets[ip]
	if !ok || !now.Before(b.resetAt) {
		l.buckets[ip] = &rateBucket{
			count:   1,
			resetAt: now.Add(l.window),
		}
		return true, 0
	}

	if b.count >= l.limit {
		retryAfter := int(time.Until(b.resetAt).Seconds()) + 1
		if retryAfter < 1 {
			retryAfter = 1
		}
		return false, retryAfter
	}

	b.count++
	return true, 0
}

func (s *Server) withRateLimit(lim *ipRateLimiter, skipOptions bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if skipOptions && r.Method == http.MethodOptions {
			next(w, r)
			return
		}
		if ok, retryAfter := lim.Allow(clientIP(r)); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeError(w, http.StatusTooManyRequests, "rate_limited", "请求过于频繁，请稍后再试")
			return
		}
		next(w, r)
	}
}

const defaultCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https: http:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; object-src 'none'"

// securityHeadersMiddleware adds standard browser security headers globally.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", defaultCSP)
		if isSecureRequest(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}
