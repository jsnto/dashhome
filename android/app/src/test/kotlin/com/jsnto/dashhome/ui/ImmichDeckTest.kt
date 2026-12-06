package com.jsnto.dashhome.ui

import android.graphics.Bitmap
import android.graphics.Color
import android.widget.VideoView
import androidx.activity.ComponentActivity
import androidx.compose.ui.Modifier
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.ui.state.DeckMediaEvent
import com.jsnto.dashhome.ui.state.DeckVideo
import com.jsnto.dashhome.ui.state.SlideshowBounds
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.concurrent.thread

/**
 * The Immich module's deck (the web's ImmichPage/ImmichWidget): the
 * served slides in the configured order (shuffled when configured),
 * photos cycled at the configured interval (held until the media
 * decodes), videos riding their natural end (a video shorter than the
 * interval advances at its end; the interval never advances a video),
 * the bounded safety net (a video whose media never becomes ready is
 * skipped at the ready grace), the progress bar's mirror of each
 * slide's real on-screen duration, manual navigation winning, and the
 * forward preload (the upcoming window fetches while the current slide
 * shows). The safety net's bounds are shortened for the test; the video
 * slides' elements are scripted (a real VideoView cannot play under
 * Robolectric).
 */
@RunWith(RobolectricTestRunner::class)
class ImmichDeckTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: FakeDashServer

    /** The safety net's bounds, shortened for the test (the production
     *  defaults - 60 s grace, 10 s margin, 30 s stall - are too slow to
     *  exercise here). */
    private val bounds = SlideshowBounds(
        readyGraceMs = 3_000L,
        endMarginMs = 1_000L,
        stallMs = 5_000L,
        tickMs = 100L,
    )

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
        server.media = mapOf(
            "img-1" to tinyJpeg(),
            "img-2" to tinyJpeg(),
            "img-3" to tinyJpeg(),
        )
    }

    @After
    fun tearDown() {
        server.stop()
    }

    /** A scripted video element: reports READY [readyAfterMs] after the
     *  attach (null = never ready) and ENDED [endedAfterMs] after the
     *  attach (null = never ends). */
    private class ScriptedVideo(
        val readyAfterMs: Long?,
        val endedAfterMs: Long?,
        override val durationSeconds: Double = 2.0,
    ) : DeckVideo {
        @Volatile
        private var onEvent: ((DeckMediaEvent) -> Unit)? = null
        private val started = AtomicBoolean(false)
        override val positionSeconds: Double get() = 0.0
        @Volatile
        override var ended = false
            private set

        override fun attach(onEvent: (DeckMediaEvent) -> Unit) {
            this.onEvent = onEvent
            if (!started.compareAndSet(false, true)) return
            readyAfterMs?.let { after ->
                thread(isDaemon = true) {
                    Thread.sleep(after)
                    this.onEvent?.invoke(DeckMediaEvent.READY)
                }
            }
            endedAfterMs?.let { after ->
                thread(isDaemon = true) {
                    Thread.sleep(after)
                    ended = true
                    this.onEvent?.invoke(DeckMediaEvent.ENDED)
                }
            }
        }

        override fun detach() {
            onEvent = null
        }
    }

    private fun settings(
        intervalSeconds: Int = 1,
        videos: Boolean = true,
        shuffle: Boolean = false,
    ) = Modules.EffectiveImmichSettings(
        url = Modules.DEFAULT_IMMICH_URL,
        source = "all",
        albumId = "",
        mediaSource = "transcoded",
        intervalSeconds = intervalSeconds,
        shuffle = shuffle,
        videos = videos,
    )

    private fun slides(vararg s: Pair<String, String>) {
        server.immichSlidesJson =
            if (s.isEmpty()) {
                "[]"
            } else {
                s.joinToString(",", "[", "]") {
                    """{"id": "${it.first}", "kind": "${it.second}", "url": "/api/immich/${if (it.second == "video") "video" else "image"}/${it.first}"}"""
                }
            }
    }

    private fun deck(
        configured: Boolean = true,
        intervalSeconds: Int = 1,
        videos: Boolean = true,
        videoFactory: (String) -> DeckVideo = { ScriptedVideo(readyAfterMs = 100, endedAfterMs = 400) },
    ) {
        composeRule.setContent {
            ImmichDeck(
                configured = configured,
                settings = settings(intervalSeconds = intervalSeconds, videos = videos),
                videoFactory = videoFactory,
                bounds = bounds,
                modifier = Modifier,
            )
        }
    }

    /** Waits for [predicate] while advancing Robolectric's paused main
     *  looper (the deck's tick loop, the progress bar's sweep) and real
     *  time (the media fetches, the scripted video's events). */
    private fun waitFor(predicate: () -> Boolean, timeoutMs: Long = 12_000) {
        val deadline = System.nanoTime() + timeoutMs * 1_000_000L
        while (!predicate()) {
            val now = System.nanoTime()
            if (now > deadline) throw AssertionError("timed out waiting")
            // The compose test environment runs the composition's
            // coroutines (the deck's tick loop, the bar's sweep) on a
            // virtual frame clock: advance it (and the test's virtual
            // time) rather than the Robolectric looper.
            composeRule.mainClock.advanceTimeBy(100)
            composeRule.waitForIdle()
            Thread.sleep(10)
        }
    }

    private fun nodeWithText(text: String): Boolean =
        try {
            composeRule.onNodeWithText(text).assertExists()
            true
        } catch (e: AssertionError) {
            false
        }

    /** The bar's progress description (the semantics merge policy
     *  stringifies a description list, so unwrap the [ ... ] form). */
    private fun progressText(): String? =
        composeRule
            .onAllNodesWithTag("slideshowProgress")
            .fetchSemanticsNodes()
            .firstOrNull()
            ?.config
            ?.get(SemanticsProperties.ContentDescription)
            ?.toString()
            ?.let {
                if (it.startsWith("[") && it.endsWith("]")) it.drop(1).dropLast(1) else it
            }

    /** The deck's position caption ("n / m"). */
    private fun positionText(): String =
        composeRule
            .onNodeWithTag("deckCount")
            .fetchSemanticsNode()
            .config
            .get(SemanticsProperties.Text)!!
            .toString()

    /** Pump the virtual frame clock and real time for ~[ms] ms. */
    private fun settle(ms: Long) {
        val deadline = System.nanoTime() + ms * 1_000_000L
        while (System.nanoTime() < deadline) {
            composeRule.mainClock.advanceTimeBy(100)
            composeRule.waitForIdle()
            Thread.sleep(50)
        }
    }

    @Test
    fun `the deck shows the served slides and fetches the current one on demand`() {
        slides("img-1" to "photo", "img-2" to "photo", "img-3" to "photo")
        deck()
        // The current slide's media fetches on demand through the
        // dashboard's route; the caption shows the position.
        waitFor({  server.mediaRequests.contains("img-1")  })
        composeRule.waitForIdle()
        composeRule.onNodeWithText("1 / 3").assertExists()
    }

    @Test
    fun `the upcoming window preloads while the current slide shows`() {
        slides("img-1" to "photo", "img-2" to "photo", "img-3" to "photo")
        deck()
        // The window (the next two slides - the deck has three) fetches
        // in the background while img-1 shows.
        waitFor({  server.mediaRequests.contains("img-2") && server.mediaRequests.contains("img-3")  })
        // The current slide is still the first (the preload never
        // advances the deck).
        composeRule.onNodeWithText("1 / 3").assertExists()
    }

    @Test
    fun `photos advance at the configured interval`() {
        slides("img-1" to "photo", "img-2" to "photo", "img-3" to "photo")
        deck(intervalSeconds = 1)
        waitFor({  nodeWithText("2 / 3")  })
        composeRule.onNodeWithText("2 / 3").assertExists()
    }

    @Test
    fun `a video shorter than the interval advances at its end, not the interval`() {
        // The video is the first slide: it ends 500 ms after the attach
        // - far inside the 3-second interval. If the interval (rather
        // than the natural end) advanced it, the next slide could not
        // be on screen before ~3 s.
        slides("vid-1" to "video", "img-2" to "photo", "img-3" to "photo")
        deck(
            intervalSeconds = 3,
            videoFactory = { ScriptedVideo(readyAfterMs = 100, endedAfterMs = 500) },
        )
        waitFor({  nodeWithText("2 / 3")  }, timeoutMs = 2_000)
        composeRule.onNodeWithText("2 / 3").assertExists()
    }

    @Test
    fun `a video whose media never becomes ready is skipped at the ready grace`() {
        slides("vid-1" to "video", "img-2" to "photo")
        // The video never becomes ready: the interval never advances a
        // video, so only the grace net (3 s, the shortened bounds)
        // skips it.
        deck(
            intervalSeconds = 1,
            videoFactory = { ScriptedVideo(readyAfterMs = null, endedAfterMs = null) },
        )
        waitFor({  nodeWithText("2 / 2")  }, timeoutMs = 8_000)
        composeRule.onNodeWithText("2 / 2").assertExists()
    }

    @Test
    fun `the progress bar is indeterminate while the media decodes, then fills across the interval`() {
        slides("img-1" to "photo", "img-2" to "photo")
        deck(intervalSeconds = 1)
        // The bar comes up (on screen) while the media's on-demand
        // fetch is in flight.
        waitFor({  progressText() != null  }, timeoutMs = 4_000)
        // Once the media is ready the bar fills across the configured
        // interval (a determinate percentage).
        waitFor({ 
            val p = progressText()
            p != null && p != "progress indeterminate"
         })
        val pct = progressText()!!
        assertTrue("bar text was: $pct", pct.startsWith("progress "))
        val value = pct.removePrefix("progress ").removeSuffix("%").toInt()
        // 0% is the first sample right after the media became ready; the
        // fill only grows from there (the slide advances at 100%).
        assertTrue("the fill is between 0 and 100: $pct", value in 0..100)
    }

    @Test
    fun `manual navigation wins over the interval`() {
        slides("img-1" to "photo", "img-2" to "photo", "img-3" to "photo")
        deck(intervalSeconds = 30) // a long interval: the deck would not advance on its own
        waitFor({  nodeWithText("1 / 3")  })
        composeRule.onNodeWithTag("deckPhoto").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("2 / 3").assertExists()
    }

    @Test
    fun `saving a new interval re-binds the showing photo's clock`() {
        slides("img-1" to "photo", "img-2" to "photo", "img-3" to "photo")
        var intervalSeconds by mutableStateOf(1)
        composeRule.setContent {
            ImmichDeck(
                configured = true,
                settings = settings(intervalSeconds = intervalSeconds),
                videoFactory = { ScriptedVideo(readyAfterMs = 100, endedAfterMs = 400) },
                bounds = bounds,
                modifier = Modifier,
            )
        }
        waitFor({  nodeWithText("1 / 3")  })
        // Save a longer interval while the slide is showing (the module
        // settings' adopt: a new settings object recomposes the deck).
        intervalSeconds = 30
        composeRule.waitForIdle()
        val before = positionText()
        // The showing photo must not advance on the old interval's
        // remainder: it holds for the new 30 s interval (2.5 s later the
        // deck is still on the same slide; the old 1 s clock would have
        // stepped it by now).
        settle(2_500)
        assertEquals(before, positionText())
    }

    @Test
    fun `the video head fetch runs once per slide across steps`() {
        slides("img-1" to "photo", "img-2" to "photo", "vid-1" to "video")
        deck(intervalSeconds = 30) // the photos do not advance on their own during the test
        // The window (the next slides - img-2 and vid-1) preloads while
        // img-1 shows: the video's head fetch is the first one.
        waitFor({  server.mediaRequests.count { it == "vid-1" } >= 1  })
        // Step to the next photo: the preload effect restarts for the
        // new window (vid-1 is still in it). The head fetch must not
        // re-run - it runs once per slide.
        composeRule.onNodeWithTag("deckPhoto").performClick()
        composeRule.waitForIdle()
        // Settle (any in-flight fetches land), then count: exactly once.
        settle(1_500)
        assertEquals(1, server.mediaRequests.count { it == "vid-1" })
    }

    @Test
    fun `a video prepared before the progression attach still reports ready`() {
        // The element's metadata load is the hold's release: the
        // prepared event posts to the main looper and can be processed
        // before the deck's attach effect wires the callback - the READY
        // is buffered and delivered at the attach (a video longer than
        // the ready grace must not lose its release and be cut off).
        val adapter = VideoViewAdapter("/api/immich/video/late")
        adapter.onVideoPrepared(120_000)
        val events = mutableListOf<DeckMediaEvent>()
        adapter.attach { events.add(it) }
        assertEquals(listOf(DeckMediaEvent.READY), events)
        // The loaded duration is recorded (the video's natural end is
        // measured from it: the interval is never armed for a video).
        assertEquals(120.0, adapter.durationSeconds, 0.001)
    }

    @Test
    fun `a video prepared after the progression attach reports ready through the callback`() {
        val adapter = VideoViewAdapter("/api/immich/video/early")
        val events = mutableListOf<DeckMediaEvent>()
        adapter.attach { events.add(it) }
        adapter.onVideoPrepared(90_000)
        assertEquals(listOf(DeckMediaEvent.READY), events)
        assertEquals(90.0, adapter.durationSeconds, 0.001)
    }

    @Test
    fun `a video's auto-play starts when its metadata loads, not at the attach`() {
        // The production element's auto-play (the web's autoPlay): the
        // network stream is still loading its metadata while the
        // progression attaches (a network round-trip exceeds the few
        // milliseconds between the view's build and the attach), so
        // the attach does not start the view - the prepared event (the
        // metadata load, the player's only legal start state) does.
        val adapter = VideoViewAdapter("/api/immich/video/vid-1")
        val view = adapter.createView(composeRule.activity) as VideoView
        val events = mutableListOf<DeckMediaEvent>()
        adapter.attach { events.add(it) }
        // The stream is still loading: the view is not started, and
        // the hold stays held (no READY before the metadata).
        assertTrue(!view.isPlaying)
        assertTrue(events.isEmpty())
        // The metadata loads (the prepared event): the view starts,
        // the hold's release is delivered, and the duration is
        // recorded (the progress bar's mirror of the slide's real
        // on-screen duration).
        adapter.onVideoPrepared(90_000)
        assertTrue(view.isPlaying)
        assertEquals(listOf(DeckMediaEvent.READY), events)
        assertEquals(90.0, adapter.durationSeconds, 0.001)
        adapter.releaseView()
    }

    @Test
    fun `an unconfigured module shows the settings note instead of the deck`() {
        deck(configured = false)
        composeRule.waitForIdle()
        composeRule.onNodeWithText(
            "Immich is not configured. Set the Immich server address in Settings → Modules → Immich " +
                "(the slideshow's source, interval, and shuffle are configured there too).",
        ).assertExists()
        composeRule.onNodeWithTag("immichDeck").assertDoesNotExist()
    }

    @Test
    fun `an empty library shows the friendly note`() {
        slides()
        deck()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("No photos or videos in the library yet.").assertExists()
    }
}
