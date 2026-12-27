package orgp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

var ErrThrottled = errors.New("ORGP throttled")

type Arrival struct {
	RouteID   string    `json:"route_id"`
	ArrivalAt time.Time `json:"arrival_at"`
}
type Forecast struct {
	FetchedAt time.Time `json:"fetched_at"`
	Arrivals  []Arrival `json:"arrivals"`
}

func parseForecast(r io.Reader, loc *time.Location, now time.Time) (Forecast, error) {
	f := Forecast{FetchedAt: now.UTC(), Arrivals: []Arrival{}}
	data, err := io.ReadAll(io.LimitReader(r, 1<<20+1))
	if err != nil {
		return f, err
	}
	if len(data) > 1<<20 {
		return f, fmt.Errorf("forecast body too large")
	}
	var body struct {
		Success bool              `json:"success"`
		Result  []json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return f, err
	}
	if !body.Success || body.Result == nil {
		return f, fmt.Errorf("invalid forecast envelope")
	}
	valid := 0
	for _, entry := range body.Result {
		var v struct {
			Route string `json:"routeId"`
			Time  string `json:"arrivingTime"`
		}
		if err := json.Unmarshal(entry, &v); err != nil {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02 15:04:05", v.Time, loc)
		if err != nil || strings.TrimSpace(v.Route) == "" {
			continue
		}
		valid++
		if t.After(now) {
			f.Arrivals = append(f.Arrivals, Arrival{v.Route, t.UTC()})
		}
	}
	if len(body.Result) > 0 && valid == 0 {
		return f, fmt.Errorf("no valid forecast entries")
	}
	sort.Slice(f.Arrivals, func(i, j int) bool {
		a, b := f.Arrivals[i], f.Arrivals[j]
		if a.ArrivalAt.Equal(b.ArrivalAt) {
			return a.RouteID < b.RouteID
		}
		return a.ArrivalAt.Before(b.ArrivalAt)
	})
	return f, nil
}

type retryError struct {
	delay time.Duration
	err   error
}

func (e *retryError) Error() string { return e.err.Error() }
func (e *retryError) Unwrap() error { return e.err }
func retryDelay(value string) time.Duration {
	if n, err := strconv.ParseUint(value, 10, 64); err == nil {
		const maxSeconds = uint64((1<<63-1)/int64(time.Second) - 1)
		return time.Duration(min(n, maxSeconds)) * time.Second
	}
	if t, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(t))
	}
	return 500 * time.Millisecond
}
func (c *Client) Forecast(ctx context.Context, stop string) (Forecast, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for attempt := 0; ; attempt++ {
		f, err := c.forecastOnce(ctx, stop)
		if err == nil {
			return f, nil
		}
		var retry *retryError
		if attempt == 1 || !errors.As(err, &retry) {
			return f, err
		}
		delay := retry.delay + time.Duration(rand.IntN(150))*time.Millisecond
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
			return f, err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return f, ctx.Err()
		case <-timer.C:
		}
	}
}
func (c *Client) forecastOnce(ctx context.Context, stop string) (Forecast, error) {
	c.mu.Lock()
	delay := time.Until(c.cooldown)
	c.mu.Unlock()
	if delay > 0 {
		return Forecast{}, &retryError{delay, ErrThrottled}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"forecast/bystop?"+url.Values{"stopID": []string{stop}}.Encode(), nil)
	if err != nil {
		return Forecast{}, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		var cert *tls.CertificateVerificationError
		var unknown x509.UnknownAuthorityError
		if errors.As(err, &cert) || errors.As(err, &unknown) || ctx.Err() != nil {
			return Forecast{}, err
		}
		return Forecast{}, &retryError{250 * time.Millisecond, err}
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || (res.StatusCode >= 500 && res.Header.Get("Retry-After") != "") {
		delay := retryDelay(res.Header.Get("Retry-After"))
		c.mu.Lock()
		c.cooldown = maxTime(c.cooldown, time.Now().Add(delay))
		c.mu.Unlock()
		return Forecast{}, &retryError{delay, ErrThrottled}
	}
	if res.StatusCode >= 500 {
		return Forecast{}, &retryError{retryDelay(res.Header.Get("Retry-After")), fmt.Errorf("ORGP status %d", res.StatusCode)}
	}
	if res.StatusCode != 200 {
		return Forecast{}, fmt.Errorf("ORGP status %d", res.StatusCode)
	}
	return parseForecast(res.Body, c.location, time.Now())
}
