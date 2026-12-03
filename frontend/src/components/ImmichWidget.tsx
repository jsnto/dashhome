import { useCallback, useEffect, useMemo, useState } from 'react'
import { ApiError, api, type ImmichSlide } from '../api'
import type { EffectiveImmichSettings } from '../types'
import { slideshowOrder } from '../utils'
import Note from './Note'
import Widget from './Widget'

/**
 * The Immich module's dashboard-home widget: the slideshow under the same
 * settings as the module's page (the configured source, interval,
 * shuffle, and videos) in a quick-view card — a video slide plays inline
 * where a photo shows (muted, inline). The whole card is the shortcut to
 * the module's page.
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

  // Cycle a slide at the configured interval (a single-slide deck has
  // nothing to cycle to).
  useEffect(() => {
    if (deck.length < 2) return
    const iv = setInterval(
      () => setIndex((i) => (i + 1) % deck.length),
      Math.max(1, settings.interval_seconds) * 1000,
    )
    return () => clearInterval(iv)
  }, [deck.length, settings.interval_seconds])

  const current = deck.length > 0 ? deck[index % deck.length] : null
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
              src={current.url}
              muted
              autoPlay
              playsInline
              aria-label="Current Immich video"
            />
          ) : (
            <img
              key={current.id}
              className="widget-slideshow-img"
              src={current.url}
              alt="Current Immich photo"
            />
          )}
        </div>
      )}
    </Widget>
  )
}
