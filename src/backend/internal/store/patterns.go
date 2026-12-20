package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sqtwix/cron/src/backend/internal/pattern"
)

const patternSelect = `SELECT p.id,p.name,p.stop_id,s.name,p.days_of_week,p.notify_before_min,p.active,
	COALESCE((SELECT jsonb_agg(jsonb_build_object('route_id',r.route_id,'short_name',COALESCE(NULLIF(r.short_name,''),r.long_name),'available',rs.active) ORDER BY r.short_name,r.route_id)
	FROM pattern_routes pr JOIN routes r USING(route_id) JOIN route_stops rs ON rs.stop_id=pr.stop_id AND rs.route_id=pr.route_id WHERE pr.pattern_id=p.id),'[]'),
	COALESCE((SELECT jsonb_agg(jsonb_build_object('start',left(i.window_start::text,5),'end',left(i.window_end::text,5)) ORDER BY i.window_start) FROM pattern_intervals i WHERE i.pattern_id=p.id),'[]')
	FROM patterns p JOIN stops s USING(stop_id) WHERE p.user_id=$1`

type queryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func views(ctx context.Context, q queryer, user, id int64) ([]pattern.View, error) {
	rows, err := q.Query(ctx, patternSelect+" AND ($2::bigint=0 OR p.id=$2) ORDER BY p.id", user, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]pattern.View, 0)
	for rows.Next() {
		var v pattern.View
		var mask int16
		var routes, intervals []byte
		if err := rows.Scan(&v.ID, &v.Name, &v.StopID, &v.StopName, &mask, &v.Lead, &v.Active, &routes, &intervals); err != nil {
			return nil, err
		}
		v.Days = pattern.Days(mask)
		if err := json.Unmarshal(routes, &v.Routes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(intervals, &v.Intervals); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
func (s *Store) Patterns(ctx context.Context, user int64) ([]pattern.View, error) {
	return views(ctx, s.Pool, user, 0)
}
func lockPattern(ctx context.Context, tx pgx.Tx, user, id int64) error {
	var found int64
	err := tx.QueryRow(ctx, "SELECT id FROM patterns WHERE id=$1 AND user_id=$2 FOR UPDATE", id, user).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
func finishPattern(ctx context.Context, tx pgx.Tx, user, id int64) (pattern.View, error) {
	result, err := views(ctx, tx, user, id)
	if err != nil {
		return pattern.View{}, err
	}
	if len(result) != 1 {
		return pattern.View{}, ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return pattern.View{}, err
	}
	return result[0], nil
}
func (s *Store) SavePattern(ctx context.Context, user, id int64, c pattern.Config) (pattern.View, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return pattern.View{}, err
	}
	defer tx.Rollback(ctx)
	if id != 0 {
		if err := lockPattern(ctx, tx, user, id); err != nil {
			return pattern.View{}, err
		}
	}
	for _, route := range c.RouteIDs {
		var available bool
		err := tx.QueryRow(ctx, "SELECT active FROM route_stops WHERE stop_id=$1 AND route_id=$2 FOR SHARE", c.StopID, route).Scan(&available)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !available) {
			return pattern.View{}, ErrInvalidPair
		}
		if err != nil {
			return pattern.View{}, err
		}
	}
	if id == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO patterns(user_id,stop_id,name,active,days_of_week,notify_before_min) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, user, c.StopID, c.Name, c.Active, c.DayMask, c.Lead).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, "DELETE FROM pattern_routes WHERE pattern_id=$1", id)
		if err == nil {
			_, err = tx.Exec(ctx, "UPDATE patterns SET stop_id=$2,name=$3,active=$4,days_of_week=$5,notify_before_min=$6 WHERE id=$1", id, c.StopID, c.Name, c.Active, c.DayMask, c.Lead)
		}
	}
	if err != nil {
		return pattern.View{}, err
	}
	for _, route := range c.RouteIDs {
		if _, err := tx.Exec(ctx, "INSERT INTO pattern_routes(pattern_id,stop_id,route_id) VALUES($1,$2,$3)", id, c.StopID, route); err != nil {
			return pattern.View{}, err
		}
	}
	keep := make([]int64, 0, len(c.Intervals))
	for _, i := range c.Intervals {
		var intervalID int64
		err := tx.QueryRow(ctx, `INSERT INTO pattern_intervals(pattern_id,window_start,window_end) VALUES($1,$2::text::time,$3::text::time)
		ON CONFLICT(pattern_id,window_start,window_end) DO UPDATE SET window_start=excluded.window_start RETURNING id`, id, i.Start, i.End).Scan(&intervalID)
		if err != nil {
			return pattern.View{}, err
		}
		keep = append(keep, intervalID)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM pattern_intervals WHERE pattern_id=$1 AND NOT(id=ANY($2))", id, keep); err != nil {
		return pattern.View{}, err
	}
	return finishPattern(ctx, tx, user, id)
}
func (s *Store) SetActive(ctx context.Context, user, id int64, active bool) (pattern.View, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return pattern.View{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockPattern(ctx, tx, user, id); err != nil {
		return pattern.View{}, err
	}
	if active {
		var available bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pattern_routes pr JOIN route_stops rs USING(stop_id,route_id) WHERE pr.pattern_id=$1 AND rs.active)`, id).Scan(&available)
		if err != nil {
			return pattern.View{}, err
		}
		if !available {
			return pattern.View{}, ErrInvalidPair
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE patterns SET active=$2 WHERE id=$1", id, active); err != nil {
		return pattern.View{}, err
	}
	return finishPattern(ctx, tx, user, id)
}
func (s *Store) DeletePattern(ctx context.Context, user, id int64) error {
	tag, err := s.Pool.Exec(ctx, "DELETE FROM patterns WHERE user_id=$1 AND id=$2", user, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

type Eligible struct {
	PatternID, IntervalID int64
	StopID, RouteID       string
	Lead                  int
}

func (s *Store) Eligible(ctx context.Context, now time.Time) ([]Eligible, error) {
	rows, err := s.Pool.Query(ctx, `SELECT p.id,i.id,p.stop_id,pr.route_id,p.notify_before_min
	FROM patterns p JOIN users u ON u.id=p.user_id JOIN pattern_intervals i ON i.pattern_id=p.id
	JOIN pattern_routes pr ON pr.pattern_id=p.id JOIN route_stops rs ON rs.stop_id=pr.stop_id AND rs.route_id=pr.route_id
	WHERE p.active AND rs.active AND p.days_of_week & (1 << (extract(isodow FROM $1::timestamptz AT TIME ZONE 'Europe/Moscow')::int-1)) <> 0
	AND (($2::boolean AND u.fcm_token IS NOT NULL) OR ($3::boolean AND u.telegram_chat_id IS NOT NULL))
	AND i.window_start <= ($1::timestamptz AT TIME ZONE 'Europe/Moscow')::time
	AND i.window_end > ($1::timestamptz AT TIME ZONE 'Europe/Moscow')::time
	AND (i.last_notified_at IS NULL OR i.last_notified_at < ((($1::timestamptz AT TIME ZONE 'Europe/Moscow')::date+i.window_start) AT TIME ZONE 'Europe/Moscow'))`, now, s.FCMEnabled, s.TelegramEnabled)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Eligible])
}

type Claim struct {
	Name, StopName, RouteName string
	FCMToken                  *string
	TelegramChatID            *int64
	WindowEnd                 time.Time
}

// ClaimNotification serializes notification claims with pattern edits.
func (s *Store) ClaimNotification(ctx context.Context, e Eligible, cycle, arrival, fetched time.Time, clock func() time.Time, ttl time.Duration) (Claim, bool, error) {
	var c Claim
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return c, false, err
	}
	defer tx.Rollback(ctx)
	var id int64
	err = tx.QueryRow(ctx, "SELECT id FROM patterns WHERE id=$1 FOR UPDATE", e.PatternID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	now := clock()
	if !arrival.After(now) || !fetched.Add(ttl).After(now) {
		return c, false, nil
	}
	err = tx.QueryRow(ctx, `UPDATE pattern_intervals i SET last_notified_at=$5
	FROM patterns p JOIN users u ON u.id=p.user_id JOIN stops s ON s.stop_id=p.stop_id
	JOIN pattern_routes pr ON pr.pattern_id=p.id JOIN route_stops rs ON rs.stop_id=pr.stop_id AND rs.route_id=pr.route_id JOIN routes r ON r.route_id=pr.route_id
	WHERE i.id=$1 AND p.id=$2 AND i.pattern_id=p.id AND p.stop_id=$3 AND pr.route_id=$4
	AND p.active AND rs.active AND p.days_of_week & (1 << (extract(isodow FROM $5::timestamptz AT TIME ZONE 'Europe/Moscow')::int-1)) <> 0
	AND (($8::boolean AND u.fcm_token IS NOT NULL) OR ($9::boolean AND u.telegram_chat_id IS NOT NULL))
	AND ($5::timestamptz AT TIME ZONE 'Europe/Moscow')::date=($6::timestamptz AT TIME ZONE 'Europe/Moscow')::date
	AND i.window_start <= ($5::timestamptz AT TIME ZONE 'Europe/Moscow')::time AND i.window_end > ($5::timestamptz AT TIME ZONE 'Europe/Moscow')::time
	AND (i.last_notified_at IS NULL OR i.last_notified_at < ((($5::timestamptz AT TIME ZONE 'Europe/Moscow')::date+i.window_start) AT TIME ZONE 'Europe/Moscow'))
	AND $7::timestamptz > $5 AND $7::timestamptz <= $5 + make_interval(mins=>p.notify_before_min::int)
	RETURNING p.name,s.name,COALESCE(NULLIF(r.short_name,''),r.long_name),u.fcm_token,u.telegram_chat_id,
	((($5::timestamptz AT TIME ZONE 'Europe/Moscow')::date+i.window_end) AT TIME ZONE 'Europe/Moscow')`, e.IntervalID, e.PatternID, e.StopID, e.RouteID, now, cycle, arrival, s.FCMEnabled, s.TelegramEnabled).Scan(&c.Name, &c.StopName, &c.RouteName, &c.FCMToken, &c.TelegramChatID, &c.WindowEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return c, false, err
	}
	return c, true, nil
}
