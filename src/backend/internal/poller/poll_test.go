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

func TestPollRejectsInvalidETA(t *testing.T) {
	now := time.Date(2026, 12, 21, 5, 30, 0, 0, time.UTC)
	tests := []struct {
		name        string
		arrival     time.Duration
		forecastAge time.Duration
		want        int32
	}{
		{name: "exact lead threshold", arrival: 5 * time.Minute, want: 1},
		{name: "beyond lead threshold", arrival: 5*time.Minute + time.Second},
		{name: "arriving now", arrival: 0},
		{name: "already arrived", arrival: -time.Second},
		{name: "expired forecast", arrival: 4 * time.Minute, forecastAge: 15 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &fakeStore{rows: []store.Eligible{
				{PatternID: 1, IntervalID: 1, StopID: "s1", RouteID: "r1", Lead: 5},
			}}
			var sends atomic.Int32
			p := &Poller{
				Store: s,
				Fetch: func(context.Context, string) (orgp.Forecast, error) {
					return orgp.Forecast{
						FetchedAt: now.Add(-tt.forecastAge),
						Arrivals:  []orgp.Arrival{{RouteID: "r1", ArrivalAt: now.Add(tt.arrival)}},
					}, nil
				},
				Send:     func(context.Context, notify.Message) { sends.Add(1) },
				Clock:    func() time.Time { return now },
				CacheTTL: 15 * time.Second,
				PushTTL:  150 * time.Second,
				Location: time.UTC,
			}
			if err := p.Cycle(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := s.claims.Load(); got != tt.want {
				t.Errorf("claims = %d, want %d", got, tt.want)
			}
			if got := sends.Load(); got != tt.want {
				t.Errorf("sends = %d, want %d", got, tt.want)
			}
		})
	}
}
