import { useEffect, useRef, type RefObject } from 'react'

/**
 * The slideshow's slide progression — the page's and the widget's shared
 * clock (one rule, one safety net, in one place):
 *
 * A PHOTO slide (and a slide whose kind is unknown, rendered as a photo)
 * is shown for the configured interval, held until its media has decoded
 * (the timer waits for the mediaReady the element reports — the hold the
 * board has always had for a first-load or a first-time transcode). The
 * interval clock advances a photo exactly as before this change.
 *
 * A VIDEO slide rides its natural duration instead: it advances when the
 * video finishes playing (the element's ended event) — a video shorter
 * than the interval advances when it ends (it does not wait out the
 * clock), and a video longer than the interval keeps playing to its end
 * (the interval clock never cuts it off). The interval never advances a
 * video.
 *
 * A video that cannot play or stalls never fires ended, so a broken
 * stream must not freeze the deck forever — the video slide carries a
 * bounded safety net (the slide is skipped — the deck moves on, as the
 * error handling does for undecodable media):
 * - a slide whose media never becomes ready (a dead stream, a stuck
 *   background preparation) is skipped VIDEO_READY_GRACE_MS after the
 *   slide became active — the preparation keeps running in the
 *   background, so the slide plays when the deck cycles back to it;
 * - a slide whose media errors (it cannot decode) is skipped at once;
 * - a READY slide that never reaches its end is skipped VIDEO_END_MARGIN_MS
 *   after its known duration (a stalled or trickling stream with a finite
 *   duration — a healthy video ends at its duration, so the margin is
 *   pure slack);
 * - a READY slide whose play position has not advanced for VIDEO_STALL_MS
 *   (a stuck stream — the bound that applies when the duration is
 *   unknown or infinite, where the duration net cannot apply) is skipped.
 *
 * Manual navigation always wins: a stepped-to slide is a new slide (a new
 * id re-arms the progression), the leaving slide's listeners and timers
 * are torn down with it, and a slide advances at most once (its end and
 * its nets can agree in the same beat — the first one takes, the rest
 * are no-ops).
 */

/** A video slide whose media never becomes ready (a dead stream, a stuck
 *  preparation) is skipped this long after the slide becomes active. */
export const VIDEO_READY_GRACE_MS = 60_000

/** A ready video that never reaches its end is skipped this much after
 *  its known duration (its end plus this margin). */
export const VIDEO_END_MARGIN_MS = 10_000

/** A ready video whose play position stops advancing is skipped after
 *  this long of stillness (the stuck-stream bound — it also covers a
 *  stalled video whose duration is unknown). */
export const VIDEO_STALL_MS = 30_000

/** The safety net's sampling cadence (the tick reads the element's
 *  readiness, duration, and play position; the bounds above resolve
 *  within this). */
const STALL_TICK_MS = 1_000

export interface SlideshowAdvanceOptions {
  /** The deck's length (a single-slide deck has nothing to advance to —
   *  no timer runs for it, as before this change). */
  count: number
  /** The configured interval in milliseconds (a photo's advance; the
   *  progress bar's photo fill mirrors it). */
  intervalMs: number
  /** The active slide's id (the progression re-arms with it — manual
   *  navigation steps to a new id and so always wins; null when the deck
   *  is empty). */
  slideId: string | null
  /** The active slide's kind ("video" rides its natural end; "photo" —
   *  or unknown — rides the interval). */
  kind: 'photo' | 'video' | null
  /** The active slide's media has decoded (the hold released by the
   *  element's load/can-play, or its error). */
  mediaReady: boolean
  /** The active slide's video element (null while a photo shows — the
   *  safety net reads the element's duration and play position from it). */
  videoRef: RefObject<HTMLVideoElement | null>
  /** The re-arm signal (the page's reload counter): a change re-arms the
   *  progression for the showing slide — a fresh interval for a photo,
   *  a fresh safety-net window for a video — as the progress bar re-arms
   *  with it (the widget passes a constant; it has no reload control). */
  rearm: number
  /** Advance to the next slide (the component's forward step — called at
   *  most once per slide, by whichever of the end and the nets fires
   *  first). */
  onAdvance: () => void
}

