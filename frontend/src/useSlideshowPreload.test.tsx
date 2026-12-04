import { act, cleanup, render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ImmichSlide } from './api'
import { useSlideshowPreload } from './useSlideshowPreload'

// The photo cache's memory bound is overridden for this file (the
// bound is a constant; the eviction policy it feeds is the pure
// evictToBudget helper, tested separately in utils.test.ts). 10,000
// bytes with 4,096-byte photos: at most 2 fit (2x4,096 = 8,192 <=
// 10,000 < 3x4,096 = 12,288), so the bound's enforcement is
// observable.
vi.mock('./utils', async () => {
  const actual = await vi.importActual<typeof import('./utils')>('./utils')
  return { ...actual, PRELOAD_PHOTO_BUDGET_BYTES: 10_000 }
})

/** An n-photo deck: the route URLs are the slides' addresses. */
function photoDeck(n: number): ImmichSlide[] {
  return Array.from({ length: n }, (_, i) => ({
    id: `p${i + 1}`,
    url: `/api/immich/image/p${i + 1}`,
    kind: 'photo' as const,
  }))
}

/** The probe: the hook's decided src with the route-URL fallback,
 *  exactly how ImmichPage and ImmichWidget render the slide (the
 *  element is keyed by the slide id, so an index change remounts it). */
function Probe({ deck, index }: { deck: ImmichSlide[]; index: number }) {
  const src = useSlideshowPreload(deck, index, deck.length)
  const current = deck[index % deck.length]
  return (
    <img
      key={current.id}
      src={src ?? current.url}
      alt={current.id}
      data-testid="slide"
    />
  )
}

const slideSrc = () =>
  document.querySelector<HTMLImageElement>('[data-testid=slide]')?.src

// jsdom has no URL.createObjectURL (the browser does): the proxy keeps
// the real URL constructor and swaps in spies for the object-URL pair
// (the hook turns a landed photo into an object URL).
function stubObjectUrls() {
  const seq = { n: 0 }
  const createSpy = vi.fn(() => {
    seq.n += 1
    return `blob:mock-${seq.n}`
  })
  const revokeSpy = vi.fn()
  const OrigURL = globalThis.URL
  vi.stubGlobal(
    'URL',
    new Proxy(OrigURL, {
      get(target, key) {
        if (key === 'createObjectURL') return createSpy
        if (key === 'revokeObjectURL') return revokeSpy
        return Reflect.get(target, key)
      },
    }),
  )
  return { createSpy, revokeSpy }
}

/** One macrotask turn: let the settled fetches run through the
 *  hook's cache. */
const settle = async () => {
  await act(async () => {
    await new Promise((r) => setTimeout(r, 0))
  })
}

