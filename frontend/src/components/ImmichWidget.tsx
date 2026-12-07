import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ApiError, api, type ImmichDropped, type ImmichSlide } from '../api'
import type { EffectiveImmichSettings } from '../types'
import { emptyDeckNote, slideshowOrder } from '../utils'
import { useSlideshowAdvance } from '../useSlideshowAdvance'
import { useSlideshowPreload } from '../useSlideshowPreload'
import Note from './Note'
import Widget from './Widget'

/**
 * The Immich module's dashboard-home widget: the slideshow under the same
 * settings as the module's page (the configured source, interval,
 * shuffle, and videos) in a quick-view card — a photo slide cycles at
 * the configured interval, and a video slide plays inline where a photo
 * shows (muted, inline, riding its natural duration: the card advances
 * when the video finishes playing, with the progression's safety net
 * skipping a video that cannot play or stalls — see useSlideshowAdvance;
 * the card holds on a slide until its media can play, a first-time video
 * transcode among them in the original media source; the module's page's
 * forward preload runs here too — the next window of slides fetches in
 * the background while the current one shows). The whole card is the
 * shortcut to the module's page.
 */
export default function ImmichWidget({
  configured,
  settings,
  onOpenImmich,
}: {
  /** The module is configured (the server address is set). */
  configured: boolean
  /** The effective module settings (source, interval, shuffle). */
  settings: EffectiveImmichSettings
  /** Open the Immich module's page (the full slideshow). */
  onOpenImmich: () => void
}) {
  const [slides, setSlides] = useState<ImmichSlide[] | null>(null)
  // The deck's dropped counts (the source's assets the browser cannot
  // present — the honest empty-deck message's signal): set with the
  // deck, null while loading.
  const [dropped, setDropped] = useState<ImmichDropped | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [index, setIndex] = useState(0)
  // The current slide's media has decoded (the photo loaded, or the
  // video reached can-play): the card holds a slide until it is
  // actually showing (see the module's page for the why).
  const [mediaReady, setMediaReady] = useState(false)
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
        if (e instanceof ApiError) setErr(e)
      })
  }, [])

  useEffect(() => {
    if (!configured) return
    load()
  }, [configured, load, sourceKey])

  // The deck: the served order, shuffled when configured (the same
  // settings as the module's page).
  const deck = useMemo(
    () => (slides ? slideshowOrder(slides, settings.shuffle) : []),
    [slides, settings.shuffle],
  )

  const current = deck.length > 0 ? deck[index % deck.length] : null

  // The forward preload (the module's page's): the upcoming window's
  // slides fetch in the background while the current one shows; the
  // hook decides the active slide's src (the preloaded blob when it is
  // local, the route URL otherwise — on demand, as before the preload).
  const preloadedSrc = useSlideshowPreload(deck, index, deck.length)

  // A new slide's media has not decoded yet (a fresh element per
  // slide, keyed by the slide's id, reports its load below). The hold
  // resets only when the current slide's identity changes: a re-fetch
  // that keeps the showing slide's id preserves the element — which
  // then emits no new load — so its (released) hold must stay released.
  useEffect(() => {
    setMediaReady(false)
  }, [current?.id])

  // The slide's progression (the module's page's shared clock, see
  // useSlideshowAdvance): a photo cycles at the configured interval
  // (held until its media decodes — exactly as before this change);
  // a video rides its natural duration — the card advances when the
  // video finishes playing (its ended event; a short video does not
  // wait out the interval, a long one is not cut off at it), with the
  // bounded safety net that skips a video that cannot play or stalls,
  // so a broken stream never freezes the deck.
  useSlideshowAdvance({
    count: deck.length,
    intervalMs: Math.max(1, settings.interval_seconds) * 1000,
    slideId: current?.id ?? null,
    kind: current?.kind ?? null,
    mediaReady,
    videoRef,
    // The page's reload re-arm signal — the widget has no reload control,
    // so a constant (its progression re-arms only with the slide).
    rearm: 0,
    onAdvance: () => setIndex((i) => (i + 1) % deck.length),
  })

  const sourceName = settings.source === 'album' ? 'selected album' : 'library'

  return (
    <Widget moduleLabel="Immich" title="Slideshow" onOpen={onOpenImmich}>
      {!configured ? (
        <Note>
          Set the Immich server address in Settings → Modules → Immich.
        </Note>
      ) : err ? (
        <Note err={err} />
      ) : current === null ? (
        slides === null ? (
          <p className="note">Loading your photos…</p>
        ) : (
          // The empty deck's note: the honest message when the
          // source's assets are all undecodable in the browser (the
          // deck's dropped counts), the generic "No … yet" when the
          // source has nothing at all.
          <p className="note">
            {emptyDeckNote(sourceName, settings.videos, dropped)}
          </p>
        )
      ) : (
        <div className="widget-slideshow">
          {current.kind === 'video' ? (
            <video
              key={current.id}
              ref={videoRef}
              className="widget-slideshow-img"
              src={preloadedSrc ?? current.url}
              muted
              autoPlay
              playsInline
              onCanPlay={() => setMediaReady(true)}
              onError={() => setMediaReady(true)}
              aria-label="Current Immich video"
            />
          ) : (
            <img
              key={current.id}
              className="widget-slideshow-img"
              src={preloadedSrc ?? current.url}
              onLoad={() => setMediaReady(true)}
              onError={() => setMediaReady(true)}
              alt="Current Immich photo"
            />
          )}
        </div>
      )}
    </Widget>
  )
}
