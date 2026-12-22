# AGENTS.md — Musitify

## What is this

Go backend for a music library sync service. Syncs songs, playlists, and user actions between client devices and a PostgreSQL database. Users have username/password accounts. Each logged-in device holds its own bearer token, and many devices can share one account.

The project was rewritten from Spring Boot to Go. The previous Java implementation is in git history (commit `960295b`) and is the reference for sync behavior.

## Commands

```bash
go build ./...                 # build
go vet ./...                   # static checks
go test ./...                  # tests; Postgres tests are skipped unless MUSITIFY_TEST_DATABASE_URL is set
MUSITIFY_TEST_DATABASE_URL=postgres://...?sslmode=disable go test -race ./...   # full suite against a throwaway DB
docker compose up -d           # starts postgres on host port 5656 -> container 5432
DATABASE_URL=postgres://... go run ./cmd/musitify   # run the server (migrations run on startup)
```

CI: `.github/workflows/ci.yml` runs build, vet and `go test -race ./...` against a Postgres 16 service (with `MUSITIFY_TEST_DATABASE_URL` set) on every push and PR.

## Stack

- Go 1.25 (`GOTOOLCHAIN=local`; newer goose versions need Go 1.26, so goose stays on v3.27.x), standard library `net/http` (no router dependency)
- PostgreSQL 16 via `pgx/v5` (`pgxpool`)
- Migrations: `goose` (library mode, `goose.NewProvider` with a session locker so concurrent instances don't migrate at once), SQL files embedded from `internal/store/migrations/`
- Passwords: argon2id (`golang.org/x/crypto/argon2`)

## Architecture

```text
cmd/musitify/main.go      # Entry point: UTC, config, DB open + migrate, routes, graceful shutdown, hourly expired-session cleanup
internal/
├── config/               # Env config: DATABASE_URL (required), ADDR, ALLOW_SIGNUP, TRUST_PROXY
├── auth/                 # Accounts, per-device sessions, password hashing, login rate limiter, Identity in context
├── handler/              # HTTP: handler.go (Register, auth middleware, JSON errors), auth.go, library.go (sync/actions), logging.go
├── service/              # Sync logic + actions engine (applies pushed actions to the library)
├── store/                # Postgres: postgres.go (Open/Migrate), postgres_auth.go (AuthRepository), library.go (Repository via (*Postgres).Library())
│   ├── migrations/       # goose SQL migrations (00001_auth, 00002_library, ...)
│   └── storetest/        # In-memory AuthRepository for tests
├── model/                # DB entities and wire DTOs (model.go library, auth.go auth)
└── normalize/            # Song title normalizer (strips noise, extracts version tags)
deploy/                   # EC2 stack: compose.yaml (caddy + app + postgres), Caddyfile, .env.example
Dockerfile                # Multi-stage build -> distroless image
```

## Key gotchas

- **API docs**: endpoint contracts for the frontend live in `README.md`, and client-side auth behaviour lives in `docs/auth-client-guide.md`. Keep both in sync when changing handlers, DTOs or auth rules. Library endpoints keep the legacy mixed snake_case/camelCase names and plain-text errors. Auth endpoints are snake_case with JSON `{"error": ...}` errors.
- **Identity comes from the token only.** Protected handlers must use `identity(r)` (user + device). Never trust `device_id`/`deviceId`/user fields from bodies. The library handlers overwrite `req.DeviceID` with the token's device.
- **Ownership**: playlist IDs are global, client-generated UUIDs. Action UUIDs are unique **per user** (`UNIQUE(user_id, uuid)`); a duplicate within an account is silently ignored. Any lookup or write on user data must be scoped by the caller's user ID (e.g. `GetPlaylistByID(ctx, userID, id)`).
- **Songs** are global and canonical by `url`, with first-writer-wins `title`/`artist`. If a client's song ID differs from the canonical one, it is stored as a per-user alias in `song_aliases` (upsert: the latest mapping wins). Resolve every song reference from a client with `ResolveSongIDs`: a canonical id with a `user_songs` row for this user wins, then the user's alias, then the id as is. `GET /sync` returns canonical IDs (read in one `WithReadTx` REPEATABLE READ snapshot).
- **Write serialization**: pushes and bootstrap take a per-user `pg_advisory_xact_lock` (`LockUser`) inside their transaction, so a user's action ids commit in order and the `lastFetchedActionId` cursor never skips rows. Each pushed action is applied in its own savepoint. Engine errors wrapping `errSkip` (`skipf`: missing/invalid fields, unknown target, name clash) are logged and the action stays stored but unapplied; **any other error (DB/infrastructure) fails the whole push** (500, nothing stored) so the client retries. New semantic failures in the engine must use `skipf`, never `errors.New`. Song inserts happen in url order (`ensureSongs`) to limit deadlocks.
- **LWW invariant**: every non-stale action advances the target row's `last_modified` to its `createdAt`, even when it is redundant (like of a liked song, delete of a deleted playlist, ...). Otherwise an older opposite action arriving later would win.
- **Input validation**: everything stored must be valid UTF-8 without NUL bytes and within the caps in `internal/service/service.go` (`MaxIDLen` 128, `MaxURLLen` 2048, `MaxTextLen` 512, positions fit INT). Request fields are rejected with 400; payload-derived fields make the action a skip. Otherwise Postgres rejects the value on every retry.
- **Tokens**: `mus_` + 32 random bytes. Only their SHA-256 is stored (`devices.token_hash`). Sessions expire after 90 days without use (the expiry is extended at most hourly). The `(user_id, device_id)` pair is unique, so logging in again replaces that device's token.
- **Rate limiting** is in memory (single instance). Behind Caddy set `TRUST_PROXY=true`, otherwise every client looks like the proxy's IP.
- **Schema changes**: add a new numbered goose file in `internal/store/migrations/`. Never edit an applied one.
- **00003 Down is lossy**: it drops `song_aliases` and restores global `UNIQUE (uuid)` on `user_actions` and `UNIQUE (user_id, name)` on `playlists`, which fails once two accounts share an action uuid or a user has a deleted playlist with a reused name. Deduplicate manually before rolling back past 00003 (see the note in `00004`).
- **Port mapping**: Postgres runs on container port 5432, mapped to host port **5656**. Running the server on the host means `DATABASE_URL` should point at `localhost:5656`.
- **UTC**: all timestamps are millis-since-epoch.
- **DB schema diagram**: see `docs/db-schema.png` (predates the auth tables and the `00003` changes: `song_aliases`, per-user action UUIDs, partial unique index on active playlist names, user FKs).
