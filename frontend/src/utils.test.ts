import { describe, expect, it } from 'vitest'
import {
  DEFAULT_IMMICH_URL,
  PRELOAD_PHOTO_BUDGET_BYTES,
  PRELOAD_TIMEOUT_MS,
  PRELOAD_VIDEO_HEAD_BYTES,
  PRELOAD_WINDOW,
  dayKey,
  emptyDeckNote,
  effectiveImmichSettings,
  evictToBudget,
  fmtWhen,
  haTileLabel,
  haTileState,
  nextHATileId,
  preloadTargets,
  slideshowOrder,
  tileName,
  upcomingEvents,
} from './utils'
import type { ApiEvent } from './types'

describe('haTileLabel / haTileState / tileName / nextHATileId', () => {
  it('labels a tile from the tile label, else the entity label, else the entity id', () => {
    expect(haTileLabel({ id: 'ha-a', entity: 'light.x', kind: 'button' }, null)).toBe('light.x')
    expect(
      haTileLabel({ id: 'ha-a', entity: 'light.x', kind: 'button', label: 'Living room' }, null),
    ).toBe('Living room')
    expect(
      haTileLabel({ id: 'ha-a', entity: 'light.x', kind: 'button' }, { label: 'Front door' }),
    ).toBe('Front door')
    expect(
      haTileLabel(
        { id: 'ha-a', entity: 'light.x', kind: 'button', label: '  ' },
        { label: 'Front door' },
      ),
    ).toBe('Front door') // a blank label falls through
  })

  it('uppercases on/off states and passes everything else through', () => {
    expect(haTileState('on')).toBe('ON')
    expect(haTileState('off')).toBe('OFF')
    expect(haTileState('21.5')).toBe('21.5')
  })

  it('names a tile by its label, else its entity (the shared tileName contract)', () => {
    const views = {
      ha_tiles: [
        { id: 'ha-a', entity: 'light.x', kind: 'button' as const },
        { id: 'ha-b', entity: 'light.y', kind: 'button' as const, label: 'Kitchen' },
      ],
    }
    expect(tileName('ha-a', views)).toBe('light.x')
    expect(tileName('ha-b', views)).toBe('Kitchen')
    expect(tileName('ha-missing', views)).toBe('ha-missing')
  })

  it('assigns the smallest free ha-n id', () => {
    expect(nextHATileId([])).toBe('ha-1')
    expect(nextHATileId([{ id: 'ha-1', entity: 'a.b', kind: 'button' }])).toBe('ha-2')
    expect(
      nextHATileId([
        { id: 'ha-2', entity: 'a.b', kind: 'button' },
        { id: 'ha-4', entity: 'c.d', kind: 'button' },
      ]),
    ).toBe('ha-1')
    expect(
      nextHATileId([
        { id: 'ha-1', entity: 'a.b', kind: 'button' },
        { id: 'ha-2', entity: 'c.d', kind: 'button' },
      ]),
    ).toBe('ha-3')
  })
})

describe('dayKey / fmtWhen', () => {
  it('keys a day in local Y-M-D', () => {
    expect(dayKey(new Date(2026, 0, 5))).toBe('2026-01-05')
  })

  it('formats an all-day event as "All day"', () => {
    expect(fmtWhen({ start: '2026-01-05', end: '2026-01-06', all_day: true })).toBe('All day')
  })
})

