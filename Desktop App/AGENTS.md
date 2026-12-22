# AGENTS.md — Musitify Desktop App

Windows desktop port of the Android `com.yatharth.musitify` app using Compose for Desktop. Source of truth for the Android behavior is `C:\Users\thecr\AndroidStudioProjects\Musitify`; the Spring Boot backend lives in this monorepo's root. See `PLAN.md` for the full phased plan.

## Commands

Run everything from `E:\Spring Boot Projects\Musitify\Desktop App`.

```powershell
gradlew.bat build                        # compile + test both modules
gradlew.bat :core:test                   # core unit tests (JUnit 5)
gradlew.bat :desktop:run                 # launch the app window
gradlew.bat :desktop:packageUberJarForCurrentOS   # fat JAR -> desktop\build\compose\jars\Musitify-windows-x64-1.0.0.jar
gradlew.bat :desktop:createDistributable # app bundle -> desktop\build\compose\binaries\main\app
gradlew.bat :desktop:packageMsi          # optional MSI (needs WiX)
```

No lint, formatter, or typecheck tools are configured.

## Stack

- Gradle 9.5.1 wrapper, JDK 23 (`JAVA_HOME`), targets bytecode 17
- Kotlin 2.4.20 (`org.jetbrains.kotlin.jvm` / `plugin.compose` / `plugin.serialization`)
- Compose Multiplatform **1.9.3** (`org.jetbrains.compose`) for Desktop (Skiko renderer)
- SQLite via `org.xerial:sqlite-jdbc` 3.49.1.0, OkHttp 5.4.0, kotlinx-serialization-json 1.11.0
- JavaFX 23.0.2 (`javafx-media`, win classifier jars) for `MediaPlayer` playback
- Coil 3.3.0 (`coil-compose`) + `com.github.gotson:webp-imageio` 0.2.2 for images
- JUnit 5 (JUnit Platform) — `useJUnitPlatform()` wired in both modules

## Architecture

```
Desktop App\
├── gradle\libs.versions.toml            # version catalog (single source of pins)
├── settings.gradle.kts                  # includes :core, :desktop
├── core\                                # PURE Kotlin/JVM: entities, DAOs, repos, services, network, AppContainer
└── desktop\                             # Compose Desktop UI + engine/media glue
    └── src\main\resources\              # fonts\ (JetBrains Mono TTFs), art_placeholder.png
```

Package root everywhere is `com.yatharth.musitify`.

## Key gotchas

- **Version catalog has no `classifier` support** — JavaFX platform artifacts (`:win`) are declared with literal coordinates in `desktop/build.gradle.kts`, e.g. `"org.openjfx:javafx-media:23.0.2:win"`. Do not move them into the TOML.
- **No `application` plugin in `:desktop`** — applying it collides with the compose plugin's own `run` task ("Cannot add task 'run'"). `compose.desktop.application` is self-contained; `mainClass = "com.yatharth.musitify.MainKt"`.
- **Fat JAR task is `packageUberJarForCurrentOS`** (renamed from `packageFatJar`). Output goes to `desktop\build\compose\jars\`.
- **JavaFX win-classifier jars** carry the real module code + natives (unclassified jars are 303-byte stubs). All three — `javafx-media`, `javafx-graphics`, `javafx-base` — `:win` are required at runtime; declared `implementation`.
- **`webp-imageio` 0.1.6 (per PLAN.md) does not exist on Maven Central** — pinned 0.2.2 (only 0.2.x published).
- **`gradlew.bat build` needs network on first run** — Compose/Skiko/Coil/JavaFX artifacts are fetched from Maven Central.
- **The plan put the version catalog under `buildSrc`** — standard `gradle/libs.versions.toml` is used instead; it is auto-discovered and mirrored from the Android project's catalog.
- Android Room schema v9 is reproduced as raw SQLite DDL in `core` (single `Database.kt`, `PRAGMA foreign_keys = ON`, connection per call on `Dispatchers.IO`). No Room migration chain — greenfield.
- Playback uses **JavaFX `MediaPlayer`** via `music/MusicPlayerManager.kt` with `Platform.startup {}`; never touch `Platform.exit` from the Compose UI thread.