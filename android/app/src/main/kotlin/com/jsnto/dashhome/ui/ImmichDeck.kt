package com.jsnto.dashhome.ui

import android.content.Context
import android.graphics.BitmapFactory
import android.net.Uri
import android.view.View
import android.widget.VideoView
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.jsnto.dashhome.api.ApiException
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.ImmichSlide
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.ui.state.BarState
import com.jsnto.dashhome.ui.state.DeckMediaEvent
import com.jsnto.dashhome.ui.state.DeckVideo
import com.jsnto.dashhome.ui.state.PhotoPreloadCache
import com.jsnto.dashhome.ui.state.PRELOAD_TIMEOUT_MS
import com.jsnto.dashhome.ui.state.PRELOAD_VIDEO_HEAD_BYTES
import com.jsnto.dashhome.ui.state.SlideshowAdvance
import com.jsnto.dashhome.ui.state.SlideshowBounds
import com.jsnto.dashhome.ui.state.preloadTargets
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import kotlin.math.PI
import kotlin.math.sin

/**
 * The Immich module's deck (the web's ImmichPage/ImmichWidget, one
 * implementation): the configured source's slides (all of the library's
 * photos and videos, or one album's, mixed by date when the module's
 * videos setting is on - the default), photos cycled at the configured
 * interval, the order shuffled on every load when shuffle is on. A video
 * slide plays inline where a photo slide shows (muted, inline) and rides
 * its natural duration: the deck advances when the video finishes
 * playing (its ended event) - a short video does not wait out the
 * interval, a long one is not cut off at it - with the bounded safety
 * net (SlideshowAdvance) that skips a video that cannot play or stalls,
 * so a broken stream never freezes the deck. The deck loads from the
 * backend (GET /api/immich/slideshow, under the module's settings), and
 * each slide loads through the dashboard's own image or video route
 * (/api/immich/image/…, /api/immich/video/…) - the backend streams it
 * from the Immich server (presenting the API key if set; the media
 * source decides the version), so the key never reaches the app.
 *
 * A thin gold progress bar under the media fills across the current
 * slide's real on-screen duration - the configured interval for a photo,
 * the video's natural duration for a video slide (known once the
 * element's metadata loads) - and re-arms with each new slide; while the
 * slide's media is still decoding (or a video's duration is not yet
 * known) it sweeps indeterminate. A slide's media holds the slideshow
 * until it can play (a photo that is still loading, or, in the original
 * media source, a first-time video still transcoding on the backend), so
 * the interval (a photo's) and the natural end (a video's) count time
 * the slide is on screen.
 *
 * Manual navigation always wins: the prev/next arrows (or a tap on the
 * media) step the deck, and the progression re-arms with the stepped-to
 * slide. The caption's Reload re-fetches the deck and re-arms the
 * showing slide (the terminal reload affordance for a failed media).
 *
 * While the current slide shows, the next window of upcoming slides
 * preloads in the background (the forward preload window, see
 * SlideshowPreload): photos into a bounded in-memory cache (the next
 * photo is already local when its slide becomes active, the transition
 * is instant), videos as a head fetch (in the original media source it
 * runs and caches the backend's transcode, in the transcoded media
 * source it is a slice of the server's pre-generated playback MP4 - and
 * the slide's activation streams from there). A preload failure
 * degrades to the on-demand fetch and never blocks the current slide.
 *
 * [compact] is the dashboard-home widget's card mode (the web's
 * ImmichWidget): the media only - no arrows, progress bar, or caption -
 * under the same settings and progression. [videoFactory] builds the
 * active video slide's element (production: a muted, inline,
 * auto-playing VideoView; tests: a scripted element). [bounds] is the
 * safety net's bounds (the web hook's proven values by default; tests
 * shorten them).
 */
