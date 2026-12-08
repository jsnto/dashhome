package com.jsnto.dashhome.ui

import org.json.JSONArray
import org.json.JSONObject
import java.net.ServerSocket
import java.net.Socket
import java.net.URLDecoder
import java.util.Collections

/**
 * A tiny in-test HTTP server standing in for the dashhome backend: it
 * serves the API's JSON endpoints from an in-memory board state - the
 * module dashboard's wire shape: the board's `modules` section is stored
 * verbatim (opaque to the backend, as in production), the `views`
 * section (calendar_mode, ha_tiles) patches field-wise, and the module
 * settings sections (home_assistant, google, hermes, immich) store their
 * masked shape (the secrets ride only as *_set booleans, with the
 * set/keep/clear save semantics: a secret key present in the body sets
 * it - "" clears it back to the environment fallback - and an absent or
 * null key keeps the stored one) - and it records every request (method,
 * path, body, query), so tests can assert on what the app sent. The
 * Immich media routes stream the configured bytes and count their
 * fetches, so tests can assert on the deck's on-demand and preloaded
 * fetches, and the events route records the calendar query parameter
 * each fetch requested (null when the fetch was the unfiltered
 * summary).
 *
 * Single-threaded accept, one thread per connection (a held /api/config
 * must not block the writes it records), Connection: close per request.
 */
class FakeDashServer {

    data class Request(val method: String, val path: String, val body: String, val query: String = "")

    /** The board object the server holds (the wire shape of GET /api/config .board). */
    @Volatile
    var boardJson: JSONObject = defaultBoard()

    /** The integration status object GET /api/config answers (and the
     *  module-settings save answers carry back). */
    @Volatile
    var integrationsJson: String = defaultIntegrations()

    /** If non-null, GET /api/ha/entities answers 200 with this entities
     *  JSON (the array content of "entities"); otherwise it answers 503
     *  like the backend when Home Assistant is not configured. */
    @Volatile
    var haEntitiesJson: String? = null

    /** The HA dashboard inventory (the array content of "dashboards"). */
    @Volatile
    var haDashboardsJson: String = "[]"

    /** If non-null, GET /api/ha/embed-url answers 200 with this URL;
     *  otherwise it answers 503 like the backend when unconfigured. */
    @Volatile
    var haEmbedUrl: String? = null

    /** The calendars list (the array content of "calendars"). */
    @Volatile
    var calendarsJson: String = "[]"

    /** The events list (the array content of "events"). */
    @Volatile
    var eventsJson: String = "[]"

    /** If non-null, GET /api/immich/albums answers 200 with this albums
     *  JSON (the array content of "albums"); otherwise it answers 503
     *  like the backend when the module is not configured. */
    @Volatile
    var immichAlbumsJson: String? = null

    /** If non-null, GET /api/immich/slideshow answers 200 with this
     *  slides JSON (the array content of "slides"); otherwise it answers
     *  503 like the backend when the module is not configured. */
    @Volatile
    var immichSlidesJson: String? = null

    /** The weather answer GET /api/weather serves (the dynamic weather
     *  theme's signal); the default mirrors the backend's degraded
     *  answer (no location set: condition "unknown", status
     *  "no_location"). */
    @Volatile
    var weatherJson: String =
        """{"source":"open-meteo","lat":null,"lon":null,"condition":"unknown","temp_c":null,"fetched_at":null,"status":"no_location"}"""

    /** The Immich media bytes, keyed by the slide id (the path suffix
     *  of /api/immich/image/ and /api/immich/video/). */
    @Volatile
    var media: Map<String, ByteArray> = emptyMap()

    /** The media fetches recorded (one entry per image/video GET, the
     *  slide's id) - the deck's on-demand and preloaded fetches. */
    val mediaRequests = Collections.synchronizedList(mutableListOf<String>())

    /** The calendar query parameter each GET /api/events fetch
     *  requested (null when the fetch omitted it, i.e. the summary's
     *  unfiltered load). */
    val eventCalendars = Collections.synchronizedList(mutableListOf<String?>())

    /** When true, a GET /api/config connection is accepted but never
     *  answered (the config stays pre-load) until stop(). */
    @Volatile
    var holdConfig: Boolean = false

    val requests = Collections.synchronizedList(mutableListOf<Request>())
    private val socket = ServerSocket(0)
    private var running = true
    val port: Int get() = socket.localPort
    val baseUrl: String get() = "http://127.0.0.1:$port"

    private val thread = Thread(::serve, "fake-dash-server").apply {
        isDaemon = true
        start()
    }

