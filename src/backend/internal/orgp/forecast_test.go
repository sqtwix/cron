package orgp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestForecast(t *testing.T) {
	loc := time.FixedZone("Moscow", 3*3600)
	now := time.Date(2026, 12, 21, 5, 30, 0, 0, time.UTC)
	s, err := parseForecast(strings.NewReader(`{"success":true,"result":[{"routeId":"230","arrivingTime":"2026-12-21 08:35:00"},{"routeId":"231","arrivingTime":"2026-12-21 08:29:00"},{"routeId":7}]}`), loc, now)
	if err != nil || len(s.Arrivals) != 1 || s.Arrivals[0].ArrivalAt.Sub(now) != 5*time.Minute {
		t.Fatalf("%+v %v", s, err)
	}
	for _, body := range []string{`{}`, `{"success":false,"result":[]}`, `{"success":true,"result":null}`, `{"success":true,"result":[{}]}`} {
		if _, err := parseForecast(strings.NewReader(body), loc, now); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestRetryAfterAcrossStops(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(503)
	}))
	defer server.Close()
	client := &Client{http: server.Client(), base: server.URL + "/", location: time.UTC}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cache := NewCache(ctx, time.Second, client.Forecast)
	for _, stop := range []string{"one", "two"} {
		if _, err := cache.Get(ctx, stop); !errors.Is(err, ErrThrottled) {
			t.Fatalf("stop %s: %v", stop, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("requests during cooldown: %d", calls.Load())
	}
}