@Composable
fun ImmichDeck(
    configured: Boolean,
    settings: Modules.EffectiveImmichSettings,
    // First optional parameter (the ModifierParameter lint check): every
    // call site passes it by name, so the move is behavior-neutral.
    modifier: Modifier = Modifier,
    compact: Boolean = false,
    videoFactory: (String) -> DeckVideo = { VideoViewAdapter(it) },
    bounds: SlideshowBounds = SlideshowBounds(),
) {
    var slides by remember { mutableStateOf<List<ImmichSlide>?>(null) }
    var err by remember { mutableStateOf<ApiException?>(null) }
    var index by remember { mutableIntStateOf(0) }
    var reloads by rememberSaveable { mutableIntStateOf(0) }
    val cache = remember { PhotoPreloadCache() }

    // The source's identity: a change (address or album) re-fetches the
    // deck (the interval and shuffle do not change which images load).
    val sourceKey = "${settings.url}|${settings.source}|${settings.albumId}"
    LaunchedEffect(configured, sourceKey, reloads) {
        if (!configured) return@LaunchedEffect
        err = null
        slides = null
        index = 0
        try {
            slides = DashApi.getImmichSlides()
        } catch (e: ApiException) {
            err = e
            slides = null
        }
    }

    // The deck: the served order, shuffled when configured (a fresh
    // shuffle on every load; stable while playing).
    val deck = remember(slides, settings.shuffle) {
        slides?.let { Modules.slideshowOrder(it, settings.shuffle) } ?: emptyList()
    }
    val count = deck.size
    val current = if (count > 0) deck[index % count] else null
    val intervalMs = Math.max(1, settings.intervalSeconds).toLong() * 1000L

    // The slide's progression (the page's and the widget's shared clock,
    // see SlideshowAdvance): a photo is shown for the configured
    // interval (held until its media decodes); a video rides its natural
    // duration - the deck advances when the video finishes playing, with
    // the bounded safety net that skips a video that cannot play or
    // stalls. The progression re-arms on every slide - an automatic
    // advance or a manual one - and the progress bar keys off the same
    // controller, so the two stay in step.
    val advance = remember(bounds) { SlideshowAdvance(bounds) }
    // The showing slide's clock (a new slide id or a re-arm is a fresh
    // activation; a new interval re-binds the showing photo's clock and
    // the bar's fill without re-arming - begin updates its stored fields
    // before the non-activation early return, and does not detach the
    // video on a same-slide re-run).
    LaunchedEffect(current?.id, intervalMs, reloads) {
        advance.onAdvance = { index = (index + 1) % count }
        advance.begin(count, intervalMs, current?.id, current?.kind, reloads)
    }
    // The safety net's sampling cadence (the web's per-second tick): a
    // stalled stream is seen as a play position that stops advancing.
    LaunchedEffect(bounds) {
        while (true) {
            delay(bounds.tickMs)
            advance.tick()
        }
    }

    // The active video slide's element (fresh per slide, keyed by the
    // slide's id - the leaving slide's listeners are torn down with it;
    // null while a photo shows).
    val videoHandle: DeckVideo? = remember(current?.id) {
        if (current?.kind == "video") videoFactory(current.url) else null
    }
    LaunchedEffect(current?.id, reloads) {
        advance.attachVideo(videoHandle)
    }
    DisposableEffect(current?.id) {
        onDispose { videoHandle?.detach() }
    }

    // The forward preload: the upcoming window's slides fetch in the
    // background while the current one shows (a preload never blocks,
    // delays, or corrupts the current slide; a stalled one degrades to
    // the on-demand fetch at activation).
    val deckKey = deck.joinToString("|") { it.id }
    val scope = rememberCoroutineScope()
    // The head-fetched videos (the web's videosRef: the head fetch runs
    // once per slide; a failed head is retried on the next window).
    val videoHeads = remember { mutableSetOf<String>() }
    // The in-flight preload fetches (the web's inflightRef: a cached or
    // in-flight slide is not re-fetched; the fetches live on the deck's
    // scope, so only the deck's unmount drops them).
    val inflight = remember { mutableSetOf<String>() }
    LaunchedEffect(deckKey, index) {
        if (count < 2) return@LaunchedEffect
        val activeId = current?.id
        preloadTargets(deck, index).forEach { t ->
            if (t.id in inflight) return@forEach
            if (t.kind == "photo") {
                if (cache.get(t.id) != null) return@forEach
            } else if (t.id in videoHeads) {
                return@forEach
            }
            inflight.add(t.id)
            scope.launch {
                try {
                    withTimeout(PRELOAD_TIMEOUT_MS.toLong()) {
                        if (t.kind == "photo") {
                            val bytes = DashApi.getBytes(t.url)
                            cache.put(t.id, bytes, activeId)
                        } else {
                            DashApi.headFetch(t.url, PRELOAD_VIDEO_HEAD_BYTES)
                            videoHeads.add(t.id)
                        }
                    }
                } catch (e: Exception) {
                    // Degrade to the on-demand fetch; the current slide
                    // is never blocked by a preload.
                } finally {
                    inflight.remove(t.id)
                }
            }
        }
    }

    val sourceName = if (settings.source == "album") "selected album" else "library"

    // The setup/loading/empty notes ride the surface the deck renders
    // on: the dashboard's card in compact mode, the page ground on the
    // full page.
    val noteColor = if (compact) {
        MaterialTheme.colorScheme.onSurfaceVariant
    } else {
        MaterialTheme.colorScheme.onBackground
    }

    Box(modifier = modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        when {
            !configured -> Note(
                text = "Immich is not configured. Set the Immich server address in " +
                    "Settings → Modules → Immich (the slideshow's source, interval, and " +
                    "shuffle are configured there too).",
                color = noteColor,
                modifier = Modifier.padding(16.dp),
            )
            err != null -> ErrorNote(
                err!!,
                // The dashboard's card in compact mode, the page ground
                // on the full page.
                color = if (compact) MaterialTheme.colorScheme.error
                    else MaterialTheme.colorScheme.onErrorContainer,
                modifier = Modifier.padding(16.dp),
            )
            slides == null -> Note(
                text = "Loading your photos…",
                color = noteColor,
                modifier = Modifier.padding(16.dp),
            )
            slides!!.isEmpty() -> Note(
                text = "No ${if (settings.videos) "photos or videos" else "images"} in the $sourceName yet.",
                color = noteColor,
                modifier = Modifier.padding(16.dp),
            )
            else -> {
                val cur = current!!
                val step = { d: Int ->
                    if (count >= 2) index = (index + d + count) % count
                }
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(horizontal = if (compact) 4.dp else 12.dp)
                        .testTag(if (compact) "immichDeckCard" else "immichDeck"),
                ) {
                    Row(modifier = Modifier.fillMaxWidth().weight(1f)) {
                        if (!compact && count > 1) {
                            ArrowButton(direction = "prev") { step(-1) }
                        }
                        Box(modifier = Modifier.weight(1f).fillMaxSize()) {
                            DeckMedia(
                                slide = cur,
                                adapter = videoHandle,
                                cache = cache,
                                advance = advance,
                                onAdvanceTap = { step(1) },
                                interactive = !compact,
                            )
                        }
                        if (!compact && count > 1) {
                            ArrowButton(direction = "next") { step(1) }
                        }
                    }
                    if (!compact) {
                        if (count > 1) {
                            SlideshowProgressBar(
                                advance = advance,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 6.dp)
                                    .testTag("slideshowProgress"),
                            )
                        }
                        DeckCaption(cur, index, count, onReload = { reloads++ })
                    }
                }
            }
        }
    }
}

