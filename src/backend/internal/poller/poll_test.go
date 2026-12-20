package poller

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sqtwix/cron/src/backend/internal/notify"
	"github.com/sqtwix/cron/src/backend/internal/orgp"
	"github.com/sqtwix/cron/src/backend/internal/store"
)

type fakeStore struct {
	rows   []store.Eligible
	claims atomic.Int32
}

func (f *fakeStore) Eligible(context.Context, time.Time) ([]store.Eligible, error) {
	return f.rows, nil
}
func (f *fakeStore) ClaimNotification(_ context.Context, e store.Eligible, _, _, _ time.Time, _ func() time.Time, _ time.Duration) (store.Claim, bool, error) {
	f.claims.Add(1)
	return store.Claim{Name: "Job", RouteName: e.RouteID, WindowEnd: time.Date(2026, 12, 21, 6, 30, 0, 0, time.UTC)}, true, nil
}
func TestPollGroupsStopsAndSelectsEarliest(t *testing.T) {
	now := time.Date(2026, 12, 21, 5, 30, 0, 0, time.UTC)
	s := &fakeStore{}
	for id := int64(1); id <= 100; id++ {
		stop := "a"
		if id > 50 {
			stop = "b"
		}
		s.rows = append(s.rows, store.Eligible{PatternID: id, IntervalID: id, StopID: stop, RouteID: "1", Lead: 5}, store.Eligible{PatternID: id, IntervalID: id, StopID: stop, RouteID: "2", Lead: 5})
	}
	var fetches, sends atomic.Int32
	p := &Poller{Store: s, Fetch: func(context.Context, string) (orgp.Forecast, error) {
		fetches.Add(1)
		return orgp.Forecast{FetchedAt: now, Arrivals: []orgp.Arrival{{RouteID: "1", ArrivalAt: now.Add(5 * time.Minute)}, {RouteID: "2", ArrivalAt: now.Add(4 * time.Minute)}}}, nil
	}, Send: func(_ context.Context, m notify.Message) {
		sends.Add(1)
		if m.Route != "2" || m.Expires.Sub(now) != 150*time.Second {
			t.Errorf("message: %+v", m)
		}
	}, Clock: func() time.Time { return now }, CacheTTL: 15 * time.Second, PushTTL: 150 * time.Second, Location: time.UTC}
	if err := p.Cycle(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fetches.Load() != 2 || sends.Load() != 100 || s.claims.Load() != 100 {
		t.Fatalf("fetches %d sends %d claims %d", fetches.Load(), sends.Load(), s.claims.Load())
	}
	s.rows = nil
	if err := p.Cycle(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fetches.Load() != 2 {
		t.Fatal("idle cycle fetched forecasts")
	}
}
