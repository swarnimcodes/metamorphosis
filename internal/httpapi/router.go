package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/smarniw/metamorphosis/internal/auth"
	"github.com/smarniw/metamorphosis/internal/config"
	"github.com/smarniw/metamorphosis/internal/httpx"
)

// requestTimeout bounds how long a request may run: past it the request context is cancelled, so a stuck
// database call cannot hold a connection forever.
const requestTimeout = 30 * time.Second

const (
	usernameCheck = "/auth/username-available"
	refreshPath   = "/auth/refresh"
)

// Before sign-in there is no user to count by, so these count by client address. The limits are loose because
// mobile carriers put many people behind one address.
func byAddress(match func(path string) bool) func(*http.Request) (string, bool) {
	return func(r *http.Request) (string, bool) {
		if !match(r.URL.Path) {
			return "", false
		}
		return httpx.ClientNetwork(r), true
	}
}

func publicLimits(cfg *config.Config) []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{
		httpx.RateLimit("auth", cfg.AuthRateLimit, byAddress(func(p string) bool {
			return strings.HasPrefix(p, "/auth/") && p != usernameCheck && p != refreshPath
		})),
		// Its own budget: everyone with the app open refreshes hourly, and that must not use up sign-ins.
		httpx.RateLimit("refresh", cfg.RefreshRateLimit, byAddress(func(p string) bool { return p == refreshPath })),
		httpx.RateLimit("username_check", cfg.UsernameCheckRateLimit, byAddress(func(p string) bool { return p == usernameCheck })),
	}
}

// userLimit counts a signed-in person's requests by user, wherever they come from. A request without a valid token
// is left for authenticate to refuse.
func userLimit(cfg *config.Config) func(http.Handler) http.Handler {
	return httpx.RateLimit("user", cfg.UserRateLimit, func(r *http.Request) (string, bool) {
		if publicRoutes[r.Method+" "+r.URL.Path] {
			return "", false
		}
		id, ok := auth.Subject(r, cfg)
		return id.String(), ok
	})
}

// healthTTL is how long one database check answers for /health, so calling it in a loop costs nothing.
const healthTTL = 5 * time.Second

func health(d Deps) httpx.HandlerFunc {
	version := Version()
	var (
		mu      sync.Mutex
		okUntil time.Time
	)
	check := func(ctx context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		if time.Now().Before(okUntil) {
			return nil
		}
		var one int
		if err := d.DB.QueryRow(ctx, "select 1").Scan(&one); err != nil {
			return httpx.FromDB(err)
		}
		okUntil = time.Now().Add(healthTTL)
		return nil
	}
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := check(r.Context()); err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": version})
		return nil
	}
}

// maxBodyBytes is the largest request body accepted. The biggest real one is a few hundred bytes.
const maxBodyBytes = 1 << 20

// NewHandler is the whole HTTP API: middleware, the health check and every operation of the spec, behind CORS.
func NewHandler(d Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(chimw.RequestID, httpx.RequestIDHeader, httpx.AccessLog, httpx.Recoverer, chimw.Timeout(requestTimeout),
		httpx.NoStore, httpx.MaxBody(maxBodyBytes))
	r.Use(publicLimits(d.Cfg)...)
	r.NotFound(httpx.NotFoundHandler)
	r.MethodFunc(http.MethodGet, "/health", httpx.Handle(health(d)))
	Register(r, d)
	return cors(d.Cfg, r)
}

// cors lets browsers may only call cross-origin from the configured origins. With none
// configured, dev mode stays permissive and production stays closed.
func cors(cfg *config.Config, next http.Handler) http.Handler {
	origins := cfg.CORSOrigins
	if len(origins) == 0 && !cfg.DevLogin {
		return next
	}
	permissive := len(origins) == 0
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowed := origin != "" && (permissive || slices.Contains(origins, origin))
		hdr := w.Header()
		switch {
		case permissive:
			if allowed {
				hdr.Set("Access-Control-Allow-Origin", "*")
			}
		default:
			// Like tower-http: the response varies by Origin whether or not this origin is allowed.
			hdr.Add("Vary", "Origin")
			if allowed {
				hdr.Set("Access-Control-Allow-Origin", origin)
			}
		}
		if r.Method == http.MethodOptions {
			if permissive {
				if allowed {
					hdr.Set("Access-Control-Allow-Methods", "*")
					hdr.Set("Access-Control-Allow-Headers", "*")
				}
			} else {
				hdr.Set("Access-Control-Allow-Methods", strings.Join([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, ","))
				hdr.Set("Access-Control-Allow-Headers", "authorization,content-type,accept")
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}
