package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Address           string
	DatabasePath      string
	SessionTTL        time.Duration
	WorkerInterval    time.Duration
	WorkerLease       time.Duration
	WorkerMaxAttempts int
	BootstrapPassword string
}

func Load() (Config, error) {
	c := Config{
		Address:           env("CORPUS_ADDR", ":8080"),
		DatabasePath:      env("CORPUS_DATABASE_PATH", ".data/corpus.db"),
		BootstrapPassword: env("CORPUS_BOOTSTRAP_PASSWORD", "change-me-now"),
		WorkerMaxAttempts: 4,
	}
	var err error
	if c.SessionTTL, err = duration("CORPUS_SESSION_TTL", 8*time.Hour); err != nil {
		return Config{}, err
	}
	if c.WorkerInterval, err = duration("CORPUS_WORKER_INTERVAL", 2*time.Second); err != nil {
		return Config{}, err
	}
	if c.WorkerLease, err = duration("CORPUS_WORKER_LEASE", 30*time.Second); err != nil {
		return Config{}, err
	}
	if raw := os.Getenv("CORPUS_WORKER_MAX_ATTEMPTS"); raw != "" {
		c.WorkerMaxAttempts, err = strconv.Atoi(raw)
		if err != nil || c.WorkerMaxAttempts < 1 {
			return Config{}, fmt.Errorf("CORPUS_WORKER_MAX_ATTEMPTS must be positive")
		}
	}
	if c.SessionTTL <= 0 || c.WorkerLease <= 0 || c.WorkerInterval <= 0 {
		return Config{}, fmt.Errorf("durations must be positive")
	}
	return c, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
func duration(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return value, nil
}
