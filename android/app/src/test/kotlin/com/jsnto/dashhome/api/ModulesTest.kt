package com.jsnto.dashhome.api

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * The module registry's rules (the port of the web's modules.ts +
 * utils.ts): the module-state normalization (the first-load derivation
 * from the legacy views, the repair of a garbled section), the save
 * payload, the effective Immich settings' defaults, and the slideshow's
 * order.
 */
class ModulesTest {

    private fun views(
        hidden: List<String> = emptyList(),
        tiles: List<HABoardTile> = emptyList(),
    ): BoardViews = BoardViews(
        calendarMode = "month",
        hidden = hidden,
        haTiles = tiles,
    )

    // --- normalizeModulesState ------------------------------------------

    @Test
    fun `absent section derives from the legacy views`() {
        val state = Modules.normalizeModulesState(
            modules = null,
            legacy = views(
                tiles = listOf(HABoardTile("ha-1", "light.kitchen", null, "button")),
            ),
        )
        // Every module is installed.
        for (id in Modules.IDS) {
            assertTrue(state.byId.getValue(id).enabled)
        }
        // The legacy derivation: the calendar tile visible (not hidden)
        // ⇒ the Calendar widget on; a visible HA tile ⇒ the HA widget on;
        // the chat tile visible ⇒ the Hermes widget on; Immich has no
        // legacy view and stays off until configured.
        assertTrue(state.byId.getValue("calendar").widgets.getValue("events"))
        assertTrue(state.byId.getValue("home_assistant").widgets.getValue("tiles"))
        assertTrue(state.byId.getValue("hermes").widgets.getValue("chat"))
        assertFalse(state.byId.getValue("immich").widgets.getValue("slideshow"))
    }

    @Test
    fun `absent section with hidden legacy views derives the hidden widgets off`() {
        val state = Modules.normalizeModulesState(
            modules = null,
            legacy = views(hidden = listOf("calendar", "chat")),
        )
        assertFalse(state.byId.getValue("calendar").widgets.getValue("events"))
        assertFalse(state.byId.getValue("hermes").widgets.getValue("chat"))
        // No HA tiles configured: the HA widget stays off.
        assertFalse(state.byId.getValue("home_assistant").widgets.getValue("tiles"))
    }

    @Test
    fun `present section keeps stored state and repairs gaps`() {
        // A section written before the Immich module existed (three ids)
        // with a widget option missing: the missing pieces repair to the
        // defaults (enabled, and the legacy derivation for the widget).
        val modules = BoardModules(
            mapOf(
                "calendar" to ModuleSection(enabled = false, widgets = mapOf("events" to true)),
                "home_assistant" to ModuleSection(enabled = null, widgets = mapOf("tiles" to false)),
                "hermes" to ModuleSection(enabled = true, widgets = mapOf("chat" to null)),
            ),
        )
        val state = Modules.normalizeModulesState(
            modules = modules,
            legacy = views(
                tiles = listOf(HABoardTile("ha-1", "light.kitchen", null, "button")),
            ),
        )
        assertEquals(false, state.byId.getValue("calendar").enabled)
        assertEquals(true, state.byId.getValue("calendar").widgets.getValue("events"))
        // A missing enabled repairs to true (installed).
        assertEquals(true, state.byId.getValue("home_assistant").enabled)
        assertEquals(false, state.byId.getValue("home_assistant").widgets.getValue("tiles"))
        // A missing widget option repairs to the legacy derivation
        // (the chat tile visible ⇒ on).
        assertEquals(true, state.byId.getValue("hermes").widgets.getValue("chat"))
        // The Immich module's absent entry repairs to the defaults
        // (enabled, widget off - no legacy view to derive from).
        assertEquals(true, state.byId.getValue("immich").enabled)
        assertEquals(false, state.byId.getValue("immich").widgets.getValue("slideshow"))
    }

    // --- modulesPayload ---------------------------------------------------

    @Test
    fun `payload carries every installed module with its full key set`() {
        val state = Modules.normalizeModulesState(modules = null, legacy = views())
        val payload = Modules.modulesPayload(state)
        for (id in Modules.IDS) {
            val section = payload.getJSONObject(id)
            assertTrue(section.has("enabled"))
            assertTrue(section.getJSONObject("widgets").has(Modules.SPECS.getValue(id).widget.key))
        }
        // The state the payload describes round-trips.
        val parsed = BoardModules(
            buildMap {
                for (id in Modules.IDS) {
                    put(
                        id,
                        ModuleSection(
                            enabled = payload.getJSONObject(id).getBoolean("enabled"),
                            widgets = mapOf(
                                Modules.SPECS.getValue(id).widget.key to
                                    payload.getJSONObject(id).getJSONObject("widgets")
                                        .getBoolean(Modules.SPECS.getValue(id).widget.key),
                            ),
                        ),
                    )
                }
            },
        )
        val reparsed = Modules.normalizeModulesState(parsed, views())
        assertEquals(state, reparsed)
    }

