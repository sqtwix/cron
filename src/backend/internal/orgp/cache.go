package orgp

import (
	"context"
	"errors"
	"sync"
	"time"
)

type Fetch func(context.Context, string) (Forecast, error)
type flight struct {
	done   chan struct{}
	result Forecast
	err    error
}
type Cache struct {
	mu         sync.Mutex
	values     map[string]Forecast
	inflight   map[string]*flight
	generation uint64
	ttl        time.Duration
	fetch      Fetch
	limits     chan struct{}
	root       context.Context
	cooldown   time.Time
}

func NewCache(ctx context.Context, ttl time.Duration, fetch Fetch) *Cache {
	return &Cache{values: map[string]Forecast{}, inflight: map[string]*flight{}, ttl: ttl, fetch: fetch, limits: make(chan struct{}, 4), root: ctx}
}
func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.values)
	c.generation++
	c.inflight = map[string]*flight{}
}
func (c *Cache) Get(ctx context.Context, stop string) (Forecast, error) {
	c.mu.Lock()
	now := time.Now()
	if f, ok := c.values[stop]; ok && f.FetchedAt.Add(c.ttl).After(now) {
		c.mu.Unlock()
		return f, nil
	}
	if now.Before(c.cooldown) {
		c.mu.Unlock()
		return Forecast{}, ErrThrottled
	}
	f := c.inflight[stop]
	if f == nil {
		if len(c.inflight) >= 512 {
			c.mu.Unlock()
			return Forecast{}, ErrThrottled
		}
		f = &flight{done: make(chan struct{})}
		c.inflight[stop] = f
		go c.run(stop, f, c.generation)
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return Forecast{}, ctx.Err()
	case <-f.done:
		return f.result, f.err
	}
}
func (c *Cache) run(stop string, f *flight, generation uint64) {
	ctx, cancel := context.WithTimeout(c.root, 5*time.Second)
	defer cancel()
	select {
	case c.limits <- struct{}{}:
		c.mu.Lock()
		throttled := time.Now().Before(c.cooldown)
		c.mu.Unlock()
		if throttled {
			f.err = ErrThrottled
		} else {
			f.result, f.err = c.fetch(ctx, stop)
		}
		<-c.limits
	case <-ctx.Done():
		f.err = ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if errors.Is(f.err, ErrThrottled) {
		delay := time.Second
		var retry *retryError
		if errors.As(f.err, &retry) {
			delay = max(delay, retry.delay)
		}
		c.cooldown = maxTime(c.cooldown, time.Now().Add(delay))
	}
	if c.generation == generation {
		delete(c.inflight, stop)
		if f.err == nil {
			if len(c.values) >= 512 {
				var oldest string
				for key, v := range c.values {
					if oldest == "" || v.FetchedAt.Before(c.values[oldest].FetchedAt) {
						oldest = key
					}
				}
				delete(c.values, oldest)
			}
			c.values[stop] = f.result
		}
	}
	close(f.done)
}
func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
