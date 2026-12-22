# Musitify Desktop

Windows desktop port of the Android **Musitify** app (YouTube → MP3 downloader, local library, playback with scrobbling, playlists, stats, cloud sync) built with **Compose for Desktop** (JVM, Kotlin).

Source of truth: the Android project at `C:\Users\thecr\AndroidStudioProjects\Musitify` and the Spring Boot backend in this monorepo's root. The full phased plan is in [`PLAN.md`](PLAN.md).

## Status

**Phase 0 — Scaffold & build toolchain: complete.**

- Gradle 9.5.1 multi-module build (`:core`, `:desktop`) with a version catalog at `gradle\libs.versions.toml`
- Kotlin 2.4.20, Compose Multiplatform 1.9.3, JVM target 17
- JetBrains Mono fonts + album art placeholder bundled in `desktop\src\main\resources\`
- `:desktop:run` opens the app window; `:desktop:packageUberJarForCurrentOS` builds a fat JAR

## Commands

```powershell
gradlew.bat build
gradlew.bat :desktop:run
gradlew.bat :desktop:packageUberJarForCurrentOS
gradlew.bat :desktop:createDistributable
```

See [AGENTS.md](AGENTS.md) for full details and gotchas.