    // --- enabledModules / widgetOn ---------------------------------------

    @Test
    fun `enabledModules keeps the menu order and widgetOn needs both flags`() {
        var state = Modules.normalizeModulesState(modules = null, legacy = views())
        assertEquals(
            listOf("calendar", "home_assistant", "hermes", "immich"),
            Modules.enabledModules(state).map { it.id },
        )
        assertTrue(Modules.widgetOn(state, "calendar"))

        // A module disabled: off the menu bar, and its widget off too
        // (a widget needs the module enabled as well as the option on).
        val disabled = state.copy(
            byId = state.byId + ("hermes" to state.byId.getValue("hermes").copy(enabled = false)),
        )
        assertEquals(
            listOf("calendar", "home_assistant", "immich"),
            Modules.enabledModules(disabled).map { it.id },
        )
        assertFalse(Modules.widgetOn(disabled, "hermes"))
    }

    // --- effectiveImmichSettings ------------------------------------------

    @Test
    fun `absent section resolves to the home-lab defaults`() {
        val s = Modules.effectiveImmichSettings(Board())
        assertEquals(MODULES_DEFAULT_IMMICH_URL, s.url)
        assertEquals("all", s.source)
        assertEquals("", s.albumId)
        assertEquals("transcoded", s.mediaSource)
        assertEquals(8, s.intervalSeconds)
        assertTrue(s.shuffle)
        assertTrue(s.videos)
    }

    @Test
    fun `empty url resolves to the home-lab default`() {
        val s = Modules.effectiveImmichSettings(
            Board(immich = ImmichSettingsBoard(url = "  ")),
        )
        assertEquals(MODULES_DEFAULT_IMMICH_URL, s.url)
    }

    @Test
    fun `album source without its id repairs to all`() {
        val s = Modules.effectiveImmichSettings(
            Board(immich = ImmichSettingsBoard(url = "http://immich:2283", source = "album", albumId = "  ")),
        )
        assertEquals("all", s.source)
        assertEquals("", s.albumId)
    }

    @Test
    fun `stored values win with the interval and source validation`() {
        val s = Modules.effectiveImmichSettings(
            Board(
                immich = ImmichSettingsBoard(
                    url = "http://immich:2283",
                    source = "album",
                    albumId = "album-7",
                    mediaSource = "original",
                    intervalSeconds = 45,
                    shuffle = false,
                    videos = false,
                ),
            ),
        )
        assertEquals("http://immich:2283", s.url)
        assertEquals("album", s.source)
        assertEquals("album-7", s.albumId)
        assertEquals("original", s.mediaSource)
        assertEquals(45, s.intervalSeconds)
        assertFalse(s.shuffle)
        assertFalse(s.videos)

        // Out-of-range intervals repair to the 8-second default; an
        // unknown media source repairs to transcoded.
        val repaired = Modules.effectiveImmichSettings(
            Board(
                immich = ImmichSettingsBoard(
                    url = "http://immich:2283",
                    mediaSource = "garbled",
                    intervalSeconds = 1,
                ),
            ),
        )
        assertEquals(8, repaired.intervalSeconds)
        assertEquals("transcoded", repaired.mediaSource)
    }

    // --- slideshowOrder -----------------------------------------------------

    @Test
    fun `no shuffle keeps the served order`() {
        val deck = listOf("a", "b", "c", "d")
        assertEquals(deck, Modules.slideshowOrder(deck, shuffle = false))
    }

    @Test
    fun `shuffle is a permutation with a deterministic rng`() {
        val deck = (1..20).map { "s$it" }
        // A fixed sequence of rng draws: the order is a permutation of
        // the deck (the same draws give the same order - deterministic).
        val draws = mutableListOf(0.1, 0.9, 0.5, 0.3, 0.7, 0.0, 0.2, 0.8, 0.4, 0.6)
        val next = {
            if (draws.isNotEmpty()) draws.removeAt(0) else 0.5
        }
        val shuffled = Modules.slideshowOrder(deck, shuffle = true, rng = next)
        assertEquals(deck.size, shuffled.size)
        assertEquals(deck.toSet(), shuffled.toSet())
        val again = Modules.slideshowOrder(deck, shuffle = true) { 0.5 }
        val again2 = Modules.slideshowOrder(deck, shuffle = true) { 0.5 }
        assertEquals(again, again2)
    }

    companion object {
        private const val MODULES_DEFAULT_IMMICH_URL = "http://10.10.20.210:2283"
    }
}
