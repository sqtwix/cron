# Bus Reminder backend implementation plan

**Goal** — Let a rider save a reusable pattern such as **Job morning**, switch it on or off from the home screen and receive a reminder when a selected bus approaches the chosen stop.

**Architecture** — One Go binary (`net/http`, `pgx/v5`) and PostgreSQL 16 Alpine under Docker Compose. PostgreSQL holds all persistent application data. The backend handles directory queries, pattern management, weekly GTFS import, live forecasts and delivery. Android is a thin online client. Follow [AGENTS.md](../../../AGENTS.md). This is a design document only.

## 1. Product model and user flow

Each pattern has **one display name, one active switch and exactly one stop**. It has three nonempty lists — routes, time intervals and weekdays. One row on the home screen represents one pattern. No extra grouping table is needed.

| Pattern | Routes | Active |
|---|---|---|
| Job morning | 223 | On |
| Gym | 223, 245 | Off |

- **Create "Job morning"** — Enter the name, set 08:30–09:30, select route 223, check Monday and Wednesday, choose Big street and turn it on. Save once. The card shows the name, route number and switch. Tap the card to edit. Keep inactive patterns visible. Restore the previous switch value if saving fails.
- **Choose in either order** — Initially show all current routes and stops. After picking routes, show stops served by every selected route. After picking a stop, offer only its routes. If no stop is shared, explain the conflict and let the rider change selections. Never silently discard selections.
- **Independent patterns** — Two patterns may have identical names, stops, routes, intervals and weekdays. Editing, disabling, deleting or notifying one never changes the other.
- **Schedule** — Every selected interval runs on every selected weekday. For different Monday and Wednesday hours, create two patterns. Use Moscow local time, Monday = 1 through Sunday = 7. Allow adjacent same-day intervals. Reject overlaps within one pattern to avoid double reminders.
- **Reminder default** — Treat routes as alternatives. Send at most one reminder per pattern, interval and local date. Default to five minutes of lead time so setup needs no extra input. For example, if routes 223 and 245 are due at 08:34 and 08:35 at the 08:30 check, send one reminder for 223. A second interval that afternoon is independently eligible.

### Thin Android client

- Fetch `GET /patterns` on home screen entry and refresh. Use the returned labels and switch states directly. Keep only current screen data, selections and unsaved input in memory. Do not write patterns, directory data, forecasts or drafts to disk. Send `Cache-Control: no-store` on API responses.
- Request the first page when a picker opens. Load more as the user scrolls. Debounce search by about 250 ms, restart from the first page when text or selections change and ignore superseded responses. Show destination/type or stop coordinates to distinguish equal labels. Render Monday through Sunday using translated UI labels. Save weekday selections with the pattern on the server.
- Confirm writes with the API. On a connection error show a retry action. If the result of a write is uncertain, reload patterns before retrying to avoid accidental duplicates. Never queue offline changes. The backend keeps evaluating saved patterns while the app is closed or offline. Push delivery still requires connectivity before expiry.

### Repository and responsibilities

Use `src/backend/` from AGENTS.md. The existing Android project is `src/cron_android_client/`. Its behavior here defines the API requirements. Implementation of the UI is outside this backend plan.

| Planned path under `src/backend/` | Responsibility |
|---|---|
| `cmd/server/main.go`, `config.go` | Validate settings, open the pool, migrate, wire shared clients and start loops. On termination stop scheduling, cancel requests, drain HTTP and close the pool. |
| `internal/api/server.go`, `auth.go`, `directory.go`, `patterns.go` | ServeMux routes, anonymous account creation, bearer authentication, bounded JSON decoding, validation, status codes and errors. |
| `internal/orgp/client.go`, `feed.go`, `forecast.go`, `cache.go` | Own TLS, HTTP limits, CSV streaming, forecast normalization and per-stop request sharing. |
| `internal/store/migrations/`, `migrate.go`, `directory.go`, `patterns.go` | Embedded SQL, bulk import and all parameterized queries, including eligibility and atomic notification claims. |
| `internal/poller/sync.go`, `poll.go` | Schedule refreshes, group eligible patterns by stop, match arrivals and dispatch claimed reminders. |
| `internal/notify/dispatch.go`, `fcm.go`, `telegram.go` | One message format, expiry checks, provider-specific requests and delivery outcomes. |

