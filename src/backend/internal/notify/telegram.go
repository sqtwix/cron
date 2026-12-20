package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Telegram struct {
	http     *http.Client
	endpoint string
}

func NewTelegram(token string) *Telegram {
	return &Telegram{http: &http.Client{Timeout: 10 * time.Second, CheckRedirect: noRedirect}, endpoint: "https://api.telegram.org/bot" + token + "/sendMessage"}
}
func (t *Telegram) Send(ctx context.Context, chat int64, m Message) error {
	if !m.Expires.After(time.Now()) {
		return errExpired
	}
	data, err := json.Marshal(map[string]any{"chat_id": chat, "text": m.Title() + "\n" + m.Body()})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithDeadline(ctx, m.Expires)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("Telegram request construction failed")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := t.http.Do(req)
	if err != nil {
		return fmt.Errorf("Telegram request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Telegram status %d", res.StatusCode)
	}
	var result struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result); err != nil || !result.OK {
		return fmt.Errorf("Telegram rejected message")
	}
	return nil
}
