import { useCallback, useEffect, useMemo, useState } from 'react'
import { ApiError, api, type ImmichSlide } from '../api'
import type { EffectiveImmichSettings } from '../types'
import { slideshowOrder } from '../utils'
import Note from './Note'

/**
 * The Immich module's page: the full-screen slideshow — the configured
 * source's images (all of the library's, or one album's), cycled at the
 * configured interval, the order shuffled on every load when shuffle is
 * on. Clicking the image or the arrows moves a slide; the deck loads from
 * the backend (GET /api/immich/slideshow, under the module's settings),
 * and each image loads through the dashboard's own image route
 * (/api/immich/image/…) — the backend streams it from the Immich server
 * (presenting the API key if set), so the key never reaches the browser.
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
  const [err, setErr] = useState<ApiError | null>(null)
  const [index, setIndex] = useState(0)
  const [reloads, setReloads] = useState(0)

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
        if (e instanceof ApiError) {
          setErr(e)
          setSlides(null)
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

  // Advance a slide at the configured interval (a single-slide deck has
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
        <p className="note">No images in the {sourceName} yet.</p>
      ) : (
        <figure className="slideshow" aria-label="Immich slideshow">
          <button
            type="button"
            className="slideshow-img-btn"
            onClick={() => setIndex((i) => (i + 1) % deck.length)}
            aria-label="Advance to the next image"
          >
            <img
              key={current!.id}
              className="slideshow-img"
              src={current!.url}
              alt={
                current!.created_at
                  ? `Photo from ${current!.created_at}`
                  : 'Photo'
              }
            />
          </button>
          <figcaption className="slideshow-caption">
            <button
              type="button"
              className="btn ghost small"
              onClick={() =>
                setIndex((i) => (i - 1 + deck.length) % deck.length)
              }
            >
              Previous
            </button>
            <span className="slideshow-count">
              {(index % deck.length) + 1} / {deck.length}
            </span>
            {current!.created_at ? (
              <span className="slideshow-date">
                {new Date(current!.created_at).toLocaleDateString()}
              </span>
            ) : null}
            <button
              type="button"
              className="btn ghost small"
              onClick={() => setIndex((i) => (i + 1) % deck.length)}
            >
              Next
            </button>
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
