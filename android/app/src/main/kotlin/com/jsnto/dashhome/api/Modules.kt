package com.jsnto.dashhome.api

import org.json.JSONObject
import kotlin.random.Random

/**
 * The dashboard's module architecture (the port of the web's
 * `frontend/src/modules.ts` + the Immich parts of `utils.ts`): a module
 * is a menu-bar button, a full page, and a dashboard-home widget the
 * user can enable. The four installed modules subsume the legacy board
 * views: the Calendar module the calendar tile, the Home Assistant
 * module the HA tile views (and the Home tile's dashboard embed), the
 * Hermes module the chat tile, and the Immich module has no legacy view
 * (a new integration: the slideshow of an Immich photo server). The
 * legacy "home" and "push" views have no module - their stored data is
 * preserved by the backend but no longer rendered.
 *
 * The state of the installed modules (which are enabled, which widgets
 * are on) persists in the board file's `modules` section - an opaque
 * JSON value the backend stores and passes through but does not
 * interpret. This file is the single owner of the section's shape:
 * [normalizeModulesState] repairs whatever the board file holds (a
 * freehand surface, plus older board files without the section at all),
 * and [modulesPayload] builds the complete section a save persists.
 */

/** One of a module's dashboard-home widget options. */
data class ModuleWidgetSpec(
    /** The widget's key in the modules section. */
    val key: String,
    /** The widget's name (settings UI). */
    val label: String,
    /** What the widget shows (settings UI). */
    val description: String,
)

/** An installed module's spec. */
data class ModuleSpec(
    val id: String,
    /** The module's display name (menu bar and settings). */
    val label: String,
    /** What the module does (settings UI). */
    val description: String,
    /** The module's widget option for the dashboard home. */
    val widget: ModuleWidgetSpec,
)

object Modules {

    /** The installed modules, in menu-bar order (the web's MODULES). */
    val SPECS: Map<String, ModuleSpec> = mapOf(
        "calendar" to ModuleSpec(
            id = "calendar",
            label = "Calendar",
            description = "Your Google calendars: a month view or a schedule of events, " +
                "with the calendars the board is configured for.",
            widget = ModuleWidgetSpec(
                key = "events",
                label = "Upcoming events",
                description = "The next events from your calendars, on the dashboard home.",
            ),
        ),
        "home_assistant" to ModuleSpec(
            id = "home_assistant",
            label = "Home Assistant",
            description = "Your Home Assistant: entity tiles (buttons and live states) and " +
                "the HA dashboard, reached only through the backend.",
            widget = ModuleWidgetSpec(
                key = "tiles",
                label = "Entity tiles",
                description = "Your Home Assistant tiles, on the dashboard home.",
            ),
        ),
        "hermes" to ModuleSpec(
            id = "hermes",
            label = "Hermes",
            description = "Your Hermes agent: a chat page and the voice input (speak a " +
                "question, get a read-aloud answer).",
            widget = ModuleWidgetSpec(
                key = "chat",
                label = "Conversation",
                description = "The latest Hermes messages, on the dashboard home.",
            ),
        ),
        "immich" to ModuleSpec(
            id = "immich",
            label = "Immich",
            description = "Your Immich photo and video library: a slideshow of its photos " +
                "and videos (all of them, or one album), photos cycled at the configured " +
                "interval and videos played to their natural end, with optional shuffle.",
            widget = ModuleWidgetSpec(
                key = "slideshow",
                label = "Slideshow",
                description = "The slideshow, cycling your Immich images, on the dashboard home.",
            ),
        ),
    )

    /** The module ids, in menu-bar order. */
    val IDS: List<String> = SPECS.keys.toList()

    /** The menu bar's short hint under each entry (the web's SUB_LABELS). */
    val SUB_LABELS: Map<String, String> = mapOf(
        "home" to "the dashboard",
        "calendar" to "events · month",
        "home_assistant" to "tiles · dashboard",
        "hermes" to "chat · voice",
        "immich" to "photos · slideshow",
        "settings" to "appearance · modules",
    )

    fun spec(id: String): ModuleSpec = SPECS.getValue(id)

    /**
     * What the legacy board was showing (the first-load derivation when
     * the board file has no modules section yet): the Calendar tile
     * visible ⇒ the Calendar widget on; some Home Assistant tile
     * visible ⇒ the Home Assistant widget on; the chat tile visible ⇒
     * the Hermes widget on. A fresh board (no legacy views at all) shows
     * the Calendar and Hermes widgets; the Home Assistant widget stays
     * off until tiles are configured, and the Immich widget stays off
     * until the module is configured (no server address, no images to
     * show).
     */
    private fun legacyWidgetOn(legacy: BoardViews?): Map<String, Boolean> {
        val hidden = legacy?.hidden ?: emptyList()
        val tiles = legacy?.haTiles ?: emptyList()
        return mapOf(
            "calendar" to ("calendar" !in hidden),
            "home_assistant" to tiles.any { it.id.isNotEmpty() && it.id !in hidden },
            "hermes" to ("chat" !in hidden),
            // Immich has no legacy view: nothing to derive from.
            "immich" to false,
        )
    }