export function useSlideshowAdvance({
  count,
  intervalMs,
  slideId,
  kind,
  mediaReady,
  videoRef,
  rearm,
  onAdvance,
}: SlideshowAdvanceOptions) {
  // The latest advance, called through the ref (the element's listeners
  // and the tick outlive re-renders — a stale closure would step the deck
  // with a stale count).
  const advanceRef = useRef(onAdvance)
  advanceRef.current = onAdvance
  // The last activation this effect ran for (the slide's id and the re-arm
  // signal at it). A change to either is a NEW activation: the deck cycled
  // back to a slide (or a manual step landed on it) — the grace counts from
  // this activation, so a revisit gets the full grace again, not the first
  // visit's — or a re-arm kept the showing slide (the page's reload), which
  // re-arms the safety net as the progress bar re-arms with it. Kept across
  // the effect's re-runs for the same activation (a mediaReady flip re-runs
  // it — the grace must not restart when the media becomes ready).
  const lastActivationRef = useRef<{ id: string | null; rearm: number }>({
    id: null,
    rearm: 0,
  })
  // The active slide's activation time (the ready grace counts from the
  // slide becoming active, not from its media becoming ready).
  const startedAtRef = useRef(0)

  useEffect(() => {
    if (count < 2 || !slideId) return

    const last = lastActivationRef.current
    if (last.id !== slideId || last.rearm !== rearm) {
      lastActivationRef.current = { id: slideId, rearm }
      startedAtRef.current = Date.now()
    }

    if (kind !== 'video') {
      // A photo (or an unknown kind, rendered as one): the configured
      // interval, held until the media has decoded — the interval counts
      // the slide's time on screen, exactly as before this change (a
      // slide that cannot play yet is not on screen). A re-arm re-runs
      // the effect and so restarts the interval, as the bar restarts.
      if (!mediaReady) return
      const iv = window.setInterval(() => advanceRef.current(), intervalMs)
      return () => window.clearInterval(iv)
    }

    // A video: its natural end advances the deck (the interval clock never
    // does), with the bounded safety net for a video that never ends.
    const startedAt = startedAtRef.current
    let fired = false
    const advance = () => {
      if (fired) return
      fired = true
      advanceRef.current()
    }

    // The natural end — the advance this change is for (a short video
    // does not wait out the interval; a long one plays through it) — and
    // the undecodable slide (its error skips it, as the error handling
    // moves the deck past a broken slide).
    const onEnded = () => advance()
    const onError = () => advance()
    const el = videoRef.current
    el?.addEventListener('ended', onEnded)
    el?.addEventListener('error', onError)

    // The safety net's tick (a per-second sample — a stalled stream is
    // seen as a play position that stops advancing, including before it
    // ever moves: an autoplay that can never start stalls at zero).
    let lastTime = -1
    let stalledSince: number | null = null
    let readySince: number | null = null
    const tick = window.setInterval(() => {
      const v = videoRef.current
      if (!v) return
      const now = Date.now()
      if (!mediaReady) {
        // The hold: the media never became ready (a dead stream, a stuck
        // preparation) — the grace is counted from the slide's
        // activation, and the skip is the bounded version of the hold
        // (the preparation keeps running in the background; the slide
        // plays when the deck cycles back to it).
        if (now - startedAt >= VIDEO_READY_GRACE_MS) advance()
        return
      }
      if (readySince === null) {
        // The media became ready on this tick: the duration net counts
        // from here (a healthy video ends duration after it can play),
        // and the stall watch starts from the play position the element
        // holds now.
        readySince = now
        lastTime = v.currentTime
      }
      if (v.ended) return
      // The hard deadline, every ready tick (a stream that trickles
      // forward below real time keeps the stall watch resetting — the
      // duration is what bounds it): its end plus the margin has passed,
      // and the ended event never came — the stream is dead.
      if (
        Number.isFinite(v.duration) &&
        v.duration > 0 &&
        now - readySince >= v.duration * 1000 + VIDEO_END_MARGIN_MS
      ) {
        advance()
        return
      }
      if (v.currentTime > lastTime) {
        // The stream is moving (a buffer that refills within the bound
        // is not a stall): the stall watch resets.
        lastTime = v.currentTime
        stalledSince = null
        return
      }
      if (stalledSince === null) stalledSince = now
      // A stalled stream, any duration (an unknown or infinite duration
      // cannot carry the duration net — the stillness bound applies): the
      // play position has not moved for the stall bound.
      if (now - stalledSince >= VIDEO_STALL_MS) advance()
    }, STALL_TICK_MS)

    return () => {
      el?.removeEventListener('ended', onEnded)
      el?.removeEventListener('error', onError)
      window.clearInterval(tick)
    }
  }, [count, intervalMs, slideId, kind, mediaReady, videoRef, rearm])
}
