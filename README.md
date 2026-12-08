# dashhome

A home dashboard: your calendars, your Home Assistant, Hermes, and your
Immich photos — on one page.

dashhome is a single Go process (Gin) on port **3000** that integrates with

- **Google Calendar** — each calendar in its own tab, plus a
  **Summary** tab that combines all of them into one month view;
- **Home Assistant** — the real HA dashboard embedded in an iframe in the
  Home Assistant module's page, the entity-state API, and a read-only API
  proxy for the dashboard inventory;
- **Hermes (chat)** — the Hermes module's chat page, plus the module's
  chat button (a floating orb on every page) that opens a Siri-style
  voice overlay: it listens to your question, gets the reply, and captions
  both — without leaving the page you are on; the typed and spoken
  questions take the same path, and the reply is read aloud;
- **Hermes (push)** — an authenticated endpoint for Hermes to push markdown
  to. Pushes are recorded durably under `DATA_DIR/hermes_pushes/` and
  browsable through the API (`GET /api/hermes/pushes*`); the web dashboard
  keeps no push view (the Hermes module subsumed the legacy board's chat
  and push views);
- **Immich** — the Immich module's page and dashboard-home widget: a
  slideshow of the Immich library's photos and videos (all of them, or
  one album; the videos mix is on by default), photos cycled at the
  configured interval and videos played to their natural end (a video
  slide advances when its video finishes), with optional shuffle. The
  backend reaches the server and
  streams each slide to the browser through the dashboard's own image
  and video routes, so the optional API key — held server-side — never
  reaches the browser.

The web board is a **module dashboard**. The main page is the **dashboard
home**: the date and time, the quick-view integration status, and the
widget slots — one card per enabled module widget. The **bottom menu bar**
switches the view to the module pages: the dashboard home, one button per
**installed module** (Calendar, Home Assistant, Hermes, Immich), and
Settings. A module is a plugin-like unit — a menu-bar button, a full
page, and a dashboard-home widget the user can enable or turn off. Three
of the installed modules subsume the legacy board views: the Calendar
module the calendar tile, the Home Assistant module the HA tile views and
the HA dashboard embed, and the Hermes module the chat tile (the Immich
module has no legacy view — it is a new integration); the legacy "home"
and "push" views have no module — their stored data (the `ha_embed` settings, the
push records, the legacy tile-layout fields) is preserved in the board
file but no longer rendered. Home Assistant tiles (button / visual, each
bound to one entity — see the Home Assistant section) are the HA module's
content, on its page and in its dashboard-home widget. A header button
toggles the browser's full-screen mode.

The dashboard has a **settings screen** (menu bar → *Settings*):
light/dark theme (the family-portal wall look - a warm dark green ground
with a subtle crosshatch, cream cards with gold borders and serif
small-caps heads, and a bottom row of dark module tiles; the light
variant is the day-side parchment of the same family - persisted per
browser, defaults to the OS preference), a **theme** (the board's look,
persisted per surface and rendered by every surface: the default set is
the current look, unchanged, plus the seasonal sets - Christmas, Chinese
New Year, and Halloween - and one ambient non-seasonal set, Aurora -
the night sky; each set is a palette wearing the same structure, defined
as a registry entry plus one localized CSS block per mode, so a new
theme is a cheap, localized change), a **weather theme** (the
board's location - its latitude/longitude, persisted to `dashhome.json`
as `board.weather` or set via `WEATHER_LAT`/`WEATHER_LON` - whose
keyless Open-Meteo current weather the backend resolves server-side:
snowing shows snow on the UI, raining shows rain, and clear/partly
cloudy or any degraded state leaves the selected static theme standing
- no key or credential ever reaches the browser, and a down source is
a degraded answer, never an error), a
**Modules** section (the default): one row per installed module —
install it or remove it from the dashboard (its menu button and widget
leave with it), toggle its dashboard-home widget option, and edit its
configuration — the Calendar module's Google credentials (the credential
fields, and the Google login state and credential mode), its page view
(month grid or schedule summary), and its configured calendar list, the
Home Assistant module's connection settings (the server URL and the
access token), its entity tiles (a button or visual tile bound to one
entity each, picked from `GET /api/ha/entities`), and its dashboard embed
settings (which HA dashboard the module page embeds, and whether the
token rides in the embed URL), the Hermes module's connection settings
(the chat connection fields, the auth value, and the push token) and its
conversation (clear it), and the Immich module's server address,
optional API key, and slideshow source (all photos and videos, or one
album). The modules' connection settings persist to `dashhome.json` in
their own sections (`board.google`, `board.home_assistant`,
`board.hermes`; see Configuration below), alongside the module's state
(which modules are installed, which widgets are on), persisted to
`dashhome.json` as `board.modules` (an opaque JSON section the backend
stores verbatim), the board's weather location (`board.weather`;
see the weather theme above), and an Updates section (the
live-update interval — how often the calendar widget re-fetches from the
backend, persisted to `dashhome.json`). The menu bar's *Settings*
button opens the page — its own view, like the module pages.

Live updates: the calendar widget polls the backend on the configured
interval; the Home Assistant module polls entity states on its own fixed
cadence; the board's weather (the dynamic weather theme's signal) polls
every thirty minutes (the backend caches the keyless upstream fetch for
fifteen minutes per location); the backend otherwise fetches fresh data
from each configured service on every request — except the read-only HA
dashboard-inventory proxy, which caches with a short TTL.