/** The deck's prev/next arrows (the web's slideshow-arrow buttons). */
@Composable
private fun ArrowButton(direction: String, onClick: () -> Unit) {
    val icon = if (direction == "prev") {
        Icons.AutoMirrored.Filled.KeyboardArrowLeft
    } else {
        Icons.AutoMirrored.Filled.KeyboardArrowRight
    }
    val desc = if (direction == "prev") "Previous image" else "Next image"
    IconButton(onClick = onClick, modifier = Modifier.size(40.dp)) {
        Icon(
            imageVector = icon,
            contentDescription = desc,
            // The arrows float over the stage (the page ground): the
            // ground-dim tone.
            tint = MaterialTheme.colorScheme.onBackground,
        )
    }
}

/**
 * The current slide's media: a photo (the preloaded bytes when local -
 * the instant transition - else the on-demand fetch through the
 * dashboard's image route) or a video (the pre-generated or transcoded
 * MP4 streamed through the dashboard's video route). The element reports
 * its load to the progression (the hold's release).
 */
@Composable
private fun DeckMedia(
    slide: ImmichSlide,
    adapter: DeckVideo?,
    cache: PhotoPreloadCache,
    advance: SlideshowAdvance,
    onAdvanceTap: () -> Unit,
    interactive: Boolean,
) {
    if (slide.kind == "video" && adapter != null) {
        DeckVideoMedia(
            slide = slide,
            adapter = adapter,
            onAdvanceTap = onAdvanceTap,
            interactive = interactive,
        )
    } else {
        DeckPhotoMedia(
            slide = slide,
            cache = cache,
            advance = advance,
            onAdvanceTap = onAdvanceTap,
            interactive = interactive,
        )
    }
}

