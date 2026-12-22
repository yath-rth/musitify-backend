# AGENTS.md — Musitify

## What is this

Go backend for a music library sync service. Syncs songs, playlists, and user actions between a mobile client and a PostgreSQL database. Early-stage — no authentication (user ID will be hardcoded as `"Yatharth"`).

The project was rewritten from Spring Boot to Go. Right now only the skeleton exists: packages are stubs and no endpoint is implemented yet. The previous Java implementation is in git history (commit `960295b`) and is the reference for behavior.

## Commands

```bash
go build ./...                 # build
go vet ./...                   # static checks
go test ./...                  # tests (none yet)
docker compose up -d           # starts postgres on host port 5656 -> container 5432
go run ./cmd/musitify          # run the server
```

No CI workflows exist.

## Stack

- Go 1.25, standard library `net/http` (no router dependency)
- PostgreSQL 16 (driver not chosen yet; `pgx` is the usual choice)

## Architecture

```text
cmd/musitify/main.go      # Entry point. Sets time.Local to UTC, loads config, starts HTTP server.
internal/
├── config/               # Env-based config: ADDR (default 0.0.0.0:8080), DATABASE_URL
├── handler/              # HTTP handlers: POST /sync/bootstrap, GET /sync, GET /actions, POST /actions
├── service/              # Sync logic + actions engine (applies pushed actions to the library)
├── store/                # Postgres data access
├── model/                # DB entities and wire DTOs
└── normalize/            # Song title normalizer (strips noise, extracts version tags)
Desktop App/              # Separate Kotlin desktop client (own Gradle build, own AGENTS.md)
```

## Key gotchas

- **API docs** — endpoint contracts for the frontend live in `README.md`. Keep it in sync when changing handlers or DTOs; the Go port must keep the same JSON field names (mixed snake_case/camelCase).
- **Port mapping** — Postgres runs on container port 5432, mapped to host port **5656**. Running the server on the host means `DATABASE_URL` should point at `localhost:5656`.
- **UTC** — all timestamps are millis-since-epoch.
- **DB schema diagram** — see `docs/db-schema.png`.
