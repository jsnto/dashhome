import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { useEffect, useRef, useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  VIDEO_END_MARGIN_MS,
  VIDEO_READY_GRACE_MS,
  VIDEO_STALL_MS,
  useSlideshowAdvance,
} from './useSlideshowAdvance'

/**
 * The probe: a slideshow deck driven by the progression hook exactly the
 * way ImmichPage and ImmichWidget drive it — the active slide's element
 * (keyed by the slide, so an advance remounts it) reports its load (the
 * hold's release), and the hook reads the element's duration and play
 * position for the safety net. A step (automatic or otherwise) moves the
 * deck forward, as the components' onAdvance does; the optional step
 * control drives a MANUAL step (the arrows' and keys' action) exactly as
 * the components' step() does; the optional re-arm control drives the
 * page's Reload (a re-fetch that keeps the showing slide) exactly as the
 * page's reload counter re-arms the progression.
 */
function Probe({
  count = 3,
  intervalMs = 2_000,
  kind = 'video',
  kinds,
  onAdvance,
  step,
  rearm,
}: {
  count?: number
  intervalMs?: number
  kind?: 'photo' | 'video'
  /** Per-slide kinds (a mixed deck, as the components serve — a photo
   *  rides the interval, a video its natural end); the kind prop applies
   *  to every slide when this is not given. */
  kinds?: Array<'photo' | 'video'>
  onAdvance: () => void
  /** The manual step control (the test drives a manual navigation
   *  through it, as the components' arrows and keys do). */
  step?: { current: (() => void) | null }
  /** The re-arm control (the test drives the page's Reload through it —
   *  the counter the page passes as the progression's re-arm signal). */
  rearm?: { current: (() => void) | null }
}) {
  const [index, setIndex] = useState(0)
  const [rearmSignal, setRearmSignal] = useState(0)
  const slideId = `s${index}`
  const slideKind = kinds ? kinds[index % count] : kind
  const videoRef = useRef<HTMLVideoElement>(null)
  const [mediaReady, setMediaReady] = useState(false)
  // A new slide's media has not decoded yet (the hold resets with the
  // slide, as in the components).
  useEffect(() => {
    setMediaReady(false)
  }, [index])
  if (step) {
    step.current = () => setIndex((i) => (i + 1) % count)
  }
  if (rearm) {
    rearm.current = () => setRearmSignal((n) => n + 1)
  }
  useSlideshowAdvance({
    count,
    intervalMs,
    slideId,
    kind: slideKind,
    mediaReady,
    videoRef,
    rearm: rearmSignal,
    onAdvance: () => {
      onAdvance()
      setIndex((i) => (i + 1) % count)
    },
  })
  return slideKind === 'video' ? (
    <video
      key={slideId}
      ref={videoRef}
      data-testid="slide"
      muted
      autoPlay
      playsInline
      onCanPlay={() => setMediaReady(true)}
      onError={() => setMediaReady(true)}
    />
  ) : (
    <img
      key={slideId}
      data-testid="slide"
      onLoad={() => setMediaReady(true)}
      onError={() => setMediaReady(true)}
      alt="probe"
    />
  )
}

/** The active slide's media element (the probe shows one at a time). */
const slide = () =>
  document.querySelector<HTMLMediaElement>('[data-testid=slide]')

/** One fake-time window: let the hooks' timers run. */
const tick = async (ms: number) =>
  act(async () => {
    await vi.advanceTimersByTime(ms)
  })

