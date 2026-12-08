package com.jsnto.dashhome.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextClearance
import androidx.compose.ui.test.performTextInput
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.ui.UpdateManager
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.json.JSONObject
import java.util.concurrent.TimeUnit

/**
 * The settings page's modules section (the web's SettingsModulesSection):
 * the overview (one row per module with its enable switch - a flip
 * persists through PUT /api/config/modules), the module page (the enable
 * switch, the per-widget toggle, and the module's settings form), and
 * the Immich form's save (the whole section statement, the API key as a
 * set/keep/clear field that an untouched save omits).
 */
@RunWith(RobolectricTestRunner::class)
class ModuleSettingsTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: FakeDashServer

    @Before
    fun setUp() {
        server = FakeDashServer()
        DashApi.baseUrl = server.baseUrl
        server.haEntitiesJson = """[{"entity_id": "light.kitchen", "label": "Kitchen", "friendly": "Light", "state": "on"}]"""
    }

    @After
    fun tearDown() {
        server.stop()
    }

    private fun waitFor(predicate: () -> Boolean, timeoutMs: Long = 8_000) {
        val deadline = System.nanoTime() + timeoutMs * 1_000_000L
        while (!predicate()) {
            val now = System.nanoTime()
            if (now > deadline) throw AssertionError("timed out waiting")
            Shadows.shadowOf(android.os.Looper.getMainLooper()).idleFor(100, TimeUnit.MILLISECONDS)
            composeRule.waitForIdle()
            Thread.sleep(10)
        }
    }

    private fun nodeWithTag(tag: String): Boolean =
        try {
            composeRule.onNodeWithTag(tag).assertExists()
            true
        } catch (e: AssertionError) {
            false
        }

    /** Scroll [tag] into view and click it (the Robolectric viewport is
     *  small: an off-screen node's touch center lands outside the
     *  window, so the click must be preceded by the scroll). */
    private fun clickTag(tag: String) {
        composeRule.onNodeWithTag(tag).performScrollTo()
        composeRule.onNodeWithTag(tag).performClick()
    }

    /** Scroll [tag] into view and type into it. */
    private fun inputTag(tag: String, text: String) {
        composeRule.onNodeWithTag(tag).performScrollTo()
        composeRule.onNodeWithTag(tag).performTextInput(text)
    }



    /** The app's self-update engine, keyless (the tests never install). */
    private val updateManager: UpdateManager by lazy { UpdateManager(composeRule.activity) }

    // The adopted board + integration status (the app's root holds these;
    // the settings page adopts a save's answer, which recomposes it).
    private var board by mutableStateOf<com.jsnto.dashhome.api.Board?>(null)
    private var integrations by mutableStateOf<com.jsnto.dashhome.api.Integrations?>(null)

    private fun settings() {
        val cfg = kotlinx.coroutines.runBlocking { DashApi.getConfig() }
        board = cfg.board
        integrations = cfg.integrations
        composeRule.setContent {
            val b = board
            val i = integrations
            if (b != null && i != null) {
                SettingsScreen(
                    onBack = {},
                    onClearServer = {},
                    theme = "light",
                    onThemePick = {},
                    themeSetId = "default",
                    onThemeSetPick = {},
                    weather = null,
                    onWeatherRefresh = {},
                    updateManager = updateManager,
                    modulesState = Modules.normalizeModulesState(b.modules, b.views),
                    board = b,
                    integrations = i,
                    onSaved = { bb, ii ->
                        board = bb
                        integrations = ii
                    },
                )
            }
        }
    }

    @Test
    fun `the overview lists every module with its enable switch`() {
        settings()
        waitFor({  nodeWithTag("moduleRow-calendar")  })
        composeRule.onNodeWithTag("moduleRow-calendar").assertExists()
        composeRule.onNodeWithTag("moduleRow-home_assistant").assertExists()
        composeRule.onNodeWithTag("moduleRow-hermes").assertExists()
        composeRule.onNodeWithTag("moduleRow-immich").assertExists()
    }

    @Test
    fun `toggling a module's enable persists the modules section`() {
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        clickTag("moduleRow-immich-toggle")
        waitFor({  server.requestsTo("/api/config/modules").isNotEmpty()  })
        val payload = JSONObject(server.lastBodyTo("/api/config/modules"))
        // The complete section: every installed module with its enabled
        // flag and its widget option.
        for (id in Modules.IDS) {
            assertTrue(payload.has(id))
        }
        // Modules default installed (enabled); the toggle turned Immich
        // off.
        assertFalse(payload.getJSONObject("immich").getBoolean("enabled"))
        assertTrue(payload.getJSONObject("calendar").getBoolean("enabled"))
        // The visible calendar view derives the events widget on.
        assertEquals(
            true,
            payload.getJSONObject("calendar").getJSONObject("widgets").getBoolean("events"),
        )
        // The server adopts the section verbatim (opaque).
        assertEquals("false", server.boardJson.getJSONObject("modules").getJSONObject("immich").get("enabled").toString())
    }

    @Test
    fun `the module page carries the enable switch the widget toggle and the form`() {
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        clickTag("moduleRow-immich")
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("modulePage-immich").assertExists()
        composeRule.onNodeWithTag("moduleEnabled-immich").assertExists()
        composeRule.onNodeWithTag("moduleWidget-immich").assertExists()
        // The widget's toggle flips the widget option (persisted).
        clickTag("moduleWidget-immich-toggle")
        waitFor({  server.requestsTo("/api/config/modules").isNotEmpty()  })
        val payload = JSONObject(server.lastBodyTo("/api/config/modules"))
        assertTrue(payload.getJSONObject("immich").getJSONObject("widgets").getBoolean("slideshow"))
        // Back returns to the overview.
        clickTag("moduleBack")
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("moduleRow-immich").assertExists()
    }

    @Test
    fun `the immich form saves the section and an untouched api key is omitted`() {
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        clickTag("moduleRow-immich")
        composeRule.waitForIdle()
        // The form's fields (the masked board section's values: the url
        // blank, the key not set).
        inputTag("immichUrl", "http://10.10.20.210:2283")
        composeRule.waitForIdle()
        clickTag("immichSave")
        waitFor({  server.requestsTo("/api/config/immich").isNotEmpty()  })
        val body = JSONObject(server.lastBodyTo("/api/config/immich"))
        assertEquals("http://10.10.20.210:2283", body.getString("url"))
        // An untouched secret sends no field at all (the server keeps
        // the stored key - the set/keep/clear semantics).
        assertFalse(body.has("api_key"))
        assertEquals("all", body.getString("source"))
        assertEquals("transcoded", body.getString("media_source"))
        assertEquals(8, body.getInt("interval_seconds"))
        assertTrue(body.getBoolean("shuffle"))
        assertTrue(body.getBoolean("videos"))
    }

    @Test
    fun `the immich form's key draft is sent as the api_key set statement`() {
        // The board says a key is stored: the form shows the Set pill
        // and the Clear button. A typed draft is sent as the set
        // statement (it replaces the stored key).
        server.boardJson.getJSONObject("immich").put("api_key_set", true)
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        clickTag("moduleRow-immich")
        composeRule.waitForIdle()
        inputTag("immichApiKey", "x")
        composeRule.waitForIdle()
        clickTag("immichSave")
        waitFor({  server.requestsTo("/api/config/immich").isNotEmpty()  })
        val body = JSONObject(server.lastBodyTo("/api/config/immich"))
        assertEquals("x", body.getString("api_key"))
    }

    @Test
    fun `the immich form's clear button sends the empty key that removes the stored key`() {
        // The board says a key is stored: the form shows the Set pill
        // and the Clear button.
        server.boardJson.getJSONObject("immich").put("api_key_set", true)
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        clickTag("moduleRow-immich")
        composeRule.waitForIdle()
        waitFor({
            try {
                composeRule.onNodeWithText("Set").assertExists()
                true
            } catch (e: AssertionError) {
                false
            }
        })
        composeRule.onNodeWithText("Clear").performScrollTo()
        composeRule.onNodeWithText("Clear").performClick()
        composeRule.waitForIdle()
        clickTag("immichSave")
        waitFor({  server.requestsTo("/api/config/immich").isNotEmpty()  })
        val body = JSONObject(server.lastBodyTo("/api/config/immich"))
        // The clear statement: the empty string removes the stored key.
        assertTrue(body.has("api_key"))
        assertEquals("", body.getString("api_key"))
        // The server drops the key: the answer reports it unset.
        assertEquals(false, server.boardJson.getJSONObject("immich").get("api_key_set"))
    }

    @Test
    fun `the immich save blocks an out-of-range interval with the web's bad_interval error`() {
        // The web's save validation (the parity reference): an interval
        // that is not a whole number in 2..600 is rejected with a visible
        // error and no save issued - the app no longer silently rewrites
        // it to the 8-second default (which left the save button disabled
        // with the typed input dropped and no feedback).
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        clickTag("moduleRow-immich")
        composeRule.waitForIdle()
        inputTag("immichInterval", "999")
        composeRule.waitForIdle()
        // The invalid input is a change to save: the button stays
        // enabled so the error can be surfaced on the attempt.
        composeRule.onNodeWithTag("immichSave").assertIsEnabled()
        clickTag("immichSave")
        composeRule.waitForIdle()
        assertEquals(0, server.requestsTo("/api/config/immich").size)
        composeRule.onNodeWithText("Enter a whole number of seconds between 2 and 600.", substring = true)
            .assertExists()
    }

    @Test
    fun `the immich save blocks an album source with a blank album id`() {
        // The web's bad_album: source=album with no id is rejected with
        // a visible error - the app no longer silently persists
        // source="all" (dropping the user's explicit album pick).
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        clickTag("moduleRow-immich")
        composeRule.waitForIdle()
        clickTag("immichSource-album")
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("immichSave").assertIsEnabled()
        clickTag("immichSave")
        composeRule.waitForIdle()
        assertEquals(0, server.requestsTo("/api/config/immich").size)
        composeRule.onNodeWithText("Pick (or type) an album.", substring = true)
            .assertExists()
    }

    @Test
    fun `the album picker re-loads when the saved address changes and guards an unsaved one`() {
        // The web's picker loads the SAVED server's albums and re-loads
        // on savedUrl change; while a typed address is unsaved the manual
        // refresh is disabled with the save-first note.
        server.integrationsJson =
            """{"homeassistant": false, "google": {"configured": true, "mode": "service_account", "login_required": false, "login_url": ""}, "hermes_chat": true, "hermes_push": true, "immich": true}"""
        server.immichAlbumsJson = """[{"id": "alb-1", "name": "Vacation"}]"""
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        clickTag("moduleRow-immich")
        composeRule.waitForIdle()
        clickTag("immichSource-album")
        composeRule.waitForIdle()
        // The module is configured: the picker loads the saved server's
        // albums on entry.
        waitFor({  server.requestsTo("/api/immich/albums").isNotEmpty()  })
        inputTag("immichAlbum", "alb-1")
        composeRule.waitForIdle()
        // A typed-but-unsaved address: the refresh is disabled and the
        // save-first note is shown (the list still shows the saved
        // server's albums).
        inputTag("immichUrl", "http://immich-b:2283")
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("immichRefreshAlbums").assertIsNotEnabled()
        composeRule.onNodeWithText("Save the address first", substring = true).assertExists()
        // The save persists the address; the adopted board re-keys the
        // picker's load, which re-lists the now-saved server's albums.
        clickTag("immichSave")
        waitFor({  server.requestsTo("/api/immich/albums").size >= 2  })
        val save = JSONObject(server.lastBodyTo("/api/config/immich"))
        assertEquals("http://immich-b:2283", save.getString("url"))
    }

    @Test
    fun `a failed album list load shows the load error, not an empty library`() {
        // The web's picker parity: a failed /api/immich/albums fetch
        // (the 503 the backend answers for an unreachable Immich
        // server) must not read as an empty library - the load error
        // with the server's code is shown instead of "No albums".
        server.integrationsJson =
            """{"homeassistant": false, "google": {"configured": true, "mode": "service_account", "login_required": false, "login_url": ""}, "hermes_chat": true, "hermes_push": true, "immich": true}"""
        // immichAlbumsJson stays null: the fake answers 503 like the
        // backend for an unconfigured/unreachable module.
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        clickTag("moduleRow-immich")
        composeRule.waitForIdle()
        clickTag("immichSource-album")
        composeRule.waitForIdle()
        waitFor({  server.requestsTo("/api/immich/albums").isNotEmpty()  })
        clickTag("immichAlbumPick")
        composeRule.waitForIdle()
        // The load error shows in the picker list (the empty-list row)
        // and in the status note below the refresh button.
        assertEquals(
            2,
            composeRule
                .onAllNodesWithText("The album list could not be loaded (immich_not_configured).")
                .fetchSemanticsNodes()
                .size,
        )
    }

    @Test
    fun `the album options carry the server's asset count`() {
        // The web's option labels: "name (asset_count)" when the
        // server reports a count, and the list's status note below the
        // refresh button.
        server.integrationsJson =
            """{"homeassistant": false, "google": {"configured": true, "mode": "service_account", "login_required": false, "login_url": ""}, "hermes_chat": true, "hermes_push": true, "immich": true}"""
        server.immichAlbumsJson = """[{"id": "alb-1", "name": "Vacation", "asset_count": 12}]"""
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        clickTag("moduleRow-immich")
        composeRule.waitForIdle()
        clickTag("immichSource-album")
        composeRule.waitForIdle()
        waitFor({  server.requestsTo("/api/immich/albums").isNotEmpty()  })
        clickTag("immichAlbumPick")
        composeRule.waitForIdle()
        composeRule.onNodeWithText("Vacation (12)").assertExists()
        composeRule.onNodeWithText("1 album on the server.").assertExists()
    }

    @Test
    fun `the ha form's save connection sends url and the token only when changed`() {
        settings()
        waitFor({  nodeWithTag("moduleRow-home_assistant")  })
        clickTag("moduleRow-home_assistant")
        composeRule.waitForIdle()
        inputTag("haConnUrl", "https://ha.example.com")
        composeRule.waitForIdle()
        clickTag("haSaveConn")
        waitFor({  server.requestsTo("/api/config/home-assistant").isNotEmpty()  })
        val body = JSONObject(server.lastBodyTo("/api/config/home-assistant"))
        assertEquals("https://ha.example.com", body.getString("url"))
        // The token is untouched: the save omits it (the server keeps
        // the stored token).
        assertFalse(body.has("token"))
    }

    @Test
    fun `the updates save adopts the answer board's refresh interval`() {
        // The web's parity: the save's answer board is adopted (the
        // shell's cfg and the calendar widget's poll cadence pick up
        // the new interval in place), not just the local field's text.
        settings()
        waitFor({  nodeWithTag("moduleRow-immich")  })
        composeRule.onNodeWithText("Updates").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("Seconds (5–3600)").performTextClearance()
        composeRule.onNodeWithText("Seconds (5–3600)").performTextInput("5")
        composeRule.waitForIdle()
        composeRule.onNodeWithText("Save").performClick()
        waitFor({  server.requestsTo("/api/config/refresh").isNotEmpty()  })
        // The answer board is adopted: the shell's board holds the new
        // interval (without the adoption it keeps the old 30).
        waitFor({  board?.refreshSeconds == 5  })
        composeRule.onNodeWithText("the calendar widget now refreshes every 5 seconds", substring = true)
            .assertExists()
    }
}