The React frontend talks only to the backend API; all integrations live in
the backend.

```
+--------------------------------------------------------------+
| nginx (:8000) — serves the React (Vite) build: the dashboard |
|   home (date/time, quick-view widgets) and the module pages    |
|   (Calendar, Home Assistant, Hermes, Immich) + the voice       |
|   chat overlay.                                               |
|   /api/* is proxied same-origin to the backend; /assets/     |
|   bundles are immutable; the client router owns other paths. |
+--------------------------------------------------------------+
| dashhome (Go + Gin, :3000)                                   |
|                                                               |
|  /api  ──► Google Calendar   (list calendars, list events)    |
|        ──► Home Assistant    (entity states, dashboards)      |
|        ──► Hermes chat       (POST message, get reply)        |
|        ◄── Hermes push       (POST markdown, token-auth)      |
|        ──► Immich            (albums, slideshow, media)       |
+--------------------------------------------------------------+
```

## Quick start

Requirements: Go ≥ 1.26.3, Node 22 (pinned in `frontend/.nvmrc` and the
frontend `engines` field), and the integrations you want to use
(Home Assistant, Google Cloud, a Hermes API, an Immich server).

```sh
# 1. configure
cp .env.example .env        # then edit the values
cp dashhome.example.json dashhome.json # optional: pick the entities/calendars

# 2. build the frontend (served by the Go binary)
make web

# 3. run everything on :3000
set -a; . ./.env; set +a
make run        # or: go run ./cmd/dashhome
```

Open http://localhost:3000.

For frontend development with hot reload:

```sh
make run          # backend on :3000
make run-web      # Vite dev server on :5173 (proxies /api to :3000)
```

## Docker

Or run the whole app with Docker Compose. There are two services:
`backend` builds the Go binary from the root `Dockerfile` (the API, on a
fixed internal port 3000) and `frontend` builds the React app and serves
it with nginx from `frontend/Dockerfile` (on 8000). The frontend proxies
`/api/` to the backend same-origin, so the app's relative `/api/...`
calls need no changes and there is no CORS:

```sh
cp .env.example .env    # then edit the values
docker compose up -d --build
```

Open http://localhost:8000 for the dashboard; the API is on
http://localhost:3000.

- The app's environment variables are passed into the backend container
  from `.env`. Set `BACKEND_PORT` / `FRONTEND_PORT` in `.env` to move
  the published host ports (defaults `3000` / `8000`); the
  container-side ports stay fixed. No credentials are stored in the
  images or the compose file.
- Push records and the Google token cache live in the `data` named
  volume on the backend, so they survive container rebuilds.
- To use a dashboard config file, create `./dashhome.json` at the stack
  root (see `dashhome.example.json`): the compose file already bind-mounts
  it read-write into the backend at the `CONFIG_FILE` default path
  (`/app/dashhome.json`), because the settings screen persists the refresh
  interval into it. For settings persistence the file must exist on the
  host and be writable by the container's `dashhome` user (uid 100; e.g.
  `chmod 666 ./dashhome.json`); the calendar IDs inside are yours to edit.
  It is optional at startup — if it is absent, Docker auto-creates a
  directory at the host path, the backend logs one line and runs
  unconfigured, and a settings save reports the board file as not
  writable.
- In the service-account mode (the `.env.example` default), the app exits
  at startup unless the key file at `GOOGLE_APPLICATION_CREDENTIALS`
  (default `/secrets/google-sa.json`) is present; add a volume entry
  mounting it (e.g. `./secrets/google-sa.json:/secrets/google-sa.json`)
  or point the variable at a mounted path.

`docker compose down` stops and removes the stack (add `-v` to also drop
the `data` volume).

## Android app

