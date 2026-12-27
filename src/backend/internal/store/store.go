package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound    = errors.New("not found")
	ErrUnavailable = errors.New("directory unavailable")
	ErrInvalidPair = errors.New("route does not serve stop")
)

type Store struct {
	Pool            *pgxpool.Pool
	FCMEnabled      bool
	TelegramEnabled bool
}

func (s *Store) Authenticate(ctx context.Context, token string) (int64, error) {
	hash := sha256.Sum256([]byte(token))
	var id int64
	err := s.Pool.QueryRow(ctx, "SELECT id FROM users WHERE token_hash=$1", hash[:]).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

func Normalize(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func prefix(value string) string {
	return strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(Normalize(value)) + "%"
}
