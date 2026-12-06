package com.jsnto.dashhome.ui

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Color
import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.semantics.SemanticsProperties
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.api.ModuleState
import com.jsnto.dashhome.api.ModulesState
import com.jsnto.dashhome.ui.state.ChatState
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

/**
 * The dashboard home (the web's DashboardHome): the wall header (the
 * brand, the quick-view integration status, the date + clock) over the
 * widget slots - one card per enabled module widget (each card the
 * shortcut to the module's page), the empty note when no widget is on.
 * The calendar widget shows the next events; the HA widget shows the
 * board's tiles with their polled states (the toggle fires the
 * allowlisted service action only); the Hermes widget shows the tail of
 * the shared transcript; the Immich widget runs the compact deck.
 */
@RunWith(RobolectricTestRunner::class)
class DashboardHomeTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: FakeDashServer
    private val chat = ChatState()

    /** A 1x1 red JPEG: the Immich slides' media bytes (the deck's
     *  preloads and on-demand fetches stream it). */
    private fun tinyJpeg(): ByteArray {
        val bmp = Bitmap.createBitmap(1, 1, Bitmap.Config.ARGB_8888)
        bmp.eraseColor(Color.RED)
        val out = java.io.ByteArrayOutputStream()
        bmp.compress(Bitmap.CompressFormat.JPEG, 100, out)
        return out.toByteArray()
    }

    @Before
    fun setUp() {
        server = FakeDashServer()
        DashApi.baseUrl = server.baseUrl
        // The widget's sources: events, the HA entities (so the tiles
        // show states), and the Immich slides (so the compact deck runs).
        server.eventsJson =
            """[{"calendar_id": "a", "calendar_label": "Alpha", "id": "e1", "summary": "Standup",
            "start": "${java.time.Instant.now().plus(java.time.Duration.ofHours(1))}",
            "end": "${java.time.Instant.now().plus(java.time.Duration.ofHours(2))}", "all_day": false}]"""
        server.haEntitiesJson = """[{"entity_id": "light.kitchen", "label": "Kitchen", "friendly": "Light", "state": "on"}]"""
        server.immichAlbumsJson = """[]"""
        server.immichSlidesJson =
            """[{"id": "img-1", "kind": "photo", "url": "/api/immich/image/img-1"},
            {"id": "img-2", "kind": "photo", "url": "/api/immich/image/img-2"},
            {"id": "img-3", "kind": "photo", "url": "/api/immich/image/img-3"}]"""
        server.media = mapOf("img-1" to tinyJpeg(), "img-2" to tinyJpeg(), "img-3" to tinyJpeg())
        // The integrations the header's status dots read (Immich on so
        // the widget's deck runs).
        server.integrationsJson =
            """{"homeassistant": true, "google": {"configured": true, "mode": "service_account", "login_required": false, "login_url": ""}, "hermes_chat": true, "hermes_push": true, "immich": true}"""
    }

    @After
    fun tearDown() {
        server.stop()
    }

    /** The module state with every widget on (the fresh default leaves
     *  the HA widget off - there is no legacy view to derive it from),
     *  minus the widgets named in [offWidgets]. */
    private fun modulesState(vararg offWidgets: String): ModulesState {
        val base = Modules.normalizeModulesState(modules = null, legacy = null)
        val allOn = base.copy(
            byId = base.byId.mapValues { (id, s: ModuleState) ->
                s.copy(widgets = s.widgets + (Modules.SPECS.getValue(id).widget.key to true))
            },
        )
        return allOn.copy(
            byId = allOn.byId.mapValues { (id, s) ->
                if (id in offWidgets) s.copy(widgets = s.widgets + (Modules.SPECS.getValue(id).widget.key to false)) else s
            },
        )
    }

    /** Waits for [predicate] while advancing the compose test
     *  environment's virtual clock (the widget decks' tick loops run on
     *  it) and real time (the IO threads). */
    private fun waitFor(predicate: () -> Boolean, timeoutMs: Long = 8_000) {
        val deadline = System.nanoTime() + timeoutMs * 1_000_000L
        while (!predicate()) {
            val now = System.nanoTime()
            if (now > deadline) throw AssertionError("timed out waiting")
            composeRule.mainClock.advanceTimeBy(100)
            composeRule.waitForIdle()
            Thread.sleep(10)
        }
    }

    /** A soft node-existence check for the wait loops. */
    private fun nodeWithTag(tag: String): Boolean =
        try {
            composeRule.onNodeWithTag(tag).assertExists()
            true
        } catch (e: AssertionError) {
            false
        }

    private fun nodeWithText(text: String): Boolean =
        try {
            composeRule.onNodeWithText(text).assertExists()
            true
        } catch (e: AssertionError) {
            false
        }

    @Test
    fun `the home shows the header and a card per enabled widget`() {
        composeRule.setContent {
            DashboardHome(
                cfg = runBlockingConfig(),
                modules = modulesState(),
                chat = chat,
                wide = false,
                onOpenModule = {},
            )
        }
        waitFor({  server.requestsTo("/api/config").isNotEmpty()  })
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("homeBrand").assertExists()
        composeRule.onNodeWithTag("homeStatus").assertExists()
        composeRule.onNodeWithTag("widgetCalendar").assertExists()
        composeRule.onNodeWithTag("widgetHA").assertExists()
        composeRule.onNodeWithTag("widgetHermes").assertExists()
        // The Immich card is the fourth (and tallest) card: below the
        // fold in the small test viewport, so scroll the lazy grid to
        // it before expecting its node.
        composeRule.onNodeWithTag("homeWidgets").performScrollToIndex(3)
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("widgetImmich").assertExists()
    }

    @Test
    fun `a card opens its module page`() {
        var opened: String? = null
        composeRule.setContent {
            DashboardHome(
                cfg = runBlockingConfig(),
                modules = modulesState(),
                chat = chat,
                wide = false,
                onOpenModule = { opened = it },
            )
        }
        waitFor({  server.requestsTo("/api/config").isNotEmpty()  })
        composeRule.onNodeWithTag("widgetHermes").performClick()
        assertEquals("hermes", opened)
        composeRule.onNodeWithTag("widgetHA").performClick()
        assertEquals("home_assistant", opened)
    }

    @Test
    fun `the calendar widget shows the next events`() {
        composeRule.setContent {
            DashboardHome(
                cfg = runBlockingConfig(),
                modules = modulesState(),
                chat = chat,
                wide = false,
                onOpenModule = {},
            )
        }
        // The event row's tag lives inside the card's merged semantics
        // (the row is not a separate node) - wait for the event's text.
        waitFor({  nodeWithText("Standup")  })
        composeRule.onNodeWithText("Standup").assertExists()
    }

    @Test
    fun `the ha widget shows the tiles and the toggle fires the service action`() {
        // The board's tile (a button tile on light.kitchen).
        server.boardJson.getJSONObject("views").put(
            "ha_tiles",
            org.json.JSONArray().put(
                org.json.JSONObject()
                    .put("id", "ha-1")
                    .put("entity", "light.kitchen")
                    .put("label", "Kitchen")
                    .put("kind", "button"),
            ),
        )
        composeRule.setContent {
            DashboardHome(
                cfg = runBlockingConfig(),
                modules = modulesState(),
                chat = chat,
                wide = false,
                onOpenModule = {},
            )
        }
        // The tile row's tag lives inside the card's merged semantics -
        // wait for the tile's label text instead.
        waitFor({  nodeWithText("Kitchen")  })
        composeRule.onNodeWithText("Kitchen").assertExists()
        composeRule.onNodeWithTag("widgetHaToggle-ha-1").performClick()
        waitFor({  server.requestsTo("/api/ha/service").isNotEmpty()  })
        val body = org.json.JSONObject(server.lastBodyTo("/api/ha/service"))
        assertEquals("light.kitchen", body.getString("entity_id"))
        assertEquals("toggle", body.getString("action"))
    }

    @Test
    fun `the hermes widget shows the transcript tail and the ask button`() {
        chat.addUserMessage("how is it going?")
        chat.addAssistantMessage("all good")
        composeRule.setContent {
            DashboardHome(
                cfg = runBlockingConfig(),
                modules = modulesState(),
                chat = chat,
                wide = false,
                onOpenModule = {},
            )
        }
        waitFor({  nodeWithText("how is it going?")  })
        composeRule.onNodeWithText("how is it going?").assertExists()
        composeRule.onNodeWithText("all good").assertExists()
        composeRule.onNodeWithTag("widgetHermesAsk").assertExists()
    }

    @Test
    fun `the immich widget runs the compact deck`() {
        composeRule.setContent {
            DashboardHome(
                cfg = runBlockingConfig(),
                modules = modulesState(),
                chat = chat,
                wide = false,
                onOpenModule = {},
            )
        }
        // The card is below the fold in the small test viewport:
        // scroll the lazy grid to it so the compact deck composes.
        composeRule.onNodeWithTag("homeWidgets").performScrollToIndex(3)
        composeRule.waitForIdle()
        // The compact deck loads the slides and shows the first one (its
        // media on-demand fetch lands through the dashboard's route).
        waitFor({  server.mediaRequests.contains("img-1")  })
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("widgetImmich").assertExists()
    }

    @Test
    fun `no widgets on shows the empty note`() {
        composeRule.setContent {
            DashboardHome(
                cfg = runBlockingConfig(),
                modules = modulesState("calendar", "home_assistant", "hermes", "immich"),
                chat = chat,
                wide = false,
                onOpenModule = {},
            )
        }
        waitFor({  server.requestsTo("/api/config").isNotEmpty()  })
        composeRule.waitForIdle()
        composeRule.onNodeWithText(
            "No widgets are enabled. Open Settings → Modules to enable one of your modules' widgets on the dashboard home.",
        ).assertExists()
        composeRule.onNodeWithTag("widgetCalendar").assertDoesNotExist()
    }


    /** The current config from the fake server (the app's root fetch). */
    @Test
    fun `the calendar widget re-arms its poll cadence when the adopted board's interval changes`() {
        // The settings save adopts its answer board (the shell's cfg);
        // the widget's poll loop re-keys on the board's interval and
        // polls at the new cadence (the web's refresh bus re-arming the
        // widget in place).
        var cfg by mutableStateOf<com.jsnto.dashhome.api.ApiConfig?>(null)
        composeRule.setContent {
            val c = cfg
            if (c != null) {
                DashboardHome(
                    cfg = c,
                    modules = modulesState("home_assistant", "hermes", "immich"),
                    chat = chat,
                    wide = false,
                    onOpenModule = {},
                )
            }
        }
        cfg = runBlockingConfig()
        composeRule.waitForIdle()
        // The widget's first poll (the board's default 30 s interval).
        waitFor({  server.requestsTo("/api/events").isNotEmpty()  })
        assertEquals(1, server.requestsTo("/api/events").size)
        // Adopt the saved interval (the save's answer board): 5 s.
        cfg = cfg!!.copy(board = cfg!!.board.copy(refreshSeconds = 5))
        composeRule.waitForIdle()
        // 8 s of virtual time: the re-armed loop polls again at once
        // (the re-arm) and once more at its 5 s tick - the old 30 s
        // cadence would leave the poll count at one for 30 s.
        repeat(80) {
            composeRule.mainClock.advanceTimeBy(100)
            composeRule.waitForIdle()
            Thread.sleep(5)
        }
        assertEquals(3, server.requestsTo("/api/events").size)
    }

    private fun runBlockingConfig(): com.jsnto.dashhome.api.ApiConfig {
        var cfg: com.jsnto.dashhome.api.ApiConfig? = null
        kotlinx.coroutines.runBlocking {
            cfg = DashApi.getConfig()
        }
        return cfg!!
    }
}
