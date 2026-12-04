import { useCallback, useEffect, useRef, useState } from 'react'
import type { ImmichSlide } from './api'
import {
  PRELOAD_PHOTO_BUDGET_BYTES,
  PRELOAD_TIMEOUT_MS,
  PRELOAD_VIDEO_HEAD_BYTES,
  evictToBudget,
  preloadTargets,
} from './utils'

interface PhotoEntry {
  objectUrl: string
  bytes: number
}

interface InFlight {
  ac: AbortController
  timer: number
}

/**
 * The slideshow's forward preload: while the current slide shows, the
 * next window of upcoming slides is fetched in the background — photos
 * into an object-URL cache under a memory bound (a preloaded photo is
 * local, so its slide transitions instantly; when the bound is hit the
 * oldest entries are evicted and their slides fetch on demand, exactly
 * as before the preload), and videos as a head fetch of the backend's
 * growing file (the server-side transcode runs and is cached even
 * after the head fetch ends — the slide's activation buffers the video
 * element's own fetch from the head, so playback starts promptly).
 *
 * A preload failure or timeout never blocks, delays, or corrupts the
 * current slide — it degrades to the on-demand fetch (the pre-preload
 * behavior). The hook returns the slide's src for display: the
 * preloaded photo's object URL when the slide becomes active (already
 * local), the slide's route URL otherwise (on demand, as before). The
 * src is decided once when a slide becomes active (no mid-show swap),
 * so a blob that lands after activation is used the next time the
 * slide appears.
 */