    /** The requests recorded for [path] (path without query string). */
    fun requestsTo(path: String): List<Request> =
        requests.filter { it.path == path }

    /** The [events] array narrowed to [calendar] by calendar_id (the
     *  real GET /api/events behavior for a non-blank calendar param). */
    private fun filterEvents(events: String, calendar: String): String {
        val arr = org.json.JSONArray(events)
        val kept = mutableListOf<String>()
        for (i in 0 until arr.length()) {
            val ev = arr.getJSONObject(i)
            if (ev.optString("calendar_id") == calendar) kept.add(ev.toString())
        }
        return kept.joinToString(", ", "[", "]")
    }

    /** The last request body for [path], if any. */
    fun lastBodyTo(path: String): String? =
        requests.lastOrNull { it.path == path }?.body

    fun stop() {
        running = false
        try {
            socket.close()
        } catch (_: Exception) {
        }
    }

    private fun serve() {
        while (running) {
            val conn = try {
                socket.accept()
            } catch (e: Exception) {
                if (running) {
                    e.printStackTrace()
                }
                continue
            }
            // One thread per connection: a held /api/config (see
            // holdConfig) must not block the server from serving the
            // writes it records.
            Thread(
                {
                    try {
                        handle(conn)
                    } catch (e: Exception) {
                        if (running) {
                            e.printStackTrace()
                        }
                    } finally {
                        try {
                            conn.close()
                        } catch (_: Exception) {
                        }
                    }
                },
                "fake-dash-conn",
            ).apply {
                isDaemon = true
                start()
            }
        }
    }

    private fun handle(s: Socket) {
        val inStream = s.getInputStream()
        val line = readLine(inStream) ?: return
        val parts = line.split(" ")
        if (parts.size < 2) return
        val method = parts[0]
        val fullPath = parts[1]
        val path = fullPath.substringBefore('?')
        val query = fullPath.substringAfter('?', "")
        var contentLength = 0
        var header = readLine(inStream)
        while (header != null && header.isNotEmpty()) {
            if (header.startsWith("Content-Length:")) {
                contentLength = header.substringAfter(':').trim().toInt()
            }
            header = readLine(inStream)
        }
        val body = if (contentLength > 0) {
            val buf = ByteArray(contentLength)
            var off = 0
            while (off < contentLength) {
                val n = inStream.read(buf, off, contentLength - off)
                if (n == -1) break
                off += n
            }
            buf.decodeToString()
        } else ""
        requests.add(Request(method, path, body, query))
        if (method == "GET" && path == "/api/config" && holdConfig) {
            while (running) {
                try {
                    Thread.sleep(50)
                } catch (e: InterruptedException) {
                    break
                }
            }
            return
        }
        val resp = route(method, path, body, query)
        val out = s.getOutputStream()
        out.write(
            "HTTP/1.1 ${resp.status}\r\nContent-Type: ${resp.contentType}\r\nContent-Length: ${resp.bytes.size}\r\nConnection: close\r\n\r\n"
                .toByteArray(),
        )
        out.write(resp.bytes)
        out.flush()
    }

    private class Resp(val status: Int, val contentType: String, val bytes: ByteArray)

    private fun json(status: Int, payload: String): Resp =
        Resp(status, "application/json", payload.toByteArray())

