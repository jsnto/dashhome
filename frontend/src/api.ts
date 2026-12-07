import type {
  ApiBoard,
  ApiConfig,
  ApiEvent,
  ApiWeather,
  CalendarInfo,
  CalendarMode,
  ChatMessage,
  GoogleSettingsUpdate,
  HABoardTile,
  HermesSettingsUpdate,
  HomeAssistantSettingsUpdate,
  ImmichSettings,
} from './types'

/** A Home Assistant entity from GET /api/ha/entities. */
export interface HAEntity {
  entity_id: string
  label: string
  friendly: string
  state: string
  attributes: Record<string, unknown>
  last_updated?: string
  last_changed?: string
}

export interface HAEntitiesResponse {
  entities: HAEntity[]
  total: number
}

/** The allowlisted service actions the backend will fire for button tiles. */
export type HAServiceAction = 'toggle' | 'turn_on' | 'turn_off'

export interface HAServiceResult {
  ok: boolean
  entity_id: string
  action: HAServiceAction
  result: Record<string, unknown> | null
}

/** One HA dashboard (GET /api/ha/dashboards). */
export interface HADashboard {
  url_path: string
  title: string
  icon?: string
  require_admin?: boolean
  show_in_sidebar?: boolean
}

/** One of the Immich server's albums (GET /api/immich/albums). */
export interface ImmichAlbum {
  id: string
  name: string
  asset_count?: number
}

/** One slide of the configured Immich slideshow (a photo or a video; GET /api/immich/slideshow). */
export interface ImmichSlide {
  id: string
  /** The slide's media kind ("photo" or "video"): the URL is the
   *  dashboard's route for the kind, and the slideshow renders a video
   *  slide inline where a photo slide shows today. */
  kind?: 'photo' | 'video'
  /** The dashboard's own image or video route (/api/immich/image/… or
   *  /api/immich/video/…): the slide streams through the backend, where
   *  the API key rides — the browser never loads cross-origin from the
   *  server. */
  url: string
  /** When the slide was created (known for the album source). */
  created_at?: string | null
}

/** The source's assets the deck dropped because the browser cannot
 *  present them (the undecodable originals — a TIFF, a camera RAW, a
 *  live photo's video part; and, when the deck includes videos, the
 *  unplayable video originals): the empty-deck message's signal — the
 *  source has photos or videos, none the viewer can show (a non-zero
 *  count with an empty deck is not an empty source). */
export interface ImmichDropped {
  /** The image assets the deck dropped (the undecodable originals). */
  photos: number
  /** The video assets the deck dropped (counted only when the deck
   *  includes videos). */
  videos: number
}

/** The configured Immich slideshow's answer (GET /api/immich/slideshow): the
 *  deck the module's page and dashboard-home widget cycle, plus the
 *  deck's dropped counts (the honest empty-deck message's signal). */
export interface ImmichSlideshow {
  slides: ImmichSlide[]
  dropped: ImmichDropped
}

/** Error returned by the backend as {error, detail}. */
export class ApiError extends Error {
  status: number
  code: string
  detail?: string

