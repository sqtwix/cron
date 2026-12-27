package api

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sqtwix/cron/src/backend/internal/orgp"
	"github.com/sqtwix/cron/src/backend/internal/pattern"
	"github.com/sqtwix/cron/src/backend/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not configured")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		if err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := &store.Store{Pool: pool, TelegramEnabled: true}
	for i := 0; i < 2; i++ {
		if err := s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	return s
}
func seedFeed(t *testing.T, s *store.Store, both bool) {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "feed.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	w := zip.NewWriter(file)
	stops := "stop_id,stop_name,stop_lat,stop_lon\ns1,Большая улица,59.93,30.32\n"
	times := "trip_id,stop_id\nt1,s1\n"
	for i := 2; i <= 61; i++ {
		stops += fmt.Sprintf("s%d,Улица %02d,59.93,30.32\n", i, i)
		times += fmt.Sprintf("t1,s%d\n", i)
	}
	if both {
		times += "t2,s1\n"
	}
	for name, body := range map[string]string{
		"stops.txt":      stops,
		"routes.txt":     "route_id,route_short_name,route_long_name,route_type\nr1,2,Central,3\nr2,10,Park,3\n",
		"trips.txt":      "trip_id,route_id\nt1,r1\nt2,r2\n",
		"stop_times.txt": times,
	} {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := orgp.OpenFeed(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Import(context.Background(), f); err != nil {
		t.Fatal(err)
	}
}

func TestFailedImportPreservesDirectory(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	seedFeed(t, s, true)
	before, err := s.LastImport(ctx)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(t.TempDir(), "invalid.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	w := zip.NewWriter(file)
	for name, body := range map[string]string{
		"stops.txt":      "stop_id,stop_name,stop_lat,stop_lon\ns-new,New stop,59.9,30.3\n",
		"routes.txt":     "route_id,route_short_name,route_long_name,route_type\nr-new,5,New,3\n",
		"trips.txt":      "trip_id,route_id\nt-new,r-new\n",
		"stop_times.txt": "trip_id,stop_id\nt-new,missing-stop\n",
	} {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	feed, err := orgp.OpenFeed(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Import(ctx, feed); err == nil {
		t.Fatal("orphan imported")
	}
	after, err := s.LastImport(ctx)
	if err != nil || !after.Equal(before) {
		t.Fatalf("import timestamp changed: %v %v", after, err)
	}
	stops, err := s.Stops(ctx, "", nil, 100, 0)
	if err != nil || len(stops) != 61 {
		t.Fatalf("old directory missing: %d %v", len(stops), err)
	}
}
func TestIntegration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	for i, token := range []string{"alice", "bob"} {
		hash := sha256.Sum256([]byte(token))
		if _, err := s.Pool.Exec(ctx, "INSERT INTO users(token_hash,telegram_chat_id) VALUES($1,$2)", hash[:], i+1); err != nil {
			t.Fatal(err)
		}
	}
	h := New(s, func(context.Context, string) (orgp.Forecast, error) {
		return orgp.Forecast{FetchedAt: time.Now(), Arrivals: []orgp.Arrival{}}, nil
	})
	request := func(token, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, status, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store")
		}
		return w
	}
	request("wrong", http.MethodGet, "/patterns", "", 401)
	request("alice", http.MethodGet, "/stops", "", 503)
	seedFeed(t, s, true)
	for n, offset := range []int{0, 30, 60} {
		w := request("alice", "GET", fmt.Sprintf("/stops?offset=%d", offset), "", 200)
		var p page[store.Stop]
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		want := 30
		if n == 2 {
			want = 1
		}
		if len(p.Items) != want {
			t.Fatalf("page %d: %+v", n, p)
		}
		if (p.Next == nil) != (n == 2) {
			t.Fatalf("next: %+v", p)
		}
	}
	request("alice", "GET", "/stops?limit=0", "", 400)
	if w := request("alice", "GET", "/stops?route_id=r1&route_id=r2", "", 200); !strings.Contains(w.Body.String(), "s1") {
		t.Fatal(w.Body.String())
	}
	if w := request("alice", "GET", "/routes", "", 200); strings.Index(w.Body.String(), `"short_name":"2"`) > strings.Index(w.Body.String(), `"short_name":"10"`) {
		t.Fatal(w.Body.String())
	}
	request("alice", "GET", "/stops/s1/live", "", 200)
	request("alice", "GET", "/stops/unknown/routes", "", 404)
	body := `{"name":"Job morning","stop_id":"s1","route_ids":["r1","r2"],"days_of_week":[1,3],"intervals":[{"start":"08:30","end":"09:30"},{"start":"17:00","end":"18:00"}],"active":true,"notify_before_min":5}`
	var ids []int64
	for i := 0; i < 2; i++ {
		w := request("alice", "POST", "/patterns", body, 201)
		var v pattern.View
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}
	if ids[0] == ids[1] {
		t.Fatal("duplicate pattern ID")
	}
	path := fmt.Sprintf("/patterns/%d", ids[0])
	request("bob", "PUT", path, body, 404)
	request("bob", "PATCH", path, `{"active":false}`, 404)
	request("bob", "DELETE", path, "", 404)
	request("alice", "PATCH", path, `{"active":false}`, 200)
	request("alice", "PATCH", path, `{"active":true}`, 200)
	request("alice", "PUT", path, body, 200)
	request("alice", "PUT", path, strings.Replace(body, `"r2"`, `"bad"`, 1), 422)
	now := time.Date(2026, 12, 21, 5, 30, 0, 0, time.UTC)
	s.TelegramEnabled = false
	rows, err := s.Eligible(ctx, now)
	if err != nil || len(rows) != 0 {
		t.Fatalf("eligible without configured sender: %v %v", rows, err)
	}
	s.TelegramEnabled = true
	for _, outside := range []time.Time{now.Add(-time.Minute), now.Add(time.Hour), now.AddDate(0, 0, 1)} {
		rows, err := s.Eligible(ctx, outside)
		if err != nil || len(rows) != 0 {
			t.Fatalf("outside scheduled window: %v %v", rows, err)
		}
	}
	rows, err = s.Eligible(ctx, now)
	if err != nil || len(rows) != 4 {
		t.Fatalf("eligible %v %v", rows, err)
	}
	claimed := rows[0]
	claimedPath := fmt.Sprintf("/patterns/%d", claimed.PatternID)
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, ok, err := s.ClaimNotification(ctx, claimed, now, now.Add(5*time.Minute), now, func() time.Time { return now }, 15*time.Second)
			if err != nil {
				t.Error(err)
			}
			if ok {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("claims: %d", wins.Load())
	}
	rows, err = s.Eligible(ctx, now)
	if err != nil || len(rows) != 2 {
		t.Fatalf("after claim %v %v", rows, err)
	}
	request("alice", "PATCH", claimedPath, `{"active":false}`, 200)
	request("alice", "PATCH", claimedPath, `{"active":true}`, 200)
	rows, err = s.Eligible(ctx, now)
	if err != nil || len(rows) != 2 {
		t.Fatalf("claim reset by toggle %v %v", rows, err)
	}
	for _, row := range rows {
		if row.PatternID == claimed.PatternID {
			t.Fatal("claimed pattern became eligible again after toggling")
		}
	}
	request("alice", "PUT", claimedPath, body, 200)
	rows, err = s.Eligible(ctx, now)
	if err != nil || len(rows) != 2 {
		t.Fatalf("claim reset by edit %v %v", rows, err)
	}
	rows, err = s.Eligible(ctx, now.AddDate(0, 0, 2))
	if err != nil || len(rows) != 4 {
		t.Fatalf("Wednesday eligibility: %v %v", rows, err)
	}
	seedFeed(t, s, false)
	w := request("alice", "GET", "/patterns", "", 200)
	if !strings.Contains(w.Body.String(), `"available":false`) {
		t.Fatal(w.Body.String())
	}
	request("alice", "DELETE", path, "", 204)
	request("alice", "DELETE", path, "", 404)
}

func TestLiveORGP(t *testing.T) {
	if os.Getenv("TEST_LIVE_ORGP") != "1" {
		t.Skip("live ORGP verification is opt-in")
	}
	s := testStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	loc, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	c, err := orgp.New("../../certs/orgp-root.pem", loc)
	if err != nil {
		t.Fatal(err)
	}
	file, err := c.Download(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	f, err := orgp.OpenFeed(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Import(ctx, f); err != nil {
		t.Fatal(err)
	}
	routes, err := s.Routes(ctx, "", "1357", 100, 0)
	if err != nil || len(routes) == 0 {
		t.Fatalf("stop 1357 routes: %v %v", routes, err)
	}
	forecast, err := c.Forecast(ctx, "1357")
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	for _, a := range forecast.Arrivals {
		for _, r := range routes {
			if r.ID == a.RouteID {
				matched++
				break
			}
		}
	}
	var stops, countRoutes, pairs int
	if err := s.Pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM stops),(SELECT count(*) FROM routes),(SELECT count(*) FROM route_stops WHERE active)").Scan(&stops, &countRoutes, &pairs); err != nil {
		t.Fatal(err)
	}
	t.Logf("directory: %d stops, %d routes, %d active pairs; stop 1357: %d routes, %d arrivals, %d matched", stops, countRoutes, pairs, len(routes), len(forecast.Arrivals), matched)
	if len(forecast.Arrivals) > 0 && matched == 0 {
		t.Fatal("none of the forecast route IDs match the imported stop")
	}
}