    /**
     * Repair the board file's modules section into a valid module state
     * (the web's normalizeModulesState):
     *
     * - section absent: the first-load derivation - every module
     *   installed (enabled) and each module's widget following what the
     *   legacy board was showing;
     * - section present: per known module id, enabled (a missing or
     *   non-boolean value repairs to true) and each widget option (a
     *   missing or non-boolean value repairs to the legacy derivation,
     *   so a section written before a widget option existed keeps the
     *   legacy default); unknown module ids are already dropped at the
     *   parse boundary (a freehand-edited section must not crash the
     *   board).
     */
    fun normalizeModulesState(modules: BoardModules?, legacy: BoardViews?): ModulesState {
        val inherited = legacyWidgetOn(legacy)
        val byId = LinkedHashMap<String, ModuleState>()
        for (id in IDS) {
            val spec = SPECS.getValue(id)
            var enabled = true
            var widget = inherited.getValue(id)
            modules?.byId[id]?.let { s ->
                s.enabled?.let { enabled = it }
                s.widgets[spec.widget.key]?.let { widget = it }
            }
            byId[id] = ModuleState(enabled = enabled, widgets = mapOf(spec.widget.key to widget))
        }
        return ModulesState(byId)
    }

    /**
     * The complete modules section a save persists: every installed
     * module, with its enabled flag and its widget options (a module
     * always persists the full key set, so the section is the
     * authoritative state once written).
     */
    fun modulesPayload(state: ModulesState): JSONObject {
        val out = JSONObject()
        for (id in IDS) {
            val s = state.byId.getValue(id)
            val key = SPECS.getValue(id).widget.key
            out.put(
                id,
                JSONObject()
                    .put("enabled", s.enabled)
                    .put("widgets", JSONObject().put(key, s.widgets[key] == true)),
            )
        }
        return out
    }

    /** The modules the menu bar shows, in menu order. */
    fun enabledModules(state: ModulesState): List<ModuleSpec> =
        IDS.filter { state.byId.getValue(it).enabled }.map { SPECS.getValue(it) }

    /** A module's widget is on: the module is installed and the option is enabled. */
    fun widgetOn(state: ModulesState, id: String): Boolean {
        val s = state.byId.getValue(id)
        return s.enabled && s.widgets[SPECS.getValue(id).widget.key] == true
    }

    // --- the Immich module's effective settings (the web's utils.ts) -------

    /** The home-lab Immich server's base URL: the default the module's
     *  settings resolve to when no address is stored (an empty stored
     *  address - or an absent section - uses the home-lab server; an
     *  explicit address always wins). */
    const val DEFAULT_IMMICH_URL = "http://10.10.20.210:2283"

    /** A complete (repaired) Immich settings: every field present and
     *  valid (what [effectiveImmichSettings] returns; what the
     *  slideshow runs under). */
    data class EffectiveImmichSettings(
        val url: String,
        val source: String,
        val albumId: String,
        /** The media source the slideshow serves (the effective setting -
         *  the default is transcoded). */
        val mediaSource: String,
        val intervalSeconds: Int,
        val shuffle: Boolean,
        /** The source's videos ride the deck (the effective setting - the
         *  default is on). */
        val videos: Boolean,
    )

    /**
     * The effective Immich module settings: the stored board.immich with
     * the documented defaults filled in (an absent or partial section,
     * or an empty address, resolves to the home-lab default address;
     * the source defaults to all photos and videos, the media source to
     * the server's pre-generated versions (transcoded), eight seconds,
     * shuffle on, and the videos mix on; an album source without its id
     * repairs to all photos and videos).
     */
    fun effectiveImmichSettings(board: Board): EffectiveImmichSettings {
        val s = board.immich
        val interval =
            if (s?.intervalSeconds?.let { it in 2..600 } == true) s.intervalSeconds else 8
        val url = s?.url?.trim().orEmpty().ifEmpty { DEFAULT_IMMICH_URL }
        val albumId = s?.albumId?.trim().orEmpty()
        val album = s?.source == "album" && albumId.isNotEmpty()
        return EffectiveImmichSettings(
            url = url,
            source = if (album) "album" else "all",
            albumId = if (album) albumId else "",
            // The media source defaults to the server's pre-generated
            // versions (transcoded): a stored "original" is a deliberate
            // pick, and an absent or unknown value repairs to the
            // default.
            mediaSource = if (s?.mediaSource == "original") "original" else "transcoded",
            intervalSeconds = interval,
            shuffle = s?.shuffle != false,
            videos = s?.videos != false,
        )
    }

    /**
     * The slideshow deck's order: as served (the server's most-recent
     * order) or shuffled (a Fisher–Yates pass with the provided rng, so
     * tests are deterministic). Returns a new list; the input is not
     * mutated.
     */
    fun <T> slideshowOrder(slides: List<T>, shuffle: Boolean, rng: () -> Double = { Random.nextDouble() }): List<T> {
        val deck = slides.toMutableList()
        if (!shuffle) return deck
        // Fisher–Yates down from the end (an IntRange.reversed() is a
        // progression, not a list, so the loop is written out).
        for (i in (deck.size - 2) downTo 0) {
            val j = Math.floor(rng() * (i + 1)).toInt()
            val tmp = deck[i]
            deck[i] = deck[j]
            deck[j] = tmp
        }
        return deck
    }
}