    private fun route(method: String, path: String, body: String, query: String = ""): Resp {
        val b = boardJson
        return when {
            method == "GET" && path == "/api/config" ->
                json(200, """{"board": ${b.toString()}, "integrations": $integrationsJson}""")

            method == "GET" && path == "/api/calendars" ->
                json(200, """{"calendars": $calendarsJson}""")

            method == "GET" && path.startsWith("/api/events") -> {
                val cal = queryValue(query, "calendar")
                eventCalendars.add(cal)
                // The real endpoint narrows the list to the requested
                // calendar: mirror it, so a client's filtered refetch
                // actually receives the filtered events (a filtered tab
                // must not keep showing another calendar's events).
                val list = if (cal.isNullOrEmpty()) eventsJson else filterEvents(eventsJson, cal)
                json(200, """{"events": $list}""")
            }

            method == "GET" && path.startsWith("/api/hermes/pushes") ->
                if (path.endsWith("/latest")) json(404, """{"error": "not_found"}""")
                else json(200, """{"pushes": []}""")

            method == "POST" && path == "/api/hermes/chat" ->
                json(200, """{"reply": "ok"}""")

            method == "GET" && path == "/api/ha/embed-url" ->
                haEmbedUrl?.let { json(200, """{"url": "$it"}""") }
                    ?: json(503, """{"error": "homeassistant_not_configured", "detail": "home assistant is not configured"}""")

            // The dynamic weather theme's signal: the degraded answer
            // is a 200 (condition "unknown"), never an error.
            method == "GET" && path == "/api/weather" ->
                json(200, weatherJson)

            method == "PUT" && path == "/api/config/weather" -> {
                val req = JSONObject(body)
                if (req.isNull("lat") || req.isNull("lon")) {
                    b.remove("weather")
                } else {
                    b.put("weather", JSONObject().put("lat", req.opt("lat")).put("lon", req.opt("lon")))
                }
                json(200, """{"board": ${b.toString()}}""")
            }

            method == "GET" && path == "/api/ha/entities" ->
                haEntitiesJson?.let { json(200, """{"entities": $it}""") }
                    ?: json(503, """{"error": "homeassistant_not_configured", "detail": "home assistant is not configured"}""")

            method == "GET" && path == "/api/ha/dashboards" ->
                json(200, """{"dashboards": $haDashboardsJson}""")

            method == "POST" && path == "/api/ha/service" ->
                json(200, """{"ok": true, "entity_id": "light.x", "action": "turn_on", "result": {}}""")

            method == "GET" && path == "/api/immich/albums" ->
                immichAlbumsJson?.let { json(200, """{"albums": $it}""") }
                    ?: json(503, """{"error": "immich_not_configured", "detail": "immich is not configured"}""")

            method == "GET" && path == "/api/immich/slideshow" ->
                immichSlidesJson?.let { json(200, """{"slides": $it}""") }
                    ?: json(503, """{"error": "immich_not_configured", "detail": "immich is not configured"}""")

            method == "GET" && (path.startsWith("/api/immich/image/") || path.startsWith("/api/immich/video/")) -> {
                val id = path.substringAfterLast('/')
                mediaRequests.add(id)
                media[id]?.let {
                    Resp(200, if (path.startsWith("/api/immich/video/")) "video/mp4" else "image/jpeg", it)
                } ?: json(404, """{"error": "not_found"}""")
            }

            method == "PUT" && path == "/api/config/refresh" -> {
                b.put("refresh_seconds", JSONObject(body).optInt("refresh_seconds", 30))
                json(200, """{"board": ${b.toString()}}""")
            }

            method == "PUT" && path == "/api/config/modules" -> {
                // The section is opaque: the backend stores it verbatim.
                b.put("modules", JSONObject(body))
                json(200, """{"board": ${b.toString()}}""")
            }

            method == "PUT" && path == "/api/config/calendars" -> {
                b.put("calendars", JSONObject(body).getJSONArray("calendars"))
                json(200, """{"board": ${b.toString()}}""")
            }

            method == "PUT" && path == "/api/config/views" -> {
                val req = JSONObject(body)
                val views = b.optJSONObject("views") ?: JSONObject().also { b.put("views", it) }
                if (req.has("calendar_mode")) views.put("calendar_mode", req.getString("calendar_mode"))
                if (req.has("ha_tiles")) views.put("ha_tiles", req.getJSONArray("ha_tiles"))
                json(200, """{"board": ${b.toString()}}""")
            }

            method == "PUT" && path == "/api/config/ha-embed" -> {
                val req = JSONObject(body)
                val haEmbed = b.optJSONObject("ha_embed") ?: JSONObject().also { b.put("ha_embed", it) }
                if (req.has("url_path")) haEmbed.put("url_path", req.opt("url_path"))
                if (req.has("token_url")) haEmbed.put("token_url", req.getBoolean("token_url"))
                json(200, """{"board": ${b.toString()}}""")
            }

            method == "PUT" && path == "/api/config/home-assistant" -> {
                val req = JSONObject(body)
                val section = b.optJSONObject("home_assistant") ?: JSONObject().also { b.put("home_assistant", it) }
                if (req.has("url")) section.put("url", req.getString("url"))
                if (req.has("token")) section.put("token_set", req.getString("token").isNotEmpty())
                json(200, """{"board": ${b.toString()}, "integrations": $integrationsJson}""")
            }

            method == "PUT" && path == "/api/config/google" -> {
                val req = JSONObject(body)
                val section = b.optJSONObject("google") ?: JSONObject().also { b.put("google", it) }
                listOf(
                    "service_account_file",
                    "domain",
                    "client_id",
                    "redirect_uri",
                    "token_cache",
                    "endpoint",
                ).forEach { k ->
                    if (req.has(k)) section.put(k, req.getString(k))
                }
                if (req.has("client_secret")) section.put("client_secret_set", req.getString("client_secret").isNotEmpty())
                if (req.has("access_token")) section.put("access_token_set", req.getString("access_token").isNotEmpty())
                json(200, """{"board": ${b.toString()}, "integrations": $integrationsJson}""")
            }

            method == "PUT" && path == "/api/config/hermes" -> {
                val req = JSONObject(body)
                val section = b.optJSONObject("hermes") ?: JSONObject().also { b.put("hermes", it) }
                listOf("base_url", "chat_path", "auth_header").forEach { k ->
                    if (req.has(k)) section.put(k, req.getString(k))
                }
                if (req.has("auth_value")) section.put("auth_value_set", req.getString("auth_value").isNotEmpty())
                if (req.has("push_token")) section.put("push_token_set", req.getString("push_token").isNotEmpty())
                json(200, """{"board": ${b.toString()}, "integrations": $integrationsJson}""")
            }

            method == "PUT" && path == "/api/config/immich" -> {
                val req = JSONObject(body)
                val section = b.optJSONObject("immich") ?: JSONObject().also { b.put("immich", it) }
                listOf(
                    "url",
                    "source",
                    "album_id",
                    "media_source",
                    "interval_seconds",
                    "shuffle",
                    "videos",
                ).forEach { k ->
                    if (req.has(k)) section.put(k, req.opt(k))
                }
                if (req.has("api_key")) section.put("api_key_set", req.getString("api_key").isNotEmpty())
                json(200, """{"board": ${b.toString()}, "integrations": $integrationsJson}""")
            }

            else -> json(404, """{"error": "not_found"}""")
        }
    }

