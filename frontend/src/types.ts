// Shared API types mirroring the Go backend JSON.

export interface HAEmbed {
  /** Dashboard url_path to embed; null/absent = Home Assistant's default dashboard. */
  url_path: string | null
  /** Embed the long-lived token in the URL (assembled server-side). Default false. */
  token_url?: boolean
}

/** How the Calendar module's page renders: the month grid or a schedule. */
export type CalendarMode = 'month' | 'schedule'

/** The board file's `views` section (the legacy tile-board layout). The
 *  module dashboard reads three things out of it:
 *  - `calendar_mode`: the Calendar module's render mode (carried over);
 *  - `ha_tiles`: the Home Assistant module's entity tiles (carried over);
 *  - `hidden`: the first-load widget derivation when no `modules`
 *    section exists yet (a hidden legacy tile ⇒ that module's widget
 *    starts off).
 *  The section's remaining legacy tile-board data (the tile order, the
 *  per-tile size steps, the stored placements) is preserved by the
 *  backend for the board file's backward compatibility; the web app
 *  never reads or writes it. */
export interface LegacyViews {
  hidden?: string[]
  calendar_mode?: CalendarMode
  ha_tiles?: HABoardTile[]
}

/** The kinds of Home Assistant tiles. */
export type HAKind = 'button' | 'visual'

/** The Immich module's slideshow source: all of the library's photos and videos, or
 *  one of the server's albums. */
export type ImmichSource = 'all' | 'album'

/** The Immich module's media source: the full-size originals (original)
 *  or the server's pre-generated versions (transcoded — the pre-generated
 *  preview JPEGs and the playback MP4s, streamed directly so the first
 *  views are near-instant). The default is transcoded. */
export type ImmichMediaSource = 'original' | 'transcoded'

/** The Immich module's settings (board.immich): the server address (an
 *  empty address resolves to the home-lab default, DEFAULT_IMMICH_URL),
 *  the optional API key (held server-side only — the board surface masks
 *  it: api_key_set reports whether one is stored, and a save carries a
 *  set/clear statement, never the stored value), the slideshow's source,
 *  the media source (original or transcoded), and its interval and shuffle.
 *  The board file is a freehand-editable surface, so a stored section may
 *  be partial — effectiveImmichSettings repairs it to a complete one
 *  (the documented defaults). A save (setImmich) is always complete. */
export interface ImmichSettings {
  /** The Immich server's base URL (e.g. http://10.10.20.210:2283). */
  url: string
  source: ImmichSource
  /** The optional Immich API key (a set/clear field: the board surface
   *  never carries the stored value — only api_key_set. A save sends the
   *  new value, "" to clear, or null/omitted to keep the stored one). */
  api_key?: string | null
  /** Whether the backend holds a key (the masked board-surface view). */
  api_key_set?: boolean
  /** The album's ID, when the source is one album. */
  album_id?: string
  /** The media source the slideshow serves: the full-size originals or
   *  the server's pre-generated versions (transcoded is the default — an
   *  absent or unknown value repairs to it). */
  media_source?: ImmichMediaSource
  /** Seconds a photo slide is shown (2–600; default 8) — a video slide
   *  rides its natural duration. */
  interval_seconds?: number
  /** Randomize the slide order on every load (default on). */
  shuffle?: boolean
  /** Mix the source's videos into the slideshow deck (default on: an
   *  absent flag is the documented default — a stored false is a
   *  deliberate off). */
  videos?: boolean
}

/** A complete (repaired) Immich settings: every field present and valid
 *  (what effectiveImmichSettings returns; what the slideshow runs under). */
export interface EffectiveImmichSettings {
  url: string
  source: ImmichSource
  album_id: string
  /** The media source the slideshow serves (the effective setting — the
   *  default is transcoded). */
  media_source: ImmichMediaSource
  interval_seconds: number
  shuffle: boolean
  /** The source's videos ride the deck (the effective setting — the
   *  default is on). */
  videos: boolean
}

/** A Home Assistant tile: bound to exactly one HA entity. */
export interface HABoardTile {
  /** Tile id: "ha-" + 1–16 lowercase alphanumerics (e.g. "ha-1"). */
  id: string
  /** The HA entity_id the tile is bound to (e.g. "light.kitchen"). */
  entity: string
  /** Display label; falls back to the entity's own label. */
  label?: string
  kind: HAKind
}

