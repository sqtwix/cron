# AGENTS.md

Guidelines for AI coding agents working on the **Bus Reminder** project — a lightweight, "set-and-forget" morning transit notification service.

## 1. Core Principles

- **KISS (Keep It Simple, Stupid):** Prefer the simplest solution that works. Do not introduce microservices, message brokers (Kafka/RabbitMQ), Redis, or heavy abstractions unless explicitly requested.
- **DRY (Don't Repeat Yourself):** Share common logic (e.g., ETA comparison, alert-window checks, ORGP HTTP client). Avoid duplicating transit API calls — always deduplicate polling by `stop_id`.
- **Lightweight first:** Keep dependencies, Docker image size, memory footprint, and APK size minimal. Favor standard library features over third-party packages whenever practical.
- **Clean code:** Write small, focused functions with clear names, explicit error handling, and flat control flow. No dead code, speculative helpers, or unnecessary boilerplate.

## 2. Project Stack & Architecture

- **Backend:** Go + PostgreSQL (`postgres:16-alpine`), deployed via Docker Compose.
- **Data source:** Saint Petersburg ORGP (`transport.orgp.spb.ru`) accessed **directly** via HTTP (do **not** use unofficial Node wrappers like `borapop/orgp`).
  - Static directory: `feed.zip` (GTFS), synced weekly into Postgres (`stops`, `routes`, `route_stops`).
  - Live data: GTFS-Realtime `/vehicle` protobuf and/or ORGP stop forecast JSON endpoint.
  - Note: ORGP requires handling the Russian trusted root CA certificate in the Linux container.
- **Android client:** Kotlin + Jetpack Compose (thin client only — UI for configuring alerts and receiving FCM push notifications).
- **iOS / alternative client:** Telegram bot wired to the same backend API and notification dispatcher.

Later project will get other APIs for other cities.

## 3. Repository Layout (Expected)

```text
/backend
  /cmd/server       # Entrypoint, wiring, graceful shutdown
  /internal/api     # HTTP handlers (thin: validate, call service, write JSON)
  /internal/orgp    # ORGP HTTP client, TLS/CA config, GTFS zip & realtime parsers
  /internal/poller  # Scheduled worker: active-window query, stop_id dedup, trigger logic
  /internal/notify  # Notification dispatcher (FCM, Telegram)
  /internal/store   # PostgreSQL queries (pgx), migrations
/android            # Thin Kotlin + Jetpack Compose client
docker-compose.yml  # Backend + postgres:16-alpine