describe('upcomingEvents', () => {
  const today = new Date()
  const d = (x: Date) => `${x.getFullYear()}-${String(x.getMonth() + 1).padStart(2, '0')}-${String(x.getDate()).padStart(2, '0')}`
  const ev = (partial: Partial<ApiEvent> & { start: string; end: string }): ApiEvent => ({
    id: 'e',
    summary: 'event',
    description: '',
    location: '',
    calendar_id: 'c',
    calendar_label: '',
    all_day: false,
    ...partial,
  })

  it('returns the full list when the range does not include today (navigated-to past month)', () => {
    const pastStart = new Date(today.getFullYear(), today.getMonth() - 2, 1)
    const pastEnd = new Date(today.getFullYear(), today.getMonth() - 2, 28)
    const events = [ev({ start: d(pastStart), end: d(pastEnd) })]
    expect(upcomingEvents(events, d(pastStart), d(pastEnd))).toEqual(events)
  })

  it('drops events that ended before today when the range includes today', () => {
    const past = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 3)
    const future = new Date(today.getFullYear(), today.getMonth(), today.getDate() + 3)
    const end = new Date(today.getFullYear(), today.getMonth(), today.getDate() + 14)
    const gone = ev({ start: d(past), end: d(past) })
    const staying = ev({ start: d(past), end: d(future) })
    expect(upcomingEvents([gone, staying], d(past), d(end))).toEqual([staying])
  })

  it('drops timed events that ended before today, keeps the rest', () => {
    const start = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 2, 0, 0)
    const end = new Date(today.getFullYear(), today.getMonth(), today.getDate() + 2, 23, 59)
    const doneYesterday = ev({
      start: new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1, 1, 0).toISOString(),
      end: new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1, 2, 0).toISOString(),
    })
    const endedEarlyToday = ev({
      start: new Date(today.getFullYear(), today.getMonth(), today.getDate(), 1, 0).toISOString(),
      end: new Date(today.getFullYear(), today.getMonth(), today.getDate(), 2, 0).toISOString(),
    })
    const laterToday = ev({
      start: new Date(today.getFullYear(), today.getMonth(), today.getDate() + 1, 1, 0).toISOString(),
      end: new Date(today.getFullYear(), today.getMonth(), today.getDate() + 1, 2, 0).toISOString(),
    })
    expect(upcomingEvents([doneYesterday, endedEarlyToday, laterToday], d(start), d(end))).toEqual([
      endedEarlyToday,
      laterToday,
    ])
  })

  it('keeps all-day events whose exclusive end date is after today', () => {
    const endExcl = new Date(today.getFullYear(), today.getMonth(), today.getDate() + 1)
    const start = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1)
    const end = new Date(today.getFullYear(), today.getMonth(), today.getDate() + 7)
    const todayAllDay = ev({ start: d(start), end: d(endExcl), all_day: true })
    expect(upcomingEvents([todayAllDay], d(start), d(end))).toEqual([todayAllDay])
  })
})

