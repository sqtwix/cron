package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

var ErrDestinationInUse = errors.New("notification destination already registered")

// CreateUser returns a randomly generated bearer credential once. Only its hash
// is persisted. A user can be created without a notification destination.
func (s *Store) CreateUser(ctx context.Context, fcmToken *string, telegramChatID *int64) (int64, string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return 0, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	hash := sha256.Sum256([]byte(token))
	var id int64
	err := s.Pool.QueryRow(ctx, "INSERT INTO users(token_hash,fcm_token,telegram_chat_id) VALUES($1,$2,$3) RETURNING id",
		hash[:], fcmToken, telegramChatID).Scan(&id)
	if err != nil {
		return 0, "", err
	}
	return id, token, nil
}

func (s *Store) SetFCMToken(ctx context.Context, userID int64, token *string) error {
	tag, err := s.Pool.Exec(ctx, "UPDATE users SET fcm_token=$2 WHERE id=$1", userID, token)
	var postgresErr *pgconn.PgError
	if errors.As(err, &postgresErr) && postgresErr.Code == "23505" {
		return ErrDestinationInUse
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
