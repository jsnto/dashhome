package com.jsnto.dashhome.api

import org.json.JSONArray
import org.json.JSONObject

/**
 * Error returned by the backend as `{"error": code, "detail": ...}`, or a
 * client-side failure (network, bad response). [status] is the HTTP status;
 * -1 means the request never completed.
 */
class ApiException(
    val status: Int,
    val code: String,
    val detail: String? = null,
) : Exception(if (detail.isNullOrBlank()) code else "$code: $detail")

/**
 * Pure JSON parsing of the dashhome API response bodies. Kept separate
 * from the HTTP layer so the parsing/state logic is unit-testable with
 * plain strings.
 *
 * The board surface is a freehand-editable surface: malformed optional
 * entries (a non-boolean flag, a string where a number belongs, an
 * unknown module id) are dropped or defaulted at this boundary, never
 * crashed on - the same rule the web's parsers apply to the same JSON.
 */
object Parsers {

    private fun bad(what: String, cause: Throwable) =
        ApiException(0, "bad_response", "$what: ${cause.message}")

    private inline fun <T> parse(what: String, block: () -> T): T =
        try {
            block()
        } catch (e: Exception) {
            throw bad(what, e)
        }

    /** GET /api/config */
    fun config(body: String): ApiConfig = parse("config") {
        val j = JSONObject(body)
        ApiConfig(boardFrom(j.optJSONObject("board")), integrationsFrom(j.optJSONObject("integrations")))
    }

    /** A module-settings save answer: `{"board": ..., "integrations": ...}`. */
    fun configSave(body: String): ConfigSave = parse("config_save") {
        val j = JSONObject(body)
        ConfigSave(boardFrom(j.optJSONObject("board")), integrationsFrom(j.optJSONObject("integrations")))
    }

    /** The board object as returned by the board-writing endpoints ({board}). */
    fun board(body: String): Board = parse("board") {
        boardFrom(
            JSONObject(body).optJSONObject("board")
                ?: throw Exception("missing board object"),
        )
    }

    /** The per-integration status object (GET /api/config and the
     *  module-settings save answers). */
    private fun integrationsFrom(i: JSONObject?): Integrations = Integrations(
        homeAssistant = i?.optBoolean("homeassistant", false) ?: false,
        google = {
            val g = i?.optJSONObject("google")
            if (g != null) {
                GoogleStatus(
                    configured = g.optBoolean("configured", false),
                    mode = g.optString("mode", "").ifEmpty { null },
                    loginRequired = g.optBoolean("login_required", false),
                    loginUrl = g.optString("login_url", "").ifEmpty { null },
                )
            } else {
                GoogleStatus(configured = false)
            }
        }(),
        hermesChat = i?.optBoolean("hermes_chat", false) ?: false,
        hermesPush = i?.optBoolean("hermes_push", false) ?: false,
        immich = i?.optBoolean("immich", false) ?: false,
    )

    /** The board wire shape, shared by the config and save responses. */
    private fun boardFrom(b: JSONObject?): Board = Board(
        haEntities = b?.optJSONArray("ha_entities")?.let { arr ->
            (0 until arr.length()).mapNotNull { arr.opt(it) as? String }
        } ?: emptyList(),
        haLabels = b?.optJSONObject("ha_labels")?.let { o ->
            buildMap { for (k in o.keys()) put(k, o.getString(k)) }
        } ?: emptyMap(),
        calendars = b?.optJSONArray("calendars")?.let { arr ->
            (0 until arr.length()).mapNotNull { i ->
                (arr.opt(i) as? JSONObject)?.let {
                    val id = it.optString("id", "")
                    id.ifEmpty { null }?.let { cid ->
                        CalendarRef(cid, it.optString("label", ""))
                    }
                }
            }
        } ?: emptyList(),
        refreshSeconds = (b?.optInt("refresh_seconds", 30) ?: 30).takeIf { it > 0 } ?: 30,
        haEmbedUrlPath = b?.optJSONObject("ha_embed")
            ?.let { if (it.isNull("url_path")) null else it.optString("url_path", "").ifEmpty { null } },
        haEmbedTokenUrl = b?.optJSONObject("ha_embed")?.optBoolean("token_url", false) ?: false,
        views = b?.optJSONObject("views")?.let { v ->
            BoardViews(
                calendarMode = (v.opt("calendar_mode") as? String) ?: "month",
                hidden = v.optJSONArray("hidden")?.let { arr ->
                    (0 until arr.length()).mapNotNull { arr.opt(it) as? String }
                } ?: emptyList(),
                haTiles = v.optJSONArray("ha_tiles")?.let { arr ->
                    (0 until arr.length()).mapNotNull { haTileFrom(arr.optJSONObject(it)) }
                } ?: emptyList(),
            )
        },
        modules = b?.optJSONObject("modules")?.let { m ->
            BoardModules(
                buildMap {
                    for (id in Modules.IDS) {
                        m.optJSONObject(id)?.let { put(id, moduleSectionFrom(it)) }
                    }
                },
            )
        },
        homeAssistant = b?.optJSONObject("home_assistant")?.let { h ->
            HomeAssistantSettings(
                url = h.optString("url", ""),
                tokenSet = h.optBoolean("token_set", false),
            )
        },
        google = b?.optJSONObject("google")?.let { g ->
            GoogleSettingsBoard(
                serviceAccountFile = g.optString("service_account_file", ""),
                domain = g.optString("domain", ""),
                clientId = g.optString("client_id", ""),
                clientSecretSet = g.optBoolean("client_secret_set", false),
                redirectUri = g.optString("redirect_uri", ""),
                tokenCache = g.optString("token_cache", ""),
                accessTokenSet = g.optBoolean("access_token_set", false),
                endpoint = g.optString("endpoint", ""),
            )
        },
        hermes = b?.optJSONObject("hermes")?.let { h ->
            HermesSettingsBoard(
                baseUrl = h.optString("base_url", ""),
                chatPath = h.optString("chat_path", ""),
                authHeader = h.optString("auth_header", ""),
                authValueSet = h.optBoolean("auth_value_set", false),
                pushTokenSet = h.optBoolean("push_token_set", false),
            )
        },
        immich = b?.optJSONObject("immich")?.let { im ->
            ImmichSettingsBoard(
                url = im.optString("url", ""),
                source = im.optString("source", "all"),
                apiKeySet = im.optBoolean("api_key_set", false),
                albumId = im.optString("album_id", "").ifEmpty { null },
                mediaSource = im.optString("media_source", "transcoded"),
                intervalSeconds = optIntIfInt(im, "interval_seconds"),
                shuffle = booleanOrNull(im, "shuffle"),
                videos = booleanOrNull(im, "videos"),
            )
        },
        weather = b?.optJSONObject("weather")?.let { w ->
            val lat = w.optDouble("lat", Double.NaN)
            val lon = w.optDouble("lon", Double.NaN)
            WeatherLocation(lat, lon).takeIf { it.lat.isFinite() && it.lon.isFinite() }
        },
    )

