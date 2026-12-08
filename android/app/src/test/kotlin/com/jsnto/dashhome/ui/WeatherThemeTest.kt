package com.jsnto.dashhome.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.jsnto.dashhome.api.Board
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.GoogleStatus
import com.jsnto.dashhome.api.Integrations
import com.jsnto.dashhome.api.WeatherLocation
import com.jsnto.dashhome.api.WeatherReport
import android.provider.Settings
import java.util.concurrent.TimeUnit
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

/**
 * The dynamic weather theme's effect layer (the app's WeatherOverlay,
 * mirroring the web's WeatherOverlay.tsx + weatherEffect): the weather
 * condition maps to the effect (snowing -> snow on the UI, raining ->
 * rain; everything else - and every degraded state - leaves the
 * selected static theme standing, unobscured), the overlay renders
 * only when there is an effect (full-screen and non-interactive, so it
 * never shifts or covers content), and the settings' state note tells
 * the graceful-degradation story in plain words (never an error
 * surface).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class WeatherEffectTest {

    @Test
    fun theConditionMapsToTheEffect() {
        assertEquals("snow", weatherEffect("snow"))
        assertEquals("rain", weatherEffect("rain"))
        assertEquals(null, weatherEffect("clear"))
        assertEquals(null, weatherEffect("partly"))
        assertEquals(null, weatherEffect("cloudy"))
        assertEquals(null, weatherEffect("fog"))
        assertEquals(null, weatherEffect("unknown"))
        assertEquals(null, weatherEffect(null))
    }

    @Test
    fun theStateNoteCoversEveryAnswerStateWithoutAnErrorSurface() {
        assertEquals(
            "Snow or rain outside shows on the board, checked every 30 minutes.",
            weatherNote(null),
        )
        assertEquals(
            "No board location set — the weather effect is off until the latitude and longitude are saved.",
            weatherNote(WeatherReport(status = "no_location", condition = "unknown")),
        )
        assertEquals(
            "Weather is unavailable right now — the selected theme stands.",
            weatherNote(WeatherReport(status = "unavailable", condition = "unknown")),
        )
        assertEquals(
            "Snowing outside — snow is falling on the board.",
            weatherNote(WeatherReport(status = "ok", condition = "snow")),
        )
        assertEquals(
            "Raining outside — rain is falling on the board.",
            weatherNote(WeatherReport(status = "ok", condition = "rain")),
        )
        assertEquals(
            "No weather effect right now — the selected theme stands.",
            weatherNote(WeatherReport(status = "ok", condition = "clear")),
        )
        // A degraded stale answer (source down, the last honest state is
        // flagged) still tells the graceful-degradation story: the
        // selected theme stands.
        assertEquals(
            "Weather is unavailable right now — the selected theme stands.",
            weatherNote(WeatherReport(status = "unavailable", condition = "unknown", stale = true)),
        )
    }

    @Test
    fun theReducedMotionStaticFrameScattersParticlesAcrossTheViewport() {
        // The reduced-motion guardrail: the static frame (t = 0) renders
        // the particles scattered across the viewport, not all of them
        // above it, and no depth band shares a synchronized y.
        val h = 800f
        for (effect in listOf("snow", "rain")) {
            val count = if (effect == "snow") SNOW_PARTICLES else RAIN_PARTICLES
            val ys = (0 until count).map { effectParticleY(effect, it, 0.0, h) }
            // At t = 0 the particles reach the lower half of the viewport
            // (a phase-less fall sat every particle above it), and at
            // least one stands inside the viewport.
            assertTrue(ys.max() > h / 2, "$effect: the static frame is empty at t = 0")
            assertTrue(
                ys.any { it in 0.0..h.toDouble() },
                "$effect: no particle in the viewport at t = 0",
            )
            // Every particle stays bounded by the screen (the fall wraps
            // by the viewport height plus the particle's margin).
            for (y in ys) {
                assertTrue(y > -100.0 && y < h.toDouble() + 100.0, "$effect: unbounded particle y $y")
            }
            // Same-depth particles (one fall speed) no longer share a y.
            val mod = if (effect == "snow") 3 else 2
            val band0 = (0 until count).filter { it % mod == 0 }.map { effectParticleY(effect, it, 1000.0, h) }
            assertEquals(band0.size, band0.toSet().size, "$effect: depth band 0 is synchronized")
        }
    }
}

/**
 * The effect overlay's composition: no effect renders no layer (the
 * selected static theme stands, unobscured); snow / rain render their
 * bounded layer (one Canvas - the particles are drawn primitives from
 * a fixed count, no per-particle views). Robolectric's unset
 * `anim_duration_scale` reads 0, so [reducedMotion] is true and the
 * layer renders its static frame - the reduced-motion path the board
 * must honor (no frame loop, deterministic).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class WeatherOverlayTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    @Before
    fun setUp() {
        // Reduce motion (the accessibility setting, the web's
        // prefers-reduced-motion): the effect renders a static frame
        // instead of animating - deterministic under Robolectric.
        Settings.Global.putInt(
            org.robolectric.RuntimeEnvironment.getApplication().contentResolver,
            Settings.Global.ANIMATOR_DURATION_SCALE,
            0,
        )
        // The overlay animates via a continuous frame loop. Under the
        // test clock the main clock is frozen (autoAdvance = false):
        // frames pump only when this test advances them, so Compose
        // still reaches idle (no AppNotIdleException) and the animation
        // stays deterministic.
        composeRule.mainClock.autoAdvance = false
    }

    /** True when no node carries [tag] (fetch throws on zero matches). */
    private fun absent(tag: String): Boolean =
        try {
            composeRule.onNodeWithTag(tag).fetchSemanticsNode()
            false
        } catch (e: AssertionError) {
            true
        }

    @Test
    fun noEffectRendersNoLayer() {
        composeRule.setContent { WeatherEffectOverlay(effect = null) }
        composeRule.waitForIdle()
        assertTrue(absent("weatherOverlay-snow"))
        assertTrue(absent("weatherOverlay-rain"))
    }

    @Test
    fun snowRendersTheSnowLayer() {
        composeRule.setContent { WeatherEffectOverlay(effect = "snow") }
        composeRule.mainClock.advanceTimeBy(1_000)
        composeRule.onNodeWithTag("weatherOverlay-snow").assertExists()
    }

    @Test
    fun rainRendersTheRainLayer() {
        composeRule.setContent { WeatherEffectOverlay(effect = "rain") }
        composeRule.mainClock.advanceTimeBy(1_000)
        composeRule.onNodeWithTag("weatherOverlay-rain").assertExists()
    }
}