describe('useSlideshowPreload', () => {
  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  describe('the decided src tracks the commit (fm-1)', () => {
    it('renders the new slide route URL on an index change, never the previous slide src', () => {
      // No preload ever lands (the fetches stay pending): every
      // decision is the route URL, and the commit where the index
      // changes must show the NEW slide's route URL — the pre-change
      // behavior for that commit, never the previous slide's src.
      vi.stubGlobal(
        'fetch',
        vi.fn(() => new Promise<unknown>(() => {})),
      )
      const deck = photoDeck(4)
      const origin = window.location.origin
      let index = 0
      const { rerender } = render(<Probe deck={deck} index={index} />)
      expect(slideSrc()).toBe(`${origin}/api/immich/image/p1`)

      for (const want of ['p2', 'p3', 'p4']) {
        index += 1
        rerender(<Probe deck={deck} index={index} />)
        expect(slideSrc()).toBe(`${origin}/api/immich/image/${want}`)
      }
    })

    it('decides the preloaded blob in the activation commit and never shows a landed blob for another slide', async () => {
      // p2 is preloaded while p1 shows: the blob lands before p2
      // becomes active.
      stubObjectUrls()
      const blob = new Blob([new Uint8Array(128)], { type: 'image/jpeg' })
      vi.stubGlobal(
        'fetch',
        vi.fn(async (url: string) =>
          url.includes('/p2')
            ? { ok: true, blob: async () => blob }
            : new Promise<unknown>(() => {}),
        ),
      )
      const deck = photoDeck(4)
      let index = 0
      const { rerender } = render(<Probe deck={deck} index={index} />)
      await settle()

      // p2 becomes active: the element renders p2's BLOB url in the
      // same commit (the preloaded photo is already local — the
      // instant transition).
      index = 1
      rerender(<Probe deck={deck} index={index} />)
      const blobSrc = slideSrc()
      expect(blobSrc).toMatch(/^blob:/)

      // p3 (not preloaded) becomes active: the route URL — never p2's
      // blob (the stale-decision bug would have shown p2's src here).
      index = 2
      rerender(<Probe deck={deck} index={index} />)
      expect(slideSrc()).toBe(`${window.location.origin}/api/immich/image/p3`)

      // Back to p2: the blob decision stands (no re-fetch — the
      // decision is kept per slide).
      index = 1
      rerender(<Probe deck={deck} index={index} />)
      expect(slideSrc()).toBe(blobSrc)
    })
  })

  describe('the photo memory bound includes the incoming entry (fm-2)', () => {
    it('evicts after the insert so the resident total stays within the bound', async () => {
      const fetchMock = vi.fn(async () => ({
        ok: true,
        blob: async () => new Blob([new Uint8Array(4_096)]),
      }))
      vi.stubGlobal('fetch', fetchMock as unknown as typeof fetch)
      const { createSpy, revokeSpy } = stubObjectUrls()

      const deck = photoDeck(5)
      let index = 0
      const { rerender, unmount } = render(<Probe deck={deck} index={index} />)
      // Walk the deck: each step preloads the forward window and the
      // bound is re-enforced after every insert (the incoming photo
      // counts against it — 3x4,096 = 12,288 must not become
      // resident when the bound is 10,000).
      for (let step = 0; step < 4; step++) {
        await settle()
        index += 1
        rerender(<Probe deck={deck} index={index} />)
      }
      await settle()

      const resident = createSpy.mock.calls.length - revokeSpy.mock.calls.length
      expect(resident).toBeLessThanOrEqual(2)
      unmount()
    })
  })

  describe('a blob decision is dead with its blob (fm-6)', () => {
    it('renders the route URL when the decision\'s blob has been evicted, never the revoked blob URL', async () => {
      // Staged fetches: each URL's preload settles only when the test
      // releases it, so the 4,096-byte photos land one at a time
      // against the 10,000-byte bound (at most 2 resident — the oldest
      // is evicted as the third lands).
      const pending = new Map<string, () => void>()
      const fetchMock = vi.fn(
        (input: RequestInfo | URL) =>
          new Promise<Response>((resolve) => {
            pending.set(String(input), () =>
              resolve({
                ok: true,
                blob: async () => new Blob([new Uint8Array(4_096)]),
              } as unknown as Response),
            )
          }),
      )
      vi.stubGlobal('fetch', fetchMock as unknown as typeof fetch)
      const { revokeSpy } = stubObjectUrls()
      const release = (part: string) => {
        for (const [u, r] of [...pending]) {
          if (u.includes(part)) {
            pending.delete(u)
            r()
          }
        }
      }

      const deck = photoDeck(5)
      const origin = window.location.origin
      let index = 1
      const { rerender } = render(<Probe deck={deck} index={index} />)

      // p3 preloaded while p2 shows; p3 becomes active WITH its blob
      // resident: the decision is p3's BLOB url (the instant
      // transition).
      release('/p3')
      await settle()
      index = 2
      rerender(<Probe deck={deck} index={index} />)
      const blobP3 = slideSrc()
      expect(blobP3).toMatch(/^blob:/)

      // p4 lands (both resident), then p5: the bound fits 2, so p3 —
      // the oldest — is evicted while p4 becomes active (p3's blob
      // decision now points at a REVOKED url).
      release('/p4')
      await settle()
      index = 3
      rerender(<Probe deck={deck} index={index} />)
      release('/p5')
      await settle()
      expect(revokeSpy).toHaveBeenCalledWith(blobP3)

      // Walk on: the deck cycles past p3 (its blob is re-fetched in
      // the background, left in flight — a landing would be a NEW,
      // live entry, not the revoked one).
      index = 4
      rerender(<Probe deck={deck} index={index} />)
      release('/p1')
      await settle()
      index = 0
      rerender(<Probe deck={deck} index={index} />)
      release('/p2')
      await settle()
      index = 1
      rerender(<Probe deck={deck} index={index} />)

      // Back to p3: the decision for the REVOKED blob must not reach
      // the screen — the rendered src is p3's ROUTE url (the pre-change
      // on-demand fetch), never the revoked blob url (the element
      // would fail to load and the slide would show blank).
      index = 2
      rerender(<Probe deck={deck} index={index} />)
      expect(slideSrc()).toBe(`${origin}/api/immich/image/p3`)
      expect(slideSrc()).not.toBe(blobP3)
    })
  })
})
