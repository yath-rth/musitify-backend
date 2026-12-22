// Package config reads app settings from the environment.
package config

import "os"

type Config struct {
	Addr        string // HTTP listen address
	DatabaseURL string // Postgres connection string
}

func Load() Config {
	return Config{
		Addr:        getenv("ADDR", "0.0.0.0:8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
