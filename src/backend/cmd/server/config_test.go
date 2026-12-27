package main

import (
	"testing"
	"time"
)

func TestConfig(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://test")
	t.Setenv("POLL_INTERVAL", "30s")
	t.Setenv("LIVE_CACHE_TTL", "15s")
	t.Setenv("PUSH_TTL", "150s")
	if _, err := loadConfig(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LIVE_CACHE_TTL", "31s")
	if _, err := loadConfig(); err == nil {
		t.Fatal("invalid cache TTL accepted")
	}
	t.Setenv("POLL_INTERVAL", "")
	t.Setenv("LIVE_CACHE_TTL", "15s")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PollInterval != time.Minute {
		t.Fatalf("default polling interval: got %s, want 1m", cfg.PollInterval)
	}
}
