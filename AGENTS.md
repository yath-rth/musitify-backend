# AGENTS.md — Musitify

## What is this

Spring Boot backend for a music library sync service. Syncs songs, playlists, and user actions between a mobile client and a PostgreSQL database. Early-stage — no authentication (user ID is hardcoded as `"Yatharth"` in controllers).

## Commands

```bash
# Build (no Docker needed)
./gradlew build          # Linux/macOS
gradlew.bat build        # Windows

# Run tests
./gradlew test

# Run app (needs Postgres — use Docker Compose first)
docker compose up -d     # starts postgres on host port 5656 -> container 5432
./gradlew bootRun        # then start the app

# Single test class
./gradlew test --tests "org.yatharth.musitify.MusitifyApplicationTests"
```

No lint, formatter, or typecheck tools are configured. No CI workflows exist.

## Stack

- Java 17, Spring Boot 4.1.0, Gradle 9.5.1
- Spring Data JPA + Hibernate + PostgreSQL 16
- Lombok (compile-only — `@Data`, `@Builder`, `@AllArgsConstructor`, `@NoArgsConstructor` on all entities/models)
- Spring Boot Docker Compose dev-services integration
- JUnit 5 (JUnit Platform)

## Architecture

Single-module Gradle project, standard Spring Boot layout:

```
src/main/java/org/yatharth/musitify/
├── MusitifyApplication.java          # Entry point. Sets JVM timezone to UTC.
├── controller/
│   ├── SyncController.java           # POST /sync/bootstrap, GET /sync
│   └── ActionController.java         # GET /actions, POST /actions
├── service/
│   ├── SyncService.java              # Core sync logic (bootstrap + fetch library)
│   └── ActionsEngine.java            # Applies pushed user actions to the stored library
├── data/
│   ├── entity/                       # JPA entities (Song, Playlist, User, etc.)
│   └── repository/                   # Spring Data JPA repositories
├── model/                            # DTOs sent over the wire (MSong, MPlaylist, etc.)
│   └── payload/                      # Request/response wrapper DTOs
└── util/
    └── SongNormalizer.java           # Normalizes song titles (strips noise, extracts version tags)
```

## Key gotchas

- **`ddl-auto=update`** — Hibernate updates the schema on startup; data persists across restarts.
- **API docs** — endpoint contracts for the frontend live in `README.md`. Keep it in sync when changing controllers or DTOs.
- **Hardcoded user ID** — `"Yatharth"` is hardcoded in `SyncController` and `ActionController`. No auth exists yet.
- **Port mapping** — Postgres runs on container port 5432, mapped to host port **5656** (not 5432). The app connects to `postgres:5432` (Docker network), so `bootRun` outside Docker uses `localhost:5656` if you reconfigure the URL — but Docker Compose dev-services should handle this.
- **UTC timezone** — `MusitifyApplication.main()` sets `TimeZone.setDefault(UTC)` at startup. All timestamps are millis-since-epoch.
- **DB schema diagram** — see `docs/db-schema.png`.
