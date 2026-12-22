# Musitify — Windows Desktop Port Plan

Port of the **Android app** (`com.yatharth.musitify`, Kotlin + Jetpack Compose) into a **Windows desktop app** using **Compose for Desktop**. Source of truth: `C:\Users\thecr\AndroidStudioProjects\Musitify` + the Spring Boot backend in this repo.

## Goals
- Feature parity with the Android app: YouTube download → MP3, local library, playback with scrobbling, playlists, sort/search, cloud sync.
- Keep the **same sync wire contract** as the backend (byte-identical JSON payloads).
- Reuse as much Android source as possible (UI is ~verbatim Compose).

## Tech Decisions
| Concern | Choice | Android equivalent |
|---|---|---|
| UI | Compose for Desktop (JVM, no Android) | Jetpack Compose |
| DB | SQLite via `org.xerial:sqlite-jdbc`, hand-written DAO impls | Room 2.8.4 |
| Playback | JavaFX `MediaPlayer` (`org.openjfx:javafx-media`) | ExoPlayer + MediaSessionService |
| Download / convert | `ProcessBuilder` → `yt-dlp` + `ffmpeg` (auto-provisioned portable binaries) | Chaquopy Python + FFmpegKit |
| Networking | OkHttp 5.4 + kotlinx-serialization | same |
| DI | Manual container (`AppContainer`) | Hilt |
| Images | Coil 3 Desktop + `webp-imageio` (JVM) | Coil 2.7 |
| Fonts | JetBrains Mono NL TTF (bundled — copied from `app/src/main/res/font/`) | same |

## Project Layout
```
Desktop App\
├── gradle.wrapper / gradle\            # wrapper + version catalog (buildSrc)
├── settings.gradle.kts                 # includes :core, :desktop
├── build.gradle.kts                    # root
├── AGENTS.md                           # desktop app agent docs
├── README.md
├── PLAN.md                             # this file
├── Requirements\                       # untouched specs
├── core\                               # PURE Kotlin (JVM): logic + DB + network
└── desktop\                            # Compose Desktop UI + engine/media glue
```

- **core module** (`com.yatharth.musitify`): entities, DAOs, repositories, services, network models/controllers, utils, `AppContainer`.
- **desktop module** (`com.yatharth.musitify`): `Main.kt`, `App.kt`, engine, media, view-models, UI (`theme/`, `screens/`, `elements/`, `elements/display/`).
- Runnable via `gradlew.bat :desktop:run` and distributable as a fat JAR / app bundle.

---

## PHASE 0 — Scaffold & build toolchain
*Goal: greenfield Gradle structure that compiles with zero app code.*

- Root `settings.gradle.kts` + `build.gradle.kts` (Compose Desktop plugin, `org.jetbrains.kotlin.plugin.compose`), `buildSrc` version catalog mirroring `gradle/libs.versions.toml`.
- `:core` Kotlin/JVM module (no platform deps).
- `:desktop` module with the `org.jetbrains.compose` + `application` plugins; `mainClass` wired.
- Copy JetBrains Mono TTFs (3 weights) into `desktop/src/main/resources/fonts/`; copy `art_placeholder.png` into resources.
- Pin dependency versions: Kotlin 2.x, Compose Multiplatform 1.9.x, OkHttp 5.4, kotlinx-serialization 1.11, sqlite-jdbc 3.x, OpenJFX 21+ (javafx-media), Coil 3.x, webp-imageio.

**Verify:** `gradlew.bat :desktop:run` opens an empty Compose window; fat-JAR task produces an artifact.

---

## PHASE 1 — Core data layer
*Goal: Room schema v9 reproduced on SQLite with identical tables/indices.*

- `core/src/main/kotlin/.../data/entity/` — port all 6 entities as plain Kotlin data classes: `Song`, `Playlist` (+ `PlaylistInfo`), `SongToPlaylist`, `Settings`, `SyncAction` (+ `ActionType` enum), `ListeningSession`.
- `data/Database.kt` — connection factory (`sqlite-jdbc`) at `%USERPROFILE%\.musitify\musitify.db`; single DDL init (Room v9 final schema — no incremental Room migrations needed; greenfield).
- `data/dao/` — DAO **interfaces** ported verbatim (suspend signatures, @Query SQL semantics preserved). `Flow<List<...>>` queries are replaced by suspend reads (view-models re-query after writes).
- `data/dao_impl/` — JDBC implementations: connection per call on `Dispatchers.IO`, prepared statements, unique-index conflict handling (IGNORE/REPLACE semantics), FK cascade via `PRAGMA foreign_keys = ON`.
- `data/repository/` — port `SongRepository`, `PlaylistRepository`, `ActionRepository` (outbox/cursor), `SettingsRepository` (device_id, hasOpened, sync_cursor, legacy_listen_backfill).
- `util/` — `SongNormalizer` (copy from Android `util/SongNormalizer.kt`), `Formatter`, `SongMedia` (playCount, collage, `getAudioDurationMs` using `javax.sound`/audio metadata), `UUIDConverter` handled inline (UUID stored as TEXT).
- `service/` — `IdManager` (device ID + library UUID backfill), `RemoteChangesManager`.
- Unit tests: `SongNormalizerTest`, `FormatterTest`, `DatabaseTest` (insert/dedupe/cascade).

