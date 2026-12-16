# dashhome Android app

A mobile client for the dashhome backend: the same data and sections the
web dashboard shows, usable from a phone or a tablet.

The app is the web's module dashboard, adapted to the display. The home
view is the dashboard home: the wall header (the brand, the quick-view
integration status, and the date + clock) over one widget card per
enabled module widget, each card the shortcut to the module's page. The
bottom menu bar is the app's only view navigation: the dashboard home,
one entry per installed (enabled) module, and Settings — the views are
full pages, not board tiles. The module pages and the settings carry
the same module state and settings as the web's surface (the board
file's `modules` section is opaque to the backend and normalized
client-side; the [main README](../README.md) owns the board-file and
module description). On wide displays (screen width ≥ 600 dp, e.g.
tablets) the same pages read in their wide layouts (the Calendar's
month grid and selected day sit side by side, the Hermes chat and push
feed sit side by side, and the widget cards sit two-up).

- **Home** — the dashboard home: the wall header over the widget slots —
  one card per enabled module widget (Calendar's upcoming events, the
  Home Assistant entity tiles, the Hermes conversation quick view, and
  the Immich slideshow's compact deck), each card the shortcut to the
  module's page (a note when no widget is enabled).
- **Calendar** — the same tabs/summary as the web: a Summary tab combining
  the calendars plus one tab per calendar, over the render the board's
  `calendar_mode` picks — the month grid with day detail ("month", the
  default) or the schedule summary of upcoming events ("schedule")
  (`GET /api/calendars`, `GET /api/events`).
- **Home Assistant** — the module's page (the web's HA page): the
  board's entity tiles (button and visual, each bound to one entity — a
  button tile fires the board's allowlisted toggle through the backend;
  states are polled through the backend, never stored) over the real HA
  dashboard in a WebView. The embed URL comes from `GET /api/ha/embed-url`
  (assembled server-side; the token rides in it only when
  `ha_embed.token_url` is set), so the HA URL and token never reach the
  app except through the backend. A WebView is a top-level page, so HA's
  `X-Frame-Options: SAMEORIGIN` header does not block it the way it can
  block the web's cross-origin iframe. "Browser" opens the same URL in
  the system browser.
- **Hermes** — the chat box (`POST /api/hermes/chat`, the whole
  conversation thread is sent as `conversation`, same as the web), with
  the mic button taking spoken input: the platform's speech recognition
  feeds the same send path (interim results live, the final transcript
  sent) and the reply to a voice-originated message is read aloud
  (TextToSpeech) — the mobile counterpart of the web's browser mic, with
  a graceful note when recognition or the microphone permission is
  unavailable — and the markdown push feed: the latest push plus date
  tabs for previous pushes, polled on the board's `refresh_seconds`
  interval (`GET /api/hermes/pushes[/:id]`). Markdown is rendered
  without raw-HTML support.
- **Immich** — the module's deck (the web's Immich page): the configured
  source's slides — all of the library's photos and videos, or one
  album's — photos cycled at the configured interval (the order shuffled
  on every load when shuffle is on), video slides playing inline (muted)
  and riding their natural end under a bounded safety net that skips a
  video that cannot play or stalls, a thin gold progress bar mirroring
  each slide's real on-screen duration, prev/next arrows and a caption
  Reload, and the next window of upcoming slides preloaded in the
  background while the current slide shows. Slides load through the
  backend's `/api/immich/*` routes — the backend fetches and streams
  them from the Immich server (presenting the API key if set), so the
  key never reaches the app.