/**
 * The Appearance section's weather block (the board's location, the
 * dynamic weather theme's settings entry): a valid latitude / longitude
 * saves through PUT /api/config/weather (the answer's board is adopted
 * and the weather answer refreshed - the effect can come up
 * immediately), an out-of-range coordinate is rejected client-side (no
 * network call), a backend error surfaces as the error note (no crash,
 * no thrown state), and the saved location seeds the form; a saved
 * location clears back to the environment fallback (the same route,
 * both coordinates null).
 */
@RunWith(RobolectricTestRunner::class)
class WeatherSectionSaveTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: FakeDashServer

    @Before
    fun setUp() {
        server = FakeDashServer()
        DashApi.baseUrl = server.baseUrl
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

    private fun setField(tag: String, text: String) {
        composeRule.onNodeWithTag(tag).performTextInput(text)
    }

    @Config(sdk = [35])
    @Test
    fun aValidLocationSavesThroughTheBoardRouteAndAdoptsTheAnswer() {
        var adopted: Board? = null
        var refreshed = false
        composeRule.setContent {
            AppearanceSection(
                theme = "dark",
                onThemePick = {},
                themeSetId = "default",
                onThemeSetPick = {},
                board = Board(),
                weather = null,
                integrations = Integrations(homeAssistant = false, google = GoogleStatus(configured = false), hermesChat = false, hermesPush = false, immich = false),
                onSaved = { board, _ -> adopted = board },
                onWeatherRefresh = { refreshed = true },
                scope = rememberCoroutineScope(),
            )
        }
        composeRule.waitForIdle()

        // No saved location (the board carries none here): the clear
        // affordance is absent.
        composeRule.onAllNodesWithTag("weatherClear").assertDoesNotExist()

        setField("weatherLat", "47.4")
        setField("weatherLon", "8.5")
        composeRule.onNodeWithTag("weatherSave").performClick()
        // (assertExists throws AssertionError - an Error, not an
        // Exception - so the predicate catches Throwable: the node is
        // absent until the save coroutine completes.)
        waitFor({
            try {
                composeRule.onNodeWithTag("weatherMsg").assertExists()
                true
            } catch (e: Throwable) {
                false
            }
        })
        // The board's weather location persisted server-side and the
        // answer's board was adopted (the weather answer refreshed, so
        // the effect can come up immediately).
        val put = server.requestsTo("/api/config/weather").last()
        assertEquals("PUT", put.method)
        assertTrue(put.body.contains("\"lat\":47.4"))
        assertTrue(put.body.contains("\"lon\":8.5"))
        assertEquals(47.4, adopted!!.weather!!.lat, 0.001)
        assertTrue(refreshed)
    }

    @Config(sdk = [35])
    @Test
    fun anOutOfRangeCoordinateIsRejectedClientSideWithNoNetworkCall() {
        composeRule.setContent {
            AppearanceSection(
                theme = "dark",
                onThemePick = {},
                themeSetId = "default",
                onThemeSetPick = {},
                board = Board(),
                weather = null,
                integrations = Integrations(homeAssistant = false, google = GoogleStatus(configured = false), hermesChat = false, hermesPush = false, immich = false),
                onSaved = { _, _ -> },
                onWeatherRefresh = {},
                scope = rememberCoroutineScope(),
            )
        }
        composeRule.waitForIdle()

        setField("weatherLat", "95")
        setField("weatherLon", "1")
        composeRule.onNodeWithTag("weatherSave").performClick()
        composeRule.waitForIdle()
        waitFor({
            try {
                composeRule.onNodeWithTag("weatherMsg").assertExists()
                true
            } catch (e: AssertionError) {
                false
            }
        })
        assertEquals(0, server.requestsTo("/api/config/weather").size)
    }

    @Config(sdk = [35])
    @Test
    fun aNonFiniteCoordinateIsRejectedClientSideWithNoNetworkCall() {
        var adopted: Board? = null
        composeRule.setContent {
            AppearanceSection(
                theme = "dark",
                onThemePick = {},
                themeSetId = "default",
                onThemeSetPick = {},
                board = Board(),
                weather = null,
                integrations = Integrations(homeAssistant = false, google = GoogleStatus(configured = false), hermesChat = false, hermesPush = false, immich = false),
                onSaved = { board, _ -> adopted = board },
                onWeatherRefresh = {},
                scope = rememberCoroutineScope(),
            )
        }
        composeRule.waitForIdle()

        // "NaN" parses to a non-finite Double (a bare NaN token is not
        // JSON): the client must reject it like out-of-range input - the
        // friendly range note, no network call, no adopted answer.
        setField("weatherLat", "NaN")
        setField("weatherLon", "1")
        composeRule.onNodeWithTag("weatherSave").performClick()
        composeRule.waitForIdle()
        waitFor({
            try {
                composeRule.onNodeWithTag("weatherMsg").assertExists()
                true
            } catch (e: AssertionError) {
                false
            }
        })
        composeRule
            .onNodeWithText("Enter the board’s latitude (−90 to 90) and longitude (−180 to 180).")
            .assertExists()
        assertEquals(0, server.requestsTo("/api/config/weather").size)
        assertNull(adopted)

        // "Infinity" is rejected the same way (fresh fields).
        composeRule.setContent {
            AppearanceSection(
                theme = "dark",
                onThemePick = {},
                themeSetId = "default",
                onThemeSetPick = {},
                board = Board(),
                weather = null,
                integrations = Integrations(homeAssistant = false, google = GoogleStatus(configured = false), hermesChat = false, hermesPush = false, immich = false),
                onSaved = { board, _ -> adopted = board },
                onWeatherRefresh = {},
                scope = rememberCoroutineScope(),
            )
        }
        composeRule.waitForIdle()
        setField("weatherLat", "Infinity")
        setField("weatherLon", "1")
        composeRule.onNodeWithTag("weatherSave").performClick()
        composeRule.waitForIdle()
        waitFor({
            try {
                composeRule.onNodeWithTag("weatherMsg").assertExists()
                true
            } catch (e: AssertionError) {
                false
            }
        })
        assertEquals(0, server.requestsTo("/api/config/weather").size)
        assertNull(adopted)
    }

    @Config(sdk = [35])
    @Test
    fun aBackendErrorSurfacesAsTheErrorNote() {
        // Force the save to fail (the server closed the config route):
        // point the client at a dead port after the section rendered.
        val context = composeRule.activity
        var adopted: Board? = null
        composeRule.setContent {
            AppearanceSection(
                theme = "dark",
                onThemePick = {},
                themeSetId = "default",
                onThemeSetPick = {},
                board = Board(),
                weather = null,
                integrations = Integrations(homeAssistant = false, google = GoogleStatus(configured = false), hermesChat = false, hermesPush = false, immich = false),
                onSaved = { board, _ -> adopted = board },
                onWeatherRefresh = {},
                scope = rememberCoroutineScope(),
            )
        }
        composeRule.waitForIdle()

        setField("weatherLat", "1")
        setField("weatherLon", "2")
        DashApi.baseUrl = "http://127.0.0.1:1" // nothing listens here
        composeRule.onNodeWithTag("weatherSave").performClick()
        waitFor({
            try {
                composeRule.onNodeWithTag("weatherMsg").assertExists()
                true
            } catch (e: AssertionError) {
                false
            }
        })
        assertNull(adopted)
    }

    @Config(sdk = [35])
    @Test
    fun aSavedLocationClearsBackToTheEnvironmentFallback() {
        var adopted: Board? = null
        var refreshed = false
        composeRule.setContent {
            AppearanceSection(
                theme = "dark",
                onThemePick = {},
                themeSetId = "default",
                onThemeSetPick = {},
                board = Board(weather = WeatherLocation(47.1, 8.4)),
                weather = null,
                integrations = Integrations(homeAssistant = false, google = GoogleStatus(configured = false), hermesChat = false, hermesPush = false, immich = false),
                onSaved = { board, _ -> adopted = board },
                onWeatherRefresh = { refreshed = true },
                scope = rememberCoroutineScope(),
            )
        }
        composeRule.waitForIdle()

        // The saved location seeds the form and the clear affordance
        // stands.
        composeRule.onNodeWithTag("weatherClear").assertExists()
        composeRule.onNodeWithTag("weatherClear").performClick()
        waitFor({
            try {
                composeRule.onNodeWithTag("weatherMsg").assertExists()
                true
            } catch (e: Throwable) {
                false
            }
        })
        // The clear rides the save's route with both coordinates null
        // (back to the environment fallback), and the answer's board -
        // with no weather section - is adopted.
        val put = server.requestsTo("/api/config/weather").last()
        assertEquals("PUT", put.method)
        assertTrue(put.body.contains("\"lat\":null"))
        assertTrue(put.body.contains("\"lon\":null"))
        assertNull(adopted!!.weather)
        assertTrue(refreshed)
        // The form reflects the cleared answer (no saved location).
        composeRule.onNodeWithTag("weatherLat").assert(
            androidx.compose.ui.test.SemanticsMatcher.expectValue(
                androidx.compose.ui.semantics.SemanticsProperties.EditableText,
                androidx.compose.ui.text.AnnotatedString(""),
            ),
        )
    }
}

