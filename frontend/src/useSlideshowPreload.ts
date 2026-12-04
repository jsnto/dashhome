import { useCallback, useEffect, useRef } from 'react'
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
 * as before the preload), and videos as a head fetch of the slide's
 * route (in the original media source it starts and caches the
 * server-side transcode's growing file even after the head fetch ends;
 * in the transcoded media source it is a slice of the server's
 * pre-generated playback MP4 — either way the slide's activation
 * buffers the video element's own fetch from the head, so playback
 * starts promptly).
 *
 * A preload failure or timeout never blocks, delays, or corrupts the
 * current slide — it degrades to the on-demand fetch (the pre-preload
 * behavior). The hook returns the slide's src for display, decided in
 * the render (the commit) where the slide is active: the preloaded
 * photo's object URL when it is local (the instant transition), the
 * slide's route URL otherwise (on demand, exactly the pre-change
 * behavior for that commit). The decision is kept per slide id and
 * stands for the slide's show (no mid-show swap — a blob that lands
 * after activation is used the next time the slide appears); a
 * decision whose blob has been evicted (its object URL revoked) is
 * dead with the blob and falls back to the slide's route URL (the
 * pre-change on-demand fetch); the commit where the index changes
 * always renders the NEW slide's src, never the previous slide's.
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
  // slide; the server holds the growing file and the cache in the
  // original media source, the pre-generated playback MP4 in the
  // transcoded media source).
  const videosRef = useRef<Set<string>>(new Set())
  // The in-flight preload fetches (aborted on unmount — a leaving
  // page drops its preloads).
  const inflightRef = useRef<Map<string, InFlight>>(new Map())
  // The per-slide src decisions (id -> the src decided in the commit
  // the slide became active, with the url it was decided for: a url
  // change for the id re-decides). A render-time decision — no
  // post-commit state lag, so an index change renders the new slide's
  // src, never the previous slide's.
  const decisionsRef = useRef<Map<string, { url: string; src: string }>>(
    new Map(),
  )
  // The active slide's id (the eviction's protected entry — the slide
  // on screen is never dropped out from under the element showing it).
  const activeIdRef = useRef<string | null>(null)

  const current = count > 0 ? deck[index % count] : null
  activeIdRef.current = current?.id ?? null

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
      activeIdRef.current,
    )
    if (drop.length === 0) return
    for (const id of drop) {
      const e = photosRef.current.get(id)
      if (!e) continue
      photosRef.current.delete(id)
      photosBytesRef.current -= e.bytes
      URL.revokeObjectURL(e.objectUrl)
      // The decision is dead with its blob (a revoked URL would blank
      // the slide at its next show): the slide fetches on demand at
      // activation, exactly as before the preload.
      decisionsRef.current.delete(id)
    }
    const dropped = new Set(drop)
    orderRef.current = orderRef.current.filter((id) => !dropped.has(id))
  }, [])

  // A photo preload: fetch the slide's route into the object-URL cache
  // (under the bound). A failure or the deadline's abort leaves nothing
  // behind — the slide fetches on demand at activation. The bound is
  // enforced AFTER the new entry is added (the incoming photo counts
  // against it — the resident total stays within the bound).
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
        const objectUrl = URL.createObjectURL(blob)
        photosRef.current.set(id, { objectUrl, bytes: blob.size })
        orderRef.current = [...orderRef.current, id]
        photosBytesRef.current += blob.size
        // Evict after the insert: the bound holds including the
        // incoming entry (the newest entry is the last eviction
        // candidate, so it survives when the budget allows).
        evict()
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
  // the first bytes). In the original media source the backend starts
  // (or keeps running) the transcode and serves the growing file — the
  // head lands in the per-asset cache there; in the transcoded media
  // source it answers a slice of the server's pre-generated playback
  // MP4. Either way the slide's activation buffers the video element's
  // own fetch from the head — playback starts promptly. The head is
  // drained and discarded (the server holds it; the element's fetch
  // re-reads it at activation).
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

  // The active slide's src, decided in this render (the commit where
  // the slide is active): the preloaded blob if it is local then (the
  // instant transition — decided here, so the index change never
  // renders the previous slide's src), the route URL otherwise (on
  // demand, exactly the pre-change behavior for that commit). The
  // decision stands for the slide's show (no mid-show swap); a url
  // change for the id re-decides (the element must load the new
  // address); a decision whose blob no longer lives in the cache (its
  // object URL revoked — evicted) re-decides to the route URL.
  if (!current) return null
  const prev = decisionsRef.current.get(current.id)
  if (prev && prev.url !== current.url) decisionsRef.current.delete(current.id)
  let decision = decisionsRef.current.get(current.id)
  if (
    decision &&
    decision.src !== current.url &&
    photosRef.current.get(current.id)?.objectUrl !== decision.src
  ) {
    // A blob decision stands only while its blob is live in the cache
    // (a revoked URL would fail the element's load and show the slide
    // blank); a dead one re-decides to the route URL — a LIVING blob
    // decision still stands (no mid-show swap).
    decisionsRef.current.delete(current.id)
    decision = { url: current.url, src: current.url }
    decisionsRef.current.set(current.id, decision)
  }
  if (!decision) {
    decision = {
      url: current.url,
      src: photosRef.current.get(current.id)?.objectUrl ?? current.url,
    }
    decisionsRef.current.set(current.id, decision)
  }
  return decision.src
}