/** The active photo slide: the preloaded bytes when they are local
 *  (the instant transition), else the on-demand fetch (which joins the
 *  cache for the slide's next visit). The hold releases on load - or on
 *  its error (a photo that cannot load still shows for the interval, as
 *  the web's onError releases the hold). */
@Composable
private fun DeckPhotoMedia(
    slide: ImmichSlide,
    cache: PhotoPreloadCache,
    advance: SlideshowAdvance,
    onAdvanceTap: () -> Unit,
    interactive: Boolean,
) {
    var bitmap by remember(slide.id) { mutableStateOf<androidx.compose.ui.graphics.ImageBitmap?>(null) }
    LaunchedEffect(slide.id) {
        try {
            val bytes = cache.get(slide.id)
                ?: DashApi.getBytes(slide.url).also { cache.put(slide.id, it, slide.id) }
            bitmap = withContext(Dispatchers.Default) {
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.asImageBitmap()
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            bitmap = null
        }
        if (coroutineContext.isActive) {
            advance.setMediaReady(true)
        }
    }
    Box(
        modifier = Modifier
            .fillMaxSize()
            .clip(RoundedCornerShape(10.dp))
            // The web's stage: the media letterboxes on the page ground
            // (the wall's own ground, the theme's background).
            .background(MaterialTheme.colorScheme.background)
            .then(
                if (interactive) {
                    Modifier
                        .semantics { contentDescription = "Advance to the next slide" }
                        .clickable(onClick = onAdvanceTap)
                        .testTag("deckPhoto")
                } else {
                    Modifier.testTag("deckPhoto")
                },
            ),
        contentAlignment = Alignment.Center,
    ) {
        val bmp = bitmap
        if (bmp != null) {
            androidx.compose.foundation.Image(
                bitmap = bmp,
                contentDescription = slide.createdAt?.let { "Photo from $it" } ?: "Photo",
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize(),
            )
        } else {
            LoadingRow()
        }
    }
}

/** The active video slide: the element the factory built for the slide
 *  (production: a muted, inline, auto-playing VideoView streaming the
 *  dashboard's video route; a scripted element in tests). The element's
 *  ready/ended/error signals wire to the progression through the
 *  adapter (see SlideshowAdvance). */
@Composable
private fun DeckVideoMedia(
    slide: ImmichSlide,
    adapter: DeckVideo,
    onAdvanceTap: () -> Unit,
    interactive: Boolean,
) {
    val context = LocalContext.current
    val view = remember(slide.id) { adapter.createView(context) }
    Box(
        modifier = Modifier
            .fillMaxSize()
            .clip(RoundedCornerShape(10.dp))
            // The web's stage: the media letterboxes on the page ground
            // (the wall's own ground, the theme's background).
            .background(MaterialTheme.colorScheme.background)
            .then(
                if (interactive) {
                    Modifier
                        .semantics { contentDescription = "Advance to the next slide" }
                        .clickable(onClick = onAdvanceTap)
                        .testTag("deckVideo")
                } else {
                    Modifier.testTag("deckVideo")
                },
            ),
    ) {
        if (view != null) {
            // Keyed per slide: a slide change builds the next slide's
            // view (an unkeyed AndroidView would keep the first slide's
            // factory-returned view across slides).
            key(slide.id) {
                AndroidView(
                    factory = { view },
                    onRelease = { adapter.releaseView() },
                    modifier = Modifier.fillMaxSize(),
                )
            }
        } else {
            // A scripted (test) element renders no real video view: the
            // placeholder is the media's on-screen surface.
            Box(
                modifier = Modifier.fillMaxSize(),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = slide.createdAt?.let { "Video from $it" } ?: "Video",
                    // The placeholder rides the stage (the page ground).
                    color = MaterialTheme.colorScheme.onBackground,
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
        }
    }
}

/** The thin gold progress bar: fills across the current slide's real
 *  on-screen duration (the controller's barState - the configured
 *  interval for a photo, the video's natural duration for a video
 *  slide) and re-arms with each new slide; while the slide's media is
 *  still decoding (or a video's duration is not yet known) it sweeps
 *  indeterminate. The fill's percentage rides the bar's semantics, so
 *  the tests (and a screen reader) can watch it track the slide. */
@Composable
private fun SlideshowProgressBar(advance: SlideshowAdvance, modifier: Modifier = Modifier) {
    var bar by remember { mutableStateOf(BarState(indeterminate = true, fraction = 0f)) }
    LaunchedEffect(advance) {
        while (true) {
            bar = advance.barState()
            delay(100)
        }
    }
    val b = bar
    val sweep = if (b.indeterminate) {
        // The indeterminate sweep: a 40% sliver oscillating across the
        // bar (the web's loading pulse).
        val t = (System.currentTimeMillis() % 1200) / 1200.0
        0.1f + 0.5f * ((sin(t * 2.0 * PI) + 1.0) / 2.0).toFloat()
    } else {
        b.fraction
    }
    Box(
        modifier = modifier
            .height(3.dp)
            .clip(RoundedCornerShape(2.dp))
            .background(
                // The web's track: the accent at 18% (color-mix in srgb,
                // var(--accent) 18%, transparent).
                MaterialTheme.colorScheme.primary.copy(alpha = 0.18f),
            )
            // A semantics boundary of its own: the deck's clickable box
            // would otherwise merge the bar's progress description into
            // its own ("Advance to the next slide").
            .semantics(mergeDescendants = false) {
                contentDescription =
                    if (b.indeterminate) "progress indeterminate"
                    else "progress ${Math.round(b.fraction * 100)}%"
            },
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth(sweep.coerceIn(0f, 1f))
                .fillMaxSize()
                // The web's fill: var(--accent).
                .background(MaterialTheme.colorScheme.primary),
        )
    }
}

/** The deck's caption: the current slide's metadata as the API provides
 *  it (its date), its kind for a video slide, the position in the deck,
 *  and the Reload (the terminal reload affordance for a failed media -
 *  it re-fetches the deck and re-arms the showing slide). */
@Composable
private fun DeckCaption(
    slide: ImmichSlide,
    index: Int,
    count: Int,
    onReload: () -> Unit,
) {
    val zone = remember { ZoneId.systemDefault() }
    val dateFmt = remember {
        DateTimeFormatter.ofPattern("MMMM d, yyyy", java.util.Locale.getDefault())
    }
    val dateLabel = slide.createdAt?.let { iso ->
        runCatching {
            LocalDate.parse(iso.substringBefore('T'), DateTimeFormatter.ISO_DATE)
                .format(dateFmt)
        }.getOrNull() ?: runCatching {
            java.time.Instant.parse(iso).atZone(zone).toLocalDate().format(dateFmt)
        }.getOrNull()
    }
    Row(
        modifier = Modifier.fillMaxWidth().padding(top = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        dateLabel?.let {
            Text(
                text = it,
                style = MaterialTheme.typography.labelMedium,
                // The caption rides the page ground: the ground-dim tone.
                color = MaterialTheme.colorScheme.onBackground,
                modifier = Modifier.weight(1f),
            )
        } ?: Spacer(Modifier.weight(1f))
        if (slide.kind == "video") {
            Text(
                text = "Video",
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.SemiBold,
                // The plain-text caption kind label (the web's
                // .slideshow-kind, per scheme).
                color = MaterialTheme.colorScheme.onTertiaryContainer,
                modifier = Modifier.padding(end = 8.dp),
            )
        }
        Text(
            text = "${index % count + 1} / $count",
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onBackground,
            modifier = Modifier.padding(end = 8.dp).testTag("deckCount"),
        )
        TextButton(
            onClick = onReload,
            colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.onTertiaryContainer),
            modifier = Modifier.testTag("deckReload"),
        ) {
            Icon(
                imageVector = Icons.Filled.Refresh,
                contentDescription = null,
                modifier = Modifier.size(14.dp),
            )
            Text("Reload")
        }
    }
}

/**
 * The production video element: a muted, inline, auto-playing VideoView
 * streaming the slide's URL through the dashboard's video route (the
 * web's <video muted autoPlay playsInline>). The element's metadata
 * load is the hold's release (READY); its completion is the natural end
 * (ENDED); a decode/stream error is ERROR (the deck skips the slide).
 */
class VideoViewAdapter(private val url: String) : DeckVideo {

    private var view: VideoView? = null
    private var callback: ((DeckMediaEvent) -> Unit)? = null
    private var preparedDuration = Double.NaN
    private var prepared = false
    private var finished = false

    override val durationSeconds: Double
        get() {
            val v = view
            return if (v != null && v.duration > 0) v.duration.toDouble() / 1000.0 else preparedDuration
        }

    override val positionSeconds: Double
        get() {
            val v = view
            if (v == null) return 0.0
            val p: Int = v.currentPosition
            return p.toDouble() / 1000.0
        }

    override val ended: Boolean get() = finished

    /** Build the slide's view (null for a scripted test element, which
     *  renders no real video). */
    override fun createView(context: Context): View? {
        val v = VideoView(context)
        view = v
        v.setOnPreparedListener { mp -> onVideoPrepared(mp.duration) }
        v.setOnCompletionListener {
            finished = true
            callback?.invoke(DeckMediaEvent.ENDED)
        }
        v.setOnErrorListener { _, _, _ ->
            callback?.invoke(DeckMediaEvent.ERROR)
            true
        }
        // The slide's url is the dashboard's own relative route; the
        // VideoView needs the absolute form.
        v.setVideoURI(Uri.parse(DashApi.absoluteUrl(url)))
        return v
    }

    /** The element's metadata load (the VideoView's prepared event):
     *  the hold's release (READY - buffered as [prepared] when the
     *  progression has not attached yet, and delivered by [attach])
     *  and the auto-play: Prepared is the player's only legal start
     *  state (a start before the prepare never takes effect, a repeat
     *  start is a no-op). */
    fun onVideoPrepared(durationMs: Int) {
        preparedDuration = durationMs.toDouble() / 1000.0
        prepared = true
        callback?.invoke(DeckMediaEvent.READY)
        view?.start()
    }

    override fun attach(onEvent: (DeckMediaEvent) -> Unit) {
        callback = onEvent
        // A re-attach re-wires the prepared listener (the element's
        // detach drops its listeners): the metadata load is the hold's
        // release, and it must reach the progression whichever of the
        // attach and the prepare comes first.
        view?.setOnPreparedListener { mp -> onVideoPrepared(mp.duration) }
        if (prepared) {
            onEvent(DeckMediaEvent.READY)
            view?.start()
        }
    }

    override fun detach() {
        view?.setOnPreparedListener(null)
        view?.setOnCompletionListener(null)
        view?.setOnErrorListener(null)
        try {
            view?.stopPlayback()
        } catch (e: Exception) {
            // A view that never started has nothing to stop.
        }
        callback = null
    }

    /** Release the view when it leaves composition. */
    override fun releaseView() {
        try {
            view?.stopPlayback()
        } catch (e: Exception) {
            // Same as above.
        }
        view = null
    }
}