There is also a native Android app (`android/`) — a mobile client for the
same backend with the web's module dashboard: the dashboard home (a
card per enabled module widget), the bottom menu bar, and the module
pages — Calendar (the same tabs, month grid or schedule summary per the
board's `calendar_mode`), the real Home Assistant dashboard in a
WebView, the Hermes chat and markdown push feed, and the Immich
photo/video deck — plus the module settings (the overview and the
per-module pages with their enable/disable and widget toggles). Both
clients read the same `dashhome.json`; the app talks to the dashhome
API; see
[`android/README.md`](android/README.md) for the app's description,
building (Docker — no Android SDK on the host), and tests.

## Configuration

Service settings (Home Assistant, Google Calendar, Hermes) can also be set
in the settings UI (each module's connection settings, in the module's own
section of the Modules screen): a value saved there (`board.home_assistant`,
`board.google`, or `board.hermes` in `dashhome.json`) wins over the matching
environment variable, which wins over the documented default, and takes
effect without a restart. Server and
deploy variables stay in the environment. Everything else comes from
environment variables (see `.env.example`) plus an optional dashboard
config file. Never commit real credentials.

### Home Assistant

| Variable | Meaning |
|---|---|
| `HOMEASSISTANT_URL` | Base URL, e.g. `https://ha.example.com` |
| `HOMEASSISTANT_TOKEN` | Long-lived access token (HA → Profile → Security) |

Which entities the entity API shows is **driven by `dashhome.json`**, not
code — edit `ha_entities` (and optional `ha_labels`) and restart (or
reload) to change what `GET /api/ha/entities` returns without a code
change. With an empty or missing `ha_entities`, all entities are
returned.

**Board tiles.** Home Assistant-backed tiles are the HA module's tiles,
added from the settings screen's Modules → Home Assistant section (or by
hand in `views.ha_tiles` below): each tile binds to exactly one entity and
is either a **button** tile (fires the board's allowlisted `toggle` action
— the API also accepts `turn_on`/`turn_off`, on any entity domain; the
toggle button wears the switch's current state — a dark button offering
*Turn off* while the entity is on, a bright button offering *Turn on*
while it is off, kept in sync with the tile's state polling) or a
**visual** tile (shows the entity's current state). Entity states are
polled by the browser while the HA module is on screen (its page or its
dashboard-home widget) — never stored, and the token stays on the server;
the only write path to HA is `POST /api/ha/service` with the allowlisted
actions (see the API table).

**Dashboard embed (iframe).** The HA module's page embeds the real HA
dashboard in an iframe at the `HOMEASSISTANT_URL` origin
(the viewer's browser loads HA directly — dashhome's backend being reachable
does not make HA reachable to the viewer's browser). Two deployment notes:

- Home Assistant sends `X-Frame-Options: SAMEORIGIN` by default, which makes
  browsers refuse the cross-origin iframe. The refusal renders inside the
  frame as a "refused to connect" page naming the HA host, while the same
  URL opens fine in a new tab (a top-level page is not subject to framing
  rules) — a useful tell that this is the cause. On instances that send the
  header, turn off **Send X-Frame-Options** (HA → Settings → System →
  Network). That weakens clickjacking protection for the HA UI on that
  origin — acceptable on a trusted home network.
- Auth: by default the iframe relies on the browser's own HA session — the
  first visit shows HA's login page inside the frame and the (partitioned)
  browser storage keeps it logged in afterwards. If the HA version still
  supports URL-token auth and you prefer that, set
  `"ha_embed": { "token_url": true }` in `dashhome.json`: the embed URL is
  assembled **server-side** with `?auth_long_lived=…` (same
  `HOMEASSISTANT_TOKEN`), so the token never lands in `dashhome.json` or
  browser storage — only in the iframe's own URL (visible in that context's
  history).

The backend also proxies the read-only dashboard inventory (WS
`lovelace/dashboards/list`, with the older `get_dashboards` name probed
automatically): see `GET /api/ha/dashboards` below.

### Google Calendar

Pick **one** credential mode:

1. **Service account** (recommended for a home server)
   - In Google Cloud: create a service account, enable the *Google Calendar
     API*, and download its JSON key.
   - `GOOGLE_APPLICATION_CREDENTIALS=/path/to/sa.json`
   - Share each calendar you want to see with the service account's email
     address (viewer access).
   - Optional `GOOGLE_DOMAIN=user@workspace.com` enables domain-wide
     delegation (the service account acts as that user).
   - The dashboard shows every calendar visible to the credentials, or the
     calendars listed in `dashhome.json` → `calendars`. For a service
     account, each `calendars` entry is one calendar the service account
     is shared on, and the calendar ID is the email address of the account
     the calendar is shared from. A shared calendar can be missing from
     the API's calendar list (sharing propagation quirk); a configured ID
     is still shown as a tab and fetched by ID in that case.
2. **3-legged OAuth** (personal Google account)
   - Create an *OAuth client* (Web application). Authorized redirect URI:
     `<https://your-host>/api/auth/google/callback`.
   - `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_REDIRECT_URI`.
   - Open http://localhost:3000/api/auth/google/login once; the token is
     cached in `DATA_DIR` and refreshed automatically. The dashboard's
     Calendar area shows a "Sign in to Google" button while this is pending.
3. **Static access token** (development): `GOOGLE_ACCESS_TOKEN=ya29.…`

`GOOGLE_API_ENDPOINT` can override the Calendar API base URL (advanced:
proxy or tests).

### Hermes chat

| Variable | Meaning |
|---|---|
| `HERMES_BASE_URL` | Base URL of the Hermes API (no trailing slash) |
| `HERMES_CHAT_PATH` | Chat endpoint path (default `/chat/completions`) |
| `HERMES_AUTH_HEADER` | Header name to send (default `Authorization`) |
| `HERMES_AUTH_VALUE` | Full header value, e.g. `Bearer sk-…` (empty = no auth) |

**Expected contract** (kept in one module — `backend/hermes` — so it is
easy to adapt to your real Hermes service): Hermes speaks the
OpenAI-compatible chat-completions contract.

- Request: `POST {base}{path}` with `Content-Type: application/json` —
  a top-level `messages` array built from the conversation history
  (oldest first) followed by the current user message as the final turn:

  ```json
  {
    "messages": [
      { "role": "user", "content": "earlier question" },
      { "role": "assistant", "content": "earlier reply" },
      { "role": "user", "content": "how's the house?" }
    ]
  }
  ```

- Response: the OpenAI envelope; the reply text is at
  `choices[0].message.content`. A 2xx body without it (missing or empty
  `choices`, empty `content`) is treated as an error, not a reply:

  ```json
  {
    "id": "chatcmpl-…",
    "object": "chat.completion",
    "choices": [
      {
        "index": 0,
        "message": { "role": "assistant", "content": "all quiet on the dashhome front" },
        "finish_reason": "stop"
      }
    ]
  }
  ```

### Hermes push

| Variable | Meaning |
|---|---|
| `HERMES_PUSH_TOKEN` | Shared secret Hermes must present (empty = push endpoint disabled) |

Hermes pushes markdown with:

```sh
curl -X POST https://<host>/api/hermes/push \
  -H "Authorization: Bearer $HERMES_PUSH_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"markdown": "## Morning brief\n\n- Front door: closed", "source": "hermes"}'
```

The token may also be sent as `X-Hermes-Token: <token>` or `?token=<token>`.
Each push is stored as a dated JSON record under `DATA_DIR/hermes_pushes/`
(durable across restarts). The web dashboard keeps no push view; the
records are browsable through the API (the latest and the history).

### Immich

The Immich module's settings have no environment-variable layer: they are
saved from the settings screen (Modules → Immich) and persisted to
`dashhome.json` as the `immich` section (see below), taking effect
without a restart.

| Field | Meaning |
|---|---|
| `url` | The Immich server's base URL (e.g. `http://10.10.20.210:2283`); empty resolves to the home-lab default |
| `api_key` | The optional Immich API key (presented as `X-Api-Key`; held server-side only — the board surface reports only whether one is set) |
| `source` | The slideshow's photos and videos: `"all"` (the library's most recent) or `"album"` (one album) |
| `album_id` | The album's ID (required when `source` is `"album"`; the settings' album picker lists `GET /api/immich/albums`) |
| `media_source` | The versions of the photos and videos the slideshow serves: `"transcoded"` (default — the server's pre-generated versions, streamed directly for near-instant first views) or `"original"` (the full-size originals, with the board-side HEIC-to-JPEG and one-time video transcodes) |
| `interval_seconds` | Seconds a photo slide is shown (2–600, default 8); a video slide plays to its natural end — the interval never cuts a video off |
| `shuffle` | Randomize the slide order on every load (default on) |
| `videos` | Mix the source's videos into the slideshow deck (default on — the deck carries photos and videos alike; a stored `false` is a deliberate off) |

The slides load through the dashboard's own image and video routes (the
backend fetches them from the Immich server) rather than cross-origin
from the server, so the API key never reaches the browser. The media
source decides what each route presents. In the transcoded media source
(the default) the image route streams the asset's pre-generated preview
JPEG (`GET /assets/{id}/thumbnail?size=preview` — no board-side HEIC
transcode; the server already made the JPEG) and the video route streams
the asset's pre-generated playback MP4 (`GET /assets/{id}/video/playback`
— no board-side download, transcode, or cache), so a slide's first view
is near-instant; a pre-generated file that is missing or still pending
degrades to the original path below (the deck never loses a slide to the
media source). In the original media source the image route serves each
photo original as-is — a HEIC/HEIF original is transcoded to JPEG before
it reaches the browser (the viewer cannot decode HEIC; the image route
row in the API table below) — and the deck lists only the encodings the
route can present (a TIFF, a camera RAW, or a live photo's video part is
dropped), so a library's HEIC stills no longer show up as broken slides.
The video route presents each video original the browser can play
natively (H.264/MP4 as-is, H.264 in another container remuxed to MP4) and
transcodes the rest once to H.264/MP4 (the video route row in the API
table below). Both transcodes
run the backend's `magick` and `ffmpeg` CLIs — the Docker runtime image
ships them, a host install needs them on `PATH` — and without a CLI the
affected route degrades to the original bytes (the route still answers).