Keep HTTP and SQL out of each other’s packages. Pass a clock and small fetch/send functions to the worker for tests. The API reads normalized arrivals from the same client as the worker.

## 2. PostgreSQL and migrations

Apply ordered, embedded SQL files at startup before starting workers. Record each version in `schema_migrations` in the same transaction as the migration. Abort startup on failure. Test on a fresh PostgreSQL 16 database and on a second startup.

| Migration / table | Columns and constraints |
|---|---|
| `001_directory.sql` · `stops` | `stop_id text PK`, `name text`, `search_name text`, `lat`, `lon` double precision with geographic bounds. |
| `routes` | `route_id text PK`, `short_name text`, `long_name text`, normalized `search_short text`, `search_long text`, `route_type integer`. Require at least one display name. |
| `route_stops` | Composite PK `(stop_id, route_id)`, both text FKs to their parents, `active boolean`. One row per distinct pair across trips. |
| `feed_state` | One row keyed by source name with `last_success_at timestamptz`. Absence means no successful import. |
| `002_patterns.sql` · `users` | `id bigint identity PK`, unique `token_hash bytea` containing a 32-byte SHA-256 digest, nullable unique `fcm_token text` and `telegram_chat_id bigint`. Migration `003_anonymous_accounts.sql` allows an account without a destination. |
| `patterns` | `id bigint identity PK`, `user_id bigint FK users`, `stop_id text FK stops`, trimmed `name text` (1–80 characters), `active boolean` default false, `days_of_week smallint` mask 1–127, `notify_before_min smallint` 1–60 default 5. Unique `(id, stop_id)` for the composite reference below. |
| `pattern_routes` | PK `(pattern_id, route_id)`. FKs `(pattern_id, stop_id)` → `patterns(id, stop_id)` and `(stop_id, route_id)` → `route_stops`. Both references use the same stop so every route belongs to the chosen stop. |
| `pattern_intervals` | `id bigint identity PK`, `pattern_id bigint FK patterns`, `window_start time`, `window_end time`, nullable `last_notified_at timestamptz`. Require start < end and minute precision. Unique `(pattern_id, window_start, window_end)`. |

All columns are required unless specified. Use opaque strings for GTFS IDs. Map distinct ISO weekdays 1–7 to mask bits 0–6. Cascade user → patterns → memberships and intervals. Directory refreshes never cascade into user data. No unique constraint on names or settings across patterns.

- **Writes** — Save one pattern per transaction. On edit, lock the owner's pattern, validate nonempty lists and sorted intervals, check every pair is active and replace route memberships around any stop change. Reconcile intervals by start/end times. Preserve unchanged rows and their claim timestamps, remove deleted intervals and start new intervals unclaimed. Never reset claims on toggle.
- **Indexes** — Normalize Cyrillic names and search text consistently. Index `stops.search_name`, `routes.search_short` and `routes.search_long` for literal prefix lookup with `text_pattern_ops`. The pair PK covers stop → routes. Add `(route_id, stop_id)` for reverse lookup. Index `patterns(user_id, id)` and `pattern_intervals(window_end, window_start)`. Check query plans with representative data.

## 3. Direct ORGP client and weekly import

### What was verified

