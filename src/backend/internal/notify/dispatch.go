package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

type Message struct {
	Pattern, Stop, Route string
	Arrival, Expires     time.Time
	FCMToken             *string
	TelegramChatID       *int64
}

func (m Message) Title() string { return m.Pattern }
func (m Message) Body() string {
	return fmt.Sprintf("Route %s arrives at %s at %s.", m.Route, m.Stop, m.Arrival.Format("15:04"))
}

type Dispatcher struct {
	FCM      *FCM
	Telegram *Telegram
}

func (d *Dispatcher) Send(ctx context.Context, m Message) {
	if m.FCMToken != nil {
		if d.FCM == nil {
			slog.Warn("FCM destination configured but sender unavailable")
		} else {
			if err := d.FCM.Send(ctx, *m.FCMToken, m); err != nil {
				slog.Warn("FCM send failed", "error", err)
			} else {
				slog.Info("FCM notification sent")
			}
		}
	}
	if m.TelegramChatID != nil {
		if d.Telegram == nil {
			slog.Warn("Telegram destination configured but sender unavailable")
		} else {
			if err := d.Telegram.Send(ctx, *m.TelegramChatID, m); err != nil {
				slog.Warn("Telegram send failed", "error", err)
			} else {
				slog.Info("Telegram notification sent")
			}
		}
	}
}

var errExpired = errors.New("notification expired")
