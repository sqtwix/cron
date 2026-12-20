package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sqtwix/cron/src/backend/internal/orgp"
	"github.com/sqtwix/cron/src/backend/internal/pattern"
)

type page[T any] struct {
	Items []T  `json:"items"`
	Next  *int `json:"next_offset"`
}

func paginate[T any](rows []T, limit, offset int) page[T] {
	if rows == nil {
		rows = []T{}
	}
	p := page[T]{Items: rows}
	if len(rows) > limit {
		next := offset + limit
		p.Next = &next
		p.Items = rows[:limit]
	}
	return p
}
func pagination(w http.ResponseWriter, r *http.Request) (string, int, int, bool) {
	q := r.URL.Query()
	term := strings.TrimSpace(q.Get("q"))
	limit, offset := 30, 0
	var err error
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil {
			limit = 0
		}
	}
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil {
			offset = -1
		}
	}
	if utf8.RuneCountInString(term) > 80 || strings.ContainsRune(term, 0) || limit < 1 || limit > 100 || offset < 0 || offset > int(^uint(0)>>1)-100 {
		problem(w, 400, "invalid_query", "", "Invalid search or pagination parameters.")
		return "", 0, 0, false
	}
	return term, limit, offset, true
}
func (a *Server) stops(w http.ResponseWriter, r *http.Request) {
	q, l, o, ok := pagination(w, r)
	if !ok {
		return
	}
	if err := a.store.DirectoryReady(r.Context()); err != nil {
		failure(w, err)
		return
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, id := range r.URL.Query()["route_id"] {
		if !pattern.ValidID(id) {
			problem(w, 400, "invalid_query", "route_id", "Invalid route ID.")
			return
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	rows, err := a.store.Stops(r.Context(), q, ids, l+1, o)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, paginate(rows, l, o))
}
func (a *Server) routes(w http.ResponseWriter, r *http.Request) {
	q, l, o, ok := pagination(w, r)
	if !ok {
		return
	}
	if err := a.store.DirectoryReady(r.Context()); err != nil {
		failure(w, err)
		return
	}
	stop := r.PathValue("id")
	if stop != "" {
		if !pattern.ValidID(stop) {
			problem(w, 404, "not_found", "", "Resource not found.")
			return
		}
		if err := a.store.StopExists(r.Context(), stop); err != nil {
			failure(w, err)
			return
		}
	}
	rows, err := a.store.Routes(r.Context(), q, stop, l+1, o)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, paginate(rows, l, o))
}
func (a *Server) live(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	stop := r.PathValue("id")
	if !pattern.ValidID(stop) {
		problem(w, 404, "not_found", "", "Resource not found.")
		return
	}
	if err := a.store.DirectoryReady(ctx); err != nil {
		failure(w, err)
		return
	}
	if err := a.store.StopExists(ctx, stop); err != nil {
		failure(w, err)
		return
	}
	f, err := a.forecast(ctx, stop)
	if err != nil {
		var timeout net.Error
		switch {
		case errors.Is(err, orgp.ErrThrottled):
			problem(w, 503, "upstream_throttled", "", "Forecast temporarily unavailable.")
		case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()):
			problem(w, 504, "upstream_timeout", "", "Forecast request timed out.")
		default:
			problem(w, 502, "upstream_error", "", "Invalid or unavailable forecast.")
		}
		return
	}
	arrivals := []orgp.Arrival{}
	now := time.Now()
	for _, v := range f.Arrivals {
		if v.ArrivalAt.After(now) {
			arrivals = append(arrivals, v)
		}
	}
	respond(w, 200, struct {
		Stop     string         `json:"stop_id"`
		Fetched  time.Time      `json:"fetched_at"`
		Arrivals []orgp.Arrival `json:"arrivals"`
	}{stop, f.FetchedAt, arrivals})
}
