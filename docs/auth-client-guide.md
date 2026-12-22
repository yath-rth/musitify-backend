# Auth guide for client apps (Android and Desktop)

This guide covers what the Musitify apps must implement to work with the authenticated backend. `README.md` is the exact API contract; this guide explains how a client should use it.

---

## 1. Concepts

| Term | Meaning |
|------|---------|
| **Account** | A username and password. It owns one library (liked songs, playlists, actions). |
| **Device** | One app install. The app generates a `device_id` once and keeps it. |
| **Token** | A random secret (`mus_…`) issued to one device on signup or login. It identifies both the account and the device. |

- One account can have **any number of devices** logged in at once, each with its own token. They all read and write the same library.
- The server works out **who you are and which device you are from the token alone**. Request bodies are never trusted for that.
- There are no refresh tokens. Each device has one token, valid until it is revoked or goes **90 days without use**.

---

## 2. Base URL and transport

- Production runs behind HTTPS: `https://<domain>`. **Never send credentials or tokens over plain `http://` to a public host.**
  - On Android, keep `usesCleartextTraffic` off in release builds. Allow cleartext only for local dev hosts (`10.0.2.2`, `localhost`) in a debug-only `network_security_config`.
- Every request and response body is JSON with UTF-8 encoding. Set `Content-Type: application/json` on POST bodies.
- Make the base URL configurable (dev, LAN or production), because the server is self-hosted.

---

## 3. Device ID

Generate the device ID **once per install** and keep it.

```kotlin
val deviceId = settings.get("device_id") ?: UUID.randomUUID().toString().also { settings.put("device_id", it) }
```

Rules:
- It must be 1–128 characters with no spaces or control characters. A UUID is ideal.
- **Do not regenerate it on logout or when switching accounts.** Keeping it stable means logging in again replaces this device's old session instead of leaving a stale one in the device list.
- Reset it only if the app's data is wiped or the app is reinstalled.
- The Desktop app already stores a "local device's custom UUID" in its `Settings` table. Reuse it.
- Also send a readable `device_name` such as `"Pixel 7"`, `"Windows – Yatharth-PC"` or `Build.MODEL` (64 characters max). It is shown in the device list. If you leave it out, the device list shows the raw `device_id`.

---

## 4. Token storage

The token is a password-equivalent credential. The server shows it **only once**, in the signup or login response.

| Platform | Store it in |
|----------|-------------|
| Android | An Android Keystore-backed store: `EncryptedSharedPreferences` (security-crypto) or DataStore with a value encrypted by a Keystore key. Exclude it from backups (`android:allowBackup="false"` or `dataExtractionRules`) so it isn't restored onto another phone. |
| Desktop | The OS credential store (Windows Credential Manager, macOS Keychain, libsecret), e.g. via `java-keyring`. Fallback: a file in the user's app-data folder, readable by the current user only. **Not** the plain SQLite `Settings` table. |

Also store, non-secret: `user_id`, `username`, the `device_id` the token belongs to, and the `expires_at` value (for display only).

**Never log the token.** If you use OkHttp's `HttpLoggingInterceptor`, call `redactHeader("Authorization")`. Also keep tokens out of crash reports, analytics and exception messages.

---

## 5. Sending the token

Add this header to every request **except** `POST /auth/signup` and `POST /auth/login`:

```
Authorization: Bearer mus_xxxxxxxx
```

```kotlin
class AuthInterceptor(private val tokens: TokenStore) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val req = chain.request()
        val path = req.url.encodedPath
        if (path == "/auth/login" || path == "/auth/signup") return chain.proceed(req)
        val token = tokens.get() ?: return chain.proceed(req) // server will answer 401
        return chain.proceed(req.newBuilder().header("Authorization", "Bearer $token").build())
    }
}
```

The `device_id` (bootstrap) and `deviceId` (actions) fields in sync bodies are **ignored** by the server now. You may keep sending them for compatibility, but they have no effect.

---

## 6. Flows

### 6.1 App start

```
token stored?
 ├─ no  → show the Login / Sign-up screen. The app can still be used offline: queue actions locally.
 └─ yes → go to the main screen and sync normally.
          The first 401 from any call means the session is over (see §7).
```

You don't need to call `GET /auth/me` on every launch, because any authenticated call validates the token. `GET /auth/me` is useful when you want to show the username or check the session explicitly.

### 6.2 Sign up (first device, possibly with offline data)

1. `POST /auth/signup` with `{username, password, device_id, device_name}`.
2. On `201`, store `token`, `user_id` and `username`.
3. If the user built a library while offline: `POST /sync/bootstrap` with the whole local library, **once**.
   - Every `playlist_songs[].playlist_id` must refer to a playlist in the same request (or one already stored for this account). Otherwise the server rejects the whole bootstrap with a 500.
4. Pull with `GET /actions?lastFetchedActionId=0` and save the highest `localId` as the cursor.

### 6.3 Log in (additional device, or the same device again)

