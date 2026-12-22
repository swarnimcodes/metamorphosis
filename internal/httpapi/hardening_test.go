package httpapi_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/smarniw/metamorphosis/internal/auth"
	"github.com/smarniw/metamorphosis/internal/httpapi"
	"github.com/smarniw/metamorphosis/internal/testutil"
)

func hardenedHandler(t *testing.T, authLimit int) http.Handler {
	t.Helper()
	cfg := testConfig()
	cfg.AuthRateLimit, cfg.RefreshRateLimit, cfg.UsernameCheckRateLimit = authLimit, authLimit, authLimit*4
	return httpapi.NewHandler(httpapi.Deps{DB: testutil.NewDB(t), Cfg: cfg, Google: verifier()})
}

func fromClient(h http.Handler, method, path, ip, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:40000" // the local proxy: the client's address is in the header
	req.Header.Set("CF-Connecting-IP", ip)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSignInRoutesAreRateLimitedPerClientAddress(t *testing.T) {
	h := hardenedHandler(t, 3)
	refresh := func(ip string) *httptest.ResponseRecorder {
		return fromClient(h, http.MethodPost, "/auth/refresh", ip, `{"refresh_token":"nope"}`)
	}
	for i := 1; i <= 3; i++ {
		if rec := refresh("203.0.113.1"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("request %d: got %d, want 401 (a wrong token, not yet limited)", i, rec.Code)
		}
	}
	rec := refresh("203.0.113.1")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" ||
		!strings.Contains(rec.Body.String(), `"error"`) {
		t.Errorf("4th request: got %d %q (Retry-After %q), want a JSON 429 with Retry-After", rec.Code, rec.Body.String(), rec.Header().Get("Retry-After"))
	}
	if rec := refresh("203.0.113.2"); rec.Code != http.StatusUnauthorized {
		t.Errorf("another client was limited too: got %d", rec.Code)
	}
	// Only /auth/* is limited.
	for i := 0; i < 10; i++ {
		if rec := fromClient(h, http.MethodGet, "/health", "203.0.113.1", ""); rec.Code != http.StatusOK {
			t.Fatalf("/health request %d: got %d", i, rec.Code)
		}
	}
}

func TestCheckingUsernamesHasItsOwnLooserBudget(t *testing.T) {
	h := hardenedHandler(t, 3) // 3 a minute for sign-in, 12 for the username check
	check := func() int {
		return fromClient(h, http.MethodGet, "/auth/username-available?username=abc", "203.0.113.5", "").Code
	}
	for i := 1; i <= 12; i++ {
		if code := check(); code != http.StatusOK {
			t.Fatalf("check %d: got %d, want 200", i, code)
		}
	}
	if code := check(); code != http.StatusTooManyRequests {
		t.Errorf("13th check: got %d, want 429", code)
	}
	// Using up the username budget does not touch the sign-in budget.
	if rec := fromClient(h, http.MethodPost, "/auth/refresh", "203.0.113.5", `{"refresh_token":"nope"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("sign-in after the username budget ran out: got %d, want 401", rec.Code)
	}
}

func TestTheRateLimitCanBeTurnedOff(t *testing.T) {
	h := hardenedHandler(t, 0)
	for i := 0; i < 50; i++ {
		if rec := fromClient(h, http.MethodPost, "/auth/refresh", "203.0.113.1", `{"refresh_token":"nope"}`); rec.Code != http.StatusUnauthorized {
			t.Fatalf("request %d: got %d, want 401", i, rec.Code)
		}
	}
}

func TestAHugeRequestBodyIsRefusedAndResponsesAreNotCacheable(t *testing.T) {
	h := hardenedHandler(t, 0)
	rec := fromClient(h, http.MethodPost, "/auth/refresh", "203.0.113.1", `{"refresh_token":"`+strings.Repeat("a", 2<<20)+`"}`)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a 2 MiB body: got %d, want 413", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control is %q, want no-store", got)
	}
	if rec := fromClient(h, http.MethodGet, "/health", "203.0.113.1", ""); rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("even /health must say no-store")
	}
}

func TestSignInAndRefreshHaveSeparateBudgets(t *testing.T) {
	h := hardenedHandler(t, 1)
	const ip = "203.0.113.9"
	fromClient(h, http.MethodPost, "/auth/refresh", ip, `{"refresh_token":"nope"}`)
	if rec := fromClient(h, http.MethodPost, "/auth/refresh", ip, `{"refresh_token":"nope"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("2nd refresh: got %d, want 429", rec.Code)
	}
	if rec := fromClient(h, http.MethodPost, "/auth/google", ip, `{}`); rec.Code == http.StatusTooManyRequests {
		t.Error("refreshing used up the sign-in budget")
	}
}

func TestSignedInRequestsAreLimitedPerUser(t *testing.T) {
	cfg := testConfig()
	cfg.UserRateLimit = 3
	pool := testutil.NewDB(t)
	h := httpapi.NewHandler(httpapi.Deps{DB: pool, Cfg: cfg, Google: verifier()})
	as := func(id uuid.UUID, path, ip string) *httptest.ResponseRecorder {
		t.Helper()
		token, err := auth.IssueAccessToken(cfg, id)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "127.0.0.1:40000"
		req.Header.Set("CF-Connecting-IP", ip)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	var logs bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	// These accounts do not exist, so a request that gets as far as the database is a 401.
	alice, bob := uuid.New(), uuid.New()
	for i, path := range []string{"/me", "/workouts", "/friends"} {
		if rec := as(alice, path, "203.0.113.1"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("request %d: got %d, want 401", i+1, rec.Code)
		}
	}
	if rec := as(bob, "/me", "203.0.113.1"); rec.Code != http.StatusUnauthorized {
		t.Errorf("another user on the same address was limited: got %d", rec.Code)
	}
	// With the database gone, only a request refused before reaching it can still be a 429.
	pool.Close()
	for i := 0; i < 5; i++ {
		rec := as(alice, "/me", "203.0.113.2")
		if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), `"code":"rate_limited"`) {
			t.Fatalf("over the limit, from a new address: got %d %q, want a 429", rec.Code, rec.Body.String())
		}
	}
	out := logs.String()
	if strings.Count(out, `msg="rate limited"`) != 1 || !strings.Contains(out, "limit=user") || !strings.Contains(out, "key="+alice.String()) {
		t.Errorf("want one log line naming the limit and the user, got:\n%s", out)
	}
}

func TestHealthSaysWhichVersionIsRunning(t *testing.T) {
	rec := fromClient(hardenedHandler(t, 0), http.MethodGet, "/health", "203.0.113.1", "")
	if want := `"version":"` + httpapi.Version() + `"`; rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
		t.Errorf("/health: got %d %q, want 200 containing %s", rec.Code, rec.Body.String(), want)
	}
}

func TestOneIPv6NetworkSharesABudgetAcrossItsAddresses(t *testing.T) {
	h := hardenedHandler(t, 2)
	refresh := func(ip string) int {
		return fromClient(h, http.MethodPost, "/auth/refresh", ip, `{"refresh_token":"nope"}`).Code
	}
	refresh("2001:db8:7:7::1")
	refresh("2001:db8:7:7:aaaa::2")
	if code := refresh("2001:db8:7:7:bbbb::3"); code != http.StatusTooManyRequests {
		t.Errorf("3rd address of one /64: got %d, want 429", code)
	}
	if code := refresh("2001:db8:7:8::1"); code != http.StatusUnauthorized {
		t.Errorf("a different /64 was limited too: got %d", code)
	}
}
