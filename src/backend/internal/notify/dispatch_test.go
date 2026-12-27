package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestTTL(t *testing.T) {
	now := time.Date(2026, 12, 21, 8, 30, 0, 0, time.UTC)
	m := Message{Pattern: "Job", Arrival: now.Add(5 * time.Minute), Expires: now.Add(137 * time.Second)}
	data, err := fcmPayload("test", m, now)
	if err != nil || !strings.Contains(string(data), `"ttl":"137s"`) {
		t.Fatalf("%s %v", data, err)
	}
	if _, err := fcmPayload("test", m, m.Expires); err == nil {
		t.Fatal("expired send accepted")
	}
}

func TestProviderRequests(t *testing.T) {
	now := time.Now()
	m := Message{Pattern: "Job", Stop: "Big street", Route: "223", Arrival: now.Add(5 * time.Minute), Expires: now.Add(time.Minute)}
	fcmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("missing OAuth header")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["message"] == nil {
			t.Errorf("invalid FCM payload: %v", err)
		}
		w.WriteHeader(200)
	}))
	defer fcmServer.Close()
	f := &FCM{http: fcmServer.Client(), endpoint: fcmServer.URL, tokens: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test-access"})}
	if err := f.Send(context.Background(), "test-device", m); err != nil {
		t.Fatal(err)
	}
	telegramServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Chat int64  `json:"chat_id"`
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Chat != 42 || !strings.Contains(body.Text, "223") {
			t.Errorf("invalid Telegram message: %+v, %v", body, err)
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer telegramServer.Close()
	tg := &Telegram{http: telegramServer.Client(), endpoint: telegramServer.URL}
	if err := tg.Send(context.Background(), 42, m); err != nil {
		t.Fatal(err)
	}
	m.Expires = now.Add(-time.Second)
	if err := tg.Send(context.Background(), 42, m); err != errExpired {
		t.Fatalf("expired: %v", err)
	}
}
