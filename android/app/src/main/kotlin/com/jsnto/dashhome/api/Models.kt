package com.jsnto.dashhome.api

/**
 * Typed models mirroring the dashhome backend API JSON shapes (see the
 * README's API table). All times are RFC3339 strings straight from the
 * wire; formatting happens in ui/state.
 *
 * The board (dashboard config file) portion of GET /api/config carries
 * no secrets: the modules' connection settings are masked exactly as the
 * web's board surface exposes them - secret fields report only their
 * <field>_set booleans.
 */

/** The board (dashboard config file) portion of GET /api/config. No secrets. */
data class Board(
    val haEntities: List<String> = emptyList(),
    val haLabels: Map<String, String> = emptyMap(),
    val calendars: List<CalendarRef> = emptyList(),
    val refreshSeconds: Int = 30,
    /** Dashboard url_path the HA embed shows; null = the default dashboard. */
    val haEmbedUrlPath: String? = null,
    /** Whether the embed URL carries the long-lived token. */
    val haEmbedTokenUrl: Boolean = false,
    /**
     * The legacy views section the app still reads (the web's
     * `LegacyViews`): the Calendar module's render mode, the first-load
     * widget derivation's hidden list, and the Home Assistant module's
     * entity tiles. The backend always sends a complete one; the legacy
     * tile-board layout fields it carries (order, sizes, geometry) are
     * no longer consumed by the module dashboard.
     */
    val views: BoardViews? = null,
    /**
     * The dashboard's module state (board.modules, opaque to the
     * backend): per known module, the enabled flag and the widget
     * options. Null when the board file predates the module dashboard
     * (the state is then derived from the legacy views - see
     * Modules.normalizeModulesState).
     */
    val modules: BoardModules? = null,
    /** The Home Assistant module's connection settings (masked). */
    val homeAssistant: HomeAssistantSettings? = null,
    /** The Calendar module's Google credential settings (masked). */
    val google: GoogleSettingsBoard? = null,
    /** The Hermes module's connection settings (masked). */
    val hermes: HermesSettingsBoard? = null,
    /** The Immich module's settings (masked; absent = the defaults). */
    val immich: ImmichSettingsBoard? = null,
    /**
     * The board's weather location (board.weather, the dynamic weather
     * theme's signal): the latitude/longitude the backend resolves the
     * current weather for (fetched server-side from the keyless
     * Open-Meteo endpoint). Absent until one is saved.
     */
    val weather: WeatherLocation? = null,
)

/** The board's weather location (board.weather). */
data class WeatherLocation(val lat: Double, val lon: Double)

/**
 * The board's current weather (GET /api/weather, the dynamic weather
 * theme's signal): the condition the effect layer understands ("snow"
 * and "rain" drive an effect; everything else - clear, partly, cloudy,
 * fog, and "unknown" (no location, source down) - leaves the selected
 * static theme standing). The route never errors for a degraded source:
 * status "unavailable" / "no_location" carries condition "unknown".
 */
data class WeatherReport(
    val source: String = "",
    val lat: Double? = null,
    val lon: Double? = null,
    val condition: String = "unknown",
    val tempC: Double? = null,
    val fetchedAt: String? = null,
    val status: String = "unknown",
    val stale: Boolean = false,
)

/**
 * The board's legacy views section (the board file's `views`), as the
 * module dashboard reads it: how the Calendar module's page renders,
 * which legacy tiles are hidden (the first-load widget derivation), and
 * the Home Assistant module's entity tiles.
 */
data class BoardViews(
    /** How the Calendar module's page renders: "month" (grid) or "schedule" (list). */
    val calendarMode: String = "month",
    /** Legacy tile IDs hidden from the legacy board. */
    val hidden: List<String> = emptyList(),
    /** Home Assistant board tiles (button or visual), bound to entities. */
    val haTiles: List<HABoardTile> = emptyList(),
)

/**
 * One module's entry in the board's modules section (the wire shape):
 * the enabled flag and the widget options, each null when the board file
 * (a freehand-editable surface) omits or garbles it - the repair (the
 * documented defaults / the legacy derivation) happens in
 * Modules.normalizeModulesState.
 */
