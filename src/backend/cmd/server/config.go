package main

import (
	"fmt"
	"os"
	"time"
)

type config struct {
	DatabaseURL, HTTPAddr, CAFile, FCMProject, Credentials, TelegramToken string
	PollInterval, CacheTTL, PushTTL                                       time.Duration
}

func env(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func loadConfig() (config, error) {
	c := config{DatabaseURL: os.Getenv("DATABASE_URL"), HTTPAddr: env("HTTP_ADDR", ":8080"), CAFile: env("ORGP_CA_FILE", "certs/orgp-root.pem"), FCMProject: os.Getenv("FCM_PROJECT_ID"), Credentials: os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"), TelegramToken: os.Getenv("TELEGRAM_BOT_TOKEN")}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL is required")
	}
	for _, item := range []struct {
		key, fallback string
		dest          *time.Duration
	}{
		{"POLL_INTERVAL", "30s", &c.PollInterval},
		{"LIVE_CACHE_TTL", "15s", &c.CacheTTL},
		{"PUSH_TTL", "150s", &c.PushTTL},
	} {
		val, err := time.ParseDuration(env(item.key, item.fallback))
		if err != nil || val <= 0 {
			return c, fmt.Errorf("%s must be a positive duration", item.key)
		}
		*item.dest = val
	}
	if c.CacheTTL >= c.PollInterval || c.PushTTL > 180*time.Second {
		return c, fmt.Errorf("cache TTL must be shorter than polling interval and push TTL at most 180s")
	}
	if (c.FCMProject == "") != (c.Credentials == "") {
		return c, fmt.Errorf("FCM_PROJECT_ID and GOOGLE_APPLICATION_CREDENTIALS must be configured together")
	}
	return c, nil
}