    /** GET /api/weather → the board's current weather (the dynamic
     *  weather theme's signal; a degraded source answers 200 with
     *  condition "unknown" - the route never errors). */
    fun weather(body: String): WeatherReport = parse("weather") {
        val j = JSONObject(body)
        WeatherReport(
            source = j.optString("source", ""),
            lat = doubleOrNull(j, "lat"),
            lon = doubleOrNull(j, "lon"),
            condition = j.optString("condition", "unknown").ifEmpty { "unknown" },
            tempC = doubleOrNull(j, "temp_c"),
            fetchedAt = j.optString("fetched_at", "").ifEmpty { null },
            status = j.optString("status", "unknown"),
            stale = j.optBoolean("stale", false),
        )
    }

    /**
     * One module's entry in the board's modules section: a plain object
     * with the enabled flag and the widget options (each a boolean, or
     * null when the freehand section garbles it - the repair happens in
     * Modules.normalizeModulesState).
     */
    private fun moduleSectionFrom(m: JSONObject): ModuleSection {
        val widgets = m.optJSONObject("widgets")?.let { w ->
            buildMap { for (k in w.keys()) put(k, booleanOrNull(w, k)) }
        } ?: emptyMap()
        return ModuleSection(enabled = booleanOrNull(m, "enabled"), widgets = widgets)
    }

    /**
     * A boolean-valued JSON field as a Boolean, or null: the board file
     * is freehand-editable, so a missing field or a non-boolean value
     * is not a boolean (mirrors the web's typeof checks).
     */
    private fun booleanOrNull(o: JSONObject, key: String): Boolean? =
        when (val v = o.opt(key)) {
            is Boolean -> v
            else -> null
        }

    /**
     * A numeric JSON field as a Double, or null: missing, JSON null,
     * non-numeric, or non-finite values are null (the board file is
     * freehand-editable; the same rule the web's Number() checks apply).
     */
    private fun doubleOrNull(o: JSONObject, key: String): Double? =
        when (val v = o.opt(key)) {
            is Number -> v.toDouble().takeIf { it.isFinite() }
            is String -> v.toDoubleOrNull()
            else -> null
        }

    /**
     * One Home Assistant board tile entry: string id/entity/kind plus an
     * optional string label (a malformed entry is dropped, never
     * crashed on - the board file is freehand-editable).
     */
    private fun haTileFrom(t: JSONObject?): HABoardTile? {
        if (t == null) return null
        val id = t.optString("id", "")
        val entity = t.optString("entity", "")
        val kind = t.optString("kind", "")
        if (id.isEmpty() || entity.isEmpty() || kind.isEmpty()) return null
        val label = t.optString("label", "").ifEmpty { null }
        return HABoardTile(id, entity, label, kind)
    }

    /**
     * An integer-valued JSON number as an Int, or null: the board file is
     * freehand-editable, so a missing field, a string, or a fractional
     * number is not an integer (mirrors the web's Number.isInteger
     * checks).
     */
    private fun optIntIfInt(o: JSONObject, key: String): Int? {
        return when (val v = o.opt(key)) {
            is Int -> v
            is Long -> v.takeIf { it in Int.MIN_VALUE..Int.MAX_VALUE }?.toInt()
            is Double ->
                v.takeIf { it == it.toLong().toDouble() }?.toLong()
                    ?.takeIf { it in Int.MIN_VALUE..Int.MAX_VALUE }?.toInt()
            else -> null
        }
    }

