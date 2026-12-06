package com.jsnto.dashhome.ui.state

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.abs

/**
 * The slideshow's progression (the web's useSlideshowAdvance hook): the
 * photo's interval (held until the media decodes), the video's natural
 * end (a short video does not wait out the interval, a long one is not
 * cut off at it), the bounded safety net (the ready grace, the error
 * skip, the end-margin deadline, the stall bound), the re-arm (a manual
 * step or a reload restarts the clock), and the progress bar's mirror.
 * The controller's clock is injected ([now]), so the bounds are exercised
 * at test speed.
 */
class SlideshowAdvanceTest {

    /** A fake video element: scripted duration, position, end, and the
     *  event signals the element would report. */
    class FakeVideo(
        var duration: Double = Double.NaN,
        var position: Double = 0.0,
    ) : DeckVideo {
        override var ended = false
        var attached = false
        var detached = false
        var onEvent: ((DeckMediaEvent) -> Unit)? = null

        override val durationSeconds: Double
            get() = duration

        override val positionSeconds: Double
            get() = position

        override fun attach(onEvent: (DeckMediaEvent) -> Unit) {
            this.onEvent = onEvent
            attached = true
        }

        override fun detach() {
            onEvent = null
            detached = true
        }

        fun fire(event: DeckMediaEvent) {
            onEvent?.invoke(event)
        }
    }

    private class Clock {
        var t = 0L
        fun now(): Long = t
        fun advance(ms: Long) {
            t += ms
        }
    }

    private fun fixture(
        bounds: SlideshowBounds = SlideshowBounds(
            readyGraceMs = 60_000L,
            endMarginMs = 10_000L,
            stallMs = 30_000L,
            tickMs = 1_000L,
        ),
    ): Triple<SlideshowAdvance, Clock, MutableList<String>> {
        val clock = Clock()
        val advancer = SlideshowAdvance(bounds = bounds, now = clock::now)
        val advances = mutableListOf<String>()
        advancer.onAdvance = { advances.add("advance at ${clock.t}") }
        return Triple(advancer, clock, advances)
    }

    // --- the photo's interval (held until the media decodes) --------------

    @Test
    fun `photo advances after the interval counts from the media becoming ready`() {
        val (adv, clock, advances) = fixture()
        adv.begin(count = 4, intervalMs = 5_000L, slideId = "a", kind = "photo", rearm = 0)
        // Before the media is ready the clock does not run (the hold).
        clock.advance(4_000)
        adv.tick()
        assertTrue(advances.isEmpty())
        adv.setMediaReady(true)
        clock.advance(4_999)
        adv.tick()
        assertTrue(advances.isEmpty())
        clock.advance(1)
        adv.tick()
        assertEquals(1, advances.size)
    }

    @Test
    fun `the hold keeps a photo from advancing before its media decodes`() {
        val (adv, clock, advances) = fixture()
        adv.begin(count = 4, intervalMs = 1_000L, slideId = "a", kind = "photo", rearm = 0)
        clock.advance(10_000)
        adv.tick()
        assertTrue("the interval clock must wait for the media", advances.isEmpty())
        adv.setMediaReady(true)
        clock.advance(1_000)
        adv.tick()
        assertEquals(1, advances.size)
    }

    // --- the video's natural end -------------------------------------------

    @Test
    fun `a video shorter than the interval advances at its end, not the interval`() {
        // The nets widened so only the element's own end is in play
        // (the test's point: the interval never advances a video - a
        // short video does not wait out the clock, and nothing else
        // fires first).
        val (adv, clock, advances) =
            fixture(SlideshowBounds(readyGraceMs = 60_000L, endMarginMs = 60_000L, stallMs = 600_000L, tickMs = 1_000L))
        val video = FakeVideo(duration = 2.0)
        adv.begin(count = 3, intervalMs = 30_000L, slideId = "v", kind = "video", rearm = 0)
        adv.attachVideo(video)
        assertTrue(video.attached)
        video.fire(DeckMediaEvent.READY)
        // The interval (30 s) has long passed - the video's clock is its
        // own duration; a 2 s video advances when it ends.
        clock.advance(31_000)
        adv.tick()
        assertTrue(advances.isEmpty())
        video.fire(DeckMediaEvent.ENDED)
        assertEquals(1, advances.size)
        assertTrue(video.detached)
    }

