package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"
)

// NoStore marks every response as not cacheable: it is one person's data, and no proxy or browser should keep it.
func NoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// MaxBody refuses a request body larger than limit bytes: reading past it fails, and the handler answers 413.
func MaxBody(limit int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler { return http.MaxBytesHandler(next, limit) }
}

// RateLimit limits how often one caller may make requests: perMinute per key, answered with 429 and Retry-After
// beyond that. key names the caller, and returns false for a request this limit does not apply to. perMinute <= 0
// turns it off. Each call has its own counters, which live in this process (right for a single instance).
//
// Rejections are logged under name, once per caller per minute, so a flood of requests is not a flood of log lines.
func RateLimit(name string, perMinute int, key func(*http.Request) (string, bool)) func(http.Handler) http.Handler {
	if perMinute <= 0 {
		return func(next http.Handler) http.Handler { return next }
	}
	type ctxKey struct{}
	keyOf := func(r *http.Request) string {
		k, _ := r.Context().Value(ctxKey{}).(string)
		return k
	}
	log := &rejectionLog{}
	limit := httprate.LimitBy(perMinute, time.Minute,
		func(r *http.Request) (string, error) { return keyOf(r), nil },
		httprate.WithLimitHandler(func(w http.ResponseWriter, r *http.Request) {
			if log.first(keyOf(r), time.Now()) {
				slog.Warn("rate limited", "limit", name, "per_minute", perMinute, "key", keyOf(r),
					"method", r.Method, "request_id", chimw.GetReqID(r.Context()))
			}
			w.Header().Set("Retry-After", "60")
			writeError(w, Coded(http.StatusTooManyRequests, "rate_limited", "too many requests, try again in a minute"))
		}))
	return func(next http.Handler) http.Handler {
		limited := limit(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if k, ok := key(r); ok {
				limited.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, k)))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// maxLoggedKeys bounds both the memory and the log lines one limit can cost in a minute.
const maxLoggedKeys = 1000

type rejectionLog struct {
	mu    sync.Mutex
	since time.Time
	seen  map[string]struct{}
}

// first reports whether this is the first rejection of key in the current minute.
func (l *rejectionLog) first(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil || now.Sub(l.since) >= time.Minute {
		l.since, l.seen = now, map[string]struct{}{}
	}
	if _, ok := l.seen[key]; ok || len(l.seen) >= maxLoggedKeys {
		return false
	}
	l.seen[key] = struct{}{}
	return true
}
