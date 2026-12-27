package orgp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheRejectsExcessFlights(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := NewCache(ctx, time.Second, func(context.Context, string) (Forecast, error) {
		t.Error("unexpected fetch")
		return Forecast{}, nil
	})
	for i := 0; i < 512; i++ {
		c.inflight[fmt.Sprint(i)] = &flight{done: make(chan struct{})}
	}
	if _, err := c.Get(ctx, "overflow"); !errors.Is(err, ErrThrottled) {
		t.Fatalf("expected overload: %v", err)
	}
}

func TestCacheSharesRequests(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	c := NewCache(ctx, time.Second, func(context.Context, string) (Forecast, error) {
		calls.Add(1)
		time.Sleep(20 * time.Millisecond)
		return Forecast{FetchedAt: time.Now(), Arrivals: []Arrival{}}, nil
	})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Get(ctx, "s1"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("calls: %d", calls.Load())
	}
	c.Clear()
	if _, err := c.Get(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatal("cache not cleared")
	}
}
