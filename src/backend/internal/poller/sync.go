package poller

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/sqtwix/cron/src/backend/internal/orgp"
	"github.com/sqtwix/cron/src/backend/internal/store"
)

func Sync(ctx context.Context, s *store.Store, c *orgp.Client, cache *orgp.Cache) {
	for ctx.Err() == nil {
		last, err := s.LastImport(ctx)
		delay := time.Hour
		if err == nil {
			delay = time.Until(last.Add(7 * 24 * time.Hour))
			if delay <= 0 {
				err = refresh(ctx, s, c)
				if err == nil {
					cache.Clear()
					slog.Info("GTFS directory refreshed")
					delay = 7 * 24 * time.Hour
				} else {
					delay = time.Hour
				}
			}
		}
		if err != nil && ctx.Err() == nil {
			slog.Error("GTFS refresh failed", "error", err)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
func refresh(ctx context.Context, s *store.Store, c *orgp.Client) error {
	file, err := c.Download(ctx)
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	f, err := orgp.OpenFeed(file)
	if err != nil {
		return err
	}
	return s.Import(ctx, f)
}