export function useSlideshowPreload(
  deck: readonly ImmichSlide[],
  index: number,
  count: number,
): string | null {
  // The photo cache (insertion order — eviction is oldest first) and
  // its byte total (the memory bound's running tally).
  const photosRef = useRef<Map<string, PhotoEntry>>(new Map())
  const orderRef = useRef<string[]>([])
  const photosBytesRef = useRef(0)
  // The preloaded video ids (dedupe — the head fetch runs once per
  // slide; the server holds the growing file and the cache).
  const videosRef = useRef<Set<string>>(new Set())
  // The in-flight preload fetches (aborted on unmount — a leaving
  // page drops its preloads).
  const inflightRef = useRef<Map<string, InFlight>>(new Map())
  // The active slide's decided src (null = nothing decided yet).
  const [activeSrc, setActiveSrc] = useState<string | null>(null)
  // A render tick (unused directly — a landed photo blob bumps it so
  // the next active-slide decision sees the cache).
  const [, setTick] = useState(0)
  // The active slide's decision record (the src was decided for this
  // id + url — a blob decision stands; a url change re-decides).
  const decidedRef = useRef<{ id: string; url: string } | null>(null)

  const current = count > 0 ? deck[index % count] : null

  // Drop the photos evictToBudget names (the policy is the pure
  // helper; this applies it and revokes the object URLs).
  const evict = useCallback(() => {
    const bytes = new Map<string, number>()
    photosRef.current.forEach((e, id) => {
      bytes.set(id, e.bytes)
    })
    const drop = evictToBudget(
      orderRef.current,
      bytes,
      PRELOAD_PHOTO_BUDGET_BYTES,
      decidedRef.current?.id ?? null,
    )
    if (drop.length === 0) return
    for (const id of drop) {
      const e = photosRef.current.get(id)
      if (!e) continue
      photosRef.current.delete(id)
      photosBytesRef.current -= e.bytes
      URL.revokeObjectURL(e.objectUrl)
    }
    const dropped = new Set(drop)
    orderRef.current = orderRef.current.filter((id) => !dropped.has(id))
  }, [])

  // A photo preload: fetch the slide's route into the object-URL cache
  // (under the bound). A failure or the deadline's abort leaves nothing
  // behind — the slide fetches on demand at activation.
  const preloadPhoto = useCallback(
    async (id: string, url: string) => {
      if (photosRef.current.has(id) || inflightRef.current.has(id)) return
      const ac = new AbortController()
      const timer = window.setTimeout(() => ac.abort(), PRELOAD_TIMEOUT_MS)
      inflightRef.current.set(id, { ac, timer })
      try {
        const res = await fetch(url, { signal: ac.signal })
        if (!res.ok) return
        const blob = await res.blob()
        if (blob.size === 0) return
        evict()
        if (photosRef.current.has(id)) return
        const objectUrl = URL.createObjectURL(blob)
        photosRef.current.set(id, { objectUrl, bytes: blob.size })
        orderRef.current = [...orderRef.current, id]
        photosBytesRef.current += blob.size
        setTick((t) => t + 1)
      } catch {
        // A preload failure never blocks: on demand at activation.
      } finally {
        window.clearTimeout(timer)
        inflightRef.current.delete(id)
      }
    },
    [evict],
  )

  // A video preload: the head fetch of the slide's route (a Range on
  // the first bytes). The backend starts (or keeps running) the
  // transcode and serves the growing file; the head lands in the
  // per-asset cache there, and the slide's activation buffers the
  // video element's own fetch from it — playback starts promptly. The
  // head is drained and discarded (the server holds it; the element's
  // fetch re-reads it at activation).
  const preloadVideo = useCallback(async (id: string, url: string) => {
    if (videosRef.current.has(id) || inflightRef.current.has(id)) return
    const ac = new AbortController()
    const timer = window.setTimeout(() => ac.abort(), PRELOAD_TIMEOUT_MS)
    inflightRef.current.set(id, { ac, timer })
    try {
      const res = await fetch(url, {
        headers: { Range: `bytes=0-${PRELOAD_VIDEO_HEAD_BYTES - 1}` },
        signal: ac.signal,
      })
      if (res.ok || res.status === 206) {
        await res.arrayBuffer()
        videosRef.current.add(id)
      }
    } catch {
      // A preload failure never blocks: on demand at activation.
      videosRef.current.delete(id)
    } finally {
      window.clearTimeout(timer)
      inflightRef.current.delete(id)
    }
  }, [])

  // The forward window: preload the upcoming slides in the background.
  // Re-runs as the deck or the active slide changes; an already-cached
  // (or in-flight) slide is not re-fetched.
  useEffect(() => {
    if (count < 2) return
    for (const t of preloadTargets(deck, index)) {
      if (t.kind === 'photo') void preloadPhoto(t.id, t.url)
      else void preloadVideo(t.id, t.url)
    }
  }, [deck, index, count, preloadPhoto, preloadVideo])

  // The active slide's src, decided when the slide becomes active:
  // the preloaded blob if it is local (the instant transition), the
  // route URL otherwise (on demand, as before the preload). A blob
  // decision stands (no mid-show swap — the media already showing is
  // not swapped for a blob that lands after activation); a url change
  // for the showing id re-decides (the element must load the new
  // address).
  useEffect(() => {
    const id = current?.id
    if (!id) {
      decidedRef.current = null
      setActiveSrc(null)
      return
    }
    const entry = photosRef.current.get(id)
    if (entry) {
      if (decidedRef.current?.id !== id) {
        decidedRef.current = { id, url: current.url }
        setActiveSrc(entry.objectUrl)
      }
      return
    }
    if (decidedRef.current?.id === id && decidedRef.current.url === current.url)
      return
    decidedRef.current = { id, url: current.url }
    setActiveSrc(current.url)
  }, [current?.id, current?.url])

  // Unmount: abort the in-flight preloads and revoke the object URLs.
  useEffect(() => {
    const inflight = inflightRef.current
    const photos = photosRef.current
    return () => {
      inflight.forEach(({ ac, timer }) => {
        window.clearTimeout(timer)
        ac.abort()
      })
      inflight.clear()
      photos.forEach((e) => URL.revokeObjectURL(e.objectUrl))
      photos.clear()
      orderRef.current = []
      photosBytesRef.current = 0
    }
  }, [])

  return activeSrc
}
