package com.jsnto.dashhome.api

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class ParsersTest {

    // --- /api/config ------------------------------------------------------

    @Test
    fun `config parses the full module-dashboard shape`() {
        val body = """
            {
              "board": {
                "ha_entities": ["climate.thermostat", "sensor.front_door"],
                "ha_labels": { "climate.thermostat": "Thermostat" },
                "calendars": [
                  { "id": "family@gmail.com", "label": "Family" },
                  { "id": "work@gmail.com", "label": "Work" }
                ],
                "refresh_seconds": 45,
                "ha_embed": { "url_path": "lovelace", "token_url": true },
                "views": {
                  "calendar_mode": "schedule",
                  "hidden": [],
                  "ha_tiles": [
                    { "id": "ha-1", "entity": "light.kitchen", "label": "Kitchen", "kind": "button" }
                  ]
                },
                "modules": {
                  "calendar": { "enabled": true, "widgets": { "events": true } },
                  "home_assistant": { "enabled": true, "widgets": { "tiles": false } },
                  "hermes": { "enabled": false, "widgets": { "chat": true } },
                  "immich": { "enabled": true, "widgets": { "slideshow": true } },
                  "unknown_module": { "enabled": true }
                },
                "home_assistant": { "url": "https://ha.example.com", "token_set": true },
                "google": {
                  "service_account_file": "",
                  "domain": "example.com",
                  "client_id": "abc.apps.googleusercontent.com",
                  "client_secret_set": true,
                  "redirect_uri": "",
                  "token_cache": "",
                  "access_token_set": false,
                  "endpoint": ""
                },
                "hermes": {
                  "base_url": "http://hermes:9000",
                  "chat_path": "/api/chat",
                  "auth_header": "Authorization",
                  "auth_value_set": true,
                  "push_token_set": false
                },
                "immich": {
                  "url": "http://10.10.20.210:2283",
                  "source": "album",
                  "api_key_set": true,
                  "album_id": "album-1",
                  "media_source": "original",
                  "interval_seconds": 12,
                  "shuffle": false,
                  "videos": true
                }
              },
              "integrations": {
                "homeassistant": true,
                "google": {
                  "configured": true,
                  "mode": "oauth",
                  "login_required": true,
                  "login_url": "http://example/api/auth/google/login"
                },
                "hermes_chat": true,
                "hermes_push": false,
                "immich": true
              }
            }
        """.trimIndent()
        val cfg = Parsers.config(body)
        val board = cfg.board
        assertEquals(2, board.haEntities.size)
        assertEquals("climate.thermostat", board.haEntities[0])
        assertEquals("Thermostat", board.haLabels["climate.thermostat"])
        assertEquals(2, board.calendars.size)
        assertEquals("family@gmail.com", board.calendars[0].id)
        assertEquals("Family", board.calendars[0].label)
        assertEquals(45, board.refreshSeconds)
        assertEquals("lovelace", board.haEmbedUrlPath)
        assertTrue(board.haEmbedTokenUrl)
        // The views section (the module dashboard's half).
        assertEquals("schedule", board.views?.calendarMode)
        assertEquals(1, board.views?.haTiles?.size)
        assertEquals("ha-1", board.views?.haTiles?.first()?.id)
        assertEquals("button", board.views?.haTiles?.first()?.kind)
        assertEquals("Kitchen", board.views?.haTiles?.first()?.label)
        // The modules section: known ids only (the unknown id is dropped at
        // the parse boundary), with the raw boolean values.
        assertEquals(4, board.modules?.byId?.size)
        assertNull(board.modules?.byId?.get("unknown_module"))
        assertTrue(board.modules?.byId?.getValue("calendar")?.enabled == true)
        assertEquals(true, board.modules?.byId?.getValue("calendar")?.widgets?.get("events"))
        assertEquals(false, board.modules?.byId?.getValue("home_assistant")?.widgets?.get("tiles"))
        assertTrue(board.modules?.byId?.getValue("hermes")?.enabled == false)
        // The masked module settings (the secrets ride only as *_set).
        assertEquals("https://ha.example.com", board.homeAssistant?.url)
        assertTrue(board.homeAssistant?.tokenSet == true)
        assertEquals("example.com", board.google?.domain)
        assertTrue(board.google?.clientSecretSet == true)
        assertEquals(false, board.google?.accessTokenSet)
        assertEquals("http://hermes:9000", board.hermes?.baseUrl)
        assertTrue(board.hermes?.authValueSet == true)
        assertEquals(false, board.hermes?.pushTokenSet)
        assertEquals("album", board.immich?.source)
        assertTrue(board.immich?.apiKeySet == true)
        assertEquals("album-1", board.immich?.albumId)
        assertEquals("original", board.immich?.mediaSource)
        assertEquals(12, board.immich?.intervalSeconds)
        assertEquals(false, board.immich?.shuffle)
        assertEquals(true, board.immich?.videos)
        // The integration status.
        assertTrue(cfg.integrations.homeAssistant)
        assertTrue(cfg.integrations.google.configured)
        assertEquals("oauth", cfg.integrations.google.mode)
        assertTrue(cfg.integrations.google.loginRequired)
        assertEquals("http://example/api/auth/google/login", cfg.integrations.google.loginUrl)
        assertTrue(cfg.integrations.hermesChat)
        assertEquals(false, cfg.integrations.hermesPush)
        assertTrue(cfg.integrations.immich)
    }

    @Test
    fun `config tolerates missing optionals with defaults`() {
        val cfg = Parsers.config("""{"board": {}, "integrations": {}}""")
        assertEquals(emptyList<String>(), cfg.board.haEntities)
        assertEquals(emptyMap<String, String>(), cfg.board.haLabels)
        assertEquals(emptyList<CalendarRef>(), cfg.board.calendars)
        assertEquals(30, cfg.board.refreshSeconds)
        assertEquals(null, cfg.board.haEmbedUrlPath)
        assertEquals(false, cfg.board.haEmbedTokenUrl)
        assertNull(cfg.board.views)
        assertNull(cfg.board.modules)
        assertNull(cfg.board.homeAssistant)
        assertNull(cfg.board.immich)
        assertEquals(false, cfg.integrations.homeAssistant)
        assertEquals(false, cfg.integrations.google.configured)
        assertEquals(false, cfg.integrations.hermesChat)
        assertEquals(false, cfg.integrations.hermesPush)
        assertEquals(false, cfg.integrations.immich)
    }

    @Test
    fun `config zero refresh_seconds is the 30 second default`() {
        val cfg = Parsers.config("""{"board": {"refresh_seconds": 0}, "integrations": {}}""")
        assertEquals(30, cfg.board.refreshSeconds)
    }

    @Test
    fun `config null ha_embed url_path stays null`() {
        val cfg =
            Parsers.config("""{"board": {"ha_embed": {"url_path": null, "token_url": false}}, "integrations": {}}""")
        assertEquals(null, cfg.board.haEmbedUrlPath)
        assertEquals(false, cfg.board.haEmbedTokenUrl)
    }

    @Test
    fun `config bad json throws bad_response`() {
        try {
            Parsers.config("not json")
            fail("expected ApiException")
        } catch (e: ApiException) {
            assertEquals("bad_response", e.code)
        }
    }

    @Test
    fun `configSave parses the board-settings save answer`() {
        val body =
            """{"board": {"refresh_seconds": 30, "home_assistant": {"url": "https://ha", "token_set": true}}, "integrations": {"homeassistant": true}}"""
        val res = Parsers.configSave(body)
        assertEquals("https://ha", res.board.homeAssistant?.url)
        assertTrue(res.integrations.homeAssistant)
    }

    @Test
    fun `board parses the board-writing answer`() {
        val b = Parsers.board(
            """{"board": {"refresh_seconds": 15, "modules": {"calendar": {"enabled": false, "widgets": {"events": false}}}}}""",
        )
        assertEquals(15, b.refreshSeconds)
        assertTrue(b.modules?.byId?.getValue("calendar")?.enabled == false)
    }

    @Test
    fun `board missing object throws`() {
        try {
            Parsers.board("""{"nope": {}}""")
            fail("expected ApiException")
        } catch (e: ApiException) {
            assertEquals("bad_response", e.code)
        }
    }

    @Test
    fun `modules section tolerates a freehand board file`() {
        // A freehand-edited section garbles a module's state: non-boolean
        // values are null (the Modules normalization repairs them), unknown
        // ids are dropped, and a malformed module object is dropped.
        val cfg = Parsers.config(
            """{"board": {"modules": {
                "calendar": { "enabled": "yes", "widgets": { "events": 1 } },
                "home_assistant": "garbled",
                "immich": { "widgets": {} }
              }}, "integrations": {}}""",
        )
        val modules = cfg.board.modules
        // Only the known ids with a well-formed entry survive the parse
        // boundary (the garbled entry and the absent one are dropped).
        assertEquals(2, modules?.byId?.size)
        // Non-boolean enabled/widgets repair to null (the normalization
        // fills the defaults); the garbled module entry is dropped.
        assertNull(modules?.byId?.getValue("calendar")?.enabled)
        assertNull(modules?.byId?.getValue("calendar")?.widgets?.get("events"))
        assertNull(modules?.byId?.get("home_assistant"))
        assertNull(modules?.byId?.getValue("immich")?.enabled)
    }

    @Test
    fun `views tolerate a freehand board file`() {
        val cfg = Parsers.config(
            """{"board": {"views": {
                "calendar_mode": 42,
                "hidden": ["calendar", 7],
                "ha_tiles": [
                  { "id": "ha-1", "entity": "light.kitchen", "kind": "button" },
                  { "id": "", "entity": "light.x", "kind": "button" },
                  "garbled"
                ]
              }}, "integrations": {}}""",
        )
        val views = cfg.board.views
        // A non-string calendar_mode is dropped (the parser's default stands).
        assertEquals("month", views?.calendarMode)
        assertEquals(listOf("calendar"), views?.hidden)
        // Malformed tile entries are dropped, never crashed on.
        assertEquals(1, views?.haTiles?.size)
        assertEquals("ha-1", views?.haTiles?.first()?.id)
    }

    // --- the data endpoints ------------------------------------------------

    @Test
    fun `calendars parses items`() {
        val list = Parsers.calendars(
            """{"calendars": [{"id": "a", "summary": "A", "label": "Alpha", "primary": true}]}""",
        )
        assertEquals(1, list.size)
        assertEquals("a", list[0].id)
        assertEquals("Alpha", list[0].label)
        assertTrue(list[0].primary)
    }

    @Test
    fun `calendars empty list stays a list`() {
        assertEquals(emptyList<CalendarInfo>(), Parsers.calendars("""{"calendars": []}"""))
    }

    @Test
    fun `events parses timed and all-day shapes`() {
        val list = Parsers.events(
            """{"events": [
              {"calendar_id": "a", "calendar_label": "Alpha", "id": "e1", "summary": "Standup",
               "start": "2025-01-15T09:00:00Z", "end": "2025-01-15T09:30:00Z", "all_day": false},
              {"calendar_id": "a", "calendar_label": "Alpha", "id": "e2", "summary": "Birthday",
               "start": "2025-01-15T00:00:00", "end": "2025-01-16T00:00:00", "all_day": true,
               "description": "Cake at noon", "location": "Kitchen"}
            ]}""",
        )
        assertEquals(2, list.size)
        assertEquals("Standup", list[0].summary)
        assertEquals(false, list[0].allDay)
        assertEquals("Birthday", list[1].summary)
        assertTrue(list[1].allDay)
        assertEquals("Cake at noon", list[1].description)
        assertEquals("Kitchen", list[1].location)
        assertEquals("Alpha", list[1].calendarLabel)
    }

    @Test
    fun `events missing required field throws`() {
        try {
            Parsers.events("""{"events": [{"summary": "x"}]}""")
            fail("expected ApiException")
        } catch (e: ApiException) {
            assertEquals("bad_response", e.code)
        }
    }

    @Test
    fun `embedUrl returns the url`() {
        assertEquals("http://ha.example/lovelace", Parsers.embedUrl("""{"url": "http://ha.example/lovelace"}"""))
    }

    @Test
    fun `embedUrl blank url throws`() {
        try {
            Parsers.embedUrl("""{"url": ""}""")
            fail("expected ApiException")
        } catch (e: ApiException) {
            assertEquals("bad_response", e.code)
        }
    }

    @Test
    fun `chatReply returns the reply text`() {
        assertEquals("hi there", Parsers.chatReply("""{"reply": "hi there"}"""))
    }

    @Test
    fun `pushes parses the list`() {
        val list = Parsers.pushes(
            """{"pushes": [{"id": "p1", "received_at": "2025-01-15T10:00:00Z", "source": "watcher", "markdown": "**hi**"}]}""",
        )
        assertEquals(1, list.size)
        assertEquals("p1", list[0].id)
        assertEquals("watcher", list[0].source)
        assertEquals("**hi**", list[0].markdown)
    }

    @Test
    fun `push parses the single record`() {
        val p = Parsers.push("""{"push": {"id": "p9", "received_at": "2025-01-15T10:00:00Z", "markdown": "x"}}""")
        assertEquals("p9", p.id)
        assertEquals(null, p.source)
    }

    @Test
    fun `haEntities parses the entity list`() {
        val list = Parsers.haEntities(
            """{"entities": [{"entity_id": "light.kitchen", "label": "Kitchen", "friendly": "Light",
              "state": "on", "last_updated": "2025-01-15T09:00:00Z", "last_changed": "2025-01-15T08:00:00Z"}]}""",
        )
        assertEquals(1, list.size)
        assertEquals("light.kitchen", list[0].entityId)
        assertEquals("Kitchen", list[0].label)
        assertEquals("on", list[0].state)
        assertEquals("2025-01-15T08:00:00Z", list[0].lastChanged)
    }

    @Test
    fun `haEntities empty list stays a list`() {
        assertEquals(emptyList<HAEntity>(), Parsers.haEntities("""{"entities": []}"""))
    }

    @Test
    fun `haService parses the allowlisted action result`() {
        val r = Parsers.haService("""{"ok": true, "entity_id": "light.x", "action": "turn_on", "result": {"state": "on"}}""")
        assertTrue(r.ok)
        assertEquals("light.x", r.entityId)
        assertEquals("on", r.result?.get("state"))
    }

    @Test
    fun `haService without a result object keeps a null result`() {
        val r = Parsers.haService("""{"ok": true, "entity_id": "light.x", "action": "toggle"}""")
        assertTrue(r.ok)
        assertNull(r.result)
    }

    @Test
    fun `haDashboards parses the inventory`() {
        val list = Parsers.haDashboards(
            """{"dashboards": [{"url_path": "lovelace", "title": "Default", "require_admin": false},
              {"url_path": "admin", "title": "Admin", "require_admin": true}]}""",
        )
        assertEquals(2, list.size)
        assertEquals("lovelace", list[0].urlPath)
        assertEquals(false, list[0].requireAdmin)
        assertEquals(true, list[1].requireAdmin)
    }

    @Test
    fun `immichAlbums parses the album list`() {
        val list = Parsers.immichAlbums(
            """{"albums": [{"id": "album-1", "name": "Kids", "asset_count": 42}, {"id": "album-2"}]}""",
        )
        assertEquals(2, list.size)
        assertEquals("album-1", list[0].id)
        assertEquals("Kids", list[0].name)
        assertEquals(42, list[0].assetCount)
        assertEquals(null, list[1].name)
        assertEquals(null, list[1].assetCount)
    }

    @Test
    fun `immichSlides parses the slide list`() {
        val list = Parsers.immichSlides(
            """{"slides": [
              {"id": "img-1", "kind": "photo", "url": "/api/immich/image/img-1", "created_at": "2025-01-01T10:00:00Z"},
              {"id": "vid-1", "kind": "video", "url": "/api/immich/video/vid-1"}
            ]}""",
        )
        assertEquals(2, list.size)
        assertEquals("img-1", list[0].id)
        assertEquals("photo", list[0].kind)
        assertEquals("/api/immich/image/img-1", list[0].url)
        assertEquals("2025-01-01T10:00:00Z", list[0].createdAt)
        assertEquals("video", list[1].kind)
        assertEquals(null, list[1].createdAt)
    }

    @Test
    fun `weather parses the weather answer`() {
        val w = Parsers.weather(
            """{"source":"open-meteo","lat":47.1,"lon":8.4,"condition":"snow","temp_c":1.5,"fetched_at":"2026-01-05T06:00:00Z","status":"ok"}""",
        )
        assertEquals("open-meteo", w.source)
        assertEquals(47.1, w.lat!!, 0.001)
        assertEquals(8.4, w.lon!!, 0.001)
        assertEquals("snow", w.condition)
        assertEquals(1.5, w.tempC!!, 0.001)
        assertEquals("2026-01-05T06:00:00Z", w.fetchedAt)
        assertEquals("ok", w.status)
        assertEquals(false, w.stale)
    }

    @Test
    fun `weather parses the degraded answers`() {
        // No location: a 200 degraded answer, condition "unknown".
        val noLoc = Parsers.weather(
            """{"source":"open-meteo","lat":null,"lon":null,"condition":"unknown","temp_c":null,"fetched_at":null,"status":"no_location"}""",
        )
        assertEquals("unknown", noLoc.condition)
        assertEquals("no_location", noLoc.status)
        assertEquals(null, noLoc.lat)
        assertEquals(null, noLoc.tempC)
        // Source down: the cached stale answer (the static theme stands
        // - the condition is "unknown" until a fresh answer lands).
        val stale = Parsers.weather(
            """{"source":"open-meteo","lat":47.1,"lon":8.4,"condition":"unknown","temp_c":null,"fetched_at":"2026-01-01T00:00:00Z","status":"unavailable","stale":true}""",
        )
        assertEquals("unavailable", stale.status)
        assertEquals(true, stale.stale)
    }

    @Test
    fun `board parses the weather location`() {
        val b = Parsers.board(
            """{"board":{"weather":{"lat":47.1,"lon":8.4}}}""",
        )
        assertEquals(47.1, b.weather!!.lat, 0.001)
        assertEquals(8.4, b.weather!!.lon, 0.001)
        // Absent (or a null) location: no location (the env fallback).
        assertEquals(null, Parsers.board("""{"board":{}}""").weather)
        assertEquals(null, Parsers.board("""{"board":{"weather":null}}""").weather)
        // A garbled location (freehand board file) is dropped, never
        // crashed on.
        assertEquals(null, Parsers.board("""{"board":{"weather":{"lat":"x"}}}""").weather)
    }
}
