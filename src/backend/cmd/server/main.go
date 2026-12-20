package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sqtwix/cron/src/backend/internal/api"
	"github.com/sqtwix/cron/src/backend/internal/notify"
	"github.com/sqtwix/cron/src/backend/internal/orgp"
	"github.com/sqtwix/cron/src/backend/internal/poller"
	"github.com/sqtwix/cron/src/backend/internal/store"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		slog.Error("backend stopped", "error", err)
		os.Exit(1)
	}
}
func run(ctx context.Context) error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(startup, c.DatabaseURL)
	if err != nil {
		return fmt.Errorf("invalid database configuration")
	}
	defer pool.Close()
	if err := pool.Ping(startup); err != nil {
		return fmt.Errorf("database connection failed")
	}
	s := &store.Store{Pool: pool, FCMEnabled: c.FCMProject != "", TelegramEnabled: c.TelegramToken != ""}
	if err := s.Migrate(startup); err != nil {
		return err
	}
	cancel()
	if len(os.Args) > 1 {
		if len(os.Args) == 2 && os.Args[1] == "provision" {
			return provision(ctx, s)
		}
		return fmt.Errorf("unknown command")
	}
	loc, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		return err
	}
	client, err := orgp.New(c.CAFile, loc)
	if err != nil {
		return err
	}
	workerCtx, stop := context.WithCancel(ctx)
	defer stop()
	cache := orgp.NewCache(workerCtx, c.CacheTTL, client.Forecast)
	dispatch := &notify.Dispatcher{}
	if c.FCMProject != "" {
		dispatch.FCM, err = notify.NewFCM(workerCtx, c.FCMProject, c.Credentials)
		if err != nil {
			return fmt.Errorf("FCM configuration failed: %w", err)
		}
	}
	if c.TelegramToken != "" {
		dispatch.Telegram = notify.NewTelegram(c.TelegramToken)
	}
	if dispatch.FCM == nil && dispatch.Telegram == nil {
		slog.Warn("no notification providers configured; no reminders will be claimed")
	}
	p := &poller.Poller{Store: s, Fetch: cache.Get, Send: dispatch.Send, Clock: time.Now, Interval: c.PollInterval, CacheTTL: c.CacheTTL, PushTTL: c.PushTTL, Location: loc}
	server := &http.Server{Addr: c.HTTPAddr, Handler: api.New(s, cache.Get), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); poller.Sync(workerCtx, s, client, cache) }()
	go func() { defer wg.Done(); p.Run(workerCtx) }()
	errs := make(chan error, 1)
	go func() { errs <- server.ListenAndServe() }()
	slog.Info("server starting", "address", c.HTTPAddr)
	select {
	case <-ctx.Done():
	case err = <-errs:
	}
	stop()
	shutdown, cancelShutdown := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelShutdown()
	if shutdownErr := server.Shutdown(shutdown); shutdownErr != nil {
		server.Close()
		if err == nil {
			err = shutdownErr
		}
	}
	wg.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// provision is an operator-only command. The generated bearer token is printed once.
func provision(ctx context.Context, s *store.Store) error {
	var fcm *string
	var chat *int64
	if value := os.Getenv("PROVISION_FCM_TOKEN"); value != "" {
		fcm = &value
	}
	if value := os.Getenv("PROVISION_TELEGRAM_CHAT_ID"); value != "" {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id == 0 {
			return fmt.Errorf("invalid PROVISION_TELEGRAM_CHAT_ID")
		}
		chat = &id
	}
	if fcm == nil && chat == nil {
		return fmt.Errorf("set PROVISION_FCM_TOKEN or PROVISION_TELEGRAM_CHAT_ID")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(token))
	var id int64
	err := s.Pool.QueryRow(ctx, "INSERT INTO users(token_hash,fcm_token,telegram_chat_id) VALUES($1,$2,$3) RETURNING id", hash[:], fcm, chat).Scan(&id)
	if err != nil {
		return fmt.Errorf("user provisioning failed (check destination uniqueness and database availability)")
	}
	fmt.Printf("User %d\nBearer token: %s\n", id, token)
	return nil
}