**Verify:** `:core` tests pass; DB file created with all 6 tables + unique indices; insert/delete cascade behaves like Room.

---

## PHASE 2 — Network & sync layer
*Goal: bidirectional sync identical to the backend contract.*

- `data/network/model/` — port `NSong`, `NPlaylist`, `NAction`, `MPlaylist_Song`, `PushLibraryPayload`, `FetchLibraryPayload`, `PushActionsPayload`, `FetchActionsPayload` (snake_case field names exactly).
- `network/SyncController.kt`, `network/ActionController.kt` — port verbatim: OkHttp to `http://localhost:8080`, endpoints `/sync/bootstrap`, `/sync`, `/actions` (GET `lastFetchedActionId`, POST `{deviceId, actions}`), action outbox push/pull with `sync_cursor`, idempotent remote-action application (unique `actionUuid`).
- Backend user ID is hardcoded `"Yatharth"` server-side — client is unaffected; noted for future auth.
- `RemoteChangesManager` ported: handles all 6 `ActionType`s; `SONG_LIKED` triggers a real yt-dlp re-download via the engine API (Phase 3 interface).
- Tests: serialization round-trip against the backend's Jackson field names.

**Verify:** with backend running (`docker compose up -d` + `gradlew.bat bootRun`), push produces server rows; pull recreates the library (this needs Phase 3 for `SONG_LIKED` re-downloads — gate full e2e to Phase 9).

---

## PHASE 3 — Download & conversion engine
*Goal: replace Chaquopy/FFmpegKit with native process orchestration.*

