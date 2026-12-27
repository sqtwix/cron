package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sqtwix/cron/src/backend/internal/orgp"
	"github.com/sqtwix/cron/src/backend/internal/pattern"
)

func (s *Store) Import(ctx context.Context, f *orgp.Feed) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `CREATE TEMP TABLE stage_stops (LIKE stops INCLUDING ALL) ON COMMIT DROP;
	CREATE TEMP TABLE stage_routes (LIKE routes INCLUDING ALL) ON COMMIT DROP;
	CREATE TEMP TABLE stage_trips (trip_id text PRIMARY KEY,route_id text NOT NULL) ON COMMIT DROP;
	CREATE TEMP TABLE stage_times (trip_id text NOT NULL,stop_id text NOT NULL) ON COMMIT DROP;
	CREATE TEMP TABLE stage_pairs (stop_id text,route_id text,PRIMARY KEY(stop_id,route_id)) ON COMMIT DROP`, pgx.QueryExecModeSimpleProtocol)
	if err != nil {
		return err
	}
	for _, item := range []struct {
		file, table     string
		fields, columns []string
		convert         func([]string) ([]any, error)
	}{
		{"stops.txt", "stage_stops", []string{"stop_id", "stop_name", "stop_lat", "stop_lon"}, []string{"stop_id", "name", "search_name", "lat", "lon"}, stopRow},
		{"routes.txt", "stage_routes", []string{"route_id", "route_short_name", "route_long_name", "route_type"}, []string{"route_id", "short_name", "long_name", "search_short", "search_long", "route_type"}, routeRow},
		{"trips.txt", "stage_trips", []string{"trip_id", "route_id"}, []string{"trip_id", "route_id"}, idRow},
		{"stop_times.txt", "stage_times", []string{"trip_id", "stop_id"}, []string{"trip_id", "stop_id"}, idRow},
	} {
		read, closeRows, err := f.Rows(item.file, item.fields...)
		if err != nil {
			return err
		}
		count, err := tx.CopyFrom(ctx, pgx.Identifier{item.table}, item.columns, pgx.CopyFromFunc(func() ([]any, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			row, err := read()
			if errors.Is(err, io.EOF) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			return item.convert(row)
		}))
		closeRows()
		if err != nil {
			return fmt.Errorf("import %s: %w", item.file, err)
		}
		if count == 0 {
			return fmt.Errorf("empty %s", item.file)
		}
	}
	var orphan bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM stage_trips t LEFT JOIN stage_routes r USING(route_id) WHERE r.route_id IS NULL)
	OR EXISTS(SELECT 1 FROM stage_times t LEFT JOIN stage_trips tr USING(trip_id) LEFT JOIN stage_stops s USING(stop_id) WHERE tr.trip_id IS NULL OR s.stop_id IS NULL)`).Scan(&orphan)
	if err != nil {
		return err
	}
	if orphan {
		return fmt.Errorf("GTFS orphan references")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO stage_pairs SELECT DISTINCT t.stop_id,tr.route_id FROM stage_times t JOIN stage_trips tr USING(trip_id)`)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("GTFS contains no route-stop pairs")
	}
	_, err = tx.Exec(ctx, `INSERT INTO stops SELECT * FROM stage_stops ON CONFLICT(stop_id) DO UPDATE SET name=EXCLUDED.name,search_name=EXCLUDED.search_name,lat=EXCLUDED.lat,lon=EXCLUDED.lon;
	INSERT INTO routes SELECT * FROM stage_routes ON CONFLICT(route_id) DO UPDATE SET short_name=EXCLUDED.short_name,long_name=EXCLUDED.long_name,search_short=EXCLUDED.search_short,search_long=EXCLUDED.search_long,route_type=EXCLUDED.route_type;
	UPDATE route_stops rs SET active=false WHERE rs.active AND NOT EXISTS(SELECT 1 FROM stage_pairs sp WHERE sp.stop_id=rs.stop_id AND sp.route_id=rs.route_id);
	INSERT INTO route_stops SELECT stop_id,route_id,true FROM stage_pairs ON CONFLICT(stop_id,route_id) DO UPDATE SET active=true;
	INSERT INTO feed_state VALUES('orgp',clock_timestamp()) ON CONFLICT(source) DO UPDATE SET last_success_at=EXCLUDED.last_success_at`, pgx.QueryExecModeSimpleProtocol)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func stopRow(v []string) ([]any, error) {
	if !pattern.ValidID(v[0]) || strings.TrimSpace(v[1]) == "" {
		return nil, fmt.Errorf("invalid stop")
	}
	lat, e1 := strconv.ParseFloat(v[2], 64)
	lon, e2 := strconv.ParseFloat(v[3], 64)
	if e1 != nil || e2 != nil || !(lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180) {
		return nil, fmt.Errorf("invalid coordinates")
	}
	return []any{v[0], v[1], Normalize(v[1]), lat, lon}, nil
}
func routeRow(v []string) ([]any, error) {
	t, err := strconv.Atoi(v[3])
	if !pattern.ValidID(v[0]) || err != nil || t < 0 || (Normalize(v[1]) == "" && Normalize(v[2]) == "") {
		return nil, fmt.Errorf("invalid route")
	}
	return []any{v[0], v[1], v[2], Normalize(v[1]), Normalize(v[2]), t}, nil
}
func idRow(v []string) ([]any, error) {
	if !pattern.ValidID(v[0]) || !pattern.ValidID(v[1]) {
		return nil, fmt.Errorf("invalid GTFS reference")
	}
	return []any{v[0], v[1]}, nil
}