describe('effectiveImmichSettings', () => {
  it('fills the documented defaults for an absent or partial section', () => {
    // An absent section resolves to the home-lab default address (the
    // module is configured out of the box) and the media source to the
    // server's pre-generated versions (transcoded).
    expect(effectiveImmichSettings({ immich: null })).toEqual({
      url: DEFAULT_IMMICH_URL,
      source: 'all',
      album_id: '',
      media_source: 'transcoded',
      interval_seconds: 8,
      shuffle: true,
      videos: true,
    })
    expect(effectiveImmichSettings({ immich: { url: 'http://x:2283', source: 'all' } })).toEqual({
      url: 'http://x:2283',
      source: 'all',
      album_id: '',
      media_source: 'transcoded',
      interval_seconds: 8,
      shuffle: true,
      videos: true,
    })
  })

  it('resolves a blank stored address to the home-lab default (an explicit address wins)', () => {
    expect(
      effectiveImmichSettings({ immich: { url: '   ', source: 'all' } }),
    ).toMatchObject({ url: DEFAULT_IMMICH_URL })
    expect(
      effectiveImmichSettings({ immich: { url: 'http://other:2283', source: 'all' } }),
    ).toMatchObject({
      url: 'http://other:2283',
    })
  })

  it('keeps a stored section as-is (a value the settings UI saved)', () => {
    expect(
      effectiveImmichSettings({
        immich: { url: 'http://x:2283', source: 'album', album_id: 'a1', media_source: 'original', interval_seconds: 30, shuffle: false, videos: false },
      }),
    ).toEqual({ url: 'http://x:2283', source: 'album', album_id: 'a1', media_source: 'original', interval_seconds: 30, shuffle: false, videos: false })
  })

  it('repairs an absent or unknown stored media source to the default (transcoded)', () => {
    expect(
      effectiveImmichSettings({ immich: { url: 'http://x:2283', source: 'all' } }),
    ).toMatchObject({ media_source: 'transcoded' })
    expect(
      effectiveImmichSettings({ immich: { url: 'http://x:2283', source: 'all', media_source: 'bogus' as never } }),
    ).toMatchObject({ media_source: 'transcoded' })
    expect(
      effectiveImmichSettings({ immich: { url: 'http://x:2283', source: 'all', media_source: 'transcoded' } }),
    ).toMatchObject({ media_source: 'transcoded' })
    expect(
      effectiveImmichSettings({ immich: { url: 'http://x:2283', source: 'all', media_source: 'original' } }),
    ).toMatchObject({ media_source: 'original' })
  })

  it('repairs an out-of-bounds stored interval to the default', () => {
    expect(
      effectiveImmichSettings({ immich: { url: 'http://x:2283', source: 'all', interval_seconds: 9000 } }),
    ).toMatchObject({ interval_seconds: 8, shuffle: true })
  })

  it('repairs an album source without its id to all photos and videos', () => {
    expect(
      effectiveImmichSettings({ immich: { url: 'http://x:2283', source: 'album' } }),
    ).toMatchObject({ source: 'all', album_id: '' })
    expect(
      effectiveImmichSettings({ immich: { url: 'http://x:2283', source: 'album', album_id: '   ' } }),
    ).toMatchObject({ source: 'all', album_id: '' })
  })
})

describe('slideshowOrder', () => {
  it('returns the served order as a new list when shuffle is off', () => {
    const input = ['a', 'b', 'c']
    const out = slideshowOrder(input, false)
    expect(out).toEqual(['a', 'b', 'c'])
    expect(out).not.toBe(input)
  })

  it('shuffles with the provided rng (deterministic in tests)', () => {
    // rng = 0.5: i=2 → j=floor(0.5*3)=1 (swap b,c), i=1 → j=floor(0.5*2)=1
    // (swap with itself). ['a','b','c'] → ['a','c','b'].
    const out = slideshowOrder(['a', 'b', 'c'], true, () => 0.5)
    expect(out).toEqual(['a', 'c', 'b'])
  })

  it('is a permutation for a fixed rng and never mutates the input', () => {
    const input = [1, 2, 3, 4, 5]
    const out = slideshowOrder(input, true, () => 0.25)
    expect([...out].sort((a, b) => a - b)).toEqual(input)
    expect(input).toEqual([1, 2, 3, 4, 5])
  })
})

describe('emptyDeckNote', () => {
  it('says the source has photos the browser cannot show (the honest case)', () => {
    expect(emptyDeckNote('library', true, { photos: 3, videos: 0 })).toBe(
      'The library has photos, but none in a format your browser can show.',
    )
    expect(emptyDeckNote('selected album', false, { photos: 1, videos: 0 })).toBe(
      'The selected album has photos, but none in a format your browser can show.',
    )
  })

  it('says the source has videos the browser cannot show (videos on)', () => {
    expect(emptyDeckNote('library', true, { photos: 0, videos: 2 })).toBe(
      'The library has videos, but none in a format your browser can show.',
    )
  })

  it('covers photos and videos together', () => {
    expect(emptyDeckNote('library', true, { photos: 1, videos: 1 })).toBe(
      'The library has photos and videos, but none in a format your browser can show.',
    )
  })

  it('keeps the generic "No … yet" when the source has nothing at all', () => {
    expect(emptyDeckNote('library', true, { photos: 0, videos: 0 })).toBe(
      'No photos or videos in the library yet.',
    )
    expect(emptyDeckNote('library', false, { photos: 0, videos: 0 })).toBe(
      'No images in the library yet.',
    )
    // No answer yet (a not-yet-fetched deck): the generic note, not a
    // crash.
    expect(emptyDeckNote('selected album', true, null)).toBe(
      'No photos or videos in the selected album yet.',
    )
  })
})