    @Test
    fun `a video longer than the interval plays to its end (the interval never cuts it)`() {
        val (adv, clock, advances) = fixture()
        val video = FakeVideo(duration = 60.0)
        adv.begin(count = 3, intervalMs = 5_000L, slideId = "v", kind = "video", rearm = 0)
        adv.attachVideo(video)
        video.fire(DeckMediaEvent.READY)
        // Ten intervals have passed; the video keeps playing.
        clock.advance(50_000)
        video.position = 50.0
        adv.tick()
        assertTrue(advances.isEmpty())
        video.ended = true
        video.fire(DeckMediaEvent.ENDED)
        assertEquals(1, advances.size)
    }

    // --- the bounded safety net ---------------------------------------------

    @Test
    fun `a video whose media never becomes ready is skipped at the ready grace`() {
        val (adv, clock, advances) =
            fixture(SlideshowBounds(readyGraceMs = 5_000L, endMarginMs = 10_000L, stallMs = 30_000L, tickMs = 1_000L))
        val video = FakeVideo()
        adv.begin(count = 3, intervalMs = 8_000L, slideId = "v", kind = "video", rearm = 0)
        adv.attachVideo(video)
        clock.advance(4_999)
        adv.tick()
        assertTrue(advances.isEmpty())
        clock.advance(1)
        adv.tick()
        assertEquals(1, advances.size)
    }

    @Test
    fun `a video whose media errors is skipped at once`() {
        val (adv, clock, advances) = fixture()
        val video = FakeVideo()
        adv.begin(count = 3, intervalMs = 8_000L, slideId = "v", kind = "video", rearm = 0)
        adv.attachVideo(video)
        video.fire(DeckMediaEvent.ERROR)
        assertEquals(1, advances.size)
    }

    @Test
    fun `a ready video that never ends is skipped at its end plus the margin`() {
        // A stall bound far beyond the margin so the duration net fires
        // first (the trickling stream that keeps the stall watch
        // resetting - the duration is what bounds it).
        val (adv, clock, advances) =
            fixture(SlideshowBounds(readyGraceMs = 60_000L, endMarginMs = 1_000L, stallMs = 600_000L, tickMs = 1_000L))
        val video = FakeVideo(duration = 10.0)
        adv.begin(count = 3, intervalMs = 8_000L, slideId = "v", kind = "video", rearm = 0)
        adv.attachVideo(video)
        video.fire(DeckMediaEvent.READY)
        clock.advance(10_000 + 999) // its duration + just short of the margin
        adv.tick()
        assertTrue(advances.isEmpty())
        clock.advance(1) // end + margin passed, the ended event never came
        adv.tick()
        assertEquals(1, advances.size)
    }

    @Test
    fun `a stalled video (unknown duration, position frozen) is skipped at the stall bound`() {
        val (adv, clock, advances) =
            fixture(SlideshowBounds(readyGraceMs = 60_000L, endMarginMs = 10_000L, stallMs = 5_000L, tickMs = 1_000L))
        val video = FakeVideo(duration = Double.NaN) // no metadata: the duration net cannot apply
        adv.begin(count = 3, intervalMs = 8_000L, slideId = "v", kind = "video", rearm = 0)
        adv.attachVideo(video)
        video.fire(DeckMediaEvent.READY)
        clock.advance(4_999)
        adv.tick() // the first still tick: the stall window starts here
        assertTrue(advances.isEmpty())
        // Not at the media-ready instant (the window is the stillness
        // bound, not the time since ready): a stream that stalls 5 s
        // into a long video still gets the full bound to recover.
        clock.advance(1)
        adv.tick()
        assertTrue(advances.isEmpty())
        clock.advance(4_999)
        adv.tick() // the stillness bound is up (5 s after the first still tick)
        assertEquals(1, advances.size)
        assertEquals("advance at 9999", advances[0])
    }

    @Test
    fun `a buffer that refills within the stall bound is not a stall`() {
        val (adv, clock, advances) =
            fixture(SlideshowBounds(readyGraceMs = 60_000L, endMarginMs = 10_000L, stallMs = 5_000L, tickMs = 1_000L))
        val video = FakeVideo(duration = Double.NaN)
        adv.begin(count = 3, intervalMs = 8_000L, slideId = "v", kind = "video", rearm = 0)
        adv.attachVideo(video)
        video.fire(DeckMediaEvent.READY)
        // The position creeps forward every 4 s (within the 5 s bound):
        // the stall watch resets each time.
        for (i in 1..10) {
            clock.advance(4_000)
            video.position += 4.0
            adv.tick()
        }
        assertTrue(advances.isEmpty())
    }

