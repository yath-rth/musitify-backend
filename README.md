# Musitify — Backend API

REST API for syncing a user's music library (liked songs, playlists, playlist contents) between client devices and the server.

- **Base URL (dev):** `http://<host>:8080`
  - Android device over USB: run `adb reverse tcp:8080 tcp:8080`, then use `http://localhost:8080`
  - Android emulator: `http://10.0.2.2:8080`
  - Same Wi-Fi: `http://<laptop-ip>:8080`
- **Content type:** all request bodies are JSON (`Content-Type: application/json`).
- **Auth:** username + password accounts. Each logged-in device gets its own bearer token; send `Authorization: Bearer <token>` on every endpoint except signup and login. See [Authentication](#authentication) and the client implementation guide [`docs/auth-client-guide.md`](docs/auth-client-guide.md).
- **Timestamps:** every timestamp is a `long` in **milliseconds since Unix epoch (UTC)**.
- **IDs:** songs, playlists, and actions use **client-generated UUID strings**. Songs are shared across accounts and identified by `url`, so the server may store a song under a different ID than the one you sent. See [Song IDs](#song-ids).
- **Field naming varies between payloads.** Some use `snake_case` and some use `camelCase`. Use the exact names shown below.

---

## Endpoint summary

| Method | Path               | Purpose                                                | Response                 |
|--------|--------------------|--------------------------------------------------------|--------------------------|
| POST   | `/auth/signup`     | Create an account and log this device in (no token)    | JSON `AuthResponse`      |
| POST   | `/auth/login`      | Log this device in to an existing account (no token)   | JSON `AuthResponse`      |
| GET    | `/auth/me`         | Who am I (user + device of the token)                  | JSON                     |
| POST   | `/auth/logout`     | Revoke this device's token                             | 204                      |
| GET    | `/auth/devices`    | List the account's logged-in devices                   | JSON `{ devices: [...] }`|
| DELETE | `/auth/devices/{deviceId}` | Log out one device (any of your own)           | 204                      |
| POST   | `/auth/password`   | Change password; logs out every other device           | 204                      |
| POST   | `/sync/bootstrap`  | Upload a device's entire library (first sync)          | plain text               |
| GET    | `/sync`            | Download the user's entire library from the server     | JSON `FetchLibrary`      |
| POST   | `/actions`         | Push a batch of user actions (like, create playlist…)  | plain text               |
| GET    | `/actions`         | Pull actions recorded after a given cursor             | JSON `{ actions: [...] }`|

---

## Authentication

An **account** is a username + password. A **device** is one app install, identified by a stable `device_id` the client generates once (e.g. a UUID saved in local settings). Any number of devices can log in to the same account; each gets its **own token**, and all of them see the same library.

- Send the token on every request except signup/login: `Authorization: Bearer mus_…`.
- The server takes the **user and the device from the token**. The `device_id` / `deviceId` fields in sync bodies are ignored (kept only for compatibility).
- Tokens expire after **90 days without use**. Any authenticated request extends the expiry (checked at most once an hour). On `401`, drop the token and log in again.
- Logging in again with the same `device_id` replaces that device's old token.
- Every protected endpoint returns `401` JSON `{"error": "missing, invalid or expired token"}` with a `WWW-Authenticate: Bearer` header when the token is missing, wrong, revoked or expired.
- Auth endpoints use **snake_case** JSON and report errors as JSON `{"error": "…"}`.

### `POST /auth/signup` and `POST /auth/login`
**Request body** (same for both)
```json
{ "username": "yatharth", "password": "…", "device_id": "3f6a…", "device_name": "Pixel 7" }
```
| Field         | Rules |
|---------------|-------|
| `username`    | 3–32 chars: letters, digits, `_` `-` `.`. Unique **case-insensitively**; login is case-insensitive too. |
| `password`    | 8+ characters (max 256 bytes). |
| `device_id`   | Required. 1–128 chars, no spaces. Stable per install. |
| `device_name` | Optional label shown in the device list (max 64 chars). Defaults to `device_id`. |

**Response** — `201` (signup) / `200` (login), `AuthResponse`:
```json
{
  "token": "mus_Xq3…",
  "token_type": "Bearer",
  "expires_at": 1737619200000,
  "user_id": "0b7c…",
  "username": "yatharth",
  "device_id": "3f6a…"
}
```
The token is shown **only once**; store it securely on the device (e.g. EncryptedSharedPreferences).

| Status | When |
|--------|------|
| 400    | Invalid body or field (message says which) |
| 401    | Login: wrong username or password (same message for both) |
| 403    | Signup is disabled on this server (`ALLOW_SIGNUP=false`) |
| 409    | Signup: username already taken |
| 429    | Too many attempts. Wait `Retry-After` seconds. Limits per 15 minutes: 10 failed logins per username + IP, 100 failed logins per username from any IP, and 20 failed logins (or signups; every signup counts) per IP (IPv6: per `/64`). Attempts are counted when they start, so parallel requests can't exceed the limits. A successful login doesn't count and resets the username + IP counter. See [`docs/auth-client-guide.md`](docs/auth-client-guide.md) §10. |
| 503    | `{"error": "request cancelled"}`: the request was cancelled or timed out on the server (usually because the client gave up first) |

### `GET /auth/me`
`200` → `{ "user_id": "…", "username": "yatharth", "device_id": "3f6a…" }`

### `POST /auth/logout`
Revokes the calling device's token. `204`, no body.

### `GET /auth/devices`
```json
{ "devices": [ { "device_id": "3f6a…", "name": "Pixel 7", "created_at": 1729843200000, "last_seen_at": 1729843200000, "expires_at": 1737619200000, "current": true } ] }
```
Sorted by `last_seen_at` (newest first). `current` marks the device making the request. `created_at` is the time of that device's latest login.

### `DELETE /auth/devices/{deviceId}`
Logs that device out (it may be the calling device). `204`, or `404` if the account has no such device.

### `POST /auth/password`
```json
{ "current_password": "…", "new_password": "…" }
```
`204` on success: the calling device stays logged in, **every other device is logged out**. `401` if `current_password` is wrong, `400` if the new password is invalid, `429` when rate-limited (same limits as login, counted separately per account; failures also count toward the per-IP limit).

---

## Data models

### Song
```json
{
  "id": "6f1c2a0e-…",
  "title": "Bohemian Rhapsody",
  "artist": "Queen",
  "url": "https://…",
  "downloaded_at": 1729843200000
}
```
| Field           | Type   | Notes                                                        |
|-----------------|--------|--------------------------------------------------------------|
| `id`            | string | UUID                                                         |
| `title`         | string |                                                              |
| `artist`        | string |                                                              |
| `url`           | string | **Unique across the server.** Two songs with the same URL count as the same song (see [Song IDs](#song-ids)). |
| `downloaded_at` | long   | When the user added or downloaded it (ms). May be `null`.    |

### Song IDs
Songs are global and **canonical by `url`**. When you send a song (bootstrap or `SONG_LIKED`) the server:
1. reuses the existing song if one with that `url` exists, otherwise
2. creates it with your ID, or with a **new random UUID** if your ID is already used by a song with a different `url`.

If the canonical ID differs from yours, the server remembers your ID as an **alias for your account** (if you later send the same ID for a different `url`, the newest mapping replaces the old one). Later references from your account (`SONG_UNLIKED`, `SONG_ADDED_TO_PLAYLIST`, `SONG_REMOVED_FROM_PLAYLIST`, `PLAYLIST_SONG_REORDERED`, bootstrap `playlist_songs`) may keep using your own ID. A song ID you send is resolved in this order: (1) a canonical ID of a song in your library (liked now or before), (2) your alias, (3) the ID as is. So if one of your own IDs happens to equal the canonical ID of another song in your library, the canonical song wins; adopting the canonical IDs avoids that ambiguity. `GET /sync` always returns **canonical IDs**: match songs by `url` and adopt the server's ID.

**Song metadata is first-writer-wins.** Because songs are shared across accounts, `title` and `artist` are stored once, by whichever account first sent that `url`; later bootstraps or likes with different `title`/`artist` don't change them. `GET /sync` returns the stored values. This is a deliberate trade-off (one canonical row per url, no per-account metadata). Pulled actions (`GET /actions`) are returned exactly as pushed, so their `songUuid` is the pushing device's ID; resolve it by the `url` in the `SONG_LIKED` payload or via `GET /sync`.

### Playlist
```json
{ "id": "a3b9…", "name": "Gym", "created_on": 1729843200000 }
```

### PlaylistSong (a song placed inside a playlist)
```json
{ "playlist_id": "a3b9…", "song_id": "6f1c…", "position": 0, "added_on": 1729843200000 }
```
| Field         | Type   | Notes                     |
|---------------|--------|---------------------------|
| `playlist_id` | string | Playlist UUID             |
| `song_id`     | string | Song UUID                 |
| `position`    | int    | Order inside the playlist |
| `added_on`    | long   | ms                        |

### UserAction
```json
{
  "localId": 0,
  "actionUuid": "c71e…",
  "type": "SONG_LIKED",
  "songUuid": "6f1c…",
  "playlistUuid": null,
  "payload": "{\"url\":\"https://…\",\"title\":\"…\",\"artist\":\"…\",\"downloaded_at\":1729843200000}",
  "createdAt": 1729843200000
}
```
| Field          | Type           | Notes |
|----------------|----------------|-------|
| `localId`      | int            | **Server-assigned sequence number.** It is ignored when you push actions. When you pull, use it as the sync cursor (see `GET /actions`). |
| `actionUuid`   | string         | Client-generated UUID, 1–128 chars. **Unique per account.** Pushing an `actionUuid` the account already has is ignored (safe retries). |
| `type`         | string (enum)  | Required. See [Action types](#action-types). |
| `songUuid`     | string \| null | Song this action targets, if any. |
| `playlistUuid` | string \| null | Playlist this action targets, if any. |
| `payload`      | string \| null | **A JSON object encoded as a string** (not a nested object). Its contents depend on `type`. Max 64 KiB. |
| `createdAt`    | long           | Required, `> 0`. When the user performed the action on the device (ms). The server uses it to resolve conflicts, so send the time the action happened, not the time it was sent. |

---

## Action types

The server applies each pushed action to the user's stored library. Fields marked required must be present (strings non-empty), or the action is stored but not applied. The same applies to payload strings that can't be stored: a NUL character (`\u0000`), `url` over 2048 bytes, or `title`/`artist`/`name` over 512 bytes, and a `position` outside the 32-bit integer range.

| `type`                       | `songUuid` | `playlistUuid` | `payload` (stringified JSON)                                                        | Effect |
|------------------------------|:----------:|:--------------:|-------------------------------------------------------------------------------------|--------|
| `SONG_LIKED`                 | required   | –              | `{"url": str, "title": str, "artist": str, "downloaded_at": long}` (all required)    | Adds the song to the user's liked songs. Creates the song on the server if its `url` is new. |
| `SONG_UNLIKED`               | required   | –              | not needed                                                                          | Removes the song from liked songs (soft delete). |
| `PLAYLIST_CREATED`           | –          | required       | `{"name": str, "created_at": long}` (both required)                                  | Creates a playlist. Names are unique among the user's **non-deleted** playlists, so a deleted playlist's name can be reused. Re-sending it for a deleted playlist (same `playlistUuid`) restores it. |
| `PLAYLIST_DELETED`           | –          | required       | not needed                                                                          | Deletes the playlist (soft delete). |
| `SONG_ADDED_TO_PLAYLIST`     | required   | required       | `{"position": int}` (required)                                                       | Adds the song to the playlist at `position`. Skipped if the playlist is deleted or the song is not in the user's liked songs. |
| `SONG_REMOVED_FROM_PLAYLIST` | required   | required       | not needed                                                                          | Removes the song from the playlist (soft delete). |
| `PLAYLIST_SONG_REORDERED`    | required   | required       | `{"position": int}` (required)                                                       | Sets the song's `position` in the playlist. Only that row changes; send one action per moved song. Skipped if the playlist is deleted or the song is not (or no longer) in it. |
| `PLAYLIST_RENAMED`           | –          | required       | –                                                                                   | **Not supported yet.** Pushing it is rejected with `400` (unknown type). |

**Conflict rule (last write wins):** an unlike, delete, or remove is applied only if its `createdAt` is newer than the record's last change. Liking, creating, or adding something that was previously removed restores it, if that action is at least as new. A reorder is applied if it is at least as new as the playlist row's last change. A **redundant** action (liking an already-liked song, unliking an unliked one, creating an existing playlist, deleting a deleted one, adding a song already in the playlist, removing a removed one) changes nothing visible but still counts as the record's latest change when it is newer, so an older opposite action that arrives later loses (e.g. like@1, like@5, then a late unlike@3: the song stays liked).

**Notes:**
- **Liking a song whose `url` already exists on the server:** the server reuses the existing song's ID, not the `songUuid` you sent, and remembers your ID as an alias (see [Song IDs](#song-ids)). Use `GET /sync` to get the server's ID.
- **Creating a playlist whose name is already used by another non-deleted playlist**, re-creating an existing (non-deleted) playlist, using a `playlistUuid` that belongs to another account, or **adding a song that is already in the playlist**, is ignored. The response is still `200`.

---

## Endpoints

### `POST /sync/bootstrap`
Uploads a device's whole library in one call. Use it **once**, when a user who used the app offline creates an account. After that, use `/actions` for incremental changes.

**Request body**
```json
{
  "device_id": "pixel-7-abc",
  "songs": [ { "id": "…", "title": "…", "artist": "…", "url": "…", "downloaded_at": 1729843200000 } ],
  "playlists": [ { "id": "…", "name": "Gym", "created_on": 1729843200000 } ],
  "playlist_songs": [ { "playlist_id": "…", "song_id": "…", "position": 0, "added_on": 1729843200000 } ]
}
```
`songs`, `playlists`, and `playlist_songs` are each optional (omit or send `null`). `device_id` is ignored (the token identifies the device).

Rules:
- `songs[].id` and `songs[].url` are required. Songs are matched by `url` (see [Song IDs](#song-ids)), so songs other accounts already have are fine. Existing songs keep their stored `title`/`artist` (first writer wins).
- String limits (`400` otherwise): no NUL characters and valid UTF-8 in every string; IDs (`songs[].id`, `playlists[].id`, `playlist_songs[].playlist_id`/`song_id`) at most 128 bytes, `url` at most 2048 bytes, `title`/`artist`/`name` at most 512 bytes; `position` must fit a 32-bit integer.
- `playlists[].id` and `playlists[].name` are required. A playlist ID this account already has is skipped. An ID owned by **another account**, or a name already used by a **different** non-deleted playlist of this account, is a `409`.
- Every `playlist_songs[]` row must reference a playlist of **this account** (in the same request or already stored) and a song in this account's library that is **not unliked** (in the same request, by your ID or the canonical one, or already stored and still liked); otherwise `400`. This is the same rule as `SONG_ADDED_TO_PLAYLIST`.
- **Idempotent:** rows that already exist are left unchanged, so retrying a bootstrap (e.g. after a timeout) is safe and returns `200`.
- All-or-nothing: on any error nothing is saved.

**Responses**
| Status | Body (text/plain)          | When |
|--------|----------------------------|------|
| 200    | `Sync BootStrap Success`   | Saved (or already saved) |
| 400    | error message              | Invalid JSON, missing field, a string limit above, or a `playlist_songs` row referencing an unknown playlist or a song not (or no longer) liked |
| 401    | JSON error                 | Missing/invalid token |
| 409    | error message              | Playlist ID owned by another account, or duplicate playlist name |
| 413    | `request body too large`   | Body over 10 MB |
| 500    | `Error while saving library` | Unexpected server error. Nothing is saved; safe to retry. |

---

### `GET /sync`
Downloads the user's full library. Use it on login, or to rebuild local state.

**Request:** no parameters, no body.

**Response `200`** (`application/json`)
```json
{
  "likedSongs": [ { "id": "…", "title": "…", "artist": "…", "url": "…", "downloaded_at": 1729843200000 } ],
  "playlists": [ { "id": "…", "name": "Gym", "created_on": 1729843200000 } ],
  "playlist_songs": [ { "playlist_id": "…", "song_id": "…", "position": 0, "added_on": 1729843200000 } ]
}
```
Note the mixed casing: `likedSongs` is camelCase and `playlist_songs` is snake_case. Each list can be empty `[]`.

Only the **current** state is returned: unliked songs, deleted playlists, songs removed from playlists, and the contents of deleted playlists are left out. Song IDs are **canonical** (see [Song IDs](#song-ids)).

**Responses**
| Status | Body |
|--------|------|
| 200    | JSON above |
| 401    | JSON error (missing/invalid token) |
| 500    | `Error while fetching library` (text) |

---

### `POST /actions`
Pushes a batch of actions the user performed on this device. In one transaction the server stores the actions it hasn't seen yet, then applies those to the library sorted by `createdAt` (ties keep push order). Pushes from the same account are processed one at a time.

**Request body**
```json
{
  "deviceId": "pixel-7-abc",
  "actions": [
    {
      "actionUuid": "c71e…",
      "type": "PLAYLIST_CREATED",
      "songUuid": null,
      "playlistUuid": "a3b9…",
      "payload": "{\"name\":\"Gym\",\"created_at\":1729843200000}",
      "createdAt": 1729843200000
    },
    {
      "actionUuid": "d82f…",
      "type": "SONG_ADDED_TO_PLAYLIST",
      "songUuid": "6f1c…",
      "playlistUuid": "a3b9…",
      "payload": "{\"position\":0}",
      "createdAt": 1729843201000
    }
  ]
}
```
Note that this endpoint uses `deviceId` (camelCase), while bootstrap uses `device_id`. Both are ignored: actions are recorded under the device of the token. Omit `localId` when pushing; the server ignores it.

**Validation** (the whole batch is rejected with `400` and nothing is stored): at most **1000** actions; each needs a non-empty `actionUuid` of at most 128 bytes, a `type`, `createdAt > 0`, `songUuid`/`playlistUuid` (when present) of at most 128 bytes, and a `payload` of at most 64 KiB. No string field (`actionUuid`, `songUuid`, `playlistUuid`, `payload`) may contain a NUL character or invalid UTF-8.

**Responses**
| Status | Body (text/plain)     | When |
|--------|-----------------------|------|
| 200    | `Saved successfully`  | Batch stored (actions already stored are ignored) |
| 400    | error message         | Invalid JSON, unknown action `type`, or a validation rule above |
| 401    | JSON error            | Missing/invalid token |
| 413    | `request body too large` | Body over 10 MB |
| 500    | `Error while saving actions` | Unexpected server error, including a database error while applying an action. **Nothing in the batch is saved**; safe to retry. |

> ⚠️ A `200` means the actions were **stored**. It does not guarantee each one was applied. An action with a missing payload field, or one that references a song or playlist that doesn't exist, is stored but skipped silently (each action is applied in isolation, so one skipped action never affects the others). Skipped actions are never retried, even if you push them again. Server-side failures (e.g. the database is unavailable) are different: they fail the whole push with `500` and nothing is stored, so resending the batch applies it. Within a batch, actions are applied in `createdAt` order; across batches, push dependent actions in order: create the playlist before adding songs to it, and like a song before adding it to a playlist.

**Retries are idempotent:** an `actionUuid` the account already has is silently ignored (not stored or applied again), also within one batch. If a push times out, resend the same batch. (Older servers answered `404` for duplicates; that no longer happens.)

---

### `GET /actions?lastFetchedActionId={int}[&limit={int}]`
Pulls every action recorded after the given cursor, from **all devices including this one**. Use this to keep multiple devices in sync.

**Query parameters**
| Name                  | Type | Required | Notes |
|-----------------------|------|----------|-------|
| `lastFetchedActionId` | int  | yes      | Send `0` on the first pull. Later, send the **highest `localId`** from the previous response. |
| `limit`               | int  | no       | 1–1000. Enables paging (see below). |

**Response `200`** (`application/json`)
```json
{
  "actions": [
    {
      "localId": 42,
      "actionUuid": "c71e…",
      "type": "SONG_LIKED",
      "songUuid": "6f1c…",
      "playlistUuid": null,
      "payload": "{\"url\":\"…\",\"title\":\"…\",\"artist\":\"…\",\"downloaded_at\":1729843200000}",
      "createdAt": 1729843200000
    }
  ]
}
```
- **Without `limit`:** all actions after the cursor, sorted by `createdAt`, **not** by `localId`. Take `max(localId)` over the whole list for the next cursor; don't just use the last item. The response has no `hasMore` field.
- **With `limit`:** at most `limit` actions, sorted by `localId` ascending, plus `"hasMore": true|false`. Use the last item's `localId` as the next cursor and repeat while `hasMore` is `true`. Apply them in `createdAt` order after fetching all pages if order matters to you.
- The cursor is safe: within an account, `localId`s become visible in increasing order, so a later pull never misses an action with a lower `localId`.
- The response includes actions this device pushed. Skip the ones whose `actionUuid` you already have.
- An empty list means you are up to date.
- A missing, non-integer or negative `lastFetchedActionId`, or a `limit` outside 1–1000, returns `400`. A server error returns `500` `Error while fetching actions`.

---

## Suggested client sync flow

1. **First launch / signup with existing offline data:** `POST /auth/signup`, then `POST /sync/bootstrap` with the full local library.
2. **Login on a new device:** `POST /auth/login` with this device's `device_id`, then `GET /sync` to load the library, then `GET /actions?lastFetchedActionId=0` (optionally paged with `limit`) and save the highest `localId` as your cursor.
3. **During use:** record each user change locally as a `UserAction` with a fresh `actionUuid` and the current `createdAt`. Push queued actions with `POST /actions` when online (max 1000 per request); on a timeout or `500`, resend the same batch.
4. **Periodically / on app open:** `GET /actions?lastFetchedActionId=<cursor>`, apply the actions you don't already have, and update the cursor.

---

## Running the backend locally

```bash
docker compose up -d     # Postgres on host port 5656
DATABASE_URL="postgres://postgres:<password>@localhost:5656/musitify?sslmode=disable" go run ./cmd/musitify
```
Database migrations (goose, embedded in the binary) run automatically at startup.

| Env var        | Default        | Meaning |
|----------------|----------------|---------|
| `DATABASE_URL` | — (required)   | Postgres connection string |
| `ADDR`         | `0.0.0.0:8080` | Listen address |
| `ALLOW_SIGNUP` | `true`         | Whether `POST /auth/signup` is open (the `deploy/` stack defaults it to `false`) |
| `TRUST_PROXY`  | `false`        | Take the client IP (for rate limiting) from the last `X-Forwarded-For` entry. Only enable behind a reverse proxy. |

Tests: `go test ./...`. The Postgres store tests run only when `MUSITIFY_TEST_DATABASE_URL` is set.

## Deploying on EC2

`deploy/` holds a single-host stack: **Caddy** (automatic Let's Encrypt HTTPS) → **app** → **Postgres**. Only Caddy is exposed; tokens and passwords never cross the internet unencrypted.

1. Launch an instance (e.g. Ubuntu, t3.micro/small), attach an **Elastic IP**, and install Docker + the compose plugin.
2. **Security group:** inbound `443/tcp`, `443/udp` and `80/tcp` (needed for certificate issuance and HTTP→HTTPS redirect) from anywhere; `22/tcp` from your IP only. Do **not** open 5432 or 8080.
3. Point a DNS name at the Elastic IP. No domain? Use `<ip-with-dashes>.sslip.io` (e.g. `3-110-12-34.sslip.io`).
4. On the instance:
   ```bash
   git clone <repo> musitify && cd musitify/deploy
   cp .env.example .env    # set DOMAIN, a URL-safe POSTGRES_PASSWORD (openssl rand -hex 24)
   docker compose up -d --build
   ```
5. Signup is **closed by default** in this stack (`ALLOW_SIGNUP=false`). To create your account, set `ALLOW_SIGNUP=true` in `deploy/.env`, run `docker compose up -d`, sign up from the app, then set it back to `false` and run `docker compose up -d` again.
6. Clients use `https://<DOMAIN>` as the base URL.

Update: `git pull && docker compose up -d --build`. Back up: `docker compose exec postgres pg_dump -U <user> <db> > backup.sql`.