### Dashboard config file (`dashhome.json`)

```json
{
  "ha_entities": ["climate.thermostat", "sensor.front_door"],
  "ha_labels": { "climate.thermostat": "Thermostat" },
  "calendars": [
    { "id": "family@gmail.com", "label": "Family" },
    { "id": "work@gmail.com", "label": "Work" }
  ],
  "refresh_seconds": 30,
  "ha_embed": { "url_path": null, "token_url": false },
  "modules": {
    "calendar": { "enabled": true, "widgets": { "events": true } },
    "home_assistant": { "enabled": true, "widgets": { "tiles": true } },
    "hermes": { "enabled": true, "widgets": { "chat": true } },
    "immich": { "enabled": true, "widgets": { "slideshow": false } }
  },
  "immich": {
    "url": "http://10.10.20.210:2283",
    "api_key": "",
    "source": "all",
    "media_source": "transcoded",
    "interval_seconds": 8,
    "shuffle": true,
    "videos": true
  },
  "weather": { "lat": 47.1, "lon": 8.4 },
  "views": {
    "calendar_mode": "month",
    "ha_tiles": [{ "id": "ha-1", "entity": "light.kitchen", "kind": "button" }]
  }
}
```

- `ha_entities` — entity IDs the entity API returns, in order.
  Empty/missing = all entities.
- `ha_labels` — friendly labels per entity (falls back to the entity's
  `friendly_name`).
- `calendars` — calendar IDs to show as tabs, in order. Empty/missing =
  show every visible calendar. Each entry is one calendar; multiple
  entries = multiple calendars. For a Google service account, the
  calendar ID is the email address of the account a calendar is shared
  from (e.g. the personal account of the person who shared it), and each
  entry is one calendar the service account is shared on. Configured IDs
  are shown and fetched even when the API's calendar list does not (yet)
  return them — with a service account that list can be empty until
  Google propagates the sharing.
- `refresh_seconds` — UI polling interval hint (default 30, range 5–3600).
  Editable from the dashboard's settings screen, which persists it here.
- `grid` — the tile grid's dimensions in units: `{"cols": N, "rows": M}`
  (1–24 per axis, default 12 × 12). A legacy board field — neither the
  web module dashboard nor the Android app renders a tile grid, so both
  leave the value untouched; the server still repairs it. Set by hand in
  `dashhome.json` (no API route writes it); stored placements that fall
  outside a shrunken grid are served repaired back to automatic placement.
