package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/sqtwix/cron/src/backend/internal/orgp"
	"github.com/sqtwix/cron/src/backend/internal/pattern"
	"github.com/sqtwix/cron/src/backend/internal/store"
)

type Server struct {
	store    *store.Store
	forecast orgp.Fetch
	signups  signupLimiter
}
type userKey struct{}

func New(s *store.Store, fetch orgp.Fetch) http.Handler {
	a := &Server{store: s, forecast: fetch}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /routes", a.routes)
	mux.HandleFunc("GET /stops", a.stops)
	mux.HandleFunc("GET /stops/{id}/routes", a.routes)
	mux.HandleFunc("GET /stops/{id}/live", a.live)
	mux.HandleFunc("GET /patterns", a.list)
	mux.HandleFunc("POST /patterns", a.save)
	mux.HandleFunc("PUT /patterns/{id}", a.save)
	mux.HandleFunc("PATCH /patterns/{id}", a.toggle)
	mux.HandleFunc("DELETE /patterns/{id}", a.delete)
	mux.HandleFunc("PUT /me/fcm-token", a.updateFCMToken)
	root := http.NewServeMux()
	root.HandleFunc("POST /auth/anonymous", a.anonymous)
	root.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" || len(token) > 512 || strings.ContainsAny(token, " \t\r\n") {
			problem(w, 401, "unauthorized", "", "Invalid credentials.")
			return
		}
		user, err := s.Authenticate(r.Context(), token)
		if errors.Is(err, store.ErrNotFound) {
			problem(w, 401, "unauthorized", "", "Invalid credentials.")
			return
		}
		if err != nil {
			failure(w, err)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		root.ServeHTTP(w, r)
	})
}
func user(r *http.Request) int64 { return r.Context().Value(userKey{}).(int64) }
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("response write failed", "error", err)
	}
}
func problem(w http.ResponseWriter, status int, code, field, message string) {
	type detail struct {
		Code    string `json:"code"`
		Field   string `json:"field,omitempty"`
		Message string `json:"message"`
	}
	respond(w, status, struct {
		Error detail `json:"error"`
	}{detail{code, field, message}})
}
func failure(w http.ResponseWriter, err error) {
	var validation *pattern.ValidationError
	switch {
	case errors.As(err, &validation):
		problem(w, 422, "invalid_pattern", validation.Field, validation.Message)
	case errors.Is(err, store.ErrNotFound):
		problem(w, 404, "not_found", "", "Resource not found.")
	case errors.Is(err, store.ErrUnavailable):
		problem(w, 503, "directory_unavailable", "", "Directory is being prepared.")
	case errors.Is(err, store.ErrInvalidPair):
		problem(w, 422, "route_not_at_stop", "route_ids", "Select routes serving the stop.")
	default:
		slog.Error("request failed", "error", err)
		problem(w, 500, "internal_error", "", "Request failed.")
	}
}
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		problem(w, 400, "invalid_json", "", "Invalid JSON body.")
		return false
	}
	if err := d.Decode(new(any)); err != io.EOF {
		problem(w, 400, "invalid_json", "", "Expected one JSON object.")
		return false
	}
	return true
}
