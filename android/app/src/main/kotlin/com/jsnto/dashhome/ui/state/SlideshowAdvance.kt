package com.jsnto.dashhome.ui.state

/**
 * The slideshow's slide progression - the module's page's and the
 * widget's shared clock (one rule, one safety net, in one place; the
 * port of the web's `useSlideshowAdvance` hook):
 *
 * A PHOTO slide (and a slide whose kind is unknown, rendered as a photo)
 * is shown for the configured interval, held until its media has decoded
 * (the timer waits for the mediaReady the element reports - the hold the
 * board has always had for a first-load or a first-time transcode). The
 * interval clock advances a photo exactly as before this change.
 *
 * A VIDEO slide rides its natural duration instead: it advances when the
 * video finishes playing (the element's ended event) - a video shorter
 * than the interval advances when it ends (it does not wait out the
 * clock), and a video longer than the interval keeps playing to its end
 * (the interval clock never cuts it off). The interval never advances a
 * video.
 *
 * A video that cannot play or stalls never fires ended, so a broken
 * stream must not freeze the deck forever - the video slide carries a
 * bounded safety net (the slide is skipped - the deck moves on, as the
 * error handling does for undecodable media):
 * - a slide whose media never becomes ready (a dead stream, a stuck
 *   background preparation) is skipped VIDEO_READY_GRACE_MS after the
 *   slide became active - the preparation keeps running in the
 *   background, so the slide plays when the deck cycles back to it;
 * - a slide whose media errors (it cannot decode) is skipped at once;
 * - a READY slide that never reaches its end is skipped VIDEO_END_MARGIN_MS
 *   after its known duration (a stalled or trickling stream with a finite
 *   duration - a healthy video ends at its duration, so the margin is
 *   pure slack);
 * - a READY slide whose play position has not advanced for VIDEO_STALL_MS
 *   (a stuck stream - the bound that applies when the duration is
 *   unknown or infinite, where the duration net cannot apply) is skipped.
 *
 * Manual navigation always wins: a stepped-to slide is a new slide (a new
 * id re-arms the progression), the leaving slide's listeners and timers
 * are torn down with it, and a slide advances at most once (its end and
 * its nets can agree in the same beat - the first one takes, the rest
 * are no-ops).
 *
 * The controller is driven explicitly (no internal timers): the UI calls
 * [begin] when the showing slide or the re-arm signal changes,
 * [setMediaReady] when the slide's media element reports, [attachVideo]
 * when the video element mounts, and [tick] on the safety net's
 * sampling cadence ([SlideshowBounds.tickMs]). [now] is injectable, so
 * the bounds are testable with a fake clock.
 */

/** A video slide whose media never becomes ready (a dead stream, a stuck
 *  preparation) is skipped this long after the slide becomes active. */
const val VIDEO_READY_GRACE_MS = 60_000L

/** A ready video that never reaches its end is skipped this much after
 *  its known duration (its end plus this margin). */
const val VIDEO_END_MARGIN_MS = 10_000L

/** A ready video whose play position stops advancing is skipped after
 *  this long of stillness (the stuck-stream bound - it also covers a
 *  stalled video whose duration is unknown). */
const val VIDEO_STALL_MS = 30_000L

/** The safety net's sampling cadence (the tick reads the element's
 *  readiness, duration, and play position; the bounds above resolve
 *  within this). */
const val STALL_TICK_MS = 1_000L

/** The safety net's bounds, with the web hook's proven values as the
 *  defaults (tests shorten them to exercise the nets quickly). */
data class SlideshowBounds(
    val readyGraceMs: Long = VIDEO_READY_GRACE_MS,
    val endMarginMs: Long = VIDEO_END_MARGIN_MS,
    val stallMs: Long = VIDEO_STALL_MS,
    val tickMs: Long = STALL_TICK_MS,
)

/** The active slide's media element events (the element's load/can-play
 *  and error/ended signals, as the web's media elements report them). */
enum class DeckMediaEvent { READY, ENDED, ERROR }

/** The active video slide's element (the progression's safety net reads
 *  its duration and play position from it). [positionSeconds] is 0.0
 *  before playback has started; [durationSeconds] is NaN until the
 *  element's metadata is in. */
interface DeckVideo {
    val durationSeconds: Double
    val positionSeconds: Double
    val ended: Boolean
    /** Wire the element's event signals (ended/ready/error) to [onEvent]. */
    fun attach(onEvent: (DeckMediaEvent) -> Unit)
    /** Tear the element's listeners down (the leaving slide). */
    fun detach()

