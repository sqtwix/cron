package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sqtwix/cron/src/backend/internal/orgp"
	"github.com/sqtwix/cron/src/backend/internal/pattern"
)

func TestAnonymousAuth(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	fetch := func(context.Context, string) (orgp.Forecast, error) { return orgp.Forecast{}, nil }
	h := New(s, fetch)
	request := func(method, path, token, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("response must not be cached")
		}
		return w
	}
	type account struct {
		UserID int64  `json:"user_id"`
		Token  string `json:"token"`
	}
	create := func() account {
		t.Helper()
		w := request("POST", "/auth/anonymous", "", "", 201)
		var a account
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
			t.Fatal(err)
		}
		raw, err := base64.RawURLEncoding.DecodeString(a.Token)
		if err != nil || len(raw) != 32 || a.UserID <= 0 {
			t.Fatal("expected a 256-bit account credential")
		}
		var hash []byte
		if err := s.Pool.QueryRow(ctx, "SELECT token_hash FROM users WHERE id=$1", a.UserID).Scan(&hash); err != nil {
			t.Fatal(err)
		}
		want := sha256.Sum256([]byte(a.Token))
		if string(hash) != string(want[:]) {
			t.Fatal("database must store the credential hash")
		}
		return a
	}
	request("GET", "/patterns", "", "", 401)
	request("POST", "/auth/anonymous", "", `{"user_id":1}`, 400)
	a, b := create(), create()
	if a.UserID == b.UserID || a.Token == b.Token {
		t.Fatal("accounts must be independent")
	}
	request("GET", "/patterns", a.Token, "", 200)
	request("PUT", "/me/fcm-token", "", `{"fcm_token":"token-a"}`, 401)
	request("PUT", "/me/fcm-token", a.Token, `{}`, 422)
	request("PUT", "/me/fcm-token", a.Token, `{"fcm_token":" "}`, 422)
	request("PUT", "/me/fcm-token", a.Token, `{"fcm_token":"token-a"}`, 204)
	request("PUT", "/me/fcm-token", a.Token, `{"fcm_token":"token-a"}`, 204)
	request("PUT", "/me/fcm-token", b.Token, `{"fcm_token":"token-a"}`, 409)
	request("PUT", "/me/fcm-token", a.Token, `{"fcm_token":"token-a-updated"}`, 204)
	request("PUT", "/me/fcm-token", b.Token, `{"fcm_token":"token-b"}`, 204)
	request("PUT", "/me/fcm-token", b.Token, `{"fcm_token":null}`, 204)
	seedFeed(t, s, true)
	body := `{"name":"Job","stop_id":"s1","route_ids":["r1"],"days_of_week":[1],"intervals":[{"start":"08:30","end":"09:30"}],"active":true}`
	w := request("POST", "/patterns", a.Token, body, 201)
	var p pattern.View
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	h = New(s, fetch)
	w = request("GET", "/patterns", a.Token, "", 200)
	var patterns []pattern.View
	if err := json.Unmarshal(w.Body.Bytes(), &patterns); err != nil || len(patterns) != 1 || patterns[0].ID != p.ID {
		t.Fatal("saved account credential must retain patterns")
	}
	w = request("GET", "/patterns", b.Token, "", 200)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("other account must not see patterns")
	}
	s.FCMEnabled = true
	now := time.Date(2026, 12, 21, 5, 30, 0, 0, time.UTC)
	rows, err := s.Eligible(ctx, now)
	if err != nil || len(rows) != 1 {
		t.Fatalf("registered destination must be eligible: %v %v", rows, err)
	}
	request("PUT", "/me/fcm-token", a.Token, `{"fcm_token":null}`, 204)
	rows, err = s.Eligible(ctx, now)
	if err != nil || len(rows) != 0 {
		t.Fatalf("removed destination must not be eligible: %v %v", rows, err)
	}
}

func TestSignupLimiter(t *testing.T) {
	var limiter signupLimiter
	now := time.Unix(100, 0)
	for i := 0; i < 60; i++ {
		if delay := limiter.allow(now); delay != 0 {
			t.Fatalf("registration %d unexpectedly limited", i)
		}
	}
	if delay := limiter.allow(now); delay != time.Minute {
		t.Fatalf("expected a one-minute delay, got %v", delay)
	}
	if delay := limiter.allow(now.Add(time.Minute)); delay != 0 {
		t.Fatalf("limit must reset, got %v", delay)
	}
}
