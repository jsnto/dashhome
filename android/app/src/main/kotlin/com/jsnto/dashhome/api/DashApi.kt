package com.jsnto.dashhome.api

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.net.URLEncoder
import java.util.concurrent.TimeUnit

/**
 * Thin OkHttp client for the dashhome backend API. House pattern: blocking
 * requests run on Dispatchers.IO via [safe]; every typed call throws
 * [ApiException] (status -1 for network failures), so callers branch on
 * one exception type.
 *
 * The app speaks the same API the web dashboard does (the module
 * dashboard's board config and settings routes, plus the Immich routes):
 * no secret value ever crosses the boundary - the secret fields are
 * set/keep/clear statements (a value sets, an empty string clears, an
 * omitted/null field keeps the stored one), and the board answers carry
 * only the masked <field>_set booleans.
 */
object DashApi {

    private val client = OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(60, TimeUnit.SECONDS)
        .writeTimeout(30, TimeUnit.SECONDS)
        .build()

    private val JSON = "application/json".toMediaType()

    /** Base URL of the dashhome server (e.g. http://10.0.0.4:3000). */
    @Volatile
    var baseUrl: String = ""

    /** One raw HTTP result; code -1 means the request never completed. */
    class Result(val code: Int, val body: String)

    fun request(method: String, url: String, json: String? = null): Result {
        val builder = Request.Builder().url(url).header("Accept", "application/json")
        if (method == "GET") builder.get() else {
            val body = (json ?: "{}").toRequestBody(JSON)
            builder.method(method, body).header("Content-Type", "application/json")
        }
        client.newCall(builder.build()).execute().use { resp ->
            return Result(resp.code, resp.body?.string() ?: "")
        }
    }

    /** Runs a blocking call on IO; failures become Result(-1, message). */
    suspend fun safe(block: () -> Result): Result =
        withContext(Dispatchers.IO) {
            try {
                block()
            } catch (e: Exception) {
                Result(-1, e.message ?: "connection failed")
            }
        }

    private fun apiPath(path: String): String =
        if (path.startsWith("http://") || path.startsWith("https://")) path
        else baseUrl.trimEnd('/') + if (path.startsWith("/")) path else "/$path"

    /** [path] as an absolute URL against [baseUrl] (an already-absolute
     *  URL passes through - the media routes are the dashboard's own
     *  relative ones, but a slide's url may carry a full one). The
     *  media calls (the deck's fetches, the VideoView's uri) need the
     *  absolute form. */
    fun absoluteUrl(path: String): String = apiPath(path)

    /** 2xx GET as a parsed JSON object. */
    suspend fun get(path: String): JSONObject =
        parseOk(safe { request("GET", apiPath(path)) }, "GET $path")

    /** 2xx POST with a JSON body. */
    suspend fun post(path: String, body: JSONObject): JSONObject =
        parseOk(safe { request("POST", apiPath(path), body.toString()) }, "POST $path")

    /** 2xx PUT with a JSON body. */
    suspend fun put(path: String, body: JSONObject): JSONObject =
        parseOk(safe { request("PUT", apiPath(path), body.toString()) }, "PUT $path")

    private fun parseOk(r: Result, what: String): JSONObject {
        if (r.code == -1) {
            throw ApiException(-1, "network", r.body.ifBlank { "cannot reach the dashhome server" })
        }
        if (r.code < 200 || r.code >= 300) {
            val j = runCatching { JSONObject(r.body) }.getOrNull()
            val code = j?.optString("error")?.ifBlank { null } ?: "request_failed"
            val detail = j?.optString("detail")?.ifBlank { null } ?: snippet(r.body)
            throw ApiException(r.code, code, detail)
        }
        return runCatching { JSONObject(r.body) }
            .getOrElse { throw ApiException(0, "bad_response", "$what returned a non-JSON body") }
    }

    private fun snippet(s: String): String {
        val t = s.trim()
        return if (t.length > 300) t.substring(0, 300) + "..." else t
    }

    // --- typed endpoints ------------------------------------------------

    /** GET /api/config */
    suspend fun getConfig(): ApiConfig = Parsers.config(get("/api/config").toString())

    /** GET /api/calendars */
    suspend fun getCalendars(): List<CalendarInfo> = Parsers.calendars(get("/api/calendars").toString())