    /**
     * Build the slide's view for the deck to host (the production
     * element: the muted, inline, auto-playing VideoView - built before
     * the progression attaches; the auto-play starts from the element's
     * prepared event, the player's only legal start state).
     * A scripted (test) element builds no view: null renders the deck's
     * placeholder surface.
     */
    fun createView(context: android.content.Context): android.view.View? = null

    /** Release the slide's view when it leaves composition. */
    fun releaseView() {}
}

/** The progress bar's state for the showing slide (the bar mirrors each
 *  slide's real on-screen duration: the configured interval for a photo,
 *  the video's natural duration for a video slide). [indeterminate] is
 *  true while the slide's media is still decoding, or a video's duration
 *  is not yet known (the bar sweeps indeterminate instead of filling). */
data class BarState(
    val indeterminate: Boolean,
    /** The fill's fraction of the slide's duration (0..1), determinate only. */
    val fraction: Float,
)

/**
 * One slideshow's progression (see the file docs). [onAdvance] advances
 * to the next slide - called at most once per activation, by whichever
 * of the end and the nets fires first.
 */
class SlideshowAdvance(
    private val bounds: SlideshowBounds = SlideshowBounds(),
    private val now: () -> Long = { System.currentTimeMillis() },
) {
    var onAdvance: (() -> Unit)? = null

    private var count = 0
    private var intervalMs = 0L
    private var slideId: String? = null
    private var kind: String? = null
    private var rearm = 0

    // The hold: the active slide's media has decoded (released by the
    // element's load/can-play, or its error). Reset only when the
    // current slide's identity changes - a re-arm that keeps the showing
    // slide (the reload) must not re-hold it.
    private var mediaReady = false
    // When the media became ready (the photo's interval and the bar's
    // fill count the slide's time on screen from here).
    private var readyAt = 0L
    // The active slide's activation time (the ready grace counts from
    // the slide becoming active, not from its media becoming ready).
    private var startedAt = 0L
    // A slide advances at most once: its end and its nets can agree in
    // the same beat - the first one takes, the rest are no-ops.
    private var fired = false

    // The safety net's watch state (fresh per activation; readySince
    // counts from the media becoming ready - a healthy video ends at
    // duration after it can play).
    private var readySince: Long? = null
    private var lastTime = -1.0
    private var stalledSince: Long? = null

    private var video: DeckVideo? = null

    /** The showing slide's video element (null while a photo shows). */
    val activeVideo: DeckVideo? get() = video

    /** The media-ready state (the hold), for the progress bar. */
    val isMediaReady: Boolean get() = mediaReady

    /**
     * Arm the progression for the showing slide: a change of [slideId]
     * is a NEW slide (a fresh element - the hold resets, a fresh safety
     * net), and a change of [rearm] (the page's reload counter) re-arms
     * the progression for the showing slide - a fresh interval for a
     * photo, a fresh safety-net window for a video - as the progress bar
     * re-arms with it. [intervalMs] is the configured interval (a
     * photo's advance; the progress bar's photo fill mirrors it).
     */
    fun begin(
        count: Int,
        intervalMs: Long,
        slideId: String?,
        kind: String?,
        rearm: Int,
    ) {
        val idChanged = slideId != this.slideId
        val newActivation = idChanged || rearm != this.rearm
        this.count = count
        this.intervalMs = intervalMs
        this.slideId = slideId
        this.kind = kind
        this.rearm = rearm
        if (!newActivation) return
        startedAt = now()
        fired = false
        readySince = null
        lastTime = -1.0
        stalledSince = null
        if (idChanged) {
            // A new slide's media has not decoded yet (a fresh element
            // per slide, keyed by the slide's id, reports its load).
            mediaReady = false
        } else if (mediaReady) {
            // A re-arm of the showing slide (the reload): the interval
            // clock restarts, and a video's safety-net windows start
            // fresh (the web's effect re-run with mediaReady already
            // true).
            readyAt = now()
            readySince = now()
            stalledSince = null
        }
        detachVideo()
    }

    /** The slide's media element reports (the photo's load/error, or the
     *  video's can-play/error - the hold's release, the web's
     *  mediaReady flip). */
    fun setMediaReady(ready: Boolean) {
        if (ready && !mediaReady) {
            mediaReady = true
            readyAt = now()
            // The video's duration net counts from the media becoming
            // ready (a healthy video ends at its duration after it can
            // play), and the stall watch's window starts here.
            readySince = now()
            stalledSince = null
            tick()
        }
    }

    /** The active slide's video element mounted (or the photo: null).
     *  The element's ended/ready/error signals wire to the progression
     *  (the leaving slide's listeners are torn down with it). */
    fun attachVideo(handle: DeckVideo?) {
        detachVideo()
        video = handle
        handle?.attach { event ->
            when (event) {
                DeckMediaEvent.READY -> setMediaReady(true)
                // The natural end - the advance this design is for - and
                // the undecodable slide (its error skips it, as the
                // error handling moves the deck past a broken slide).
                DeckMediaEvent.ENDED -> {
                    setMediaReady(true)
                    advance()
                }
                DeckMediaEvent.ERROR -> {
                    setMediaReady(true)
                    advance()
                }
            }
        }
    }

    private fun detachVideo() {
        video?.detach()
        video = null
    }

    /** The safety net's tick (a per-[SlideshowBounds.tickMs] sample):
     *  a stalled stream is seen as a play position that stops advancing,
     *  including before it ever moves (an autoplay that can never start
     *  stalls at zero). */
    fun tick() {
        if (count < 2 || slideId == null || fired) return
        val t = now()
        if (kind == "video") {
            if (!mediaReady) {
                // The hold: the media never became ready (a dead stream,
                // a stuck preparation) - the grace is counted from the
                // slide's activation, and the skip is the bounded version
                // of the hold (the preparation keeps running in the
                // background; the slide plays when the deck cycles back
                // to it).
                if (t - startedAt >= bounds.readyGraceMs) advance()
                return
            }
            val v = video ?: return
            if (readySince == null) {
                // The media became ready on this tick: the duration net
                // counts from here, and the stall watch starts from the
                // play position the element holds now.
                readySince = t
                lastTime = v.positionSeconds
            }
            if (v.ended) return
            // The hard deadline, every ready tick (a stream that trickles
            // forward below real time keeps the stall watch resetting -
            // the duration is what bounds it): its end plus the margin
            // has passed, and the ended event never came - the stream is
            // dead.
            val d = v.durationSeconds
            if (
                d.isFinite() && d > 0 &&
                t - (readySince ?: t) >= d * 1000 + bounds.endMarginMs
            ) {
                advance()
                return
            }
            val p = v.positionSeconds
            if (p > lastTime) {
                // The stream is moving (a buffer that refills within the
                // bound is not a stall): the stall watch resets.
                lastTime = p
                stalledSince = null
                return
            }
            if (stalledSince == null) stalledSince = t
            // A stalled stream, any duration (an unknown or infinite
            // duration cannot carry the duration net - the stillness
            // bound applies): the play position has not moved for the
            // stall bound.
            (stalledSince ?: return).let { since ->
                if (t - since >= bounds.stallMs) advance()
            }
        } else {
            // A photo (or an unknown kind, rendered as one): the
            // configured interval, held until the media has decoded -
            // the interval counts the slide's time on screen.
            if (mediaReady && t - readyAt >= intervalMs) advance()
        }
    }

    /** The progress bar's state for the showing slide: the configured
     *  interval's fill for a photo (counting the slide's time on screen
     *  from the media becoming ready), the video's play position over
     *  its natural duration for a video slide (known once the element's
     *  metadata loads) - and indeterminate while the slide's media is
     *  still decoding, or a video's duration is not yet known (the bar
     *  sweeps indeterminate instead of filling). */
    fun barState(): BarState {
        if (!mediaReady) return BarState(indeterminate = true, fraction = 0f)
        if (kind == "video") {
            val v = video ?: return BarState(indeterminate = true, fraction = 0f)
            val d = v.durationSeconds
            if (!d.isFinite() || d <= 0.0) return BarState(indeterminate = true, fraction = 0f)
            return BarState(false, (v.positionSeconds / d).toFloat().coerceIn(0f, 1f))
        }
        if (intervalMs <= 0) return BarState(indeterminate = true, fraction = 0f)
        return BarState(false, ((now() - readyAt).toFloat() / intervalMs).coerceIn(0f, 1f))
    }

    private fun advance() {
        if (fired || count < 2) return
        fired = true
        // The leaving slide's element is torn down with the advance (its
        // listeners and timers are done - the next slide's element is
        // attached as it mounts).
        detachVideo()
        onAdvance?.invoke()
    }
}