- **Settings** — the app's settings page. The **Modules** section (the
  default): the overview — one row per installed module (its display
  name and its enable switch; enabling a module adds its page to the
  menu bar, and the module's widget toggle shows it on the dashboard
  home; the module state persists through `PUT /api/config/modules`, an
  opaque section the backend stores verbatim) — and, per module, a page
  (tapped from the overview's row) with the enable switch and the
  widget toggle above the module's own settings form: Calendar (the
  Google credentials — the credential fields and the secrets as
  set/keep/clear fields held server-side only —, the page's render,
  `board.views.calendar_mode`, and the calendars the module shows), Home
  Assistant (the connection settings — `board.home_assistant`, the
  server URL and the access token —, the entity tiles —
  `board.views.ha_tiles`, each bound to one entity picked from
  `GET /api/ha/entities` — and the dashboard embed settings —
  `board.ha_embed`, which HA dashboard the page embeds and whether the
  token rides in the embed URL), Hermes (the connection settings —
  `board.hermes`, the chat connection fields, the auth value, and the
  push token as set/keep/clear fields — and the conversation's
  client-side clear), and Immich (the server address and the optional
  API key — set/keep/clear, held server-side only —, the slideshow's
  source — all, or one album from a picker that lists the saved
  server's albums, with a manual refresh and a load-error/count note —,
  the interval, shuffle, the videos mix, and the media source — the
  server's pre-generated versions, or the originals). Every answer is
  adopted (the web's adopt-after-save), so the forms re-derive their
  drafts from the saved board while the page is open. Plus the app's
  own sections: Appearance (the theme set pick — the board's look: the
  default family theme or one of the seasonal / ambient sets, the
  registry `frontend/src/theme.ts` owns and the app's `Theme.kt`
  mirrors; persisted client-side), the light/dark mode pick (persisted
  client-side; the OS preference applies and is followed live until
  the user picks one), and the dynamic weather theme's board location
  (the latitude/longitude, persisted server-side via
  `PUT /api/config/weather`; the last answer's state in plain words and
  a clear back to the `WEATHER_LAT`/`WEATHER_LON` environment
  fallback), Server (the dashhome server URL, LAN address), the
  live-update interval (persisted server-side via
  `PUT /api/config/refresh`), the app's self-update (the "Update" area:
  check the public GitHub `releases/latest` of `jsnto/dashhome` for a
  newer build — a numeric per-component version compare, never a string
  compare — download the newest release's `.apk` asset with progress,
  and install it through the platform's installer, gated on the
  one-time "install unknown apps" permission; the app is sideloaded as
  an APK, so this is the only update path), and the danger zone (forget
  this server).

The app talks to the dashhome backend API — and, for the settings' Update
check, to the public GitHub releases of this repository (unauthenticated).
The dashboard has no login, so the server URL and the theme picks (the
light/dark mode and the theme set) are the only client-side settings
(SharedPreferences; the web persists the picks in localStorage).

## Building

No Android SDK or JDK is required on the build host — only a Docker
daemon. The build mirrors the lumi Android Docker pattern:

```sh
./scripts/build-apk-docker.sh
```

- Output: `android/dist/dashhome-android-release.apk` (repo root).
- The first run downloads the Android SDK (~500 MB) and the Gradle
  distribution into a Docker image; later runs reuse the
  `android_gradle-cache` volume for incremental builds.
- Every published APK is signed with the ONE permanent dashhome release
  key (see [Release signing](#release-signing)) - a stable certificate
  across builds, so on-device updates don't fail with a signature
  conflict.
- Overrides: `DASHHOME_DOCKER_IMAGE=<image>`, `OUT_DIR=<dir>`,
  `DASHHOME_RELEASE_SIGNING_DIR=<dir>`.

Install on a device (USB or wireless ADB):

```sh
adb install -r android/dist/dashhome-android-release.apk
```

On first launch, enter the dashhome server's LAN URL (e.g.
`http://10.0.0.4:3000`) on the setup screen and press **Connect** — the
app verifies the server with `GET /api/config` before saving it.

## Release signing

The permanent release signing key lives on the build host (prod480) in
`/home/jasonto/dashhome-signing` - a pointer only: the key material is
never in this repo (or in the builder image). `scripts/build-apk-docker.sh`
mounts that directory read-only at `/release` and exports
`DASHHOME_RELEASE_KEYSTORE` / `DASHHOME_RELEASE_KEYSTORE_PROPS`
(in-container paths) that `app/build.gradle.kts` uses to sign the release
build (`stableRelease` signingConfig); a local (non-Docker) release build
exports the same two variables at the host paths.

- The build script refuses to build without the key - the published
  signature must never be regenerated per build (a different certificate
  per build makes in-app updates impossible and trips Play Protect
  first-sight warnings on every release).
- Without the env vars (e.g. the JVM unit-test runs) the release buildType
  falls back to the debug signing config, so the key is never re-created
  as a side effect of a test run.
- v0.3.1 is the first release signed by this key: devices on the
  old-signed builds need a one-time uninstall + clean install of the
  first stable-signed build (see the v0.3.1 release notes).
- If the key is lost, every installed dashhome app is orphaned (an
  app re-signed by a different key cannot update in place): back the
  whole directory up - the directory's own README.md covers the backup
  and regeneration rules.

## Unit tests

The parsing/state logic (API JSON parsing, the module state's
normalization — the `modules` section's repair and the first-load
derivation from the legacy `views` — the month grid, event formatting,
push feed ordering, chat thread state, the Home Assistant tile-ID rules
(the `normalize`, `next_id`, and `display_names` golden vectors shared
with the Go suite — the fixture contract is pinned in
[frontend/test-fixtures/board-layout/README.md](../frontend/test-fixtures/board-layout/README.md)),
the slideshow's advance math (the photo interval, the video's natural
end, and the bounded ready/stall/end safety net) and its forward-preload
window (the upcoming window, the photo cache's memory bound and
oldest-first eviction, the video head fetch, and the preload deadline),
the theme set registry (the web's set order and the per-set palettes'
mirror of the web's data-set blocks), and the self-update's version
ordering + GitHub `/releases/latest` parse + APK-asset pick, plus the
install-settings action's fallback selection and the platform install
failure's surfacing copy) is covered by JVM unit tests; the markdown
push feed is covered by a Robolectric
render test that runs the real Compose + Markwon stack and
asserts the body TextView is painted with the theme's visible text color
(regression guard for the "invisible body" bug: Compose packs the ARGB
in the top 32 bits of `Color.value`, so a platform `TextView` needs
`toArgb()`, not `value.toInt()`); and the module dashboard's UI — the
dashboard home's widget cards (including the Immich slideshow's compact
deck), the bottom menu bar, the Appearance section (the theme set
dropdown and the weather location's save and clear, with the client
range validation and the answer's state note), the weather effect
layer (the snow/rain rendering, the animation clock's frame-by-frame
advance under normal motion, and the reduced-motion static frame),
the module settings flow (the overview's enable switches and the
per-module pages' widget toggles and settings forms, against the
module-settings save endpoints with their set/keep/clear secret
semantics), and the Immich deck (the advance and safety-net semantics,
the progress bar, manual navigation, and the forward preload — the
video slides' elements are scripted, a real VideoView cannot play under
Robolectric) — is covered by Robolectric Compose tests that run
the app against an in-test fake backend (an in-memory board that
records the app's writes); and the settings'
Update area — the check, the streamed download, the install-settings
action's fallback (and the no-resolving manual path), and the platform
install's outcome (the surfaced rejected-install failure, the no-error
user abort) — is covered by a Robolectric Compose test that drives the
real update flow against a local stand-in of the releases API:

```sh
docker run --rm -v "$HOME/.gradle":/home/gradle/.gradle -w /src/android \
  dashhome-apk-builder:1 ./gradlew testDebugUnitTest --no-daemon
```

(or the same `./gradlew testDebugUnitTest` inside the build image).
These run without a device; the pure-JVM tests use the `org.json:json`
artifact to mirror the platform `org.json`, and the Robolectric tests
use the `android-all` framework jar Robolectric downloads on first run.

## Stack

- Kotlin + Jetpack Compose (Material 3), single `:app` module.
- OkHttp for the API client; org.json for parsing (no serialization codegen).
- Markwon for markdown rendering (tables + strikethrough extensions; no
  HTML extension).
- AGP 8.7.3, Kotlin 2.0.21, compile/target SDK 35, min SDK 26
  (Android 8.0 — the test device runs Android 17).
- `android:usesCleartextTraffic="true"` so plain-HTTP LAN dashhome
  instances (and HTTP Home Assistant instances) work.

## Layout

```
android/
  Dockerfile                     # JDK 17 + Android SDK 35 build image
  gradle/                        # wrapper + version catalog
  app/
    src/main/kotlin/com/jsnto/dashhome/
      api/        # OkHttp client, JSON parsers, API models, and the
                  # module state (the board file's `modules` section:
                  # the single owner of its shape)
      data/       # SharedPreferences (server URL, the theme and theme
                  # set picks) + the self-update's pure version/parse
                  # logic
      ui/         # Compose screens: the dashboard home + bottom menu
                  # bar, the module pages (Calendar, Home Assistant
                  # (WebView), Hermes, the Immich deck), Settings (the
                  # modules overview + the per-module pages), setup,
                  # shared components, theme
      ui/state/   # state logic: pure, unit-tested (month grid, schedule,
                  # push feed, chat thread, the HA tile-ID rules, the
                  # slideshow's advance + preload), plus the shared
                  # board/section state and the platform voice
                  # input + read-aloud
      markdown/   # Markwon renderer + Compose MarkdownText
    src/test/kotlin/             # JVM unit tests
```
