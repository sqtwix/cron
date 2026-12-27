# AGENTS.md

Guidelines for AI coding agents working on the **Bus Reminder** project — a lightweight, "set-and-forget" morning transit notification service.

## 1. Core Principles

- **KISS (Keep It Simple, Stupid):** Prefer the simplest solution that works. Do not introduce microservices, message brokers (Kafka/RabbitMQ), Redis, or heavy abstractions unless explicitly requested.
- **DRY (Don't Repeat Yourself):** Share ETA comparisons, interval checks and the ORGP HTTP client. Deduplicate upstream polling by `stop_id` across all users and patterns. Keep each pattern's notification state independent.
- **Lightweight first:** Keep dependencies, Docker image size, memory footprint, and APK size minimal. Favor standard library features over third-party packages whenever practical.
- **Clean code:** Write small, focused functions with clear names, explicit error handling, and flat control flow. No dead code, speculative helpers, or unnecessary boilerplate.

## 2. Project Stack & Architecture

- **Backend:** Go + PostgreSQL (`postgres:16-alpine`), deployed via Docker Compose.
- **Data source:** Saint Petersburg ORGP (`transport.orgp.spb.ru`) accessed **directly** via HTTP (do **not** use unofficial Node wrappers like `borapop/orgp`).
  - Static directory: `feed.zip` (GTFS), synced weekly into Postgres (`stops`, `routes`, `route_stops`).
  - Live data: GTFS-Realtime `/vehicle` protobuf and/or ORGP stop forecast JSON endpoint.
  - Note: ORGP requires handling the Russian trusted root CA certificate in the Linux container.
- **Android client:** Thin Kotlin + Jetpack Compose UI. Display API results, submit pattern edits and receive FCM pushes. Keep transient screen state in memory. The authentication credential is the only persistent client application state. Do not cache API responses on disk or queue offline writes.
- **Authentication:** Automatically create an anonymous account on the first app launch. Keep the server-issued bearer credential securely on the device and reuse it on subsequent launches. PostgreSQL stores only its hash. No login form, password, phone number or personal identifier is required. All pattern operations use the authenticated user ID. Register and refresh the FCM destination separately.
- **iOS / alternative client:** Telegram bot wired to the same backend API and notification dispatcher.

Later project will get other APIs for other cities.

## 3. Pattern and directory rules

- The **pattern** is the main user-facing object. Each pattern has **one display name, one active switch and exactly one stop**. The home screen shows a list of patterns with their names, selected route labels and switches. Keep inactive patterns visible and editable.
- Each pattern belongs to one user. Support one or more routes, time intervals and weekdays. Apply the selected weekdays to all intervals in that pattern. Independent patterns may share any or all settings. Identify them by ID and never merge them by name, route, stop or schedule.
- Treat selected routes as alternatives. Send at most one reminder per pattern, interval and local date. Toggling the pattern must preserve its settings and notification history.
- Support choosing routes before a stop or starting with a stop. Every selected route must serve the chosen stop. Use GTFS IDs as keys and human-readable labels for display. Validate current route/stop membership on the server.
- Persist all application data on the backend in PostgreSQL. Keep weekly GTFS imports, forecast caching, polling, schedule evaluation and notification delivery on the server. A failed import must leave the previous directory available.
- Search, filter, sort and paginate routes and stops on the backend. Empty search lets users browse the entire eligible list page by page. Fetch only the pages needed on screen. Keep weekday selection in calendar order, Monday through Sunday. Use Moscow local time for schedules.

## 4. Repository Layout (Expected)

```text
/src/backend
  /cmd/server       # Entrypoint, wiring, graceful shutdown
  /internal/api     # HTTP handlers (thin: validate, call service, write JSON)
  /internal/orgp    # ORGP HTTP client, TLS/CA config, GTFS zip & realtime parsers
  /internal/poller  # Scheduled worker: active-window query, stop_id dedup, trigger logic
  /internal/notify  # Notification dispatcher (FCM, Telegram)
  /internal/store   # PostgreSQL queries (pgx), migrations
/src/cron_android_client  # Existing Kotlin + Jetpack Compose client
docker-compose.yml  # Backend + postgres:16-alpine
```