- `ha_embed` — the full-dashboard iframe (optional; missing = default
dashboard, no token in the URL):
  - `url_path` — dashboard `url_path` to embed (`null` = the default
    dashboard; find the value in the HA UI sidebar or via
    `GET /api/ha/dashboards`).
  - `token_url` — put the long-lived token in the embed URL (server-side
    only). Default `false`. See the notes above.
- `modules` — the dashboard's module state (optional; missing = the
  first-load derivation from the legacy `views`: every module installed,
  each widget following what the legacy board was showing). An opaque JSON
  section owned by the clients (the web frontend and the Android app) —
  the backend stores and passes it through verbatim without interpreting
  it, and each client normalizes it. Each client persists the complete
  section on each save (Settings → Modules): per installed module
  an `enabled` flag (installed: the module has a menu-bar button and a
  page) and a `widgets` map of the module's dashboard-home widget options
  (Calendar: `events`, Home Assistant: `tiles`, Hermes: `chat`,
  Immich: `slideshow`).
- `immich` — the Immich module's settings (optional; missing = the
  documented defaults, including the home-lab default address): `url`
  (the server's base URL; empty resolves to the home-lab default),
  `api_key` (optional; the backend presents it as `X-Api-Key` and never
  includes it in API responses — the board surface reports only
  `api_key_set`), `source` (`"all"` the library's most recent photos and
  videos, or `"album"` one album), `album_id` (required when `source` is
  `"album"`), `media_source` (`"transcoded"`, the default — the server's
  pre-generated preview JPEGs and playback MP4s, streamed directly — or
  `"original"`, the full-size originals with the board-side transcodes;
  an absent or unknown value repairs to the default),
  `interval_seconds` (2–600, default 8), `shuffle` (default
  `true`), and `videos` (mixes the source's videos into the deck; default
  on, a stored `false` is a deliberate off). Hand-edited values are
  repaired to the documented defaults, not rejected.
- `weather` — the board's weather location (the dynamic weather
  theme's signal; optional; missing = the `WEATHER_LAT`/`WEATHER_LON`
  environment fallback, and the dynamic weather theme stays off until a
  location is set): `lat` (−90…90) and `lon` (−180…180) — the
  latitude/longitude the backend resolves the current weather for, via
  the keyless Open-Meteo endpoint fetched **server-side** (no key or
  credential ever reaches the browser or the app). Saved from the
  settings screen's Appearance section (the latitude/longitude fields)
  or `PUT /api/config/weather` (the Appearance section also offers a
  clear back to the environment fallback); a one-sided or out-of-range
  hand edit is not rejected — the stored section is dropped and the
  backend falls back to `WEATHER_LAT`/`WEATHER_LON` (or to no location
  if those are unset).
- `views` — the legacy tile-layout section. The module dashboard (both
  clients) reads three of its fields — `calendar_mode` (how the Calendar
  module's page
  renders), `ha_tiles` (the Home Assistant module's tiles), and `hidden`
  (only for the first-load widget derivation when no `modules` section
  exists yet) — and writes only the first two (Settings → Modules, both
  clients); the rest of the section is legacy board data, preserved in
  the board file (the server still accepts and repairs it) and no longer
  rendered by any client:
  - `order` — the board tile IDs (the four view IDs `calendar`, `chat`,
    `home`, `push` plus every `views.ha_tiles` id) in the tile grid's
    reading order (row by row, left to right); the API always returns it
    as a permutation of the board tile IDs.
  - `hidden` — the board tile IDs hidden from the board (a subset of the
    board tile IDs); a hidden tile is not rendered and needs no data
    polling.
  - `calendar_mode` — how the Calendar module's page renders: `"month"`
    (the month grid) or `"schedule"` (a chronological list of upcoming
    events). Editable from Settings → Modules → Calendar.
  - `sizes` — a per-tile map of board tile ID to size step: `"s"` (a third of
    the grid width), `"m"` (a half, the default), `"l"` (two thirds),
    or `"xl"` (the full row). The step is a fraction of the grid's
    `cols` (rounded, clamped to 1–`cols`); on the default 12-unit grid
    that is 4 / 6 / 8 / 12 units. Missing/absent entries fall back to
    `"m"`.
  - `geometry` — a per-tile map of tile ID (view ID or HA tile ID) to a
    fixed grid cell `{"x", "y", "w", "h"}` (1-based columns and rows,
    `1 ≤ x ≤ cols-w+1`, `1 ≤ y ≤ rows-h+1`, `w ≤ cols`, `h ≤ rows`, the
    cell must stay inside the board and must not overlap another placed
    tile). Tiles with no entry are placed automatically
    in board order (row by row); a fixed tile renders at its stored
    cell, width included. On load, invalid entries (out of bounds,
    non-integer, non-object, or overlapping) are dropped and the tile
    falls back to auto placement; on save, out-of-bounds placements are
    refused with 400 `bad_views`, malformed values (non-integer or
    non-object) refuse the request with 400 `bad_request`, and
    overlapping entries are dropped with the tile falling back to auto
    placement — the server never serves a colliding layout.
  - `ha_tiles` — the Home Assistant module's tiles, in board order: an `id`
    (`ha-<name>`, 1–16 lowercase alphanumerics), the bound `entity`
    (entity ID), a `kind` (`"button"` or `"visual"`), and an optional
    `label` shown on the tile instead of the entity's own label. Settings
    → Modules → Home Assistant replaces this list wholesale on each save;
    IDs dropped from the list are also removed from `order`, `hidden`,
    `sizes`, and `geometry`.
  Hand-edited values are repaired, not rejected: unknown IDs are dropped
  (missing board tile IDs re-appear in the default order), an unknown
  `calendar_mode` falls back to `"month"`, `sizes` entries with an
  unknown board tile ID or an unknown step fall back to the default size,
  `grid` dimensions outside 1–24 fall back to 12 per axis, `geometry`
  entries that fall outside the grid (columns or rows) or overlap a
  neighbour are dropped (the tile falls back to automatic placement), and
  `ha_tiles` entries with a bad id, entity, or kind are dropped.

- `home_assistant` — the Home Assistant module's connection settings
  (optional; missing = environment variables only): `url` and `token`.
  Saved from Settings → Modules → Home Assistant; a value saved here wins
  over the matching environment variable, which wins over the documented
  default, and takes effect without a restart. The token is only ever
  written, never read back: the board surface reports only whether it is
  set.

- `google` — the Calendar module's Google credential settings (optional;
  missing = environment variables only): `service_account_file`, `domain`,
  `client_id`, `client_secret`, `redirect_uri`, `token_cache`,
  `access_token`, `endpoint`. Saved from Settings → Modules → Calendar;
  a value saved here wins over the matching environment variable, which
  wins over the documented default, and takes effect without a restart.
  The client secret and the static access token are only ever written,
  never read back: the board surface reports only whether they are set.

