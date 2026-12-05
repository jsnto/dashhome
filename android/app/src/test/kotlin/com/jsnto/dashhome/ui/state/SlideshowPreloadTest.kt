package com.jsnto.dashhome.ui.state

import com.jsnto.dashhome.api.ImmichSlide
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * The slideshow's forward preload (the web's useSlideshowPreload + the
 * utils.ts policy): the window's slides (the next window after the
 * current, cyclic, never the current slide), the cache's budget
 * eviction (oldest first, the active slide protected), and the bounded
 * cache.
 */
class SlideshowPreloadTest {

    private fun deck(sizes: List<Pair<String, String>>): List<ImmichSlide> =
        sizes.mapIndexed { i, (id, kind) ->
            ImmichSlide(
                id = id,
                kind = kind,
                url = if (kind == "video") "/api/immich/video/$id" else "/api/immich/image/$id",
                createdAt = null,
            )
        }

    // --- the window --------------------------------------------------------

    @Test
    fun `the window is the next slides after the current in deck order`() {
        val d = deck(listOf("a" to "photo", "b" to "photo", "c" to "video", "d" to "photo", "e" to "photo"))
        val targets = preloadTargets(d, current = 0)
        assertEquals(listOf(1, 2, 3), targets.map { it.index })
        assertEquals(listOf("b", "c", "d"), targets.map { it.id })
        assertEquals(listOf("photo", "video", "photo"), targets.map { it.kind })
        assertEquals("/api/immich/video/c", targets[1].url)
    }

    @Test
    fun `the window wraps cyclically and never includes the current slide`() {
        val d = deck(listOf("a" to "photo", "b" to "photo", "c" to "video"))
        val targets = preloadTargets(d, current = 2)
        // From the last slide: the window wraps to the front (and the
        // window is longer than the deck, so it revisits the current
        // slide - which is dropped).
        assertEquals(listOf(0, 1), targets.map { it.index })
        assertEquals(listOf("a", "b"), targets.map { it.id })
    }

    @Test
    fun `a single-slide deck has no window`() {
        assertEquals(emptyList<PreloadTarget>(), preloadTargets(deck(listOf("a" to "photo")), current = 0))
    }

    @Test
    fun `an unknown slide kind preloads as a photo`() {
        val d = deck(listOf("a" to "photo", "b" to "movie", "c" to "photo", "d" to "photo", "e" to "photo"))
        val targets = preloadTargets(d, current = 0)
        assertEquals(listOf("photo", "photo", "photo"), targets.map { it.kind })
    }

    @Test
    fun `a zero window yields nothing`() {
        val d = deck(listOf("a" to "photo", "b" to "photo", "c" to "photo"))
        assertEquals(emptyList<PreloadTarget>(), preloadTargets(d, current = 0, window = 0))
    }

    // --- the eviction policy -----------------------------------------------

    @Test
    fun `eviction is oldest first and stops at the bound`() {
        // The cache holds 10 + 10 + 10 = 30 bytes, over the 20-byte
        // bound: the oldest (a) drops, and at 20 == bound the eviction
        // stops (the web's rule: drop while the total is over the bound)
        // - c remains.
        val drop = evictToBudget(
            order = listOf("a", "b", "c"),
            bytes = mapOf("a" to 10L, "b" to 10L, "c" to 10L),
            bound = 20L,
            protect = null,
        )
        assertEquals(listOf("a"), drop)
    }

    @Test
    fun `the protected (active) slide is never evicted`() {
        // c is the active slide: the eviction drops a (and would drop b)
        // but leaves c in place even though it is the largest entry.
        val drop = evictToBudget(
            order = listOf("a", "b", "c"),
            bytes = mapOf("a" to 5L, "b" to 5L, "c" to 100L),
            bound = 10L,
            protect = "c",
        )
        assertEquals(listOf("a", "b"), drop)
    }

    @Test
    fun `under the bound nothing drops`() {
        assertEquals(
            emptyList<String>(),
            evictToBudget(
                order = listOf("a", "b"),
                bytes = mapOf("a" to 5L, "b" to 5L),
                bound = 20L,
                protect = null,
            ),
        )
    }

    // --- the bounded cache ----------------------------------------------------

    @Test
    fun `the cache serves the preloaded bytes`() {
        val cache = PhotoPreloadCache(bound = 1024)
        assertNull(cache.get("a"))
        cache.put("a", byteArrayOf(1, 2, 3))
        assertArrayEquals(byteArrayOf(1, 2, 3), cache.get("a")!!)
        assertEquals(1, cache.size)
        // Re-putting the same id is a no-op (the bytes are not replaced).
        cache.put("a", byteArrayOf(9, 9))
        assertArrayEquals(byteArrayOf(1, 2, 3), cache.get("a")!!)
        assertEquals(1, cache.size)
    }

    @Test
    fun `the cache evicts the oldest past the bound, never the active slide`() {
        val cache = PhotoPreloadCache(bound = 20)
        // a and b fill the budget (10 each).
        cache.put("a", ByteArray(10), protect = "a")
        cache.put("b", ByteArray(10), protect = "b")
        assertEquals(2, cache.size)
        // c arrives while b is the active slide: a (oldest) drops; b is
        // protected and c stays (10 + 10 <= 20).
        cache.put("c", ByteArray(10), protect = "b")
        assertNull(cache.get("a"))
        assertEquals(10, cache.get("b")?.size)
        assertEquals(10, cache.get("c")?.size)
        assertEquals(2, cache.size)
    }

    @Test
    fun `the default budget is the 48 MiB photo budget`() {
        assertEquals(48L * 1024 * 1024, PRELOAD_PHOTO_BUDGET_BYTES)
        assertEquals(3, PRELOAD_WINDOW)
        assertEquals(2 * 1024 * 1024, PRELOAD_VIDEO_HEAD_BYTES)
        assertEquals(30_000L, PRELOAD_TIMEOUT_MS)
        assertFalse(PRELOAD_PHOTO_BUDGET_BYTES > Long.MAX_VALUE)
    }
}
