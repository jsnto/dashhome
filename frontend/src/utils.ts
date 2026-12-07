import type {
  ApiBoard,
  ApiEvent,
  EffectiveImmichSettings,
  HABoardTile,
  LegacyViews,
} from './types'

/** The display label for an HA tile: the tile's label (non-blank), else
 *  the entity's own label, else the entity id. */
export function haTileLabel(tile: HABoardTile, entity: { label?: string } | null): string {
  if (tile.label && tile.label.trim() !== '') return tile.label.trim()
  if (entity?.label) return entity.label
  return tile.entity
}

/** The display name of an HA tile (the shared tileName contract: the web
 *  and Android copies of the server's label rule). */
export function tileName(id: string, views: Pick<LegacyViews, 'ha_tiles'>): string {
  const t = views.ha_tiles?.find((x) => x.id === id)
  return t ? (t.label || t.entity) : id
}

/** The next free Home Assistant tile id (ha-1, ha-2, …): the smallest
 *  "ha-" + n not already in the list. The server side is
 *  config.nextHATileID; the first-free rule is pinned by the shared
 *  vectors (frontend/test-fixtures/board-layout/ha-tiles.json, asserted
 *  by the Go and Android suites). */
export function nextHATileId(tiles: HABoardTile[]): string {
  const used = new Set(tiles.map((t) => t.id))
  for (let n = 1; ; n++) {
    const id = `ha-${n}`
    if (!used.has(id)) return id
  }
}

/** The human state for an HA tile: ON/OFF when that is the vocabulary, else the raw state. */
export function haTileState(state: string): string {
  if (state === 'on' || state === 'off') return state.toUpperCase()
  return state
}

/** The day key (local Y-M-D) for a date. */
export function dayKey(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

/** Start–end times for a timed event, or "All day" for all-day events. */
export function fmtWhen(e: { start: string; end: string; all_day: boolean }): string {
  if (e.all_day) {
    return 'All day'
  }
  const t = (d: Date) => d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })
  return `${t(new Date(e.start))} – ${t(new Date(e.end))}`
}

/**
 * Upcoming events: when the loaded range includes today, events that
 * already ended before today drop out (navigated-to past months list
 * their full month instead). All-day ends are exclusive dates (end date
 * = last real day + 1) that the backend emits as midnight, so the
 * all-day branch compares in date space (zero-padded date prefix vs.
 * local today), not wall-clock time: a wall-clock compare shifts with
 * the browser's timezone. Timed events carry explicit offsets, so they
 * compare as absolute times.
 */
export function upcomingEvents(
  events: ApiEvent[],
  rangeStart: string,
  rangeEnd: string,
): ApiEvent[] {
  const t = new Date()
  const todayStart = new Date(t.getFullYear(), t.getMonth(), t.getDate())
  const todayDate = `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, '0')}-${String(t.getDate()).padStart(2, '0')}`
  const rs = new Date(rangeStart + 'T00:00:00')
  const re = new Date(rangeEnd + 'T23:59:59')
  const includesToday = todayStart >= rs && todayStart <= re
  if (!includesToday) return events
  return events.filter((e) => (e.all_day ? e.end.slice(0, 10) > todayDate : new Date(e.end) >= todayStart))
}

/** The home-lab Immich server's base URL: the default the module's
 *  settings resolve to when no address is stored (an empty stored address
 *  — or an absent section — uses the home-lab server; an explicit address
 *  always wins). */
export const DEFAULT_IMMICH_URL = 'http://10.10.20.210:2283'

/**
 * The effective Immich module settings: the stored board.immich with the
 * documented defaults filled in (an absent or partial section, or an
 * empty address, resolves to the home-lab default address; the source
 * defaults to all photos and videos, the media source to the server's
 * pre-generated versions (transcoded), eight seconds, shuffle on, and the
 * videos mix on; an album source without its id repairs to all photos and
 * videos).
 */
export function effectiveImmichSettings(
  board: Pick<ApiBoard, 'immich'>,
): EffectiveImmichSettings {
  const s = board.immich
  const interval =
    typeof s?.interval_seconds === 'number' && s.interval_seconds >= 2 && s.interval_seconds <= 600
      ? s.interval_seconds
      : 8
  const url = typeof s?.url === 'string' && s.url.trim() !== '' ? s.url.trim() : DEFAULT_IMMICH_URL
  const albumId = typeof s?.album_id === 'string' ? s.album_id.trim() : ''
  const album = s?.source === 'album' && albumId !== ''
  return {
    url,
    source: album ? 'album' : 'all',
    album_id: album ? albumId : '',
    // The media source defaults to the server's pre-generated versions
    // (transcoded): a stored "original" is a deliberate pick, and an
    // absent or unknown value repairs to the default.
    media_source: s?.media_source === 'original' ? 'original' : 'transcoded',
    interval_seconds: interval,
    shuffle: s?.shuffle !== false,
    videos: s?.videos !== false,
  }
}

