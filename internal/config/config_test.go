package config_test

import (
	"testing"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/config"
)

func clearConfig(t *testing.T) {
	t.Helper()
	for _, key := range []string{"CORPUS_ADDR", "CORPUS_DATABASE_PATH", "CORPUS_SESSION_TTL", "CORPUS_WORKER_INTERVAL", "CORPUS_WORKER_LEASE", "CORPUS_WORKER_MAX_ATTEMPTS", "CORPUS_BOOTSTRAP_PASSWORD"} {
		t.Setenv(key, "")
	}
}

func TestDefaultConfiguration(t *testing.T) {
	clearConfig(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Address != ":8080" {
		t.Fatalf("unexpected address %q", cfg.Address)
	}
	if cfg.DatabasePath != ".data/corpus.db" {
		t.Fatalf("unexpected database %q", cfg.DatabasePath)
	}
	if cfg.SessionTTL != 8*time.Hour {
		t.Fatalf("unexpected session ttl %s", cfg.SessionTTL)
	}
	if cfg.WorkerInterval != 2*time.Second {
		t.Fatalf("unexpected interval %s", cfg.WorkerInterval)
	}
	if cfg.WorkerLease != 30*time.Second {
		t.Fatalf("unexpected lease %s", cfg.WorkerLease)
	}
	if cfg.WorkerMaxAttempts != 4 {
		t.Fatalf("unexpected attempts %d", cfg.WorkerMaxAttempts)
	}
	if cfg.BootstrapPassword != "change-me-now" {
		t.Fatalf("unexpected bootstrap password")
	}
}

func TestEnvironmentOverrides(t *testing.T) {
	clearConfig(t)
	t.Setenv("CORPUS_ADDR", "127.0.0.1:9090")
	t.Setenv("CORPUS_DATABASE_PATH", "/tmp/custom.db")
	t.Setenv("CORPUS_SESSION_TTL", "90m")
	t.Setenv("CORPUS_WORKER_INTERVAL", "250ms")
	t.Setenv("CORPUS_WORKER_LEASE", "45s")
	t.Setenv("CORPUS_WORKER_MAX_ATTEMPTS", "7")
	t.Setenv("CORPUS_BOOTSTRAP_PASSWORD", "different-bootstrap-password")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Address != "127.0.0.1:9090" || cfg.DatabasePath != "/tmp/custom.db" {
		t.Fatalf("string overrides lost %+v", cfg)
	}
	if cfg.SessionTTL != 90*time.Minute || cfg.WorkerInterval != 250*time.Millisecond || cfg.WorkerLease != 45*time.Second {
		t.Fatalf("duration overrides lost %+v", cfg)
	}
	if cfg.WorkerMaxAttempts != 7 || cfg.BootstrapPassword != "different-bootstrap-password" {
		t.Fatalf("other overrides lost %+v", cfg)
	}
}

func TestInvalidDurations(t *testing.T) {
	for _, item := range []struct{ key, value string }{{"CORPUS_SESSION_TTL", "later"}, {"CORPUS_WORKER_INTERVAL", "often"}, {"CORPUS_WORKER_LEASE", "soon"}, {"CORPUS_SESSION_TTL", "0s"}, {"CORPUS_WORKER_INTERVAL", "-1s"}, {"CORPUS_WORKER_LEASE", "0s"}} {
		t.Run(item.key+item.value, func(t *testing.T) {
			clearConfig(t)
			t.Setenv(item.key, item.value)
			if _, err := config.Load(); err == nil {
				t.Fatalf("invalid %s=%s accepted", item.key, item.value)
			}
		})
	}
}

func TestInvalidAttemptCounts(t *testing.T) {
	for _, value := range []string{"zero", "0", "-1"} {
		t.Run(value, func(t *testing.T) {
			clearConfig(t)
			t.Setenv("CORPUS_WORKER_MAX_ATTEMPTS", value)
			if _, err := config.Load(); err == nil {
				t.Fatalf("invalid attempt count %q accepted", value)
			}
		})
	}
}
