import type { ApiEvent, HABoardTile, LegacyViews } from './types'

/**
 * The Home Assistant tile rules (the web's copy of the server's rules —
 * backend/config is the source of truth). The shared board-layout vectors
 * in frontend/test-fixtures/board-layout/ pin the HA tile-ID rules
 * (ha-tiles.json); the Go and Android suites assert them.
 */

/** A valid Home Assistant tile id: "ha-" + 1–16 lowercase alphanumerics. */
const HA_TILE_ID = /^ha-[a-z0-9]{1,16}$/

function isHABoardTile(t: unknown): t is HABoardTile {
  if (typeof t !== 'object' || t === null) return false
  const o = t as Record<string, unknown>
  if (typeof o.id !== 'string' || !HA_TILE_ID.test(o.id)) return false
  if (typeof o.entity !== 'string' || o.entity.trim() === '') return false
  if (o.kind !== 'button' && o.kind !== 'visual') return false
  if (o.label !== undefined && typeof o.label !== 'string') return false
  return true
}

/** Repair a raw ha_tiles list: valid entries only, duplicate ids deduped (first wins). */
export function normalizeHATiles(raw: unknown): HABoardTile[] {
  if (!Array.isArray(raw)) return []
  const seen = new Set<string>()
  const out: HABoardTile[] = []
  for (const t of raw) {
    if (!isHABoardTile(t) || seen.has(t.id)) continue
    seen.add(t.id)
    out.push({
      id: t.id,
      entity: t.entity,
      ...(typeof t.label === 'string' && t.label !== '' ? { label: t.label } : {}),
      kind: t.kind,
    })
  }
  return out
}

export function isHATileId(id: string): boolean {
  return HA_TILE_ID.test(id)
}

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
