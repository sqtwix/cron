package poller

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/sqtwix/cron/src/backend/internal/notify"
	"github.com/sqtwix/cron/src/backend/internal/orgp"
	"github.com/sqtwix/cron/src/backend/internal/store"
)

type PatternStore interface {
	Eligible(context.Context, time.Time) ([]store.Eligible, error)
	ClaimNotification(context.Context, store.Eligible, time.Time, time.Time, time.Time, func() time.Time, time.Duration) (store.Claim, bool, error)
}
type Poller struct {
	Store                       PatternStore
	Fetch                       orgp.Fetch
	Send                        func(context.Context, notify.Message)
	Clock                       func() time.Time
	Interval, CacheTTL, PushTTL time.Duration
	Location                    *time.Location
}

func (p *Poller) Run(ctx context.Context) {
	ticker := time.NewTicker(p.Interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := p.Cycle(ctx); err != nil && ctx.Err() == nil {
			slog.Error("poll cycle failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (p *Poller) Cycle(ctx context.Context) error {
	cycle := p.Clock()
	rows, err := p.Store.Eligible(ctx, cycle)
	if err != nil {
		return err
	}
	groups := map[string][]store.Eligible{}
	for _, row := range rows {
		groups[row.StopID] = append(groups[row.StopID], row)
	}
	if len(groups) == 0 {
		return nil
	}
	slog.Info("poll cycle", "eligible_routes", len(rows), "distinct_stops", len(groups))
	jobs := make(chan []store.Eligible)
	var wg sync.WaitGroup
	for i := 0; i < min(4, len(groups)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for rows := range jobs {
				p.process(ctx, cycle, rows)
			}
		}()
	}
	for _, rows := range groups {
		select {
		case jobs <- rows:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return ctx.Err()
		}
	}
	close(jobs)
	wg.Wait()
	return ctx.Err()
}
func (p *Poller) process(ctx context.Context, cycle time.Time, rows []store.Eligible) {
	f, err := p.Fetch(ctx, rows[0].StopID)
	if err != nil {
		slog.Warn("forecast failed", "error", err)
		return
	}
	now := p.Clock()
	if !f.FetchedAt.Add(p.CacheTTL).After(now) {
		return
	}
	earliest := map[string]time.Time{}
	for _, a := range f.Arrivals {
		if !a.ArrivalAt.After(now) {
			continue
		}
		t := earliest[a.RouteID]
		if t.IsZero() || a.ArrivalAt.Before(t) {
			earliest[a.RouteID] = a.ArrivalAt
		}
	}
	type match struct {
		row     store.Eligible
		arrival time.Time
	}
	matches := map[int64]match{}
	for _, row := range rows {
		t := earliest[row.RouteID]
		if t.IsZero() || t.Sub(now) > time.Duration(row.Lead)*time.Minute {
			continue
		}
		old, ok := matches[row.IntervalID]
		if !ok || t.Before(old.arrival) || (t.Equal(old.arrival) && row.RouteID < old.row.RouteID) {
			matches[row.IntervalID] = match{row, t}
		}
	}
	for _, m := range matches {
		c, ok, err := p.Store.ClaimNotification(ctx, m.row, cycle, m.arrival, f.FetchedAt, p.Clock, p.CacheTTL)
		if err != nil {
			slog.Error("notification claim failed", "error", err)
			continue
		}
		if !ok {
			continue
		}
		exp := p.Clock().Add(p.PushTTL)
		if m.arrival.Before(exp) {
			exp = m.arrival
		}
		if c.WindowEnd.Before(exp) {
			exp = c.WindowEnd
		}
		p.Send(ctx, notify.Message{Pattern: c.Name, Stop: c.StopName, Route: c.RouteName, Arrival: m.arrival.In(p.Location), Expires: exp, FCMToken: c.FCMToken, TelegramChatID: c.TelegramChatID})
	}
}
