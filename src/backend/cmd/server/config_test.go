package main

import "testing"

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
}
