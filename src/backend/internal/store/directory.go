package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type Stop struct {
	ID   string  `json:"stop_id"`
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}
type Route struct {
	ID        string `json:"route_id"`
	ShortName string `json:"short_name"`
	LongName  string `json:"long_name"`
	Type      int    `json:"route_type"`
}

func (s *Store) LastImport(ctx context.Context) (time.Time, error) {
	var t time.Time
	err := s.Pool.QueryRow(ctx, "SELECT last_success_at FROM feed_state WHERE source='orgp'").Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return t, err
}
func (s *Store) DirectoryReady(ctx context.Context) error {
	t, err := s.LastImport(ctx)
	if err != nil {
		return err
	}
	if t.IsZero() {
		return ErrUnavailable
	}
	return nil
}
func (s *Store) StopExists(ctx context.Context, id string) error {
	var exists bool
	err := s.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM route_stops WHERE stop_id=$1 AND active)", id).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}
func (s *Store) Stops(ctx context.Context, q string, routes []string, limit, offset int) ([]Stop, error) {
	if routes == nil {
		routes = []string{}
	}
	rows, err := s.Pool.Query(ctx, `SELECT s.stop_id,s.name,s.lat,s.lon FROM stops s
	WHERE s.search_name LIKE $1 AND EXISTS(SELECT 1 FROM route_stops rs WHERE rs.stop_id=s.stop_id AND rs.active)
	AND (SELECT count(*) FROM route_stops rs WHERE rs.stop_id=s.stop_id AND rs.active AND rs.route_id=ANY($2))=cardinality($2)
	ORDER BY s.search_name,s.stop_id LIMIT $3 OFFSET $4`, prefix(q), routes, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Stop])
}
func (s *Store) Routes(ctx context.Context, q, stop string, limit, offset int) ([]Route, error) {
	rows, err := s.Pool.Query(ctx, `SELECT r.route_id,r.short_name,r.long_name,r.route_type FROM routes r
	WHERE (r.search_short LIKE $1 OR r.search_long LIKE $1)
	AND EXISTS(SELECT 1 FROM route_stops rs WHERE rs.route_id=r.route_id AND rs.active AND ($2::text='' OR rs.stop_id=$2))
	ORDER BY CASE WHEN r.short_name ~ '^[0-9]{1,18}$' THEN r.short_name::bigint END NULLS LAST,
	r.search_short,r.search_long,r.route_id LIMIT $3 OFFSET $4`, prefix(q), stop, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Route])
}