- `hermes` — the Hermes module's connection settings (optional; missing
  = environment variables only): `base_url`, `chat_path`, `auth_header`,
  `auth_value` (the chat API's authentication value), and `push_token`.
  Saved from Settings → Modules → Hermes; a value saved here wins over
  the matching environment variable, which wins over the documented
  default, and takes effect without a restart. The auth value and the
  push token are only ever written, never read back: the board surface
  reports only whether they are set.

- The retired `services` section (board files written before the module
  settings): on load its stored values are merged into the per-module
  sections above, field by field (a value already stored in the new
  section wins — it was written more recently by the module's settings —
  and an empty new field adopts the legacy value); the legacy section is
  then inert (nothing reads it anymore) and drops from the board file on
  the next write. A config written in the old shape loads and behaves
  identically, with no configured value lost.

Path: `CONFIG_FILE` (default `./dashhome.json`).

### Other

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `3000` | Listen port (the Docker backend is pinned to this) |
| `BACKEND_PORT` | `3000` | Docker: published host port for the backend (API) service |
| `FRONTEND_PORT` | `8000` | Docker: published host port for the frontend (dashboard) service |
| `DATA_DIR` | `./data` | Push records + Google token cache + the Immich transcode cache (HEIC-to-JPEG photos and remuxed/transcoded videos) |
| `CONFIG_FILE` | `./dashhome.json` | Dashboard config |
| `WEATHER_LAT` / `WEATHER_LON` | — (unset) | The board's weather location fallback (the dynamic weather theme's signal): used when no valid `board.weather` section is saved (a valid saved board location always wins); out-of-range or non-numeric values are ignored (no location: the dynamic theme stays off) |

## API