- `engine/BinaryProvisioner.kt` — first-run download of portable `yt-dlp.exe` + `ffmpeg.exe` into `%USERPROFILE%\.musitify\bin\`; release-URL pinned; Settings flag; PATH fallback if present.
- `engine/YtDlp.kt` — `ProcessBuilder` wrappers:
  - `downloadSong(url, outputDir)` → `yt-dlp --format bestaudio/best --write-thumbnail --no-playlist --newline --print-json`; parse stdout JSON; title/artist/duration/thumbnail-path + final filename; `.part` cleanup; 3-retry backoff.
  - `getPlaylistUrls(playlistUrl)` → `--flat-playlist --print-json` → `{name, urls[]}`.
- `engine/ConvertSong.kt` — `ffmpeg -y -i <in> -vn -acodec libmp3lame -q:a 0 <out>.mp3`; keep the Android file-exists poll guard; delete intermediate; returns base name.
- `engine/DownloadManager.kt` — concurrency-limited queue (5 parallel) with progress callback, mirrors `downloadSongsFromSync`.
- Replace all `Python.getInstance()...` call sites in repositories with the engine.

**Verify:** CLI smoke test — a YouTube URL yields an MP3 + `.webp` in the library dir; playlist URL yields N URLs; retry on transient failure; binaries auto-provision on clean machine.

---

## PHASE 4 — Media playback
*Goal: JavaFX MediaPlayer standing in for ExoPlayer, with identical repository API.*

- `media/MusicPlayerManager.kt` — JavaFX `MediaPlayer` wrapper; `Platform.startup { }` on init (no stage/window), own `Application` thread; exposes: load queue (list of file paths), `play/pause/seekToNext/previous`, `repeatMode` (Off/All/One), `currentPosition`, `duration`, status + "media ended"/"next media" listeners; local file only (MP3).
- Exception/edge handling: missing file → skip to next; unsupported codec → error state surfaced in UI.
- `data/repository/MediaControllerRepository.kt` — port verbatim logic (500ms position polling, 7s scrobble with 15s jump cap, flush on pause/track change, `ListeningSession` inserts, per-song + per-playlist `timeHeard`). Map ExoPlayer ints/`C.TIME_UNSET` to the wrapper's API.
- **Bonus:** `FillBar` drag-to-seek via the wrapper's `seek(s)`.

**Verify:** play/pause/next/previous/repeat-all/one work on converted MP3s; scrobble rows land in `ListeningSessions` + `timeHeard` updates both song and playlist; stats reflect after Phase 5/8.

---

## PHASE 5 — State layer (view-models)
*Goal: port the 4 ViewModels without Android lifecycle.*

- Replace `androidx.lifecycle.ViewModel` + `viewModelScope` with manual `CoroutineScope(SupervisorJob() + Dispatchers.Main)` owned per "screen controller", created by `AppContainer`; disposed when screen leaves composition.
- Port `HomeScreenViewModel` (sort modes, debounced 300ms search, playlist selection, dialog UI states, delete/sync/fetch actions), `AddSongsViewModel`, `PlaybackControllerViewModel`, `StatsViewModel` (refresh-trigger recompute of `StatsComputer`).
- `StatsComputer` + `StatsSnapshot` ported as-is (pure functions).

**Verify:** flows/state behave as Android (collectAsState in UI); mutations trigger DAO re-query so lists self-refresh; stats window math matches (today/week/month/daily-series).

---

## PHASE 6 — UI theme & design system
*Goal: byte-for-byte visual parity.*

- `ui/theme/Color.kt` — port palette (sage `0xFFDBE0D8`, coral `0xFFCB3D38`, green `0xFF52AB2E`, gold `0xFFE7C277`, itemsBg `0xFFF8FFFF`, text/cardBorder `0xFF1A1A2E`).
- `ui/theme/Type.kt` — JetBrains Mono from bundled TTFs; `adaptiveSp` reads window width instead of `screenWidthDp`.
- `ui/theme/Theme.kt` — `MaterialTheme(colorScheme, adaptiveTypography())`, light/dark scheme ported.
- `ui/theme/DesignSystem.kt` — hard-offset `ShadowBox` pattern, press-animation buttons, switch, segmented control, progress bar, text field.
- `ui/elements/ShadowBox.kt`, `CustomButton.kt` (incl. `CustomCircularButton`, `detectTapGestures` — no Android-only APIs), `CustomSwitch`, `FillBar`, `CustomAlertBox`, `SortIcon` (+`SortMode`).

**Verify:** rendered components pixel-match screenshots/intent of the Android app.

---

## PHASE 7 — Carousels & playback UI
*Goal: the two 3D cover-flow carousels + vinyl record.*

- `ui/elements/display/MusicCarousel.kt` — port tracking/center detection math unchanged; swap `LazyRow` to Compose Desktop's `snapping` fling API; `graphicsLayer` scale/`rotationY`/alpha/cameraDistance preserved; `combinedClickable` replaced with pointer-detect (tap + long-press).
- `ui/elements/display/PlaylistCarousel.kt` — same port for playlists with `PlaylistArt` collage.
- `ui/elements/MusicRecord.kt` — Canvas vinyl (grooves, white label) + album art via Compose `AsyncImage` (webp via `webp-imageio` JVM plugin — fallback: convert `.webp`→`.png` at download).
- `ui/screens/PlaybackScreen.kt` — rotating record (10s/360°) with `Animatable`, paused on stop.

**Verify:** carousels snap-fling with correct 3D falloff; record spins only while playing.

---

## PHASE 8 — Screens & app wiring
*Goal: full app assembled in a desktop window.*

- `ui/screens/HomeScreen.kt` — port (playlist header w/ selected playlist, song/playlist carousels, list-mode with search + `SongListRow`/`PlaylistListRow`, bottom `PlaybackControls`, sync FAB, delete confirmations, `AddSongDialog`, `PlaylistDialog`).
- `ui/screens/StatsScreen.kt` — port (hero totals, period cards, daily bar chart, top songs/artists/playlists with `FillBar` share rows).
- `ui/elements/AddSongDialog.kt`, `PlaylistDialog.kt`, `PlaybackControls.kt` — ported.
- `Main.kt` / `App.kt` — `singleWindowApplication` (default ≈ portrait phone frame, resizable), `MusitifyTheme`, Home ↔ Stats toggle mirroring Android's `showStats` switch.
- `AppContainer` (DI) instantiated in `main()`; first-run flow (`hasOpened` → `IdManager.generateDeviceId()`).
- App icon + window title.

**Verify:** full UI interactions work end-to-end in-window; no Android-only APIs compile anywhere.

---

## PHASE 9 — Verification, packaging & docs
*Goal: shippable Windows build + full acceptance.*

- **Acceptance suite** (manual + scripted):
  1. `:desktop:run` launches window, carousels render, vinyl spins.
  2. YouTube URL → download/convert → appears in library, plays, scrobbles.
  3. Playlist create/add/remove/delete; sort modes; debounced search; list/carousel toggle.
  4. Stats screen shows correct all-time/today/week/month figures.
  5. Sync e2e with backend running: push action rows server-side (all 6 `ActionType`s), pull on a clean DB recreates library incl. MP3s.
- Unit tests across `core` (normalizer, formatter, stats, serialization, DB).
- Packaging: fat JAR + platform bundle (`jpackage` optional) into `Desktop App\build\distributions`.
- Write `AGENTS.md` (commands, structure, gotchas) + `README.md`.

**Verify:** clean-machine cold start (fresh DB + auto-provisioned binaries) passes acceptance 1–5.

---

## Risks & Fallbacks
- **Coil/`webp-imageio` gaps** → switch thumbnails to `.png` at encode time.
- **JavaFX init in Compose app** → isolated `Platform.startup`; no UI hang observed on JDK 17+.
- **`LazyRow` snap-fling / `combinedClickable` API drift** → carousels are the highest-risk UI port; isolated to two files for a contained rework.
- **yt-dlp rate limiting / binary version skew** → retry-with-backoff + pinned release version + update setting.

## Dependencies & Versions (initial pin, resolve in Phase 0)
Compose Multiplatform 1.9.x · Kotlin 2.x · OkHttp 5.4.0 · kotlinx-serialization 1.11.0 · sqlite-jdbc 3.49.x · OpenJFX 21 (javafx-media) · Coil 3.x · webp-imageio 0.1.6