**Deployment dependency** — The [ORGP API agreement, §§2.4 and 2.7](https://transport.orgp.spb.ru/help) specifies a static IP, an application to `API.transportal@orgp.spb.ru` and provider-defined limits. Arrange fixed outbound IP and confirm coverage of these internal paths before sustained use. Compare the approved access guide with the observed contract.

| GET path relative to `https://transport.orgp.spb.ru/Portal/transport/internalapi/` | Use |
|---|---|
| [`forecast/bystop?stopID=1357`](https://transport.orgp.spb.ru/Portal/transport/internalapi/forecast/bystop?stopID=1357) | One stop per request. Preserve the uppercase `ID` and encode the value as a query parameter. |
| [`gtfs/feed.zip`](https://transport.orgp.spb.ru/Portal/transport/internalapi/gtfs/feed.zip) | Weekly directory import. HEAD returned 200, `application/zip`, 35,617,580 bytes. Contents still need validation. |
| [`gtfs/realtime/vehicle`](https://transport.orgp.spb.ru/Portal/transport/internalapi/gtfs/realtime/vehicle) | Vehicle positions. The brief lists `routeIDs`, `bbox`, `transports` filters. No call needed for the forecast MVP. |

The [portal help page](https://transport.orgp.spb.ru/help) loaded but its returned text did not establish the forecast contract. The [wrapper source](https://github.com/borapop/orgp/blob/master/index.js) gives the path over HTTP and its [tests](https://github.com/borapop/orgp/blob/master/test.js) identify stop 1357. A direct, certificate-verified **HTTPS** GET on 2026-12-20 returned HTTP 200. This is a reduced example from that response.

```json
{"success":true,"result":[{"routeId":"230","arrivingTime":"2026-12-20 18:11:11"}]}
```

A second response at 15:11:40 UTC listed 18:12:20 as the first arrival, consistent with Moscow time. Confirm the timezone and ID mapping against the portal and current feed before enabling sends. Use forecast JSON for ETAs. [GTFS-RT VehiclePosition](https://gtfs.org/documentation/realtime/reference/#message-vehicleposition) alone cannot supply a reliable arrival prediction. Defer the protobuf dependency. If positions become necessary, use the same HTTP policy with a separate body limit, validate the feed header and observation timestamps, and discard corrupt or stale entities. Never trigger a reminder from coordinates.

### TLS and HTTP behavior

- Obtain the [Минцифры root from Госуслуги](https://www.gosuslugi.ru/crt) following the [government CA guidance](https://cdn.dom.gosuslugi.ru/webhelp/topics/login/administrative_body/t_add_main_certs-reg.html). Review its fingerprint and expiry before bundling the PEM. Copy it to `/etc/bus-reminder/orgp-root.pem`. Allow a local path override via `ORGP_CA_FILE`.
- Append the PEM to a copy of the system root pool used only by the ORGP transport. Require certificate and hostname validation, restrict redirects to the same HTTPS host and fail startup on a missing or invalid configured PEM. Leave FCM and Telegram trust unchanged. Local curl initially failed with an untrusted root and succeeded with the [dedicated root file](https://gu-st.ru/content/lending/russian_trusted_root_ca_pem.crt).
- Implementation discovered that the server can omit its issuing CA. Bundle the 2024 issuing certificate alongside the root as `orgp-sub.pem`, obtained from the certificate's AIA URL at `http://nuc-cdp.digital.gov.ru/cdp/subca_ssl_rsa2024.crt`. Verify its signature and validity under the configured root at startup before adding it to the ORGP-only trust pool. Its SHA-256 certificate fingerprint is `2155785036C900DBB5F1BB2A1569C80C55595BD6BF94867A29BBDDBC7D88A3F2`.
- Reuse connections. Give each live lookup a 5-second total budget including at most one retry with jitter for transient network errors, 429 or 5xx. Honor `Retry-After` if it fits, otherwise defer and respect the cooldown. Skip retries on TLS, other 4xx or parse failures. Cap forecast bodies at 1 MiB.
- Require HTTP 200, `success:true` and a present array. Accept `[]`. Ignore extra fields, reject invalid route IDs or times, and report a nonempty wholly malformed array as an upstream error. Interpret the observed wall time in `Europe/Moscow` provisionally. Convert once to absolute instants, sort and drop past arrivals again at use time. Never use an expired cache entry on failure.

### Import and publication

1. On startup read `feed_state`. Import immediately if absent or overdue, then schedule the next run seven days after success. Run one import at a time. Retry a failed run after one hour. Return 503 for directory-dependent calls until the first success, keeping previous data available on later failures.
2. Stream the ZIP to a temporary file with a dedicated 5-minute deadline, compressed and expanded byte limits sized from a real archive, and cleanup on every exit. Open only `stops.txt`, `routes.txt`, `trips.txt` and `stop_times.txt` with `archive/zip` and `encoding/csv`. Read by header, strip the BOM and preserve string IDs.
3. On one pooled connection, bulk-copy rows into temporary staging tables with pgx. Keep only the trip → route and trip → stop keys needed for the join. Derive distinct stop/route pairs in PostgreSQL. Reject missing columns, duplicate primary IDs, orphan references, invalid coordinates and empty datasets. Drop temporary tables on completion or discard the connection on cleanup failure.
4. In a short transaction upsert stops, routes and active pairs. Mark missing pairs inactive, hide them from search and polling, retain referenced rows and report availability for each route on existing patterns. Keep serving the remaining active routes. If none remain, show a warning and skip polling without changing the saved switch. Update `feed_state` and commit together. No live-table truncation. Readers see a complete old or new snapshot. Clear cached forecasts on publication. Roll back on any error.

## 4. Polling, deduplication and delivery

1. Every 30 seconds start a cycle only if the previous one finished. In one query join active patterns, users, intervals, memberships and current stop/route pairs. Match the Moscow weekday bit and `start ≤ local time < end`. Require `last_notified_at` to be null or earlier than today's interval start as an instant. With no matches, make zero ORGP calls.
2. Group by `stop_id`. Fetch once per distinct stop with up to four concurrent lookups. A bounded per-stop map (512 entries, 15-second TTL) shares successful results and in-flight work with `GET /stops/{id}/live`. Never hold the map lock during HTTP. One failed stop must not block others. A retry belongs to the same shared fetch.
3. Index the earliest future arrival per route for that stop. For each pattern independently, take the earliest across its selected, available routes. Break ties by route ID. Trigger only when **0 < arrival − now ≤ notify_before_min × 60 seconds**. Include the pattern name, winning route label, stop and local arrival time.
4. In a short transaction lock the parent pattern as edits do. Recheck the current switch, stop, winning route membership, date, window, lead and forecast freshness. Conditionally update the matching interval's `last_notified_at` only if still unclaimed for this window. Dispatch only after the winning update commits. A disabled, edited-out or deleted match cannot claim. Never hold a lock during network I/O.
5. Send once to each configured channel. In this MVP `last_notified_at` means **dispatch attempted**. A crash after claiming or a provider rejection can lose a reminder. Log per-channel outcomes without secrets. Do not retry ambiguous sends or resend a successful channel.
6. Set expiry to the earliest of arrival, window end and claim time + 150 seconds. Skip expired sends. Use remaining whole seconds for [FCM HTTP v1 Android TTL](https://firebase.google.com/docs/cloud-messaging/customize-messages/setting-message-lifespan) and include an absolute expiry for the client. Use Google OAuth credentials for FCM. For [Telegram sendMessage](https://core.telegram.org/bots/api#sendmessage), check expiry immediately before sending and include the absolute local arrival time. Ordinary bot messages have no equivalent delivery TTL, so offline display can still be late.

## 5. REST contracts

**Anonymous authentication** — On first launch, request a new account with a randomly generated 256-bit bearer credential. Store only its SHA-256 digest in PostgreSQL. Require `Authorization: Bearer <token>` over HTTPS for all endpoints except anonymous registration. Resolve ownership from the credential. The Android client retains the credential securely between launches as the sole exception to its transient application state. Account recovery after loss of the credential is outside the anonymous MVP. Operator provisioning remains available for Telegram and manual testing.

### Authentication and notification destinations

- **POST `/auth/anonymous` → 201** creates an account without a login form or notification destination. Use an empty body or `{}`. The response contains `user_id` and `token`. Return the credential once and send `Cache-Control: no-store`. Limit public signup to 60 requests per minute per backend instance and return 429 with `Retry-After` when exceeded.
- **PUT `/me/fcm-token` → 204** registers or replaces the authenticated account's Android notification destination. Accept `{"fcm_token":"current-device-token"}` or `{"fcm_token":null}` to remove it. Return 409 if the destination belongs to another account. An account with no configured notification destination can manage patterns, but its intervals are ineligible for dispatch.

IDs, coordinates, route labels and times below are illustrative. Use RFC 3339 UTC instants and local `HH:mm` interval strings.

### Directory and live data

- **GET `/routes?q=22`** searches current route numbers and names. **GET `/stops/s1/routes?q=2`** restricts the same search to routes serving the chosen stop.
- **GET `/stops?q=Big&route_id=r7&route_id=r8`** searches stop names. With route filters, return only stops served by every selected route. Omit the filters to browse all active stops.
- All three endpoints query PostgreSQL. Missing or blank `q` browses the entire eligible set. Accept single-digit searches, cap at 80 characters and treat wildcards literally. Sort stops alphabetically and numeric route labels by number (2 before 10), breaking ties by label and stable ID. Apply filters and ordering before pagination.
- Default to `limit=30&offset=0`. Accept limits of 1–100 and nonnegative offsets. Read one extra row to detect another page. Return `next_offset` as the next starting position or null on the last page. Empty results return `{"items":[],"next_offset":null}`.

Example route page for `GET /routes?limit=1`

```json
{
  "items": [{"route_id":"r7","short_name":"223","long_name":"Central Station","route_type":3}],
  "next_offset": 1
}
```

Example stop page for `GET /stops?route_id=r7&route_id=r8`

```json
{"items":[{"stop_id":"s1","name":"Big street","lat":59.935,"lon":30.325}],"next_offset":null}
```

**GET `/stops/s1/live` → 200** returns the observation time and future arrivals ordered by ETA. A valid empty forecast returns `arrivals: []`. Unknown or inactive stops return 404 before an ORGP call.

```json
{"stop_id":"s1","fetched_at":"2026-12-21T05:30:00Z","arrivals":[{"route_id":"r7","arrival_at":"2026-12-21T05:35:00Z"}]}
```

### Patterns

**POST `/patterns` → 201** creates an independent pattern even when its settings match another. Require one trimmed name, one scalar stop ID and nonempty arrays of distinct route IDs, weekdays and valid intervals. Only `active` and `notify_before_min` may be omitted, defaulting to false and 5.

```json
{
  "name": "Job morning",
  "stop_id": "s1",
  "route_ids": ["r7"],
  "intervals": [{"start":"08:30","end":"09:30"}],
  "days_of_week": [1,3],
  "active": true
}
```

**Response** — Return the saved pattern with labels for the home screen so it needs no additional lookup per row. Route availability follows the current directory independently of the user's switch.

```json
{
  "id": 42,
  "name": "Job morning",
  "stop_id": "s1",
  "stop_name": "Big street",
  "routes": [{"route_id":"r7","short_name":"223","available":true}],
  "intervals": [{"start":"08:30","end":"09:30"}],
  "days_of_week": [1,3],
  "notify_before_min": 5,
  "active": true
}
```

- **GET `/patterns` → 200** returns an array of the caller's complete patterns in ID order, including inactive ones. A new user gets `[]`. Load related rows in a bounded number of queries.
- **PATCH `/patterns/42` → 200** accepts only `{"active":false}` or `{"active":true}`. Set the requested state idempotently and return the updated pattern. Always allow switching off. Reject activation if no selected route is available.
- **DELETE `/patterns/42` → 204** removes the pattern and its children. Scope every operation to the authenticated owner. Missing and foreign IDs both return 404.
- **PUT `/patterns/42` → 200** replaces the settings atomically and returns the saved pattern. Supply all writable fields. For example, add another route and an afternoon interval for the same days.

```json
{
  "name": "Job",
  "stop_id": "s1",
  "route_ids": ["r7","r8"],
  "intervals": [{"start":"08:30","end":"09:30"},{"start":"17:00","end":"18:00"}],
  "days_of_week": [1,3],
  "notify_before_min": 5,
  "active": true
}
```

**Errors** — Use stable codes and a field path. Never expose provider responses, credentials or SQL errors.

```json
{"error":{"code":"route_not_at_stop","field":"route_ids","message":"Select routes that serve Big street."}}
```

Use 400 for malformed JSON or query syntax, 401 for invalid credentials, 404 for unknown resources, 422 for invalid selections or schedules, 502 for invalid provider data, 503 for an unavailable directory or upstream throttling, 504 for timeouts and 500 for unexpected internal errors.

## 6. Configuration and deployment

| Environment | Meaning |
|---|---|
| `POSTGRES_DB`, `POSTGRES_USER`, `POSTGRES_PASSWORD` | Compose database initialization. Keep real credentials out of Git. |
| `DATABASE_URL`, `HTTP_ADDR=:8080` | Required pgx connection string using Compose host `db`, and the HTTP listener. |
| `HOST_PORT=8080` | Host-side Compose port. Override when the default port is reserved. |
| `ORGP_CA_FILE=/etc/bus-reminder/orgp-root.pem` | Reviewed CA file for the fixed ORGP host. |
| `POLL_INTERVAL=30s`, `LIVE_CACHE_TTL=15s`, `PUSH_TTL=150s` | Positive durations. Cache TTL shorter than a cycle, push TTL capped at 180 seconds. |
| `FCM_PROJECT_ID`, `GOOGLE_APPLICATION_CREDENTIALS` | FCM project and path to a read-only mounted service account file. |
| `TELEGRAM_BOT_TOKEN` | Secret for Telegram delivery. Configure credentials for every provisioned channel. |

- **`src/backend/Dockerfile`** — Use a pinned Go Alpine builder, download modules from `go.mod` and `go.sum`, and build `./cmd/server` with CGO disabled. A pinned Alpine runtime needs `ca-certificates`, `tzdata`, the binary with embedded migrations, the reviewed PEM, writable temporary space and a non-root user. Keep secrets outside the build context.
- **Root `docker-compose.yml`** — Two services. `db` uses `postgres:16-alpine`, a persistent data volume, internal networking and a `pg_isready` health check. `backend` builds from `./src/backend`, waits for healthy Postgres, mounts credentials read-only and binds `127.0.0.1:8080` locally. Require HTTPS termination before external access. Restart on failure. Log import counts, eligible patterns, distinct stop fetches, provider errors and claims without tokens or chat IDs.

## 7. Ordered MVP milestones

Run Go checks from `src/backend/` and Compose checks from the repository root. Start each milestone with the named failing case, implement the smallest change that passes, then rerun the check. Live checks are opt-in. Keep routine tests offline with fixtures and `httptest`. Use a disposable database for store tests.

- [ ] **1. Server lifecycle and database service.** Test invalid config, failed DB connection and cancellation in `cmd/server/main_test.go`. Run `docker compose up -d db` and `go test ./cmd/server`. Expect a healthy database and clean shutdown.

- [ ] **2. Schema and migration runner.** In `internal/store/migrate_test.go` migrate a disposable PostgreSQL 16 database twice. Run `go test ./internal/store -run TestMigrations`. Expect no duplicate versions. Reject orphan memberships, mismatched stops, bad weekdays and inverted windows. Accept two identical independent patterns.

- [ ] **3. TLS and directory refresh.** Use `internal/orgp/feed_test.go` and `internal/store/directory_test.go`. Run `go test ./internal/orgp ./internal/store` with a tiny ZIP, multiple trips serving one pair, a corrupt ZIP and a removed route. Verify concurrent readers see complete snapshots, removed pairs suppress polling and pattern IDs survive. Import the real feed once and check stop 1357 against its current routes.

- [ ] **4. Directory API.** Run `go test ./internal/api -run TestDirectory` against `internal/api/directory_test.go`. Browse 61 eligible rows with blank search over three pages (30, 30, 1). Check stable ordering, no duplicates or gaps on an unchanged feed, invalid limits, Cyrillic case, numeric sorting, route-first intersection, stop-first filtering, empty results and `Cache-Control: no-store`.

- [ ] **5. Forecast parser, shared cache and live API.** Run `go test -race ./internal/orgp ./internal/api` on a supported development host. In `forecast_test.go` and `cache_test.go` cover empty, malformed, past, timeout and 429 responses. Simultaneous reads of one stop must count one upstream request. During service hours compare authenticated `GET /stops/1357/live` with `curl --cacert orgp-root.pem "https://transport.orgp.spb.ru/Portal/transport/internalapi/forecast/bystop?stopID=1357"` using the reviewed PEM. Match IDs and converted times, allowing for updates.

- [ ] **6. Pattern management.** Run `go test ./internal/api -run TestPatterns` using `internal/api/patterns_test.go`. Round-trip “Job morning”, create an identical copy, toggle one twice and verify the other is unchanged. Test the two-route PUT, rollback on a bad pair, empty lists, overlapping intervals, owner-only reads, 404 across users and 204 on deletion.

- [ ] **7. Polling and claims.** Run `go test -race ./internal/poller ./internal/store`. In `poll_test.go` and `patterns_test.go` use a fixed clock, fake sender and real test DB. Check Monday 08:30 inclusion and 09:30 exclusion, no Tuesday work, Wednesday reactivation, exact lead boundary, disable mid-fetch, two matching routes yielding one send, two intervals yielding two sends, independent duplicate patterns, 100 patterns at two stops producing two fetches, one winner in a claim race and no repeat after a toggle or restart.

- [ ] **8. Delivery and deployment.** In `internal/notify/dispatch_test.go` capture both provider requests, check shortened TTL, expired sends, partial failure and restart after claim. Run `go test ./...`, `go vet ./...`, `docker compose config --quiet` and `docker compose up --build -d`. With test destinations, confirm one message per configured channel across two cycles and a restart, plus persistence after restart.

## 8. Open questions before rollout

1. **ORGP access** — Which URLs, polling limits, credentials and attribution does ORGP authorize for this service? A public GET establishes technical access only.
2. **Forecast semantics** — Confirm zone-less times are always Moscow local, `routeId` matches GTFS `route_id` across transport types, and stop/route pairs distinguish the required direction. Check empty and error responses on real service data. Keep unmatched IDs out of reminders.
3. **Identity** — Automatic anonymous accounts and FCM token refresh are implemented. Account recovery and Telegram chat verification remain future decisions.
4. **Product behavior** — Confirm the five-minute default, shared weekday list, same-day intervals, one reminder for the earliest qualifying route per interval, and delivery to both linked channels. Claiming before send favors avoiding duplicates over retrying a possibly lost reminder.

## Implementation evidence

On 2026-12-20, the opt-in Go integration test downloaded the real GTFS archive over certificate-verified HTTPS and imported it into PostgreSQL 16. It produced 8,796 stops, 548 routes and 27,704 active stop-route pairs. All ten forecast arrivals returned for stop 1357 matched the imported route IDs.

The server, migrations, ORGP client, polling worker, notification adapters and all nine original endpoints are implemented. The Go suite with a disposable PostgreSQL 16 database, Linux race tests for the forecast client and poller, `go vet ./...`, native build, Docker image build and Compose smoke test passed. The Compose test created and listed a pattern with bearer authentication across a backend restart. Notification provider requests were verified against test HTTP servers. Actual push delivery requires user-provided FCM or Telegram credentials and a destination.

Anonymous registration and authenticated FCM destination management extend the API to eleven endpoints. PostgreSQL integration tests verify unique credentials, hashed storage, account isolation, token registration and removal, and reuse of the credential after reinitializing the HTTP server.