data class ModuleSection(
    val enabled: Boolean?,
    val widgets: Map<String, Boolean?> = emptyMap(),
)

/** The board's modules section: one entry per known module (unknown
 *  module ids are dropped at the parse boundary, never crashed on). */
data class BoardModules(val byId: Map<String, ModuleSection>)

/** One installed module's effective state (after the repair). */
data class ModuleState(
    /** The module is installed: it has a menu-bar button and a page. */
    val enabled: Boolean,
    /** The module's widget options, keyed by widget key. */
    val widgets: Map<String, Boolean>,
)

/** The effective state of every installed module. */
data class ModulesState(val byId: Map<String, ModuleState>)

/** A Home Assistant board tile: bound to exactly one HA entity. */
data class HABoardTile(
    /** Tile id: "ha-" + 1–16 lowercase alphanumerics (e.g. "ha-1"). */
    val id: String,
    /** The HA entity_id the tile is bound to (e.g. "light.kitchen"). */
    val entity: String,
    /** Display label; falls back to the entity's own label. */
    val label: String? = null,
    /** The tile kind: "button" or "visual". */
    val kind: String,
)

/** A Home Assistant entity from GET /api/ha/entities (state snapshot). */
data class HAEntity(
    val entityId: String,
    val label: String = "",
    val friendly: String = "",
    val state: String = "",
    val lastUpdated: String? = null,
    val lastChanged: String? = null,
)

/** The result of POST /api/ha/service (an allowlisted action on one entity). */
data class HAServiceResult(
    val ok: Boolean,
    val entityId: String,
    val action: String,
    val result: Map<String, Any?>? = null,
)

/** One HA dashboard (GET /api/ha/dashboards; metadata only). */
data class HADashboard(
    val urlPath: String,
    val title: String = "",
    val requireAdmin: Boolean = false,
)

/** One calendar reference in the board config. */
data class CalendarRef(val id: String, val label: String)

/** One of the Immich server's albums (GET /api/immich/albums). */
data class ImmichAlbum(
    val id: String,
    val name: String? = null,
    val assetCount: Int? = null,
)

/**
 * One slide of the configured Immich slideshow (a photo or a video;
 * GET /api/immich/slideshow). The URL is the dashboard's own image or
 * video route: the slide streams through the backend, where the API key
 * rides - the app never loads cross-origin from the Immich server.
 */
data class ImmichSlide(
    val id: String,
    /** The slide's media kind ("photo" or "video"); null = rendered as a photo. */
    val kind: String?,
    /** The dashboard's own /api/immich/image/… or /api/immich/video/… route. */
    val url: String,
    /** When the slide was created (known for the album source). */
    val createdAt: String? = null,
)

/** Google Calendar integration status from /api/config (booleans only). */
data class GoogleStatus(
    val configured: Boolean,
    val mode: String? = null,
    val loginRequired: Boolean = false,
    val loginUrl: String? = null,
)

/** The per-integration status of GET /api/config (booleans + the Google
 *  login state only - no secret values). */
data class Integrations(
    val homeAssistant: Boolean,
    val google: GoogleStatus,
    val hermesChat: Boolean,
    val hermesPush: Boolean,
    val immich: Boolean,
)

/** GET /api/config: board config plus per-integration status booleans. */
data class ApiConfig(
    val board: Board,
    val integrations: Integrations,
)

/**
 * A module-settings save answer (PUT /api/config/<module>): the saved
 * board (masked) and the integration status (the effective configuration
 * after the save - the module's status dot goes fresh).
 */
data class ConfigSave(
    val board: Board,
    val integrations: Integrations,
)

/** The Home Assistant module's connection settings, as the board surface
 *  exposes them (masked): the server URL and whether a token is stored
 *  (the token itself never reaches the client). */
data class HomeAssistantSettings(
    val url: String = "",
    val tokenSet: Boolean = false,
)

/** The Home Assistant module's connection save (PUT
 *  /api/config/home-assistant): a complete statement of the section, the
 *  token excepted (null keeps the stored token, "" clears it back to the
 *  environment fallback, a value sets it). */