/**
 * The slideshow deck's order: as served (the server's most-recent order)
 * or shuffled (a Fisher–Yates pass with the provided rng, so tests are
 * deterministic). Returns a new list; the input is not mutated.
 */
export function slideshowOrder<T>(
  slides: readonly T[],
  shuffle: boolean,
  rng: () => number = Math.random,
): T[] {
  const deck = [...slides]
  if (!shuffle) return deck
  for (let i = deck.length - 1; i > 0; i--) {
    const j = Math.floor(rng() * (i + 1))
    ;[deck[i], deck[j]] = [deck[j], deck[i]]
  }
  return deck
}

/**
 * The empty deck's note (the module's page and dashboard-home widget
 * share it): when the deck is empty, the honest message if the source's
 * assets are all undecodable in the browser (the deck's dropped counts
 * — the source has photos or videos, none the viewer can show), the
 * generic "No … yet" when the source has nothing at all.
 */
export function emptyDeckNote(
  sourceName: string,
  videos: boolean,
  dropped: { photos: number; videos: number } | null,
): string {
  const p = dropped?.photos ?? 0
  const v = dropped?.videos ?? 0
  if (p > 0 && v > 0) {
    return `The ${sourceName} has photos and videos, but none in a format your browser can show.`
  }
  if (p > 0) return `The ${sourceName} has photos, but none in a format your browser can show.`
  if (v > 0) return `The ${sourceName} has videos, but none in a format your browser can show.`
  return `No ${videos ? 'photos or videos' : 'images'} in the ${sourceName} yet.`
}

// --- The slideshow's forward preload -----------------------------------

/** The preload's forward window: the number of upcoming slides the
 *  slideshow fetches in the background while the current one shows
 *  (small by design — the photo budget below is the binding bound, and
 *  the active slide's own fetch always wins). */
export const PRELOAD_WINDOW = 3

/** The preloaded-photo cache's memory bound (the bytes held in JS
 *  memory as object URLs — a preloaded photo is local, so its slide
 *  transitions instantly): 48 MiB holds a window of the board's
 *  full-size photos with room to slide. When the bound is hit the
 *  oldest preloaded photos are evicted (honest degradation — the
 *  evicted slide fetches on demand at activation, as before the
 *  preload). */
export const PRELOAD_PHOTO_BUDGET_BYTES = 48 * 1024 * 1024

/** The video preload's head fetch: the first bytes of the slide's video
 *  (in the original media source the backend's growing file — the
 *  transcode runs and is cached server-side; in the transcoded media
 *  source a slice of the server's pre-generated playback MP4; the
 *  slide's activation buffers the video element's own fetch from
 *  there). 2 MiB of head is well past the first frames. */
export const PRELOAD_VIDEO_HEAD_BYTES = 2 * 1024 * 1024

/** The preload's deadline (ms): a preload fetch that has not finished
 *  by then is aborted — a preload must never block, delay, or corrupt
 *  the current slide; a stalled one degrades to the on-demand fetch at
 *  activation. */
export const PRELOAD_TIMEOUT_MS = 30_000

/** One slide of the preload window (its deck index, id, kind, and the
 *  dashboard route to fetch). */
export interface PreloadTarget {
  index: number
  id: string
  kind: 'photo' | 'video'
  url: string
}

/**
 * The slideshow's forward preload window: the next `window` slides
 * after `current` (cyclic, in deck order), never the current slide
 * itself. A deck with no other slides yields nothing. Returns new
 * entries; the deck is not mutated.
 */
export function preloadTargets<T extends { id: string; kind?: string; url: string }>(
  deck: readonly T[],
  current: number,
  window = PRELOAD_WINDOW,
): PreloadTarget[] {
  const count = deck.length
  if (count < 2 || window < 1) return []
  const seen = new Set<string>([deck[current % count]?.id])
  const out: PreloadTarget[] = []
  for (let step = 1; step <= window; step++) {
    const index = (current + step) % count
    const s = deck[index]
    if (!s || seen.has(s.id)) continue
    seen.add(s.id)
    out.push({
      index,
      id: s.id,
      kind: s.kind === 'video' ? 'video' : 'photo',
      url: s.url,
    })
  }
  return out
}

/**
 * The preload cache's eviction, oldest first (insertion order — the
 * least recently added yields; the slide currently showing is never
 * evicted — the element is showing it, evicting it only saves memory
 * for what is coming). Returns the ids to drop so the cache's `total`
 * bytes fall to the bound (honest degradation: a dropped photo's slide
 * fetches on demand at activation). A pure helper (the hook applies
 * the drops) so the policy is testable without the DOM.
 */
export function evictToBudget(
  order: readonly string[],
  bytes: ReadonlyMap<string, number>,
  bound: number,
  protect: string | null,
): string[] {
  let total = 0
  bytes.forEach((n) => {
    total += n
  })
  if (total <= bound) return []
  const drop: string[] = []
  for (const id of order) {
    if (total <= bound) break
    if (id === protect) continue
    const n = bytes.get(id)
    if (n === undefined) continue
    total -= n
    drop.push(id)
  }
  return drop
}
