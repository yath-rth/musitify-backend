# Musitify — Backend API

REST API for syncing a user's music library (liked songs, playlists, playlist contents) between client devices and the server.

- **Base URL (dev):** `http://<host>:8080`
  - Android device over USB: run `adb reverse tcp:8080 tcp:8080`, then use `http://localhost:8080`
  - Android emulator: `http://10.0.2.2:8080`
  - Same Wi-Fi: `http://<laptop-ip>:8080`
- **Content type:** all request bodies are JSON (`Content-Type: application/json`).
- **Auth:** none yet. Every request acts on a single hardcoded user. No user ID or token is sent.
- **Timestamps:** every timestamp is a `long` in **milliseconds since Unix epoch (UTC)**.
- **IDs:** songs, playlists, and actions use **client-generated UUID strings**.
- **Field naming varies between payloads.** Some use `snake_case` and some use `camelCase`. Use the exact names shown below.

---

## Endpoint summary

| Method | Path               | Purpose                                                | Response                 |
|--------|--------------------|--------------------------------------------------------|--------------------------|
| POST   | `/sync/bootstrap`  | Upload a device's entire library (first sync)          | plain text               |
| GET    | `/sync`            | Download the user's entire library from the server     | JSON `FetchLibrary`      |
| POST   | `/actions`         | Push a batch of user actions (like, create playlist…)  | plain text               |
| GET    | `/actions`         | Pull actions recorded after a given cursor             | JSON `{ actions: [...] }`|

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
| `url`           | string | **Unique across the server.** Two songs with the same URL count as the same song. |
| `downloaded_at` | long   | When the user added or downloaded it (ms). May be `null`.    |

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
| `actionUuid`   | string         | Client-generated UUID. **Must be globally unique.** The server rejects duplicates. |
| `type`         | string (enum)  | See [Action types](#action-types). |
| `songUuid`     | string \| null | Song this action targets, if any. |
| `playlistUuid` | string \| null | Playlist this action targets, if any. |
| `payload`      | string \| null | **A JSON object encoded as a string** (not a nested object). Its contents depend on `type`. |
| `createdAt`    | long           | When the user performed the action on the device (ms). The server uses it to resolve conflicts, so send the time the action happened, not the time it was sent. |

---

## Action types

The server applies each pushed action to the user's stored library. Fields marked required must be present, or the action is stored but not applied.

| `type`                       | `songUuid` | `playlistUuid` | `payload` (stringified JSON)                                                        | Effect |
|------------------------------|:----------:|:--------------:|-------------------------------------------------------------------------------------|--------|
| `SONG_LIKED`                 | required   | –              | `{"url": str, "title": str, "artist": str, "downloaded_at": long}` (all required)    | Adds the song to the user's liked songs. Creates the song on the server if its `url` is new. |
| `SONG_UNLIKED`               | required   | –              | not needed                                                                          | Removes the song from liked songs (soft delete). |
| `PLAYLIST_CREATED`           | –          | required       | `{"name": str, "created_at": long}` (both required)                                  | Creates a playlist. Playlist names are unique per user. |
| `PLAYLIST_DELETED`           | –          | required       | not needed                                                                          | Deletes the playlist (soft delete). |
| `SONG_ADDED_TO_PLAYLIST`     | required   | required       | `{"position": int}` (required)                                                       | Adds the song to the playlist at `position`. |
| `SONG_REMOVED_FROM_PLAYLIST` | required   | required       | not needed                                                                          | Removes the song from the playlist (soft delete). |
| `PLAYLIST_SONG_REORDERED`    | –          | –              | –                                                                                   | **Not implemented yet.** The server stores it and returns it on pull, but does not change the library. |

**Conflict rule (last write wins):** an unlike, delete, or remove is applied only if its `createdAt` is newer than the record's last change. Liking, creating, or adding something that was previously removed restores it, if that action is at least as new.

**Notes:**
- **Liking a song whose `url` already exists on the server:** the server reuses the existing song's ID, not the `songUuid` you sent. Use `GET /sync` to get the server's ID.
- **Re-creating a playlist with an existing name**, or **adding a song that is already in the playlist**, is ignored. The response is still `200`.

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
`songs`, `playlists`, and `playlist_songs` are each optional (omit or send `null`).

**Responses**
| Status | Body (text/plain)          | When |
|--------|----------------------------|------|
| 200    | `Sync BootStrap Success`   | Saved |
| 500    | Spring error JSON          | Bad data, e.g. a song `url` that already exists on the server |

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

**Responses**
| Status | Body |
|--------|------|
| 200    | JSON above |
| 500    | `Error while fetching library` (text) |

> ⚠️ **Known issue:** this endpoint does not filter out soft-deleted rows yet. Unliked songs, deleted playlists, and songs removed from playlists still show up here. Until that is fixed, replay `GET /actions` to get the accurate current state.

---

### `POST /actions`
Pushes a batch of actions the user performed on this device. The server stores them, then applies them to the library in order.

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
Note that this endpoint uses `deviceId` (camelCase), while bootstrap uses `device_id`. Omit `localId` when pushing; the server ignores it.

**Responses**
| Status | Body (text/plain)     | When |
|--------|-----------------------|------|
| 200    | `Saved successfully`  | Batch stored |
| 404    | error message         | Batch could not be stored, e.g. a duplicate `actionUuid`. **Nothing in the batch is saved.** |

> ⚠️ A `200` means the actions were **stored**. It does not guarantee each one was applied. An action with a missing payload field, or one that references a song or playlist that doesn't exist, is stored but skipped silently. Send dependent actions in order: create the playlist before adding songs to it, and like a song before adding it to a playlist.

**Retries:** the server rejects a batch that contains any `actionUuid` it has already seen. If a push times out and you retry, drop the actions that already succeeded, or keep batches small.

---

### `GET /actions?lastFetchedActionId={int}`
Pulls every action recorded after the given cursor, from **all devices including this one**. Use this to keep multiple devices in sync.

**Query parameters**
| Name                  | Type | Required | Notes |
|-----------------------|------|----------|-------|
| `lastFetchedActionId` | int  | yes      | Send `0` on the first pull. Later, send the **highest `localId`** from the previous response. |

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
- Results are sorted by `createdAt`, **not** by `localId`. Take `max(localId)` over the whole list for the next cursor; don't just use the last item.
- The response includes actions this device pushed. Skip the ones whose `actionUuid` you already have.
- An empty list means you are up to date.
- A missing `lastFetchedActionId` returns `400`.

---

## Suggested client sync flow

1. **First launch / signup with existing offline data:** `POST /sync/bootstrap` with the full local library.
2. **Login on a new device:** `GET /sync` to load the library, then `GET /actions?lastFetchedActionId=0` and save the highest `localId` as your cursor.
3. **During use:** record each user change locally as a `UserAction` with a fresh `actionUuid` and the current `createdAt`. Push queued actions with `POST /actions` when online.
4. **Periodically / on app open:** `GET /actions?lastFetchedActionId=<cursor>`, apply the actions you don't already have, and update the cursor.

---

## Running the backend locally

```bash
docker compose up -d     # Postgres on host port 5656
go run ./cmd/musitify
```
Server listens on `0.0.0.0:8080` (override with the `ADDR` env var).

> ⚠️ The backend is being rewritten in Go. The endpoints above describe the intended contract and are not implemented in the Go server yet.
