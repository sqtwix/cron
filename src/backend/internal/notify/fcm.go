package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

type FCM struct {
	http     *http.Client
	endpoint string
	tokens   oauth2.TokenSource
}

func NewFCM(ctx context.Context, project, file string) (*FCM, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	cfg, err := google.JWTConfigFromJSON(data, "https://www.googleapis.com/auth/firebase.messaging")
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: noRedirect}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, client)
	return &FCM{http: client, endpoint: "https://fcm.googleapis.com/v1/projects/" + url.PathEscape(project) + "/messages:send", tokens: cfg.TokenSource(ctx)}, nil
}
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
func fcmPayload(token string, m Message, now time.Time) ([]byte, error) {
	seconds := int(m.Expires.Sub(now) / time.Second)
	if seconds <= 0 {
		return nil, errExpired
	}
	return json.Marshal(map[string]any{"message": map[string]any{
		"token": token, "data": map[string]string{"title": m.Title(), "body": m.Body(), "expires_at": m.Expires.UTC().Format(time.RFC3339Nano), "arrival_at": m.Arrival.UTC().Format(time.RFC3339Nano)},
		"android": map[string]string{"ttl": fmt.Sprintf("%ds", seconds), "priority": "HIGH"},
	}})
}
func (f *FCM) Send(ctx context.Context, token string, m Message) error {
	if !m.Expires.After(time.Now()) {
		return errExpired
	}
	auth, err := f.tokens.Token()
	if err != nil {
		return fmt.Errorf("FCM authentication failed")
	}
	payload, err := fcmPayload(token, m, time.Now())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithDeadline(ctx, m.Expires)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("FCM request construction failed")
	}
	req.Header.Set("Authorization", "Bearer "+auth.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	res, err := f.http.Do(req)
	if err != nil {
		return fmt.Errorf("FCM request failed")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("FCM status %d", res.StatusCode)
	}
	return nil
}