  constructor(status: number, code: string, detail?: string) {
    super(detail ? `${code}: ${detail}` : code)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.detail = detail
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api${path}`, {
    ...init,
    headers: { 'Content-Type': 'application/json' },
  })
  const text = await res.text()
  let body: unknown = null
  if (text) {
    try {
      body = JSON.parse(text)
    } catch {
      body = text
    }
  }
  if (!res.ok) {
    const b = body as { error?: string; detail?: string } | string | null
    if (typeof b === 'object' && b && b.error) {
      throw new ApiError(res.status, b.error, b.detail)
    }
    throw new ApiError(res.status, 'request_failed', typeof b === 'string' ? b : undefined)
  }
  return body as T
}

export const api = {
  getConfig: () => request<ApiConfig>('/config'),

  /** Persist the Home Assistant module's connection settings
   *  (board.home_assistant) server-side: the server URL ("" clears it
   *  back to the .env fallback) and the access token (a set/clear field:
   *  the stored token never reaches the browser — null/omitted keeps it,
   *  "" clears it, a value sets it). A save is a complete statement of
   *  the section, the token excepted. The answer carries the saved board
   *  (masked: adopt it) and the integration status (adopt it, so the
   *  module's status dot goes fresh). */
  setHomeAssistant: (settings: HomeAssistantSettingsUpdate) =>
    request<{ board: ApiBoard; integrations: ApiConfig['integrations'] }>('/config/home-assistant', {
      method: 'PUT',
      body: JSON.stringify(settings),
    }),

  /** Persist the Calendar module's Google credential settings
   *  (board.google) server-side: every credential field ("" clears it
   *  back to the .env fallback), the client secret and the static access
   *  token as set/clear fields (the stored secrets never reach the
   *  browser — null/omitted keeps them, "" clears them, a value sets
   *  them). A save is a complete statement of the section, the secrets
   *  excepted. The answer carries the saved board (masked: adopt it) and
   *  the integration status (adopt it, so the Google login state and
   *  mode go fresh). */
  setGoogle: (settings: GoogleSettingsUpdate) =>
    request<{ board: ApiBoard; integrations: ApiConfig['integrations'] }>('/config/google', {
      method: 'PUT',
      body: JSON.stringify(settings),
    }),

  /** Persist the Hermes module's connection settings (board.hermes)
   *  server-side: the chat connection fields ("" clears them back to the
   *  .env fallbacks) and the auth value and push token as set/clear
   *  fields (the stored secrets never reach the browser — null/omitted
   *  keeps them, "" clears them, a value sets them). A save is a complete
   *  statement of the section, the secrets excepted. The answer carries
   *  the saved board (masked: adopt it) and the integration status (adopt
   *  it, so the chat and push status dots go fresh). */
  setHermes: (settings: HermesSettingsUpdate) =>
    request<{ board: ApiBoard; integrations: ApiConfig['integrations'] }>('/config/hermes', {
      method: 'PUT',
      body: JSON.stringify(settings),
    }),

  /** Persist the UI polling interval (board.refresh_seconds) server-side. */
  setRefreshSeconds: (seconds: number) =>
    request<{ board: ApiBoard }>('/config/refresh', {
      method: 'PUT',
      body: JSON.stringify({ refresh_seconds: seconds }),
    }).then((b) => b.board),

  /**
   * Persist part of the board's views section (board.views) server-side:
   * the Calendar module's render mode (calendar_mode) and the Home
   * Assistant module's tile list (ha_tiles, a full-list replacement).
   * Omitted fields keep their current server-side value; the answer
   * carries the saved board (adopt it).
   */
  setViews: (views: { calendar_mode?: CalendarMode; ha_tiles?: HABoardTile[] }) =>
    request<{ board: ApiBoard }>('/config/views', {
      method: 'PUT',
      body: JSON.stringify(views),
    }).then((b) => b.board),

  /**
   * Persist the dashboard's module state (board.modules) server-side. The
   * section is owned by the frontend (which modules are enabled and which
   * widgets are on); the backend stores the JSON object verbatim and
   * preserves it across every other board-file write. The answer carries
   * the saved board (adopt it).
   */
  setModules: (modules: unknown) =>
    request<{ board: ApiBoard }>('/config/modules', {
      method: 'PUT',
      body: JSON.stringify(modules),
    }).then((b) => b.board),

  /**
   * Replace the configured calendar list (board.calendars) server-side.
   * An empty list restores "show every calendar visible to the
   * credentials". The answer carries the saved board (adopt it).
   */
  setCalendars: (calendars: { id: string; label: string }[]) =>
    request<{ board: ApiBoard }>('/config/calendars', {
      method: 'PUT',
      body: JSON.stringify({ calendars }),
    }).then((b) => b.board),

  /**
   * Persist the full-dashboard embed settings (board.ha_embed)
   * server-side: which HA dashboard the Home Assistant module embeds
   * (url_path, null = the default dashboard) and whether the token rides
   * in the embed URL (assembled server-side, so it never lands in the
   * board file). The answer carries the saved board (adopt it).
   */
  setHAAEmbed: (embed: { url_path: string | null; token_url: boolean }) =>
    request<{ board: ApiBoard }>('/config/ha-embed', {
      method: 'PUT',
      body: JSON.stringify(embed),
    }).then((b) => b.board),

  getCalendars: () =>
    request<{ calendars: CalendarInfo[] }>('/calendars').then((b) => b.calendars),

  getEvents: (start: string, end: string, calendar?: string) =>
    request<{ events: ApiEvent[] }>(
      `/events?start=${encodeURIComponent(start)}&end=${encodeURIComponent(end)}` +
        (calendar ? `&calendar=${encodeURIComponent(calendar)}` : ''),
    ).then((b) => b.events),

  /**
   * Fully-formed iframe URL for the HA dashboard embed, assembled
   * server-side (token only when token_url is enabled, so the token never
   * lands in the board file or browser storage).
   */
  getHAAEmbedURL: () => request<{ url: string }>('/ha/embed-url').then((b) => b.url),

  chat: (message: string, conversation: ChatMessage[]) =>
    request<{ reply: string }>('/hermes/chat', {
      method: 'POST',
      body: JSON.stringify({ message, conversation }),
    }).then((b) => b.reply),

  /** Home Assistant entities (for the settings picker and board tiles).
   *  503 = not configured, 502 = HA unreachable. */
  getHAEntities: () => request<HAEntitiesResponse>('/ha/entities'),

  /**
   * Fire an allowlisted service action on one entity (the button tiles).
   * The backend accepts only the fixed toggle/turn_on/turn_off actions —
   * never a free-form service or data payload — and no secret crosses
   * the boundary. 400 = bad action, 404 = unknown entity,
   * 502/503 = HA unavailable.
   */
  callHAService: (entityId: string, action: HAServiceAction) =>
    request<HAServiceResult>('/ha/service', {
      method: 'POST',
      body: JSON.stringify({ entity_id: entityId, action }),
    }),

  /** The HA instance's dashboards (metadata only, read-only proxy). */
  getHADashboards: () =>
    request<{ dashboards: HADashboard[] }>('/ha/dashboards').then((b) => b.dashboards),

  /**
   * The Immich module's albums (the settings' album picker). 503 = the
   * module is not configured, 502 = the server unreachable.
   */
  getImmichAlbums: () =>
    request<{ albums: ImmichAlbum[] }>('/immich/albums').then((b) => b.albums),

  /**
   * The configured Immich slideshow's answer (the deck the module's
   * page and dashboard-home widget cycle, under the same settings — the
   * source's photos and videos when the videos setting is on, the
   * default — and the deck's dropped counts: the source's assets the
   * browser cannot present, the honest empty-deck message's signal).
   * Each slide's URL is the dashboard's own image or video route (the
   * slides stream through the backend, where the API key rides). 503 =
   * the module is not configured, 502 = the Immich server unreachable.
   */
  getImmichSlides: () => request<ImmichSlideshow>('/immich/slideshow'),

  /**
   * Persist the Immich module's settings (board.immich) server-side: the
   * server address (an empty address resolves to the home-lab default),
   * the API key (a set/clear field: the stored key never reaches the
   * browser — null/omitted keeps it, "" clears it), the source, the
   * album, the interval, the shuffle, the videos mix. A save is a
   * complete statement of the section, the key excepted. The answer
   * carries the saved board (masked: adopt it) and the integration
   * status (adopt it, so the module's status dot goes fresh).
   */
  setImmich: (settings: ImmichSettings) =>
    request<{ board: ApiBoard; integrations: ApiConfig['integrations'] }>('/config/immich', {
      method: 'PUT',
      body: JSON.stringify(settings),
    }),

  /**
   * The board's current weather (the dynamic weather theme's signal):
   * the keyless Open-Meteo current weather for the board's location,
   * fetched server-side (no key or credential ever reaches the browser;
   * the answer carries only the public forecast fields). The route never
   * errors for a degraded source: no location set or the source down
   * answer 200 with condition "unknown" (the selected static theme
   * stands - there is no error surface for this).
   */
  getWeather: () => request<ApiWeather>('/weather'),

  /**
   * Persist the board's weather location (board.weather) server-side:
   * both coordinates together (a save), or both null (a clear, back to
   * the environment fallback - the dynamic weather theme stays off
   * until a location is saved). The answer carries the saved board
   * (adopt it).
   */
  setWeatherLocation: (lat: number | null, lon: number | null) =>
    request<{ board: ApiBoard }>('/config/weather', {
      method: 'PUT',
      body: JSON.stringify({ lat, lon }),
    }).then((b) => b.board),
}