| Route | Description |
|---|---|
| `GET /healthz` | Liveness probe |
| `GET /api/config` | Dashboard config + integration status (no secrets) |
| `PUT /api/config/refresh` | `{"refresh_seconds": n}` (5–3600) → persist to `dashhome.json` (the board file must be writable by the backend), `200 {board}` |
| `PUT /api/config/views` | `{"calendar_mode": "month"\|"schedule", "ha_tiles": [...]}` (any subset; omitted fields keep their value, `ha_tiles` replaces the list) — the module dashboard's half of the legacy views section (the Calendar module's page view, the Home Assistant module's tiles); the legacy layout fields (`order`, `hidden`, `sizes`, `geometry`) remain accepted and repaired as before (no client renders them any more) → persist to `dashhome.json` (the board file must be writable by the backend); invalid field values are refused with `400 bad_views`, `503` when the board file is missing or not writable, `200 {board}` |
| `PUT /api/config/modules` | The dashboard's module state (a JSON object — the section is opaque to the backend, stored and echoed back verbatim; a non-object or > 64 KiB body is refused with `400 bad_modules`) → persist to `dashhome.json` as `board.modules` (the board file must be writable by the backend), `503` when the board file is missing or not writable, `200 {board}` |
| `PUT /api/config/calendars` | `{"calendars": [{"id": "…", "label": "…"}]}` (a full-list replacement; an empty list restores "show every calendar visible to the credentials") → persist the Calendar module's configured calendars to `dashhome.json` (the board file must be writable by the backend); bad entries are refused with `400 bad_calendars`, `503` when the board file is missing or not writable, `200 {board}` |
| `PUT /api/config/ha-embed` | `{"url_path": "…" \| null, "token_url": bool}` (both required; `url_path` takes any string — leading/trailing slashes are ignored — and an empty one is stored as `null` = the default dashboard) → persist the Home Assistant module's dashboard-embed settings to `dashhome.json` (the board file must be writable by the backend); a malformed body is refused with `400 bad_request`, `503` when the board file is missing or not writable, `200 {board}` |
| `PUT /api/config/home-assistant` | `{"url": "…", "token": "…"}` (a complete statement of the Home Assistant module's connection settings; the token omitted or null keeps the stored token, an empty string clears it back to the environment fallback) → persist them to `dashhome.json` as `board.home_assistant` (the board file must be writable by the backend); a malformed body is refused with `400 bad_request`, `503 no_board_file` when the board file is missing, `503 board_file_not_writable` when it is not writable, `200 {board, integrations}` (the saved board, the token masked) |
| `PUT /api/config/google` | `{"service_account_file": "…", "domain": "…", "client_id": "…", "client_secret": "…" (omitted or null keeps the stored secret; an empty string clears it), "redirect_uri": "…", "token_cache": "…", "access_token": "…" (omitted or null keeps the stored token; an empty string clears it), "endpoint": "…"}` (a complete statement of the Calendar module's Google credential settings; the secrets excepted) → persist them to `dashhome.json` as `board.google` (the board file must be writable by the backend); a malformed body is refused with `400 bad_request`, `503 no_board_file` when the board file is missing, `503 board_file_not_writable` when it is not writable, `200 {board, integrations}` (the saved board, the secrets masked) |
| `PUT /api/config/hermes` | `{"base_url": "…", "chat_path": "…", "auth_header": "…", "auth_value": "…" (omitted or null keeps the stored value; an empty string clears it), "push_token": "…" (omitted or null keeps the stored token; an empty string clears it)}` (a complete statement of the Hermes module's connection settings; the secrets excepted) → persist them to `dashhome.json` as `board.hermes` (the board file must be writable by the backend); a malformed body is refused with `400 bad_request`, `503 no_board_file` when the board file is missing, `503 board_file_not_writable` when it is not writable, `200 {board, integrations}` (the saved board, the secrets masked) |
| `PUT /api/config/immich` | `{"url": "…", "api_key": "…" (omitted or null keeps the stored key; an empty string clears it), "source": "all"\|"album", "album_id": "…", "media_source": "transcoded"\|"original" (which versions of the photos and videos the slideshow serves; the default is transcoded), "interval_seconds": n, "shuffle": bool, "videos": bool (mixes the source's videos into the deck; omitted keeps the default, on)}` — a complete statement of the Immich module's settings (the key excepted) → persist them to `dashhome.json` as `board.immich` (the board file must be writable by the backend); a malformed body is refused with `400 bad_request`, an invalid section with `400 bad_immich`, `503 no_board_file` when the board file is missing, `503 board_file_not_writable` when it is not writable, `200 {board, integrations}` (the saved board, the key masked) |
| `GET /api/weather` | The board's current weather (the dynamic weather theme's signal): the keyless Open-Meteo current weather for the board's location (a saved `board.weather` section, else `WEATHER_LAT`/`WEATHER_LON`), fetched **server-side** — no key or credential ever reaches the client; the answer carries only public forecast fields. The route **never errors for a degraded source**: no location set answers `200` with `condition "unknown"`, `status "no_location"` (no upstream call); the source down answers the last honest fetch flagged `stale` while it is within the six-hour stale window, else `200` with `condition "unknown"`, `status "unavailable"` (the client leaves the selected static theme standing — there is no error surface for this). The upstream fetch is cached server-side for fifteen minutes per location (the board's poll stays cheap: ≤ ~96 upstream calls a day), and the WMO weather code maps to the effect layer's conditions (`snow`, `rain`, `clear`, `partly`, `cloudy`, `fog`, else `unknown`) |
| `PUT /api/config/weather` | `{"lat": n, "lon": n}` (both coordinates together: lat −90…90, lon −180…180) → persist the board's weather location to `dashhome.json` as `board.weather` (the board file must be writable by the backend); `{"lat": null, "lon": null}` clears it (back to the environment fallback — the dynamic weather theme stays off until a location is saved); a one-sided or out-of-range save is refused with `400 bad_weather`, `503 no_board_file` when the board file is missing, `503 board_file_not_writable` when it is not writable, `200 {board}` |
| `GET /api/calendars` | Calendar tabs: the configured `calendars` (shown even if the API's calendar list omits them), else every calendar visible to the credentials (labels from config) |
| `GET /api/events?start=&end=&calendar=` | Events in a range (RFC3339 or `YYYY-MM-DD`); optional `calendar` ID; otherwise all configured calendars (summary) |
| `GET /api/ha/entities` | Configured entities with current states |
| `POST /api/ha/service` | `{"entity_id": "light.kitchen", "action": "toggle"\|"turn_on"\|"turn_off"}` → calls the HA service matching the action on that entity (only these three actions are accepted, on any entity domain, via `homeassistant.toggle`/`turn_on`/`turn_off`), `404 ha_entity_not_found`, `502 homeassistant_unavailable` when HA cannot be reached, `503 homeassistant_not_configured`, `200 {ok: true}` |
| `GET /api/ha/embed-url` | Fully-formed iframe URL for the Home Assistant module page's dashboard embed (token only when `ha_embed.token_url`) |
| `GET /api/ha/dashboards?reload=1` | Dashboard inventory (metadata only; `reload` bypasses the TTL cache) |
| `POST /api/hermes/chat` | `{message, conversation}` → `{reply}` |
| `POST /api/hermes/push` | Authenticated markdown push → `201 {push}` |
| `GET /api/hermes/pushes?limit=` | Previous pushes, newest first |
| `GET /api/hermes/pushes/latest` | Latest push |
| `GET /api/hermes/pushes/:id` | One push by ID |
| `GET /api/immich/albums` | The Immich server's albums (the module settings' album picker options: `{id, name, asset_count}`); `503 immich_not_configured`, `502 immich_unavailable` when the server cannot be reached, `200 {albums}` |
| `GET /api/immich/slideshow` | The configured slideshow's slide list (up to 200 slides, newest first; the source's photos and videos mixed when the `videos` setting is on (the default) — each entry's `kind` ("photo" or "video") picks its `url`: the dashboard's own image route `GET /api/immich/image/:id` or video route `GET /api/immich/video/:id`) plus the deck's dropped counts (`dropped`: the per-kind counts of the source's assets the deck drops because the browser cannot present them — the honest empty-deck message's signal, an empty deck with a non-zero count is a source with undecodable content, not an empty source); `503 immich_not_configured`, `502 immich_unavailable` when the server cannot be reached, `200 {slides, dropped}` |
| `GET /api/immich/image/:id` | One slide's image (the browser's image path — the optional API key is presented server-side and never reaches the browser): in the transcoded media source (the default) the asset's pre-generated preview JPEG (`/assets/{id}/thumbnail?size=preview`) streams through directly — no board-side HEIC transcode; a preview that is missing or unservable degrades to the original path below (the deck never loses a slide to the media source). In the original media source the asset's original bytes are served as-is byte-identical — except a HEIC/HEIF original, which the backend transcodes to JPEG (the viewer cannot decode HEIC) and serves as `image/jpeg`, caching the result per asset under the data dir so each photo converts once; `503 immich_not_configured`, `502 immich_unavailable` when the server cannot be reached |
| `GET /api/immich/video/:id` | One slide's video (the browser's video path — the optional API key is presented server-side and never reaches the browser): in the transcoded media source (the default) the asset's pre-generated playback MP4 (`/assets/{id}/video/playback`) streams straight through with the browser's `Range` honored (206 head/seek fetches, 416 mirrored) — no board-side download, transcode, or cache; a playback file that is missing or unservable degrades to the original path below (the deck never loses a slide to the media source). In the original media source the browser-decodable H.264/MP4 original streams through byte-identical (no cache), an H.264 original in another container (MOV, MKV, …) is remuxed to MP4 without re-encoding, and every other video original (HEVC and the rest of the common encodings) is transcoded once to H.264/MP4 — each remux/transcode cached per asset under the data dir so each video converts once; a probe or transcode failure degrades to the original bytes (the route still answers); `503 immich_not_configured`, `502 immich_unavailable` when the server cannot be reached |
| `GET /api/auth/google/login` | OAuth login URL (OAuth mode) |
| `GET /api/auth/google/callback` | OAuth code exchange → redirect to `/` |