    /** GET /api/events?start=&end=[&calendar=] (RFC3339 or YYYY-MM-DD). */
    suspend fun getEvents(start: String, end: String, calendar: String? = null): List<ApiEvent> {
        var path = "/api/events?start=${enc(start)}&end=${enc(end)}"
        if (!calendar.isNullOrBlank()) path += "&calendar=${enc(calendar)}"
        return Parsers.events(get(path).toString())
    }

    /** GET /api/ha/embed-url → the fully-formed embed URL. */
    suspend fun getHAAEmbedUrl(): String = Parsers.embedUrl(get("/api/ha/embed-url").toString())

    /** POST /api/hermes/chat → the reply text. [conversation] is oldest first. */
    suspend fun chat(message: String, conversation: List<ChatMessage>): String {
        val conv = JSONArray()
        conversation.forEach { conv.put(JSONObject().put("role", it.role).put("content", it.content)) }
        val body = JSONObject().put("message", message).put("conversation", conv)
        return Parsers.chatReply(post("/api/hermes/chat", body).toString())
    }

    /** GET /api/hermes/pushes?limit= (newest first). */
    suspend fun getPushes(limit: Int = 50): List<Push> =
        Parsers.pushes(get("/api/hermes/pushes?limit=$limit").toString())

    /** GET /api/hermes/pushes/:id */
    suspend fun getPush(id: String): Push =
        Parsers.push(get("/api/hermes/pushes/${enc(id)}").toString())

    /** PUT /api/config/refresh → the updated board. */
    suspend fun setRefreshSeconds(seconds: Int): Board =
        Parsers.board(put("/api/config/refresh", JSONObject().put("refresh_seconds", seconds)).toString())

    /**
     * GET /api/weather → the board's current weather (the dynamic
     * weather theme's signal): the keyless Open-Meteo current weather
     * for the board's location, resolved server-side (no key or
     * credential ever reaches the app; the answer carries only the
     * public forecast fields). A degraded source never errors: no
     * location set or the source down answers the degraded state as
     * condition "unknown" (the selected static theme stands).
     */
    suspend fun getWeather(): WeatherReport = Parsers.weather(get("/api/weather").toString())

    /**
     * PUT /api/config/weather → persist the board's weather location
     * (board.weather) server-side: both coordinates together (a save),
     * or both null (a clear, back to the environment fallback - the
     * dynamic weather theme stays off until a location is saved).
     * Returns the saved board (adopt it).
     */
    suspend fun setWeatherLocation(lat: Double?, lon: Double?): Board {
        val body = JSONObject()
        if (lat == null || lon == null) {
            body.put("lat", JSONObject.NULL)
            body.put("lon", JSONObject.NULL)
        } else {
            body.put("lat", lat)
            body.put("lon", lon)
        }
        return Parsers.board(put("/api/config/weather", body).toString())
    }

    /**
     * Persist part of the board's views section (board.views) server-side
     * - the module dashboard's half of it: [calendarMode] how the
     * Calendar module's page renders, and [haTiles] the Home Assistant
     * module's tile list (a full-list replacement). Omitted (null)
     * fields keep their current server-side value. Returns the updated
     * board (adopt it).
     */
    suspend fun setViews(
        calendarMode: String? = null,
        haTiles: List<HABoardTile>? = null,
    ): Board {
        val body = JSONObject()
        if (calendarMode != null) {
            body.put("calendar_mode", calendarMode)
        }
        if (haTiles != null) {
            body.put("ha_tiles", JSONArray().apply {
                haTiles.forEach { t ->
                    val o = JSONObject().put("id", t.id).put("entity", t.entity).put("kind", t.kind)
                    if (!t.label.isNullOrEmpty()) o.put("label", t.label)
                    put(o)
                }
            })
        }
        return Parsers.board(put("/api/config/views", body).toString())
    }

    /**
     * Persist the dashboard's module state (board.modules) server-side.
     * The section is owned by the client (which modules are enabled and
     * which widgets are on); the backend stores the JSON object verbatim
     * and preserves it across every other board-file write. [payload] is
     * the complete section (Modules.modulesPayload). Returns the updated
     * board (adopt it).
     */
    suspend fun setModules(payload: JSONObject): Board =
        Parsers.board(put("/api/config/modules", payload).toString())