export interface ApiBoard {
  ha_entities: string[]
  ha_labels: Record<string, string>
  calendars: { id: string; label: string }[]
  refresh_seconds: number
  ha_embed?: HAEmbed | null
  /** The legacy views section; the backend always sends a complete one. */
  views?: LegacyViews | null
  /** The dashboard's module state (opaque JSON, owned by the web
   *  frontend; absent on board files predating the module dashboard). */
  modules?: unknown
  /** The Home Assistant module's connection settings (board.home_assistant;
   *  masked: the token is never carried, only token_set. Absent on board
   *  files that never saved the module's connection). */
  home_assistant?: HomeAssistantSettings | null
  /** The Calendar module's Google credential settings (board.google;
   *  masked: the client secret and the static access token are never
   *  carried, only their _set booleans). */
  google?: GoogleSettings | null
  /** The Hermes module's connection settings (board.hermes; masked: the
   *  auth value and the push token are never carried, only their _set
   *  booleans). */
  hermes?: HermesSettings | null
  /** The Immich module's settings (board.immich; absent on board files
   *  predating the module — the effective settings are the defaults,
   *  including the home-lab default address). */
  immich?: ImmichSettings | null
  /** The board's weather location (board.weather, the dynamic weather
   *  theme's signal source): the latitude/longitude the backend
   *  resolves the current weather for (fetched server-side from the
   *  keyless Open-Meteo endpoint). Absent until one is saved. */
  weather?: { lat: number; lon: number } | null
}

/**
 * The board's current weather (GET /api/weather, the dynamic weather
 * theme's signal): the condition the effect layer understands ("snow"
 * and "rain" drive an effect; everything else — clear, partly, cloudy,
 * fog, and "unknown" (no location, source down) — leaves the selected
 * static theme standing). The route never errors for a degraded source:
 * status "unavailable" / "no_location" carries condition "unknown".
 */
export interface ApiWeather {
  source: string
  lat: number | null
  lon: number | null
  condition: 'snow' | 'rain' | 'clear' | 'partly' | 'cloudy' | 'fog' | 'unknown'
  temp_c: number | null
  fetched_at: string | null
  status: 'ok' | 'unavailable' | 'no_location'
  stale?: boolean
}

/** The Home Assistant module's connection settings as the board surface
 *  exposes them (masked): the server URL ("" = the .env value is active)
 *  and whether a token is stored (the token itself never reaches the
 *  browser). */
export interface HomeAssistantSettings {
  url: string
  token_set?: boolean
}

/** The Calendar module's Google credential settings as the board surface
 *  exposes them (masked): the non-secret credential fields ("" = the .env
 *  value is active) and the set booleans of the secrets (the client
 *  secret and the static access token never reach the browser).
 *  Credential-mode precedence when several are set: static access token,
 *  then service account, then the OAuth client. */
export interface GoogleSettings {
  service_account_file: string
  domain: string
  client_id: string
  client_secret_set?: boolean
  redirect_uri: string
  token_cache: string
  access_token_set?: boolean
  endpoint: string
}

/** The Hermes module's connection settings as the board surface exposes
 *  them (masked): the chat connection's non-secret fields ("" = the .env
 *  values are active) and the set booleans of the secrets (the auth value
 *  and the push token never reach the browser). */
export interface HermesSettings {
  base_url: string
  chat_path: string
  auth_header: string
  auth_value_set?: boolean
  push_token_set?: boolean
}

/** The Home Assistant module's connection save (PUT
 *  /api/config/home-assistant): a complete statement of the section, the
 *  token excepted (null/omitted keeps the stored token, "" clears it back
 *  to the .env fallback, a value sets it). */
export interface HomeAssistantSettingsUpdate {
  url: string
  token: string | null
}

/** The Calendar module's Google credential save (PUT
 *  /api/config/google): a complete statement of the section, the secrets
 *  excepted (null/omitted keeps the stored value, "" clears it back to
 *  the .env fallback, a value sets it). */
export interface GoogleSettingsUpdate {
  service_account_file: string
  domain: string
  client_id: string
  client_secret: string | null
  redirect_uri: string
  token_cache: string
  access_token: string | null
  endpoint: string
}

/** The Hermes module's connection save (PUT /api/config/hermes): a
 *  complete statement of the section, the secrets excepted (null/omitted
 *  keeps the stored value, "" clears it back to the .env fallback, a
 *  value sets it). */
export interface HermesSettingsUpdate {
  base_url: string
  chat_path: string
  auth_header: string
  auth_value: string | null
  push_token: string | null
}

export interface ApiConfig {
  board: ApiBoard
  integrations: {
    homeassistant: boolean
    google: {
      configured: boolean
      mode?: string
      login_required: boolean
      login_url: string
    }
    hermes_chat: boolean
    hermes_push: boolean
    immich: boolean
  }
}

export interface CalendarInfo {
  id: string
  summary: string
  label: string
  primary?: boolean
}

export interface ApiEvent {
  calendar_id: string
  calendar_label: string
  id: string
  summary: string
  description?: string
  location?: string
  start: string
  end: string
  all_day: boolean
}

export interface ChatMessage {
  role: 'user' | 'assistant'
  content: string
}
