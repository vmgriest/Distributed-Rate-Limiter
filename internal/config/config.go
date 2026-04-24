package config

import (
	"os"
	"strconv"
)

// Config holds all runtime configuration sourced from environment variables.
type Config struct {
	Port          string
	RedisAddr     string
	RedisPassword string
	MaxTokens     int64
	RefillRate    float64 // tokens per second
	BackendURL    string  // optional upstream to proxy to
}

// Load reads configuration from the environment with sensible defaults.
func Load() *Config {
	return &Config{
		Port:          env("PORT", "8080"),
		RedisAddr:     env("REDIS_ADDR", "localhost:6379"),
		RedisPassword: env("REDIS_PASSWORD", ""),
		MaxTokens:     envInt64("MAX_TOKENS", 100),
		RefillRate:    envFloat64("REFILL_RATE", 10.0),
		BackendURL:    env("BACKEND_URL", ""),
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt64(key string, def int64) int64 {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return def
}

func envFloat64(key string, def float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}
