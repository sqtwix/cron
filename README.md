# cron — Bus Reminder

The Go backend stores transport data and user patterns in PostgreSQL, refreshes the Saint Petersburg GTFS directory weekly, and sends reminders through FCM or Telegram.

## Run locally

1. Copy `.env.example` to `.env`. Change the database password in both `POSTGRES_PASSWORD` and `DATABASE_URL`. URL-encode special characters in the connection string.
2. Configure a notification provider. For FCM, place the service account JSON under the ignored `secrets/` directory and set `FCM_PROJECT_ID` and `GOOGLE_APPLICATION_CREDENTIALS=/run/secrets/firebase.json`. Ensure the container user can read the file. For Telegram, set `TELEGRAM_BOT_TOKEN`.
3. From the repository root, run:

```sh
docker compose up --build -d
docker compose logs -f backend
```

The API listens on `127.0.0.1:8080` by default. Set `HOST_PORT` in `.env` if the port is reserved or in use. Initial directory import can take several minutes. Directory requests return 503 until the first successful import. The backend serves the previous catalog if a subsequent import fails.

The bundled Минцифры root and 2024 intermediate are used exclusively by the ORGP client. The intermediate is verified against the configured root at startup because ORGP can omit it from the server chain. The client requires normal certificate and hostname verification. See [the implementation plan](docs/superpowers/plans/2026-12-20-bus-reminder-backend.md) for source details and ORGP access conditions. Confirm access and permitted polling limits before ongoing operation.

## Anonymous authentication

On first launch the Android client calls `POST /auth/anonymous` without authorization or a request body. The response contains a new user ID and a random bearer credential. Store the credential securely on the device and reuse it for future requests. All patterns stay on the backend. Removing the credential creates a new identity on the next registration.

```sh
curl -X POST "http://127.0.0.1:8080/auth/anonymous"
```

The server returns HTTP 201 and JSON containing `user_id` and `token`. Store the token immediately. Account creation is limited to 60 requests per minute across the backend instance. Subsequent authenticated requests use the `Authorization: Bearer <token>` header.

Register the FCM token after creating the account, and repeat this request whenever FCM issues a replacement. Use a JSON null value to remove the destination.

```sh
curl -X PUT -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"fcm_token":"YOUR_FCM_TOKEN"}' "http://127.0.0.1:8080/me/fcm-token"
```

Successful destination updates return HTTP 204. A destination already registered to another account returns HTTP 409.

## Provision a Telegram or test user

For Telegram or manual testing, set `PROVISION_TELEGRAM_CHAT_ID` or `PROVISION_FCM_TOKEN` in your shell environment, then run:

```sh
docker compose run --rm -e PROVISION_TELEGRAM_CHAT_ID -e PROVISION_FCM_TOKEN backend provision
```

Save the generated bearer token securely. PostgreSQL keeps its hash. Telegram account linking is a future API decision.

Configure the corresponding sender before expecting reminders. If no sender is configured, the API remains available and the poller leaves notification state unchanged. FCM uses data messages containing a title, body and absolute expiry for the future Android receiver.

## API example

Set `TOKEN` in the shell to the account's bearer token. Use the returned route and stop IDs when creating patterns.

```sh
curl -H "Authorization: Bearer $TOKEN" "http://127.0.0.1:8080/routes?q=223"
curl -H "Authorization: Bearer $TOKEN" "http://127.0.0.1:8080/patterns"
```

The [plan](docs/superpowers/plans/2026-12-20-bus-reminder-backend.md) documents the endpoints and pattern payloads. For access from a mobile device, deploy behind HTTPS.

## Development checks

Run from `src/backend/` with Go 1.26 or later.

```sh
go test ./...
go vet ./...
go build ./cmd/server
```

Set `TEST_DATABASE_URL` to a disposable PostgreSQL 16 database to include the integration test. It creates and drops an isolated test schema. Forecast and notification unit tests run without external provider access.

An opt-in live test downloads the real GTFS archive and checks route ID mapping for stop 1357. Set `TEST_LIVE_ORGP=1` together with `TEST_DATABASE_URL` and run `go test -v ./internal/api -run TestLiveORGP -timeout 7m`.