    /**
     * Replace the configured calendar list (board.calendars)
     * server-side. An empty list restores "show every calendar visible
     * to the credentials". Returns the updated board (adopt it).
     */
    suspend fun setCalendars(calendars: List<CalendarRef>): Board {
        val arr = JSONArray()
        calendars.forEach { arr.put(JSONObject().put("id", it.id).put("label", it.label)) }
        return Parsers.board(
            put("/api/config/calendars", JSONObject().put("calendars", arr)).toString(),
        )
    }

    /**
     * Persist the full-dashboard embed settings (board.ha_embed)
     * server-side: which HA dashboard the Home Assistant module embeds
     * (url_path, null = the default dashboard) and whether the token
     * rides in the embed URL (assembled server-side, so it never lands
     * in the board file). Returns the updated board (adopt it).
     */
    suspend fun setHAAEmbed(urlPath: String?, tokenUrl: Boolean): Board =
        Parsers.board(
            put(
                "/api/config/ha-embed",
                JSONObject()
                    .put("url_path", urlPath ?: JSONObject.NULL)
                    .put("token_url", tokenUrl),
            ).toString(),
        )

    /**
     * Persist the Home Assistant module's connection settings
     * (board.home_assistant) server-side: the server URL ("" clears it
     * back to the environment fallback) and the access token (a
     * set/keep/clear field: [token] null/omitted keeps it, "" clears it,
     * a value sets it - the stored token never reaches the client). A
     * save is a complete statement of the section, the token excepted.
     * The answer carries the saved board (masked) and the integration
     * status (adopt both).
     */
    suspend fun setHomeAssistant(settings: HomeAssistantSettingsUpdate): ConfigSave =
        Parsers.configSave(
            put(
                "/api/config/home-assistant",
                settings.token
                    ?.let { JSONObject().put("url", settings.url).put("token", it) }
                    ?: JSONObject().put("url", settings.url),
            ).toString(),
        )

    /**
     * Persist the Calendar module's Google credential settings
     * (board.google) server-side: every credential field ("" clears it
     * back to the environment fallback), the client secret and the
     * static access token as set/keep/clear fields (null/omitted keeps,
     * "" clears, a value sets - the stored secrets never reach the
     * client). A save is a complete statement of the section, the
     * secrets excepted. The answer carries the saved board (masked) and
     * the integration status (adopt both).
     */
    suspend fun setGoogle(settings: GoogleSettingsUpdate): ConfigSave {
        val body = JSONObject()
            .put("service_account_file", settings.serviceAccountFile)
            .put("domain", settings.domain)
            .put("client_id", settings.clientId)
            .put("redirect_uri", settings.redirectUri)
            .put("token_cache", settings.tokenCache)
            .put("endpoint", settings.endpoint)
        settings.clientSecret?.let { body.put("client_secret", it) }
        settings.accessToken?.let { body.put("access_token", it) }
        return Parsers.configSave(put("/api/config/google", body).toString())
    }

    /**
     * Persist the Hermes module's connection settings (board.hermes)
     * server-side: the chat connection fields ("" clears them back to
     * the environment fallbacks) and the auth value and push token as
     * set/keep/clear fields (null/omitted keeps, "" clears, a value
     * sets - the stored secrets never reach the client). A save is a
     * complete statement of the section, the secrets excepted. The
     * answer carries the saved board (masked) and the integration
     * status (adopt both).
     */
    suspend fun setHermes(settings: HermesSettingsUpdate): ConfigSave {
        val body = JSONObject()
            .put("base_url", settings.baseUrl)
            .put("chat_path", settings.chatPath)
            .put("auth_header", settings.authHeader)
        settings.authValue?.let { body.put("auth_value", it) }
        settings.pushToken?.let { body.put("push_token", it) }
        return Parsers.configSave(put("/api/config/hermes", body).toString())
    }

    /**
     * Persist the Immich module's settings (board.immich) server-side:
     * the server address (an empty address resolves to the home-lab
     * default), the API key (a set/keep/clear field: [apiKey]
     * null/omitted keeps it, "" clears it, a value sets it - the
     * stored key never reaches the client), the source, the album, the
     * media source, the interval, the shuffle, and the videos mix. A
     * save is a complete statement of the section, the key excepted.
     * The answer carries the saved board (masked) and the integration
     * status (adopt both).
     */
    suspend fun setImmich(settings: ImmichSettingsUpdate): ConfigSave {
        val body = JSONObject()
            .put("url", settings.url)
            .put("source", settings.source)
            .put("album_id", settings.albumId)
            .put("media_source", settings.mediaSource)
            .put("interval_seconds", settings.intervalSeconds)
            .put("shuffle", settings.shuffle)
            .put("videos", settings.videos)
        settings.apiKey?.let { body.put("api_key", it) }
        return Parsers.configSave(put("/api/config/immich", body).toString())
    }

