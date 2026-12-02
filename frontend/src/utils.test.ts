import { describe, expect, it } from 'vitest'
import {
  dayKey,
  fmtWhen,
  haTileLabel,
  haTileState,
  isHATileId,
  nextHATileId,
  normalizeHATiles,
  tileName,
  upcomingEvents,
} from './utils'
import type { ApiEvent } from './types'

describe('normalizeHATiles', () => {
  it('keeps valid tiles and drops malformed ones (id, entity, kind)', () => {
    const out = normalizeHATiles([
      { id: 'ha-livingroom', entity: 'light.living_room', kind: 'button' },
      { id: 'ha-temp', entity: 'sensor.living_room_temperature', kind: 'visual', label: 'Temp' },
      { id: 'nope', entity: 'light.x', kind: 'button' }, // bad id shape
      { id: 'ha-a', entity: '', kind: 'button' }, // empty entity
      { id: 'ha-b', entity: 'light.x', kind: 'explode' }, // bad kind
      { id: 'ha-c', entity: 'light.x' }, // missing kind
      'garbage',
      { id: 'ha-livingroom', entity: 'light.other', kind: 'visual' }, // duplicate id
    ])
    expect(out).toEqual([
      { id: 'ha-livingroom', entity: 'light.living_room', kind: 'button' },
      { id: 'ha-temp', entity: 'sensor.living_room_temperature', kind: 'visual', label: 'Temp' },
    ])
  })

  it('is a no-op on non-list input', () => {
    expect(normalizeHATiles(undefined)).toEqual([])
    expect(normalizeHATiles({})).toEqual([])
  })
})

describe('isHATileId / haTileLabel / haTileState / tileName / nextHATileId', () => {
  it('recognizes the ha- id shape', () => {
    expect(isHATileId('ha-livingroom')).toBe(true)
    expect(isHATileId('ha-1a')).toBe(true)
    expect(isHATileId('calendar')).toBe(false)
    expect(isHATileId('HA-x')).toBe(false)
    expect(isHATileId('ha-' + 'a'.repeat(17))).toBe(false)
  })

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