1. `POST /auth/login` with `{username, password, device_id, device_name}`.
2. On `200`, store the token and related fields.
3. `GET /sync` to load the full library, then `GET /actions?lastFetchedActionId=0` and save the highest `localId` as the cursor.
4. **Don't bootstrap on login.** Bootstrap is only for the first upload of an account's offline library. To merge a device's local data into an existing account, push it as actions instead (each with a new `actionUuid`).

### 6.4 Log out

1. Call `POST /auth/logout` (it revokes this device's token on the server).
2. **Whatever the result** (204, 401, or a network error), delete the token and user info locally. Logout must always succeed from the user's point of view.
3. Decide what happens to local library data. Recommended: keep downloaded MP3 files, but clear the account-bound sync state (see §8).

### 6.5 Switching accounts

Treat it as logout followed by login. All account-bound local state from §8 **must** be reset before using the new account. Otherwise the app would push account A's queued actions into account B, or reuse A's sync cursor.

### 6.6 Device management screen (recommended)

- `GET /auth/devices` returns `{devices: [{device_id, name, created_at, last_seen_at, expires_at, current}]}`, newest `last_seen_at` first.
  - Mark the entry with `current: true` as "This device".
  - `last_seen_at` is only updated about once an hour, so show it as "Active ~2h ago", not as an exact time.
- "Sign out" on a row calls `DELETE /auth/devices/{device_id}` (URL-encode the ID). It returns 204, or 404 if the device is already gone; treat 404 as success and refresh the list.
- Revoking the **current** device is the same as logout: clear local auth state afterwards.
- Revoked devices find out on their next request (401). There is no push notification.

### 6.7 Change password

1. `POST /auth/password` with `{current_password, new_password}`.
2. On `204`, this device stays logged in with the same token. **Every other device is logged out** and gets 401 on its next call. Tell the user so before they confirm.
3. On `401`, the current password is wrong. Show it as a field error and **don't** log the user out. This 401 has an `{"error": "invalid username or password"}` body, not the session-expired one.

---

## 7. Handling 401 (session ended)

Any protected endpoint can return 401 when the token is missing, wrong, revoked from another device, logged out by a password change, or expired after 90 idle days. The body is:

```json
{"error": "missing, invalid or expired token"}
```
along with a `WWW-Authenticate: Bearer realm="musitify"` header.

There is nothing to refresh. When you get it:
1. Stop sync loops and the push queue.
2. Clear the token, but **keep** queued, unpushed actions, so they can still be pushed if the same user logs back in.
3. Send the user to the login screen with a message like "You were signed out. Please log in again."
4. After the user logs back in, check that the account is the **same** `user_id` as before. If so, resume pushing the queue. If it is a different account, treat it as an account switch (§6.5).

Handle 401 **once**. Several requests in flight may all fail at the same moment, so use a single flag or mutex so that only one logout and navigation happens.

```kotlin
// OkHttp: called on every 401. Returning null means "don't retry".
class SessionExpiredAuthenticator(private val onExpired: () -> Unit) : Authenticator {
    private val fired = AtomicBoolean(false)
    override fun authenticate(route: Route?, response: Response): Request? {
        val path = response.request.url.encodedPath
        // A 401 from login or change-password means wrong credentials, not an ended session.
        if (path != "/auth/login" && path != "/auth/password" && fired.compareAndSet(false, true)) onExpired()
        return null
    }
    fun reset() = fired.set(false) // call after a successful login
}
```

Never retry a 401 automatically with the same token.

---

## 8. Account-bound local state

These belong to the logged-in account and must be cleared or reset when the account changes:

| State | Why |
|-------|-----|
| Token, `user_id`, `username` | Identity |
| `lastFetchedActionId` cursor | Action IDs are per server, but the action stream is per account. A new account starts at `0`. |
| Queue of unpushed actions | Must never be pushed to a different account |
| Synced library rows (liked songs, playlists, playlist songs) | Belong to the previous account. Re-fetch with `GET /sync` after login. |
| "Bootstrap done" flag | Per account |

Things that are **not** account-bound: `device_id`, downloaded audio files (they can be reused if the new account likes the same `url`), and app settings.

---

## 9. Error handling reference

Auth endpoints (`/auth/*`) **always** return JSON errors shaped like `{"error": "<message>"}`. The four library endpoints keep their legacy **plain-text** error bodies, but a 401 from them is still the JSON shape above. Look at `Content-Type` before parsing.

| Status | Where | Meaning | Client action |
|--------|-------|---------|---------------|
| 400 | all | Invalid body or field. For auth endpoints the message is readable, e.g. `"password must be at least 8 characters"`. | Show the message on the form. This is a client bug if it happens outside forms. |
| 401 | login | Wrong username or password (one message for both, on purpose) | Show "Invalid username or password" |
| 401 | change password | Wrong current password | Field error. Don't log out. |
| 401 | everything else | Session ended | §7 |
| 403 | signup | Signup is turned off on this server | "Sign-ups are closed on this server. Log in instead." |
| 404 | revoke device | Device not found (already removed) | Treat as success and refresh the list |
| 409 | signup | Username taken (case-insensitive: `Alice` = `alice`) | Field error on username |
| 413 | all | Body too large (16 KB for auth, 10 MB for sync) | Split the upload, e.g. a smaller bootstrap or smaller action batches |
| 429 | login, signup, change password | Rate-limited | §10 |
| 500 | all | Server error | Retry later with backoff. Don't log out. |
| 503 | login, signup, change password | `{"error": "request cancelled"}`: the request was cancelled or timed out on the server side (normally only seen if the client gave up first) | Nothing to show if the client cancelled; otherwise treat like 500 |

---

## 10. Rate limits

The server counts failed attempts in a 15-minute window:
- **Per username + IP:** 10 failed logins for one username from one IP block logins for that username **from that IP** for the rest of the window, even when the correct password is used. The same username from other IPs is not affected, so someone guessing your password can't lock you out of your own network.
- **Per username (backstop):** 100 failed logins for one username, from any mix of IPs, lock logins for that username everywhere for the rest of the window.
- **Change password:** the same two limits (10 per account + IP, 100 per account) apply to wrong `current_password` attempts. These counters are separate from the login ones.
- **Per IP:** 20 failed logins, failed current-password checks or signup attempts (all signups count, successful or not) block that IP for the rest of the window. IPv6 clients are counted per `/64` network, not per address.
- A login with a username that can't exist (not 3-32 characters of letters, digits, `_`, `-`, `.`) returns the normal `401` and counts only towards the per-IP limit.
- Every attempt is counted when it starts, so sending many requests in parallel can't get more than the limit through. A successful login (or password change) doesn't count, and it resets the username + IP counter for that IP. Earlier failures still count towards the per-username backstop and per-IP limits until the window ends. Requests rejected with `429` are not counted.
- Counters live in server memory and reset when the server restarts.

When rate-limited the server returns `429` with `{"error": "too many attempts, try again later"}` and a `Retry-After: <seconds>` header. The client should:
- Read `Retry-After`, disable the Login button, and show a countdown ("Try again in 4:12").
- **Never auto-retry** login, signup or change-password requests. Only retry when the user acts.
- Remember that devices that are already logged in are not affected, because sync calls aren't rate-limited.

---

## 11. Client-side validation (mirror the server)

Validate before sending to give instant feedback. The server is still the authority.

| Field | Rule |
|-------|------|
| `username` | 3–32 characters; only `A–Z a–z 0–9 _ - .`; compared case-insensitively. Regex: `^[A-Za-z0-9_.-]{3,32}$` |
| `password` / `new_password` | At least 8 characters, at most 256 bytes (UTF-8). Spaces and any Unicode are allowed. **Don't trim passwords.** |
| `device_id` | 1–128 characters, no whitespace or control characters |
| `device_name` | Optional, trimmed, at most 64 characters |

The login form only needs non-empty fields. Don't apply the signup rules there; just send what the user typed.

---

## 12. Session lifetime

- `expires_at` (milliseconds since the epoch, UTC) in the signup and login response is only a snapshot. The server **extends it to 90 days from the latest use** each time the token is used (at most once per hour).
- So a device that syncs at least once every 90 days never gets logged out. A device left idle longer gets a 401 and must log in again.
- Don't expire tokens locally based on `expires_at`. The server decides, and the device's clock may be wrong.

---

## 13. Sync rules affected by auth

- Everything you push is recorded under **this token's account and device**. `GET /actions` returns actions from **all devices of the account**, including this one, so skip `actionUuid`s you already have (as before).
- `actionUuid`, playlist IDs and song IDs must be freshly generated UUIDs. Playlist and action IDs are **global across all accounts**, so reusing an ID can collide with another account's data and the server will reject it.
- You can only modify your own playlists. Actions that reference a playlist owned by another account are stored but not applied, and a bootstrap that references one fails.

---

## 14. Security checklist

- [ ] HTTPS everywhere except local debug
- [ ] Token kept in Keystore-backed storage (Android) or the OS credential store (Desktop); excluded from backups
- [ ] `Authorization` header redacted from logs and crash reports
- [ ] Password fields: `inputType=textPassword`, no autofill into non-password fields, never persisted, cleared from memory or state after submit
- [ ] Account switch resets every item in §8
- [ ] 401 handled once, globally, without loops
- [ ] 429 honours `Retry-After`; no automatic credential retries

## 15. Implementation checklist

- [ ] Generate and persist `device_id`; choose a `device_name`
- [ ] Login and Sign-up screens with validation (§11) and error mapping (§9)
- [ ] Token store (§4) plus auth interceptor (§5)
- [ ] Global 401 handler (§7)
- [ ] Post-signup bootstrap and post-login full sync (§6.2, §6.3)
- [ ] Logout, with local cleanup that always succeeds (§6.4)
- [ ] Account-switch reset (§8)
- [ ] Devices screen: list and revoke (§6.6)
- [ ] Change-password screen with a warning that other devices will be logged out (§6.7)
- [ ] Rate-limit countdown UI (§10)
- [ ] Configurable base URL and a debug-only cleartext exception (§2)
