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
 * defaults to all photos and videos, eight seconds, shuffle on, and the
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