describe('useSlideshowAdvance', () => {
  afterEach(() => {
    cleanup()
    vi.useRealTimers()
  })

  describe('a photo rides the interval (the existing behavior stands)', () => {
    it('advances at the interval, held until the media loads', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="photo" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      const img = slide()
      expect(img?.tagName).toBe('IMG')

      // The hold: the media has not loaded — the interval elapses, the
      // deck does not move (the hold the board has always had).
      await tick(2_000)
      expect(n).toBe(0)

      // It loads: the interval counts the slide's time on screen — each
      // slide's element reports its own load (a fresh element per slide,
      // as in the components).
      fireEvent.load(img!)
      await tick(2_000)
      expect(n).toBe(1)
      fireEvent.load(slide()!)
      await tick(2_000)
      expect(n).toBe(2)
    })

    it('skips a photo whose media errors (the hold releases, the interval runs)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="photo" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      fireEvent.error(slide()!)
      await tick(2_000)
      expect(n).toBe(1)
    })
  })

  describe('a video rides its natural duration (the interval never governs it)', () => {
    it('advances on its natural end — a short video does not wait out the clock', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      const v = slide()!
      // A 1s clip (shorter than the 2s interval): its metadata is in by
      // can-play, and it ends before the interval would.
      Object.defineProperty(v, 'duration', { value: 1, configurable: true })
      fireEvent(v, new Event('canplay'))

      // It ends at its natural end (before the interval): the deck
      // advances on the ended event.
      await tick(1_000)
      fireEvent(v, new Event('ended'))
      expect(n).toBe(1)

      // The interval clock never fired for the video (the old rhythm
      // would have advanced at the interval regardless of the end).
      await tick(2_000)
      expect(n).toBe(1)
    })

    it('plays a long video past the interval to its natural end (the clock never cuts it off)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      const v = slide()!
      // A 30s clip (the old cut-off was the 2s interval): it plays on.
      Object.defineProperty(v, 'duration', { value: 30, configurable: true })
      fireEvent(v, new Event('canplay'))

      // The old cut-off passes — the video is still playing, the deck
      // does not move (the interval no longer advances a video).
      await tick(2_500)
      expect(n).toBe(0)

      // The stream plays (the play position advances — the stall watch
      // resets on each advance of it), and the video ends at its natural
      // end: the deck advances, well past the old cut-off.
      for (let s = 3; s < 30; s += 3) {
        v.currentTime = s
        await tick(3_000)
      }
      expect(n).toBe(0)
      fireEvent(v, new Event('ended'))
      expect(n).toBe(1)
    })

    it('holds a video until it can play (the whole interval elapses without skipping it)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      const v = slide()!
      // The media is still loading (a first-time transcode): the hold
      // stands — the interval elapses, the slide does not move (no
      // skipped, unplayed video slide).
      await tick(2_500)
      expect(n).toBe(0)
      Object.defineProperty(v, 'duration', { value: 5, configurable: true })
      fireEvent(v, new Event('canplay'))
      await tick(2_000)
      expect(n).toBe(0)
      fireEvent(v, new Event('ended'))
      expect(n).toBe(1)
    })
  })

  describe('the safety net (a broken video never freezes the deck)', () => {
    it('skips a video whose media never becomes ready (a dead stream — the bounded hold)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      // No can-play, no error: the stream is dead. The hold is bounded
      // (the grace) — the deck advances after it, not after the video's
      // (nonexistent) end.
      await tick(VIDEO_READY_GRACE_MS - 1_000)
      expect(n).toBe(0)
      await tick(2_000)
      expect(n).toBe(1)
    })

    it('gives a revisit to a once-dead video a fresh ready grace (the deck cycled back to it)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe
          intervalMs={2_000}
          kinds={['video', 'photo', 'photo']}
          onAdvance={() => (n += 1)}
        />,
      )
      // The first visit: the video's stream is dead (no can-play), and
      // the deck is skipped at the end of the grace …
      await tick(VIDEO_READY_GRACE_MS + 1_000)
      expect(n).toBe(1)

      // …the deck cycles on (the photos ride the interval) and back to
      // the same video slide …
      fireEvent.load(slide()!)
      await tick(2_000)
      expect(n).toBe(2)
      fireEvent.load(slide()!)
      await tick(2_000)
      expect(n).toBe(3)

      // …a fresh element for the revisit, the media still loading: the
      // ready grace is fresh (it counts from this activation) — the
      // first ticks hold the slide, not the first visit's (long-elapsed)
      // grace …
      await tick(5_000)
      expect(n).toBe(3)

      // …and a stream that can now play (the background preparation
      // finished while the deck cycled) plays: the slide advances on its
      // natural end.
      const v = slide()!
      Object.defineProperty(v, 'duration', { value: 5, configurable: true })
      fireEvent(v, new Event('canplay'))
      await tick(1_000)
      fireEvent(v, new Event('ended'))
      expect(n).toBe(4)
    })

    it('gives a manually-stepped-back video a fresh ready grace (manual navigation re-activates the slide)', async () => {
      vi.useFakeTimers()
      let n = 0
      const step: { current: (() => void) | null } = { current: null }
      render(
        <Probe
          intervalMs={2_000}
          kinds={['video', 'photo', 'photo']}
          onAdvance={() => (n += 1)}
          step={step}
        />,
      )
      // The first visit: the video's stream is dead, and the deck is
      // skipped at the end of the grace (to the next slide) …
      await tick(VIDEO_READY_GRACE_MS + 1_000)
      expect(n).toBe(1)

      // …and manual navigation (the arrows' action) cycles the deck back
      // to the same slide (past the photos, which never loaded) …
      act(() => {
        step.current!()
      })
      act(() => {
        step.current!()
      })
      // …a fresh element, the media still loading: the grace is fresh —
      // the first ticks hold the slide, not the first visit's (long-
      // elapsed) grace …
      await tick(5_000)
      expect(n).toBe(1)

      // …and a stream that can now play plays (a healed slide is not
      // skipped unplayed for the lifetime of the page).
      const v = slide()!
      Object.defineProperty(v, 'duration', { value: 5, configurable: true })
      fireEvent(v, new Event('canplay'))
      await tick(1_000)
      fireEvent(v, new Event('ended'))
      expect(n).toBe(2)
    })

    it('skips a video whose media errors at once (an undecodable slide — the deck moves on)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      // The media cannot decode: the slide is skipped at once (not held
      // for the grace, not skipped unplayed at the interval) — and the
      // skip fires exactly once for the slide.
      fireEvent.error(slide()!)
      expect(n).toBe(1)
      await tick(5_000)
      expect(n).toBe(1)
    })

    it('skips a stalled video past its play-position stillness (a stuck stream, a known duration)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      const v = slide()!
      // A 60s clip whose stream dies early: it can play, the position
      // reaches 5s and holds there (the stream is dead — the ended event
      // never comes).
      Object.defineProperty(v, 'duration', { value: 60, configurable: true })
      fireEvent(v, new Event('canplay'))
      v.currentTime = 5
      await tick(1_000)
      // The stillness accumulates: at the bound, the deck advances (well
      // before the duration net — 60s plus the margin).
      await tick(VIDEO_STALL_MS - 1_000)
      expect(n).toBe(0)
      await tick(2_000)
      expect(n).toBe(1)
    })

    it('skips a stalled video whose duration is unknown (the stillness bound carries it)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      const v = slide()!
      // No duration (jsdom's NaN — a stream whose metadata never fully
      // loads): the duration net cannot apply, the stillness bound is
      // the net.
      expect(Number.isFinite(v.duration)).toBe(false)
      fireEvent(v, new Event('canplay'))
      await tick(VIDEO_STALL_MS + 1_000)
      expect(n).toBe(1)
      await tick(10_000)
      expect(n).toBe(1)
    })

    it('skips a ready video past its known duration plus the margin (a stream that crawls without ending)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      const v = slide()!
      // A 5s clip whose stream crawls (the play position advances —
      // slowly — so the stall watch resets on every advance of it), but
      // cannot reach its end.
      Object.defineProperty(v, 'duration', { value: 5, configurable: true })
      fireEvent(v, new Event('canplay'))
      for (let s = 1; s <= 12; s += 1) {
        v.currentTime = s / 10
        await tick(1_000)
      }
      expect(n).toBe(0)
      // Past the known duration plus the margin (5s + 10s = 15s), the
      // net skips it (the stall watch alone would not — the position
      // still moves, if slowly).
      await tick(5_000)
      expect(n).toBe(1)
    })

    it('skips a ready video whose stream trickles below real time (the position creeps on every tick, the end never comes)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      const v = slide()!
      // A 5s clip whose stream trickles: it can play, and the play
      // position creeps forward a little on EVERY tick (0.2x real time)
      // — the stall watch (stillness) resets on every creep, but the end
      // never comes (the stream never finalizes).
      Object.defineProperty(v, 'duration', { value: 5, configurable: true })
      fireEvent(v, new Event('canplay'))
      for (let t = 1; t <= 15; t += 1) {
        v.currentTime = 0.2 * t
        await tick(1_000)
        expect(n).toBe(0)
      }
      // The hard deadline — the known duration plus the margin, from the
      // first ready tick (5s + 10s = 15s) — skips the slide even though
      // the position is still creeping (the stall watch never accumulated
      // — it is reset on every creep).
      v.currentTime = 0.2 * 16
      await tick(1_000)
      expect(n).toBe(1)
      // The skip fires exactly once.
      await tick(10_000)
      expect(n).toBe(1)
    })

    it('advances a slide at most once (its end and its nets agree in the same beat)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      const v = slide()!
      Object.defineProperty(v, 'duration', { value: 30, configurable: true })
      fireEvent(v, new Event('canplay'))
      // The stream holds at its end (the position reaches the duration
      // and stops — the ended event is the advance that is due) …
      v.currentTime = 30
      await tick(29_000)
      expect(n).toBe(0)
      // …and it fires, in the same beat the stillness bound would pass:
      // the advance is once per slide — the deck steps, not skips ahead.
      fireEvent(v, new Event('ended'))
      expect(n).toBe(1)
      await tick(5_000)
      expect(n).toBe(1)
    })

    it('a stepped-to slide re-arms the progression (manual navigation wins; the leaving slide is torn down)', async () => {
      vi.useFakeTimers()
      let n = 0
      const step: { current: (() => void) | null } = { current: null }
      render(
        <Probe
          kind="video"
          intervalMs={2_000}
          onAdvance={() => (n += 1)}
          step={step}
        />,
      )
      const v0 = slide()!
      // The first slide's stream stalls (its net is arming).
      Object.defineProperty(v0, 'duration', { value: 60, configurable: true })
      fireEvent(v0, new Event('canplay'))
      v0.currentTime = 5
      await tick(1_000)

      // Manual navigation steps the deck to the next slide (a new slide
      // id): the leaving slide's net is torn down — it does not fire
      // later — and the new slide's progression stands on its own.
      act(() => {
        step.current!()
      })
      const v1 = slide()!
      expect(v1).not.toBe(v0)
      // The new slide plays on, healthy (its position advances — its
      // nets stay quiet in this window, its duration is long) …
      Object.defineProperty(v1, 'duration', { value: 120, configurable: true })
      fireEvent(v1, new Event('canplay'))
      for (let s = 1; s <= 40; s += 1) {
        v1.currentTime = s
        await tick(1_000)
      }
      // …well past the leaving slide's stall bound (it must NOT have
      // fired for the stepped-away slide): the deck has not moved.
      expect(n).toBe(0)
      // …and the new slide advances on its own natural end.
      fireEvent(v1, new Event('ended'))
      expect(n).toBe(1)
    })

    it('tears the progression down on unmount (no advance after the deck leaves)', async () => {
      vi.useFakeTimers()
      let n = 0
      const { unmount } = render(
        <Probe kind="video" intervalMs={2_000} onAdvance={() => (n += 1)} />,
      )
      unmount()
      await tick(VIDEO_READY_GRACE_MS + VIDEO_STALL_MS + VIDEO_END_MARGIN_MS)
      expect(n).toBe(0)
    })

    it('a single-slide deck never advances (nothing to advance to)', async () => {
      vi.useFakeTimers()
      let n = 0
      render(
        <Probe
          count={1}
          kind="video"
          intervalMs={2_000}
          onAdvance={() => (n += 1)}
        />,
      )
      const v = slide()!
      Object.defineProperty(v, 'duration', { value: 5, configurable: true })
      fireEvent(v, new Event('canplay'))
      fireEvent(v, new Event('ended'))
      await tick(VIDEO_READY_GRACE_MS + 1_000)
      expect(n).toBe(0)
    })
  })

  describe('a re-arm (the page\'s reload) re-arms the progression for the showing slide', () => {
    it('gives a reloaded photo slide a fresh interval (the clock and the bar restart together)', async () => {
      vi.useFakeTimers()
      let n = 0
      const rearm: { current: (() => void) | null } = { current: null }
      render(
        <Probe
          kind="photo"
          intervalMs={2_000}
          onAdvance={() => (n += 1)}
          rearm={rearm}
        />,
      )
      const img = slide()
      fireEvent.load(img!)
      // Partway through the interval, a reload (the caption\'s Reload —
      // the same slide stays showing): the clock re-arms with it …
      await tick(1_500)
      act(() => {
        rearm.current!()
      })
      // …the first interval elapses without advancing (the original clock
      // would have fired at the interval) …
      await tick(1_500)
      expect(n).toBe(0)
      // …and the slide advances at the end of its fresh interval.
      await tick(1_000)
      expect(n).toBe(1)
    })

    it('gives a reloaded video slide a fresh ready grace (not the first activation\'s)', async () => {
      vi.useFakeTimers()
      let n = 0
      const rearm: { current: (() => void) | null } = { current: null }
      render(
        <Probe
          kind="video"
          intervalMs={2_000}
          onAdvance={() => (n += 1)}
          rearm={rearm}
        />,
      )
      // The stream is dead (no can-play). Partway through the grace, a
      // reload (the same slide stays showing): the grace re-arms with it …
      await tick(VIDEO_READY_GRACE_MS - 1_000)
      act(() => {
        rearm.current!()
      })
      // …the first activation\'s grace is long past (the original schedule
      // would have skipped the slide now) — the deck holds …
      await tick(1_000)
      expect(n).toBe(0)
      // …and the slide is skipped only at the end of its fresh grace.
      await tick(VIDEO_READY_GRACE_MS + 1_000)
      expect(n).toBe(1)
    })
  })

  describe('the bounds are what the completion record states', () => {
    it('exports the exact bounds (the grace, the margin, the stillness)', async () => {
      expect(VIDEO_READY_GRACE_MS).toBe(60_000)
      expect(VIDEO_END_MARGIN_MS).toBe(10_000)
      expect(VIDEO_STALL_MS).toBe(30_000)
    })
  })
})
