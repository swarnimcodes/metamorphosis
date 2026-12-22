// Package config reads the same environment variables the Rust API did, so /etc/metamorph/env works unchanged.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	DatabaseURL string
	JWTSecret   string
	// AccessTokenTTLSecs is how long an access token lives.
	AccessTokenTTLSecs int64
	// DevLogin mounts POST /auth/dev-login. Must stay off in production.
	DevLogin bool
	BindAddr string
	// GoogleClientIDs are the OAuth client ids whose ID tokens we accept. Empty disables Google sign-in.
	GoogleClientIDs []string
	// CORSOrigins are the origins allowed to call the API from a browser.
	CORSOrigins   []string
	RunMigrations bool
	// Requests per minute before a 429; 0 turns that limit off. The first three count by client address, the last by
	// signed-in user. AuthRateLimit covers the sign-in and signup routes.
	AuthRateLimit          int
	RefreshRateLimit       int
	UsernameCheckRateLimit int
	UserRateLimit          int
	// LogLevel is debug, info, warn or error; at debug the server also logs one line per request (route and status,
	// never the URL, a body or a token).
	LogLevel slog.Level
	// LogJSON switches the log format from text to JSON.
	LogJSON bool
}

func list(name string) []string {
	var out []string
	for _, part := range strings.Split(os.Getenv(name), ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func flag(name string) bool {
	v := os.Getenv(name)
	return v == "true" || v == "1"
}

// MinJWTSecretLen is the shortest JWT_SECRET the server will start with.
const MinJWTSecretLen = 32

func FromEnv() (*Config, error) {
	c := &Config{
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		JWTSecret:          os.Getenv("JWT_SECRET"),
		AccessTokenTTLSecs: 3600,
		DevLogin:           flag("DEV_LOGIN"),
		BindAddr:           "127.0.0.1:3000",
		GoogleClientIDs:    list("GOOGLE_CLIENT_IDS"),
		CORSOrigins:        list("CORS_ORIGINS"),
		RunMigrations:      flag("RUN_MIGRATIONS"),
	}
	if c.JWTSecret == "" {
		return nil, errors.New("JWT_SECRET must be set")
	}
	// A short secret makes every token guessable offline. `openssl rand -hex 32` gives 64 characters.
	if len(c.JWTSecret) < MinJWTSecretLen {
		return nil, fmt.Errorf("JWT_SECRET must be at least %d characters (try: openssl rand -hex 32)", MinJWTSecretLen)
	}
	if c.DatabaseURL == "" {
		return nil, errors.New("DATABASE_URL must be set")
	}
	if v := os.Getenv("ACCESS_TOKEN_TTL_SECS"); v != "" {
		ttl, err := strconv.ParseInt(v, 10, 64)
		if err != nil || ttl <= 0 {
			return nil, fmt.Errorf("ACCESS_TOKEN_TTL_SECS must be a positive integer, got %q", v)
		}
		c.AccessTokenTTLSecs = ttl
	}
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		if err := c.LogLevel.UnmarshalText([]byte(v)); err != nil {
			return nil, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error, got %q", v)
		}
	}
	for _, l := range []struct {
		name     string
		dst      *int
		fallback int
	}{
		{"AUTH_RATE_LIMIT_PER_MINUTE", &c.AuthRateLimit, 300},
		{"REFRESH_RATE_LIMIT_PER_MINUTE", &c.RefreshRateLimit, 300},
		{"USERNAME_CHECK_RATE_LIMIT_PER_MINUTE", &c.UsernameCheckRateLimit, 600},
		{"USER_RATE_LIMIT_PER_MINUTE", &c.UserRateLimit, 300},
	} {
		*l.dst = l.fallback
		if v := os.Getenv(l.name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("%s must be 0 or a positive integer, got %q", l.name, v)
			}
			*l.dst = n
		}
	}
	c.LogJSON = os.Getenv("LOG_FORMAT") == "json"
	if v := os.Getenv("BIND_ADDR"); v != "" {
		c.BindAddr = v
	}
	return c, nil
}