Errors are JSON: `{"error": "code", "detail": "..."}`. Unconfigured
integrations return `503` with a `*_not_configured` code; the UI turns these
into friendly setup notes.

## Security notes

- The Hermes push endpoint is gated by the shared token (constant-time
  compare); leaving `HERMES_PUSH_TOKEN` empty disables ingestion.
- Push record IDs are validated against a strict pattern (no path
  traversal).
- Markdown from Hermes is stored as-is under `DATA_DIR/hermes_pushes/`;
  the web dashboard renders no push view, and where pushed markdown is
  rendered (the Android app) raw HTML is not enabled, so pushed content
  cannot inject HTML.
- `GET /api/config` exposes only non-secret board settings and per-integration
  booleans; tokens and credentials (in `.env` or `dashhome.json`) are never
  included in API responses — the per-module connection settings
  (`board.home_assistant`, `board.google`, `board.hermes`) report only
  whether a secret field is set, never its value. One deliberate exception:
  `GET /api/ha/embed-url` returns the
  embed URL with `?auth_long_lived=<token>` **only when `ha_embed.token_url`
  is set** — the token is assembled server-side for the iframe and never
  written to `dashhome.json` or browser storage.
- The dashboard-inventory proxy (`/api/ha/dashboards`) is read-only and
  caches its results in memory with a TTL (`?reload=1` forces a
  re-fetch). The one write path to Home Assistant is `POST /api/ha/service`,
  which accepts a fixed allowlist of actions (`toggle`, `turn_on`, `turn_off` — the three
  standard actions, on any entity) against a caller-supplied entity ID
  (not restricted to the entities the board shows) — no free-form
  service or data payload — so the board can flip a light but
  cannot invoke arbitrary HA services.
- Secrets live in env vars, your secrets store, or `dashhome.json`
  (the modules' connection sections, written by the settings UI); `.env`,
  `data/`, and `dashhome.json` are git-ignored.

## Development

```sh
make test   # go test ./...  +  golangci-lint (Docker Go image)  +  frontend typecheck & build  +  vitest  +  eslint/prettier
```

- The frontend legs require Node 22 (pinned in `frontend/.nvmrc` and the
  frontend `engines` field): run `nvm use` in `frontend/` first.
- Backend tests use local fakes (httptest servers + in-memory fakes) — no
  real HA, Google, Hermes, or Immich calls.
- Layout: `cmd/dashhome` (entrypoint), `backend/api` (Gin handlers),
  `backend/calendar` (Google client), `backend/ha` (HA client),
  `backend/hermes` (Hermes client), `backend/immich` (Immich client),
  `backend/store` (push persistence), `backend/config` (env + board
  config), `frontend/` (React app), `android/` (native Android app).
