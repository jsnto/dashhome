import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ApiError, api, type ImmichDropped, type ImmichSlide } from '../api'
import type { EffectiveImmichSettings } from '../types'
import { emptyDeckNote, slideshowOrder } from '../utils'
import { useSlideshowAdvance } from '../useSlideshowAdvance'
import { useSlideshowPreload } from '../useSlideshowPreload'
import Note from './Note'

/**
 * The Immich module's page: the full-screen slideshow — the configured
 * source's slides (all of the library's photos and videos, or one
 * album's, mixed by date when the module's videos setting is on — the
 * default), photos cycled at the configured interval, the order shuffled
 * on every load when shuffle is on. A video slide plays inline where a
 * photo slide shows (muted, inline) and rides its natural duration: the
 * slide advances when the video finishes playing (its ended event) — a
 * short video does not wait out the interval, a long one is not cut off
 * at it (a video that cannot play or stalls is skipped by the progression's
 * safety net, so a broken stream never freezes the deck — see
 * useSlideshowAdvance). Left/right arrows on the
 * image (tapped or clicked, or the left and right arrow keys) move a
 * slide; clicking the image advances. A thin
 * gold progress bar under the image fills across the current slide's
 * duration — the configured interval for a photo, the video's natural
 * duration for a video slide (known once the element's metadata loads —
 * the bar and the progression re-arm together on every slide, so each
 * slide is shown for exactly its duration; the bar sweeps indeterminate
 * while the slide's media is still decoding, and while a video's
 * duration is not yet known; no separate setting). A slide's media holds
 * the
 * slideshow until it can play — a photo that is still loading, or, in
 * the original media source, a first-time video still transcoding on the
 * backend (the bar sweeps indeterminate meanwhile; the cached videos
 * stream at once — the transcoded media source, the default, streams
 * the server's pre-generated playback MP4 near at once) — so the
 * interval (a photo's) and the natural end (a video's) count time the
 * slide is on screen. While the current
 * slide shows, the next window of upcoming slides preloads in the
 * background (photos into a bounded in-memory cache — the next photo
 * is already local when its slide becomes active, the transition is
 * instant; videos as a head fetch — in the original media source it
 * runs and caches the backend's transcode, in the transcoded media
 * source it is a slice of the server's pre-generated playback MP4 — and
 * the slide's activation buffers from the head, so playback starts
 * promptly): a preload failure degrades to the
 * on-demand fetch (the pre-preload behavior) and never blocks the
 * current slide. The caption carries the
 * current slide's metadata as the API provides it (its date), its kind
 * for a video slide, and the position in the deck. The deck loads from
 * the backend (GET /api/immich/slideshow, under the module's settings),
 * and each slide loads through the dashboard's own image or video route
 * (/api/immich/image/…, /api/immich/video/…) — the backend streams it
 * from the Immich server (presenting the API key if set; the media
 * source decides the version — the original's path, a video the browser
 * cannot play natively transcoded once to H.264/MP4 and cached there, or
 * the server's pre-generated versions streamed straight through), so
 * the key never reaches the browser.
 */
