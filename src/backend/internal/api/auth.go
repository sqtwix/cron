package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
	"unicode"

	"github.com/sqtwix/cron/src/backend/internal/store"
)

// A global limit bounds public account creation on the single backend instance.
type signupLimiter struct {
	mu    sync.Mutex
	until time.Time
	count int
}

func (l *signupLimiter) allow(now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.until) {
		l.until = now.Add(time.Minute)
		l.count = 0
	}
	if l.count >= 60 {
		return l.until.Sub(now)
	}
	l.count++
	return 0
}

func (a *Server) anonymous(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		problem(w, 400, "invalid_json", "", "Expected an empty request body.")
		return
	}
	if len(bytes.TrimSpace(body)) != 0 {
		var empty map[string]json.RawMessage
		if err := json.Unmarshal(body, &empty); err != nil || empty == nil || len(empty) != 0 {
			problem(w, 400, "invalid_json", "", "Expected an empty request body.")
			return
		}
	}
	if delay := a.signups.allow(time.Now()); delay > 0 {
		seconds := (delay + time.Second - 1) / time.Second
		w.Header().Set("Retry-After", strconv.FormatInt(int64(seconds), 10))
		problem(w, 429, "signup_rate_limited", "", "Try again later.")
		return
	}
	id, token, err := a.store.CreateUser(r.Context(), nil, nil)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 201, struct {
		UserID int64  `json:"user_id"`
		Token  string `json:"token"`
	}{id, token})
}

func (a *Server) updateFCMToken(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token json.RawMessage `json:"fcm_token"`
	}
	if !decode(w, r, &input) {
		return
	}
	var token *string
	if len(input.Token) == 0 || json.Unmarshal(input.Token, &token) != nil ||
		(token != nil && !validFCMToken(*token)) {
		problem(w, 422, "invalid_fcm_token", "fcm_token", "Provide an FCM token or null.")
		return
	}
	err := a.store.SetFCMToken(r.Context(), user(r), token)
	if errors.Is(err, store.ErrDestinationInUse) {
		problem(w, 409, "destination_in_use", "fcm_token", "This notification destination belongs to another account.")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validFCMToken(token string) bool {
	if token == "" || len(token) > 4096 {
		return false
	}
	for _, r := range token {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}