    /** Home Assistant entities (GET /api/ha/entities). 503 = not
     *  configured, 502 = HA unreachable. */
    suspend fun getHAEntities(): List<HAEntity> =
        Parsers.haEntities(get("/api/ha/entities").toString())

    /**
     * Fire an allowlisted service action on one entity (the button
     * tiles). The backend accepts only the fixed toggle/turn_on/turn_off
     * actions - never a free-form service.
     */
    suspend fun callHAService(entityId: String, action: String): HAServiceResult =
        Parsers.haService(
            post(
                "/api/ha/service",
                JSONObject().put("entity_id", entityId).put("action", action),
            ).toString(),
        )

    /** The HA instance's dashboards (metadata only, read-only proxy). */
    suspend fun getHADashboards(): List<HADashboard> =
        Parsers.haDashboards(get("/api/ha/dashboards").toString())

    /** The Immich module's albums (the settings' album picker). 503 =
     *  the module is not configured, 502 = the server unreachable. */
    suspend fun getImmichAlbums(): List<ImmichAlbum> =
        Parsers.immichAlbums(get("/api/immich/albums").toString())

    /**
     * The configured Immich slideshow's slide list (the deck the module
     * cycles under its settings). Each slide's URL is the dashboard's
     * own image or video route (the slides stream through the backend,
     * where the API key rides). 503 = the module is not configured,
     * 502 = the Immich server unreachable.
     */
    suspend fun getImmichSlides(): List<ImmichSlide> =
        Parsers.immichSlides(get("/api/immich/slideshow").toString())

    /**
     * The raw bytes of a 2xx GET (a slide's media through the
     * dashboard's own route). [url] is a fully-formed absolute URL
     * (the slide's route).
     */
    suspend fun getBytes(url: String): ByteArray =
        withContext(Dispatchers.IO) {
            try {
                client.newCall(Request.Builder().url(absoluteUrl(url)).header("Accept", "*/*").build())
                    .execute().use { resp ->
                        if (resp.code < 200 || resp.code >= 300) {
                            throw ApiException(resp.code, "request_failed", "HTTP ${resp.code}")
                        }
                        resp.body?.bytes() ?: ByteArray(0)
                    }
            } catch (e: ApiException) {
                throw e
            } catch (e: Exception) {
                throw ApiException(-1, "network", e.message ?: "connection failed")
            }
        }

    /**
     * A bounded head fetch of a media URL (the slideshow's video
     * preload: [maxBytes] at most, a Range request the backend serves
     * from the pre-generated or transcoded file). Never throws for a
     * server refusal (null = degrade to the on-demand fetch); a
     * network failure throws like every other call.
     */
    suspend fun headFetch(url: String, maxBytes: Int): ByteArray? =
        withContext(Dispatchers.IO) {
            try {
                client.newCall(
                    Request.Builder()
                        .url(absoluteUrl(url))
                        .header("Range", "bytes=0-${maxBytes - 1}")
                        .header("Accept", "*/*")
                        .build(),
                ).execute().use { resp ->
                    if (resp.code == 200 || resp.code == 206) {
                        // Bounded read: at most [maxBytes] off the wire
                        // (a 200 with no Range support still never blocks
                        // the deck - the rest of the body is not read).
                        val stream = resp.body?.byteStream() ?: return@withContext null
                        val buf = ByteArray(maxBytes)
                        var n = 0
                        while (n < maxBytes) {
                            val r = stream.read(buf, n, maxBytes - n)
                            if (r == -1) break
                            n += r
                        }
                        buf.copyOf(n)
                    } else {
                        resp.body?.close()
                        null
                    }
                }
            } catch (e: ApiException) {
                throw e
            } catch (e: Exception) {
                throw ApiException(-1, "network", e.message ?: "connection failed")
            }
        }

    private fun enc(s: String): String = URLEncoder.encode(s, "UTF-8")
}