    // --- the re-arm (manual navigation and the reload) ---------------------

    @Test
    fun `a stepped-to slide re-arms the progression and advances at most once`() {
        val (adv, clock, advances) = fixture()
        val v1 = FakeVideo(duration = 2.0)
        adv.begin(count = 2, intervalMs = 8_000L, slideId = "a", kind = "photo", rearm = 0)
        adv.setMediaReady(true)
        // The deck steps to the video (a new slide - a fresh activation).
        val v2 = FakeVideo(duration = 2.0)
        adv.begin(count = 2, intervalMs = 8_000L, slideId = "v", kind = "video", rearm = 0)
        adv.attachVideo(v2)
        v2.fire(DeckMediaEvent.READY)
        v2.fire(DeckMediaEvent.ENDED)
        assertEquals(1, advances.size)
        // The end and a same-beat net agree: the advance is once, the
        // rest are no-ops.
        clock.advance(120_000)
        adv.tick()
        assertEquals(1, advances.size)
    }

    @Test
    fun `a reload re-arms the showing photo with a fresh interval`() {
        val (adv, clock, advances) = fixture()
        adv.begin(count = 2, intervalMs = 5_000L, slideId = "a", kind = "photo", rearm = 0)
        adv.setMediaReady(true)
        clock.advance(3_000)
        // The reload (the caption's Reload): a fresh interval for the
        // showing photo - it does not advance on the old clock's
        // remaining 2 s.
        adv.begin(count = 2, intervalMs = 5_000L, slideId = "a", kind = "photo", rearm = 1)
        clock.advance(2_000)
        adv.tick()
        assertTrue(advances.isEmpty())
        clock.advance(3_000) // the fresh 5 s has passed
        adv.tick()
        assertEquals(1, advances.size)
    }

    @Test
    fun `a single-slide deck never advances`() {
        val (adv, clock, advances) = fixture()
        adv.begin(count = 1, intervalMs = 1_000L, slideId = "a", kind = "photo", rearm = 0)
        adv.setMediaReady(true)
        clock.advance(10_000)
        adv.tick()
        assertTrue(advances.isEmpty())
    }

    // --- the progress bar's mirror -------------------------------------------

    @Test
    fun `the bar is indeterminate while the slide's media is decoding`() {
        val (adv, clock, _) = fixture()
        adv.begin(count = 3, intervalMs = 4_000L, slideId = "a", kind = "photo", rearm = 0)
        clock.advance(2_000)
        val bar = adv.barState()
        assertTrue(bar.indeterminate)
    }

    @Test
    fun `the photo's bar fills across the configured interval from the media ready`() {
        val (adv, clock, _) = fixture()
        adv.begin(count = 3, intervalMs = 4_000L, slideId = "a", kind = "photo", rearm = 0)
        adv.setMediaReady(true)
        clock.advance(2_000)
        val mid = adv.barState()
        assertFalse(mid.indeterminate)
        assertTrue(abs(mid.fraction - 0.5f) < 0.05f)
        clock.advance(2_000)
        val done = adv.barState()
        assertEquals(1f, done.fraction, 0.05f)
    }

    @Test
    fun `the video's bar mirrors the play position over the natural duration`() {
        val (adv, clock, _) = fixture()
        val video = FakeVideo(duration = Double.NaN)
        adv.begin(count = 3, intervalMs = 4_000L, slideId = "v", kind = "video", rearm = 0)
        adv.attachVideo(video)
        video.fire(DeckMediaEvent.READY)
        // Ready, but the duration is not yet known: indeterminate.
        assertTrue(adv.barState().indeterminate)
        video.duration = 20.0
        video.position = 10.0
        val mid = adv.barState()
        assertFalse(mid.indeterminate)
        assertEquals(0.5f, mid.fraction, 0.05f)
        clock.advance(1_000) // the fill is the position, not the clock
        assertEquals(0.5f, adv.barState().fraction, 0.05f)
    }
}