data class HomeAssistantSettingsUpdate(
    val url: String,
    val token: String? = null,
)

/** The Calendar module's Google credential settings, as the board
 *  surface exposes them (masked): the non-secret credential fields and
 *  the set booleans of the secrets (the client secret and the static
 *  access token never reach the client). */
data class GoogleSettingsBoard(
    val serviceAccountFile: String = "",
    val domain: String = "",
    val clientId: String = "",
    val clientSecretSet: Boolean = false,
    val redirectUri: String = "",
    val tokenCache: String = "",
    val accessTokenSet: Boolean = false,
    val endpoint: String = "",
)

/** The Calendar module's Google credential save (PUT /api/config/google):
 *  a complete statement of the section, the secrets excepted (null
 *  keeps the stored value, "" clears it back to the environment
 *  fallback, a value sets it). */
data class GoogleSettingsUpdate(
    val serviceAccountFile: String,
    val domain: String,
    val clientId: String,
    val clientSecret: String? = null,
    val redirectUri: String,
    val tokenCache: String,
    val accessToken: String? = null,
    val endpoint: String,
)

/** The Hermes module's connection settings, as the board surface exposes
 *  them (masked): the chat connection's non-secret fields and the set
 *  booleans of the secrets (the auth value and the push token never
 *  reach the client). */
data class HermesSettingsBoard(
    val baseUrl: String = "",
    val chatPath: String = "",
    val authHeader: String = "",
    val authValueSet: Boolean = false,
    val pushTokenSet: Boolean = false,
)

/** The Hermes module's connection save (PUT /api/config/hermes): a
 *  complete statement of the section, the secrets excepted (null keeps
 *  the stored value, "" clears it back to the environment fallback, a
 *  value sets it). */
data class HermesSettingsUpdate(
    val baseUrl: String,
    val chatPath: String,
    val authHeader: String,
    val authValue: String? = null,
    val pushToken: String? = null,
)

/** The Immich module's settings (board.immich), as the board surface
 *  exposes them (masked): the server address (an empty address resolves
 *  to the home-lab default), whether an API key is stored (the key
 *  itself never reaches the client), the slideshow's source and album,
 *  the media source, and the interval/shuffle/videos mix. A stored
 *  section may be partial (the board file is a freehand-editable
 *  surface); the effective settings (Modules.effectiveImmichSettings)
 *  repair it to a complete one. */
data class ImmichSettingsBoard(
    val url: String = "",
    val source: String = "all",
    val apiKeySet: Boolean = false,
    val albumId: String? = null,
    /** The media source the slideshow serves ("original" or "transcoded"). */
    val mediaSource: String = "transcoded",
    val intervalSeconds: Int? = null,
    val shuffle: Boolean? = null,
    /** Mix the source's videos into the deck; null = the documented default (on). */
    val videos: Boolean? = null,
)

/** The Immich module's settings save (PUT /api/config/immich): a
 *  complete statement of the section, the key excepted (null keeps the
 *  stored key, "" clears it, a value sets it). */
data class ImmichSettingsUpdate(
    val url: String,
    val apiKey: String? = null,
    val source: String,
    val albumId: String = "",
    val mediaSource: String,
    val intervalSeconds: Int,
    val shuffle: Boolean,
    val videos: Boolean,
)

/** One calendar tab as returned by GET /api/calendars. */
data class CalendarInfo(
    val id: String,
    val summary: String = "",
    val label: String = "",
    val primary: Boolean = false,
)

/**
 * One calendar event (GET /api/events). [start]/[end] are RFC3339; for
 * all-day events the backend emits the day at local midnight.
 */
data class ApiEvent(
    val calendarId: String,
    val calendarLabel: String = "",
    val id: String,
    val summary: String = "",
    val description: String? = null,
    val location: String? = null,
    val start: String,
    val end: String,
    val allDay: Boolean,
)

/** One Hermes markdown push (GET /api/hermes/pushes[/...]). */
data class Push(
    val id: String,
    val receivedAt: String,
    val source: String? = null,
    val markdown: String,
)

/** One chat turn in the conversation sent to /api/hermes/chat. */
data class ChatMessage(val role: String, val content: String)