describe('preloadTargets', () => {
  const deck = [
    { id: 'a', kind: 'photo', url: '/api/immich/image/a' },
    { id: 'b', kind: 'video', url: '/api/immich/video/b' },
    { id: 'c', kind: 'photo', url: '/api/immich/image/c' },
    { id: 'd', kind: 'photo', url: '/api/immich/image/d' },
    { id: 'e', kind: 'video', url: '/api/immich/video/e' },
  ]

  it('takes the next window of slides after the current (cyclic, never the current)', () => {
    const out = preloadTargets(deck, 0)
    expect(out.map((t) => t.id)).toEqual(['b', 'c', 'd'])
    expect(out[0]).toEqual({
      index: 1,
      id: 'b',
      kind: 'video',
      url: '/api/immich/video/b',
    })
  })

  it('wraps the end of the deck and skips duplicates (a small deck targets every other slide)', () => {
    const out = preloadTargets(deck, 4)
    expect(out.map((t) => t.id)).toEqual(['a', 'b', 'c'])
    const tiny = preloadTargets(deck.slice(0, 2), 0)
    expect(tiny.map((t) => t.id)).toEqual(['b'])
  })

  it('honors a custom window and a kindless slide (a photo by default)', () => {
    const out = preloadTargets(deck, 0, 1)
    expect(out.map((t) => t.id)).toEqual(['b'])
    const kindless = preloadTargets([{ id: 'x', url: '/u' }, { id: 'y', url: '/v' }], 0)
    expect(kindless[0].kind).toBe('photo')
  })

  it('yields nothing for a single-slide deck or an empty window', () => {
    expect(preloadTargets(deck.slice(0, 1), 0)).toEqual([])
    expect(preloadTargets(deck, 0, 0)).toEqual([])
  })
})

describe('evictToBudget', () => {
  it('drops the oldest entries until the cache fits the bound (honest degradation)', () => {
    const bytes = new Map([
      ['a', 30],
      ['b', 30],
      ['c', 30],
    ])
    // 90 bytes over a 50-byte bound: the two oldest (a, b) go.
    expect(evictToBudget(['a', 'b', 'c'], bytes, 50, null)).toEqual(['a', 'b'])
  })

  it('never evicts the protected slide (the one currently showing)', () => {
    const bytes = new Map([
      ['a', 30],
      ['b', 40],
    ])
    // b is protected: a goes, b stays over the bound.
    expect(evictToBudget(['a', 'b'], bytes, 50, 'b')).toEqual(['a'])
  })

  it('drops nothing when the cache is under the bound', () => {
    const bytes = new Map([
      ['a', 20],
      ['b', 20],
    ])
    expect(evictToBudget(['a', 'b'], bytes, 50, null)).toEqual([])
  })
})

describe('the preload constants', () => {
  it('are the pinned preload contract: a 3-slide window, a 48 MiB photo bound, a 2 MiB video head, and a 30 s deadline', () => {
    // The intent pins the forward preload window and its caps: the
    // next 3 slides, photos into a 48 MiB object-URL cache (the memory
    // bound), videos as a 2 MiB head fetch, and a 30 s deadline that
    // degrades a stalled preload to the on-demand fetch.
    expect(PRELOAD_WINDOW).toBe(3)
    expect(PRELOAD_PHOTO_BUDGET_BYTES).toBe(48 * 1024 * 1024)
    expect(PRELOAD_VIDEO_HEAD_BYTES).toBe(2 * 1024 * 1024)
    expect(PRELOAD_TIMEOUT_MS).toBe(30_000)
  })
})