    /**
     * The value of the [name] query parameter of [query] (URL-decoded),
     * or null when the parameter is absent.
     */
    private fun queryValue(query: String, name: String): String? {
        if (query.isEmpty()) return null
        val pair = query.split('&').firstOrNull { it.substringBefore('=') == name } ?: return null
        val raw = pair.substringAfter('=', "")
        return try {
            URLDecoder.decode(raw, Charsets.UTF_8)
        } catch (e: Exception) {
            raw
        }
    }

    private fun readLine(s: java.io.InputStream): String? {
        val sb = StringBuilder()
        while (true) {
            val c = s.read()
            if (c == -1) return sb.toString().takeIf { it.isNotEmpty() }
            if (c == '\n'.code) break
            if (c != '\r'.code) sb.append(c.toChar())
        }
        return sb.toString()
    }

    /**
     * A default board: the module dashboard's wire shape - the legacy
     * views section (calendar_mode, hidden, ha_tiles), no modules section
     * yet (the first-load derivation applies), and the masked module
     * settings sections, all at their stored defaults.
     */
    private fun defaultBoard(): JSONObject {
        val views = JSONObject()
            .put("calendar_mode", "month")
            .put("hidden", JSONArray())
            .put("ha_tiles", JSONArray())
        return JSONObject()
            .put("ha_entities", JSONArray())
            .put("ha_labels", JSONObject())
            .put("calendars", JSONArray())
            .put("refresh_seconds", 30)
            .put("ha_embed", JSONObject().put("url_path", JSONObject.NULL).put("token_url", false))
            .put("views", views)
            .put("home_assistant", JSONObject().put("url", "").put("token_set", false))
            .put(
                "google",
                JSONObject()
                    .put("service_account_file", "")
                    .put("domain", "")
                    .put("client_id", "")
                    .put("client_secret_set", false)
                    .put("redirect_uri", "")
                    .put("token_cache", "")
                    .put("access_token_set", false)
                    .put("endpoint", ""),
            )
            .put(
                "hermes",
                JSONObject()
                    .put("base_url", "")
                    .put("chat_path", "")
                    .put("auth_header", "")
                    .put("auth_value_set", false)
                    .put("push_token_set", false),
            )
            .put(
                "immich",
                JSONObject()
                    .put("url", "")
                    .put("source", "all")
                    .put("api_key_set", false)
                    .put("media_source", "transcoded")
                    .put("interval_seconds", JSONObject.NULL)
                    .put("shuffle", JSONObject.NULL)
                    .put("videos", JSONObject.NULL),
            )
    }

    /** The default integration status (matches the old fake's defaults:
     *  Google and Hermes up, Home Assistant and Immich not configured). */
    private fun defaultIntegrations(): String =
        """{"homeassistant": false, "google": {"configured": true, "mode": "service_account", "login_required": false, "login_url": ""}, "hermes_chat": true, "hermes_push": true, "immich": false}"""
}
