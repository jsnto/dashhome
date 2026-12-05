package com.jsnto.dashhome.ui.state

import com.jsnto.dashhome.api.ImmichSlide

/**
 * The slideshow's forward preload window (the port of the web's
 * `useSlideshowPreload` + the pure policy in `frontend/src/utils.ts`):
 * while the current slide shows, the next window of upcoming slides
 * preloads in the background - photos into a bounded in-memory cache
 * (the next photo is already local when its slide becomes active, the
 * transition is instant; a preloaded photo's bytes are the slide's
 * source), videos as a head fetch (in the original media source it runs
 * and caches the backend's transcode, in the transcoded media source it
 * is a slice of the server's pre-generated playback MP4 - and the
 * slide's activation streams from there). A preload failure degrades to
 * the on-demand fetch and never blocks the current slide.
 */

/** The preload's forward window: the number of upcoming slides the
 *  slideshow fetches in the background while the current one shows
 *  (small by design - the photo budget below is the binding bound, and
 *  the active slide's own fetch always wins). */
const val PRELOAD_WINDOW = 3

/** The preloaded-photo cache's memory bound (the bytes held in app
 *  memory): 48 MiB holds a window of the board's full-size photos with
 *  room to slide. When the bound is hit the oldest preloaded photos are
 *  evicted (honest degradation - the evicted slide fetches on demand at
 *  activation, as before the preload). */
const val PRELOAD_PHOTO_BUDGET_BYTES = 48L * 1024 * 1024

/** The video preload's head fetch: the first bytes of the slide's video
 *  (2 MiB is well past the first frames). */
const val PRELOAD_VIDEO_HEAD_BYTES = 2 * 1024 * 1024

/** The preload's deadline (ms): a preload fetch that has not finished
 *  by then is aborted - a preload must never block, delay, or corrupt
 *  the current slide; a stalled one degrades to the on-demand fetch at
 *  activation. */
const val PRELOAD_TIMEOUT_MS = 30_000L

/** One slide of the preload window (its deck index, id, kind, and the
 *  dashboard route to fetch). */
data class PreloadTarget(
    val index: Int,
    val id: String,
    val kind: String,
    val url: String,
)

/**
 * The preload window's slides: the next [window] slides after [current]
 * (cyclic, in deck order), never the current slide itself. A deck with
 * no other slides yields nothing. Returns new entries; the deck is not
 * mutated.
 */
fun preloadTargets(
    deck: List<ImmichSlide>,
    current: Int,
    window: Int = PRELOAD_WINDOW,
): List<PreloadTarget> {
    val count = deck.size
    if (count < 2 || window < 1) return emptyList()
    val seen = mutableSetOf(deck[current % count].id)
    val out = mutableListOf<PreloadTarget>()
    for (step in 1..window) {
        val index = (current + step) % count
        val s = deck[index]
        if (s.id in seen) continue
        seen.add(s.id)
        out += PreloadTarget(
            index = index,
            id = s.id,
            kind = if (s.kind == "video") "video" else "photo",
            url = s.url,
        )
    }
    return out
}

/**
 * The preload cache's eviction, oldest first (insertion order - the
 * least recently added yields; the slide currently showing is never
 * evicted - it is on screen, evicting it only saves memory for what is
 * coming). Returns the ids to drop so the cache's total bytes fall to
 * [bound] (honest degradation: a dropped photo's slide fetches on
 * demand at activation). A pure policy (the cache applies the drops) so
 * it is testable without the media stack.
 */
fun evictToBudget(
    order: List<String>,
    bytes: Map<String, Long>,
    bound: Long,
    protect: String?,
): List<String> {
    var total = bytes.values.sum()
    if (total <= bound) return emptyList()
    val drop = mutableListOf<String>()
    for (id in order) {
        if (total <= bound) break
        if (id == protect) continue
        val n = bytes[id] ?: continue
        total -= n
        drop.add(id)
    }
    return drop
}

/**
 * The preloaded-photo cache: a bounded (in [PRELOAD_PHOTO_BUDGET_BYTES]
 * by default) in-memory byte cache, insertion-ordered for the oldest
 * eviction. The slide currently showing is [protect]ed from eviction.
 */
class PhotoPreloadCache(bound: Long = PRELOAD_PHOTO_BUDGET_BYTES) {
    private val bound = bound
    private val order = mutableListOf<String>()
    private val data = LinkedHashMap<String, ByteArray>()

    /** The cached bytes for [id], if any (a preloaded - or already
     *  shown - photo is local, so its slide transitions instantly). */
    fun get(id: String): ByteArray? = data[id]

    val size: Int get() = data.size

    /** Insert [bytes] under [id] (a no-op when already cached), evicting
     *  the oldest entries past the bound - never the [protect]ed id. */
    fun put(id: String, bytes: ByteArray, protect: String? = null) {
        if (data.containsKey(id)) return
        data[id] = bytes
        order.add(id)
        val drop = evictToBudget(
            order,
            data.mapValues { it.value.size.toLong() },
            bound,
            protect,
        )
        for (d in drop) {
            data.remove(d)
            order.remove(d)
        }
    }
}
