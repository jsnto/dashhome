import { useCallback, useEffect, useMemo, useState } from 'react'
import { ApiError, api, type ImmichSlide } from '../api'
import type { EffectiveImmichSettings } from '../types'
import { slideshowOrder } from '../utils'
import { useSlideshowPreload } from '../useSlideshowPreload'
import Note from './Note'
import Widget from './Widget'

/**
 * The Immich module's dashboard-home widget: the slideshow under the same
 * settings as the module's page (the configured source, interval,
 * shuffle, and videos) in a quick-view card — a video slide plays inline
 * where a photo shows (muted, inline; the card holds on a slide until
 * its media can play, a first-time video transcode among them in the
 * original media source; the
 * module's page's forward preload runs here too — the next window of
 * slides fetches in the background while the current one shows). The
 * whole card is the shortcut to the module's page.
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
  const [err, setErr] = useState<ApiError | null>(null)
  const [index, setIndex] = useState(0)
  // The current slide's media has decoded (the photo loaded, or the
  // video reached can-play): the card holds a slide until it is
  // actually showing (see the module's page for the why).
  const [mediaReady, setMediaReady] = useState(false)

  // The source's identity: a change (address or album) re-fetches the
  // deck (the interval and shuffle do not change which images load).
  const sourceKey = `${settings.url}|${settings.source}|${settings.album_id ?? ''}`

  const load = useCallback(() => {
    setErr(null)
    api
      .getImmichSlides()
      .then((s) => {
        setSlides(s)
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

  // Cycle a slide at the configured interval (a single-slide deck has
  // nothing to cycle to), re-arming on every slide once its media has
  // decoded — the interval counts the slide's time on screen.
  useEffect(() => {
    if (deck.length < 2 || !mediaReady) return
    const iv = setInterval(
      () => setIndex((i) => (i + 1) % deck.length),
      Math.max(1, settings.interval_seconds) * 1000,
    )
    return () => clearInterval(iv)
  }, [deck.length, settings.interval_seconds, index, mediaReady])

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
          <p className="note">
            No {settings.videos ? 'photos or videos' : 'images'} in the{' '}
            {sourceName} yet.
          </p>
        )
      ) : (
        <div className="widget-slideshow">
          {current.kind === 'video' ? (
            <video
              key={current.id}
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