/**
 * The API client's weather calls (the dynamic weather theme's signal):
 * GET /api/weather parses the answer (a degraded source is a 200 with
 * condition "unknown" - the route never errors), and
 * PUT /api/config/weather persists the location as the pair
 * (or both-null to clear).
 */
@RunWith(RobolectricTestRunner::class)
class DashApiWeatherTest {

    @Before
    fun setUp() {
        server = FakeDashServer()
        DashApi.baseUrl = server.baseUrl
    }

    private lateinit var server: FakeDashServer

    @After
    fun tearDown() {
        server.stop()
    }

    @Test
    fun getWeatherParsesTheAnswer() = kotlinx.coroutines.runBlocking {
        // The default (degraded) answer: no location set.
        val degraded = DashApi.getWeather()
        assertEquals("unknown", degraded.condition)
        assertEquals("no_location", degraded.status)

        // A configured source: the condition drives the effect.
        server.weatherJson =
            """{"source":"open-meteo","lat":47.1,"lon":8.4,"condition":"snow","temp_c":1.5,"fetched_at":"2026-01-05T06:00:00Z","status":"ok"}"""
        val snow = DashApi.getWeather()
        assertEquals("snow", snow.condition)
        assertEquals("ok", snow.status)
        assertEquals(1.5, snow.tempC!!, 0.001)
        // Two GETs: the degraded default, then the configured source.
        assertEquals(2, server.requestsTo("/api/weather").size)
    }

    @Test
    fun setWeatherLocationPersistsThePair() = kotlinx.coroutines.runBlocking {
        val board = DashApi.setWeatherLocation(47.4, 8.5)
        assertEquals(47.4, board.weather!!.lat, 0.001)
        val put = server.requestsTo("/api/config/weather").last()
        assertEquals("PUT", put.method)
        assertTrue(put.body.contains("\"lat\":47.4"))
        assertTrue(put.body.contains("\"lon\":8.5"))
    }

    @Test
    fun setWeatherLocationClearsTheLocation() = kotlinx.coroutines.runBlocking {
        DashApi.setWeatherLocation(1.0, 2.0)
        val cleared = DashApi.setWeatherLocation(null, null)
        assertEquals(null, cleared.weather)
        val put = server.requestsTo("/api/config/weather").last()
        assertTrue(put.body.contains("null"))
    }
}
