// Shared API types mirroring the Go backend JSON.

export interface HAEmbed {
  /** Dashboard url_path to embed; null/absent = Home Assistant's default dashboard. */
  url_path: string | null
  /** Embed the long-lived token in the URL (assembled server-side). Default false. */
  token_url?: boolean
}

/** How the Calendar module's page renders: the month grid or a schedule. */
export type CalendarMode = 'month' | 'schedule'

/** The board's tile grid dimensions (a legacy tile-board setting; the
 *  new module dashboard has no tile grid, so the app never edits it —
 *  the backend keeps the value for the board file's backward
 *  compatibility). */
export interface GridDims {
  cols: number
  rows: number
}

/** A legacy tile placement (board.views.geometry); kept so the board
 *  file's stored placements parse. The new app never renders or edits
 *  them. */
export interface TileGeometry {
  x: number
  y: number
  w: number
  h: number
}

/** The board file's `views` section: the legacy tile-board layout. The
 *  new module dashboard reads three things out of it:
 *  - `calendar_mode`: the Calendar module's render mode (carried over);
 *  - `ha_tiles`: the Home Assistant module's entity tiles (carried over);
 *  - `hidden`: the first-load widget derivation when no `modules`
 *    section exists yet (a hidden legacy tile ⇒ that module's widget
 *    starts off).
 *  The rest (`order`, `sizes`, `geometry`) is legacy tile-board data the
 *  app no longer renders; the backend preserves it, and the app never
 *  writes it. */
export interface LegacyViews {
  order?: string[]
  hidden?: string[]
  calendar_mode?: CalendarMode
  sizes?: Record<string, string>
  geometry?: Record<string, TileGeometry>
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
  /** Seconds between slides (2–600; default 8). */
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
  /** Legacy tile grid dimensions; absent when the board file sets none. */
  grid?: GridDims | null
  /** The legacy views section; the backend always sends a complete one. */
  views?: LegacyViews | null
  /** The dashboard's module state (opaque JSON, owned by the web
   *  frontend; absent on board files predating the module dashboard). */
  modules?: unknown
  /** The Immich module's settings (board.immich; absent on board files
   *  predating the module — the effective settings are the defaults,
   *  including the home-lab default address). */
  immich?: ImmichSettings | null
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

/** One field of the masked service-settings view (GET/PUT
 *  /api/config/services). Non-secret fields expose the value set in the
 *  settings UI and the .env fallback; secret fields expose only the set
 *  booleans — a secret value never reaches the browser. */
export interface ServiceField {
  /** The value set in the UI ("" = not set in the UI). Secrets: always "". */
  value: string
  /** The .env fallback value ("" = not set there). Secrets: always "". */
  fallback: string
  /** A value is set in the UI settings. */
  set: boolean
  /** A value is set in the .env fallback. */
  fallback_set: boolean
}

/** The masked service settings, grouped per integration. */
export interface ServiceSettings {
  homeassistant: {
    url: ServiceField
    token: ServiceField
  }
  google: {
    service_account_file: ServiceField
    domain: ServiceField
    client_id: ServiceField
    client_secret: ServiceField
    redirect_uri: ServiceField
    token_cache: ServiceField
    access_token: ServiceField
    endpoint: ServiceField
  }
  hermes_chat: {
    base_url: ServiceField
    chat_path: ServiceField
    auth_header: ServiceField
    auth_value: ServiceField
  }
  hermes_push: {
    token: ServiceField
  }
}

/** A partial service-settings update (PUT /api/config/services). Omitted
 *  (null) fields keep their current UI value; an empty string clears the
 *  UI value back to the .env fallback. */
export type ServiceSettingsUpdate = {
  homeassistant?: { url?: string | null; token?: string | null }
  google?: {
    service_account_file?: string | null
    domain?: string | null
    client_id?: string | null
    client_secret?: string | null
    redirect_uri?: string | null
    token_cache?: string | null
    access_token?: string | null
    endpoint?: string | null
  }
  hermes_chat?: {
    base_url?: string | null
    chat_path?: string | null
    auth_header?: string | null
    auth_value?: string | null
  }
  hermes_push?: { token?: string | null }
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
