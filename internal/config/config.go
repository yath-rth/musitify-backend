// Package config reads app settings from the environment.
package config

import (
	"errors"
	"os"
	"strconv"
)

type Config struct {
	Addr        string // HTTP listen address
	DatabaseURL string // Postgres connection string (required)
	AllowSignup bool   // ALLOW_SIGNUP: whether POST /auth/signup is open (default true)
	TrustProxy  bool   // TRUST_PROXY: take client IP from X-Forwarded-For (default false)
}

func Load() (Config, error) {
	cfg := Config{
		Addr:        getenv("ADDR", "0.0.0.0:8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
	}
	var err error
	if cfg.AllowSignup, err = getbool("ALLOW_SIGNUP", true); err != nil {
		return cfg, err
	}
	if cfg.TrustProxy, err = getbool("TRUST_PROXY", false); err != nil {
		return cfg, err
	}
	if cfg.DatabaseURL == "" {
		return cfg, errors.New("DATABASE_URL is required")
	}
	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getbool(key string, fallback bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, errors.New(key + ": expected true or false")
	}
	return b, nil
}