export default function ImmichPage({
  configured,
  settings,
}: {
  /** The module is configured (the server address is set). */
  configured: boolean
  /** The effective module settings (source, interval, shuffle). */
  settings: EffectiveImmichSettings
}) {
  const [slides, setSlides] = useState<ImmichSlide[] | null>(null)
  // The deck's dropped counts (the source's assets the browser cannot
  // present — the honest empty-deck message's signal): set with the
  // deck, null while loading and on error.
  const [dropped, setDropped] = useState<ImmichDropped | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [index, setIndex] = useState(0)
  const [reloads, setReloads] = useState(0)
  // The current slide's media has decoded (the photo loaded, or the video
  // reached can-play). The slideshow holds on a slide until its media is
  // actually showing: in the original media source a first-time video
  // transcode can take a while server-side (the cached ones stream at
  // once), and the slide is not shown until it can play (a photo for the
  // interval, a video to its natural end).
  const [mediaReady, setMediaReady] = useState(false)
  // The active video slide's known duration in seconds (from the element
  // once its metadata loads — the progress bar's video fill runs for it).
  // Null for a photo slide and until the video's metadata is in.
  const [videoDuration, setVideoDuration] = useState<number | null>(null)
  // The active video slide's element (the progression's safety net reads
  // its duration and play position from it — null while a photo shows).
  const videoRef = useRef<HTMLVideoElement>(null)

  // The source's identity: a change (address or album) re-fetches the
  // deck (the interval and shuffle do not change which images load).
  const sourceKey = `${settings.url}|${settings.source}|${settings.album_id ?? ''}`

  const load = useCallback(() => {
    setErr(null)
    api
      .getImmichSlides()
      .then((b) => {
        setSlides(b.slides)
        setDropped(b.dropped)
        setIndex(0)
      })
      .catch((e: unknown) => {
        if (e instanceof ApiError) {
          setErr(e)
          setSlides(null)
          setDropped(null)
        }
      })
  }, [])

  useEffect(() => {
    if (!configured) return
    load()
  }, [configured, load, sourceKey, reloads])

  // The deck: the served order, shuffled when configured (a fresh
  // shuffle on every load; stable while playing).
  const deck = useMemo(
    () => (slides ? slideshowOrder(slides, settings.shuffle) : []),
    [slides, settings.shuffle],
  )
  const count = deck.length

  // The forward preload: the upcoming window's slides fetch in the
  // background while the current one shows (see useSlideshowPreload);
  // the hook decides the active slide's src — the preloaded blob when
  // it is local (the instant transition), the route URL otherwise (on
  // demand, as before the preload).
  const preloadedSrc = useSlideshowPreload(deck, index, count)

  const step = useCallback(
    (d: number) => {
      if (count < 2) return
      setIndex((i) => (i + d + count) % count)
    },
    [count],
  )

  const current = count > 0 ? deck[index % count] : null

  // A new slide's media has not decoded yet (a fresh element per slide,
  // keyed by the slide's id, reports its load below). The hold and the
  // video's duration (the progress bar's fill) reset only when the
  // current slide's identity changes: a re-fetch that keeps the showing
  // slide's id preserves the element — which then emits no new load — so
  // its (released) hold must stay released.
  useEffect(() => {
    setMediaReady(false)
    setVideoDuration(null)
  }, [current?.id])

  // The slide's progression (the page's and the widget's shared clock,
  // see useSlideshowAdvance): a photo is shown for the configured
  // interval (held until its media decodes — exactly as before this
  // change); a video rides its natural duration — the slide advances
  // when the video finishes playing (its ended event; a short video does
  // not wait out the interval, a long one is not cut off at it), with
  // the bounded safety net that skips a video that cannot play or
  // stalls, so a broken stream never freezes the deck. The progression
  // re-arms on every slide — an automatic advance or a manual one — and
  // the progress bar keys off the same changes, so the two stay in step.
  useSlideshowAdvance({
    count,
    intervalMs: Math.max(1, settings.interval_seconds) * 1000,
    slideId: current?.id ?? null,
    kind: current?.kind ?? null,
    mediaReady,
    videoRef,
    rearm: reloads,
    onAdvance: () => setIndex((i) => (i + 1) % count),
  })

  // Keyboard navigation: the left and right arrow keys move a slide
  // (the arrows on the image are the same action, for tap and click).
  // A key press that starts in an editable element (an input, a textarea,
  // or a contenteditable — the Hermes chat's text input, opened over the
  // page, auto-focuses when voice is blocked) keeps the browser's own
  // behavior: the text cursor moves, the slide does not.
  useEffect(() => {
    if (!configured || count < 2) return
    const onKey = (e: KeyboardEvent) => {
      const t = e.target
      if (
        t instanceof HTMLElement &&
        (t.isContentEditable ||
          t.tagName === 'INPUT' ||
          t.tagName === 'TEXTAREA')
      ) {
        return
      }
      if (e.key === 'ArrowRight') {
        e.preventDefault()
        step(1)
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault()
        step(-1)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [configured, count, step])

  const intervalSec = Math.max(1, settings.interval_seconds)
  // The progress bar's fill for the current slide: the configured interval
  // for a photo, the video's natural duration for a video slide (known
  // once its metadata loads — the slide advances at its natural end, so
  // the bar runs for the duration the slide is actually on screen). A
  // video whose duration is not yet known (and every slide whose media is
  // still decoding) sweeps indeterminate instead of filling.
  const isVideoSlide = current?.kind === 'video'
  const videoBarSec =
    isVideoSlide && videoDuration !== null ? videoDuration : null
  const barSeconds = videoBarSec ?? intervalSec
  const barIndeterminate = !mediaReady || (isVideoSlide && videoBarSec === null)
  // The current slide's metadata as the API provides it (its
  // file-creation date), presented in the caption.
  const dateLabel = current?.created_at
    ? new Date(current.created_at).toLocaleDateString(undefined, {
        year: 'numeric',
        month: 'long',
        day: 'numeric',
      })
    : null

  const sourceName = settings.source === 'album' ? 'selected album' : 'library'

  return (
    <div className="page slideshow-page">
      {!configured ? (
        <Note>
          Immich is not configured. Set the Immich server address in Settings →
          Modules → Immich (the slideshow's source, interval, and shuffle are
          configured there too).
        </Note>
      ) : err ? (
        <Note err={err} />
      ) : slides === null ? (
        <p className="note">Loading your photos…</p>
      ) : slides.length === 0 ? (
        // The empty deck's note: the honest message when the source's
        // assets are all undecodable in the browser (the deck's dropped
        // counts), the generic "No … yet" when the source has nothing
        // at all.
        <p className="note">
          {emptyDeckNote(sourceName, settings.videos, dropped)}
        </p>
      ) : (
        <figure className="slideshow" aria-label="Immich slideshow">
          <div className="slideshow-stage">
            {count > 1 && (
              <button
                type="button"
                className="slideshow-arrow prev"
                onClick={() => step(-1)}
                aria-label="Previous image"
              >
                <svg
                  width="22"
                  height="22"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="2.2"
                  aria-hidden="true"
                >
                  <path d="m14.5 5.5-6.5 6.5 6.5 6.5" />
                </svg>
              </button>
            )}

            <button
              type="button"
              className="slideshow-img-btn"
              onClick={() => step(1)}
              aria-label="Advance to the next slide"
            >
              {current!.kind === 'video' ? (
                <video
                  key={current!.id}
                  ref={videoRef}
                  className="slideshow-img"
                  src={preloadedSrc ?? current!.url}
                  muted
                  autoPlay
                  playsInline
                  onCanPlay={(e) => {
                    setMediaReady(true)
                    // The slide's known duration (its metadata is in by
                    // can-play): the progress bar's video fill runs for
                    // it (its natural end is where the slide advances).
                    const d = e.currentTarget.duration
                    if (Number.isFinite(d) && d > 0) setVideoDuration(d)
                  }}
                  onError={() => setMediaReady(true)}
                  aria-label={
                    current!.created_at
                      ? `Video from ${current!.created_at}`
                      : 'Video'
                  }
                />
              ) : (
                <img
                  key={current!.id}
                  className="slideshow-img"
                  src={preloadedSrc ?? current!.url}
                  onLoad={() => setMediaReady(true)}
                  onError={() => setMediaReady(true)}
                  alt={
                    current!.created_at
                      ? `Photo from ${current!.created_at}`
                      : 'Photo'
                  }
                />
              )}
            </button>

            {count > 1 && (
              <button
                type="button"
                className="slideshow-arrow next"
                onClick={() => step(1)}
                aria-label="Next image"
              >
                <svg
                  width="22"
                  height="22"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="2.2"
                  aria-hidden="true"
                >
                  <path d="m9.5 5.5 6.5 6.5-6.5 6.5" />
                </svg>
              </button>
            )}

            {/* The thin accent progress bar: fills across the current
                slide's duration — the configured interval for a photo,
                the video's natural duration for a video slide (known
                once its metadata loads) — and resets with each new
                slide: the key re-arms it with the progression above
                (which itself waits for the slide's media to decode, so
                the bar runs for the duration the slide is actually on
                screen; while the media is still decoding — or a video's
                duration is still unknown — the bar pulses instead of
                filling). */}
            {count > 1 && (
              <div className="slideshow-progress" aria-hidden="true">
                <div
                  key={`${reloads}:${index}:${intervalSec}:${
                    barIndeterminate ? 0 : barSeconds
                  }`}
                  className={
                    barIndeterminate
                      ? 'slideshow-progress-fill loading'
                      : 'slideshow-progress-fill'
                  }
                  style={
                    barIndeterminate
                      ? undefined
                      : { animationDuration: `${barSeconds}s` }
                  }
                />
              </div>
            )}
          </div>

          <figcaption className="slideshow-caption">
            {dateLabel ? (
              <span className="slideshow-date">{dateLabel}</span>
            ) : (
              <span className="slideshow-date" />
            )}
            {current?.kind === 'video' && (
              <span className="slideshow-kind">Video</span>
            )}
            <span className="slideshow-count">
              {(index % count) + 1} / {count}
            </span>
            <button
              type="button"
              className="btn ghost small"
              onClick={() => setReloads((n) => n + 1)}
            >
              Reload
            </button>
          </figcaption>
        </figure>
      )}
    </div>
  )
}