    /** GET /api/calendars → the calendars list. */
    fun calendars(body: String): List<CalendarInfo> = parse("calendars") {
        val arr = JSONObject(body).getJSONArray("calendars")
        (0 until arr.length()).map {
            val c = arr.getJSONObject(it)
            CalendarInfo(
                id = c.getString("id"),
                summary = c.optString("summary"),
                label = c.optString("label"),
                primary = c.optBoolean("primary", false),
            )
        }
    }

    /** GET /api/events → the events list. */
    fun events(body: String): List<ApiEvent> = parse("events") {
        val arr = JSONObject(body).getJSONArray("events")
        (0 until arr.length()).map {
            val e = arr.getJSONObject(it)
            ApiEvent(
                calendarId = e.getString("calendar_id"),
                calendarLabel = e.optString("calendar_label"),
                id = e.getString("id"),
                summary = e.optString("summary"),
                description = e.optString("description", "").ifEmpty { null },
                location = e.optString("location", "").ifEmpty { null },
                start = e.getString("start"),
                end = e.getString("end"),
                allDay = e.optBoolean("all_day", false),
            )
        }
    }

    /** GET /api/ha/embed-url → the fully-formed embed URL. */
    fun embedUrl(body: String): String = parse("embed_url") {
        val url = JSONObject(body).getString("url")
        if (url.isBlank()) throw Exception("empty url")
        url
    }

    /** GET /api/ha/entities → the entity state list. */
    fun haEntities(body: String): List<HAEntity> = parse("ha_entities") {
        val arr = JSONObject(body).getJSONArray("entities")
        (0 until arr.length()).map {
            val e = arr.getJSONObject(it)
            HAEntity(
                entityId = e.getString("entity_id"),
                label = e.optString("label"),
                friendly = e.optString("friendly"),
                state = e.optString("state"),
                lastUpdated = e.optString("last_updated", "").ifEmpty { null },
                lastChanged = e.optString("last_changed", "").ifEmpty { null },
            )
        }
    }

    /** POST /api/ha/service → the allowlisted action result. */
    fun haService(body: String): HAServiceResult = parse("ha_service") {
        val j = JSONObject(body)
        val result = j.optJSONObject("result")?.let { o ->
            buildMap { for (k in o.keys()) put(k, o.opt(k)) }
        }
        HAServiceResult(
            ok = j.optBoolean("ok", false),
            entityId = j.optString("entity_id"),
            action = j.optString("action"),
            result = result,
        )
    }

    /** GET /api/ha/dashboards → the dashboard inventory (metadata only). */
    fun haDashboards(body: String): List<HADashboard> = parse("ha_dashboards") {
        val arr = JSONObject(body).getJSONArray("dashboards")
        (0 until arr.length()).map {
            val d = arr.getJSONObject(it)
            HADashboard(
                urlPath = d.optString("url_path", ""),
                title = d.optString("title", ""),
                requireAdmin = d.optBoolean("require_admin", false),
            )
        }
    }

    /** GET /api/immich/albums → the album list. */
    fun immichAlbums(body: String): List<ImmichAlbum> = parse("immich_albums") {
        val arr = JSONObject(body).getJSONArray("albums")
        (0 until arr.length()).map {
            val a = arr.getJSONObject(it)
            ImmichAlbum(
                id = a.getString("id"),
                name = a.optString("name", "").ifEmpty { null },
                assetCount = optIntIfInt(a, "asset_count"),
            )
        }
    }

    /** GET /api/immich/slideshow → the slide list. */
    fun immichSlides(body: String): List<ImmichSlide> = parse("immich_slides") {
        val arr = JSONObject(body).getJSONArray("slides")
        (0 until arr.length()).map {
            val s = arr.getJSONObject(it)
            ImmichSlide(
                id = s.getString("id"),
                kind = s.optString("kind", "").ifEmpty { null },
                url = s.getString("url"),
                createdAt = s.optString("created_at", "").ifEmpty { null },
            )
        }
    }

    /** POST /api/hermes/chat → the reply text. */
    fun chatReply(body: String): String = parse("chat_reply") {
        val reply = JSONObject(body).getString("reply")
        if (reply.isBlank()) throw Exception("empty reply")
        reply
    }

    /** GET /api/hermes/pushes → the pushes list (newest first per the API). */
    fun pushes(body: String): List<Push> = parse("pushes") {
        val arr = JSONObject(body).getJSONArray("pushes")
        (0 until arr.length()).map { push(arr.getJSONObject(it)) }
    }

    /** GET /api/hermes/pushes/latest and /api/hermes/pushes/:id. */
    fun push(body: String): Push = parse("push") {
        push(JSONObject(body).getJSONObject("push"))
    }

    private fun push(j: JSONObject): Push = Push(
        id = j.getString("id"),
        receivedAt = j.getString("received_at"),
        source = j.optString("source", "").ifEmpty { null },
        markdown = j.getString("markdown"),
    )
}
