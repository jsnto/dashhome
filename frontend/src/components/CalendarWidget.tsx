import { useCallback, useEffect, useState } from 'react'
import { ApiError, api } from '../api'
import type { ApiEvent } from '../types'
import { fmtWhen, upcomingEvents } from '../utils'
import { onRefreshSeconds } from '../refreshBus'
import Note from './Note'
import Widget from './Widget'

/** The range the quick view loads: from today, the next two weeks. */
function widgetRange(): { start: string; end: string } {
  const t = new Date()
  const p = (n: number) => String(n).padStart(2, '0')
  const d = (x: Date) =>
    `${x.getFullYear()}-${p(x.getMonth() + 1)}-${p(x.getDate())}`
  const end = new Date(t.getFullYear(), t.getMonth(), t.getDate() + 14)
  return { start: d(t), end: d(end) }
}

const MAX_ROWS = 5

/**
 * The Calendar module's dashboard-home widget: a quick view of the next
 * events from the configured calendars (all calendars, today through two
 * weeks ahead, past events dropped). Polls on the board's configured
 * interval; a new interval saved in settings re-arms the timer through
 * the refresh bus, without a reload. The module's page keeps the full
 * calendar view.
 */
export default function CalendarWidget({
  refreshSeconds,
  onOpenCalendar,
}: {
  refreshSeconds: number
  onOpenCalendar: () => void
}) {
  const [events, setEvents] = useState<ApiEvent[]>([])
  const [err, setErr] = useState<ApiError | null>(null)
  const [loading, setLoading] = useState(true)
  // The effective polling interval: the board's configured value,
  // re-armed live when settings save a new one (the refresh bus).
  const [seconds, setSeconds] = useState(refreshSeconds)
  useEffect(() => setSeconds(refreshSeconds), [refreshSeconds])

  const load = useCallback(async () => {
    const range = widgetRange()
    api
      .getEvents(range.start, range.end)
      .then((ev) => {
        setEvents(ev)
        setErr(null)
      })
      .catch((e: unknown) => {
        if (e instanceof ApiError) setErr(e)
      })
      .finally(() => setLoading(false))
  }, [])

  useEffect(() => {
    load()
    const iv = setInterval(load, Math.max(5, seconds) * 1000)
    const off = onRefreshSeconds(setSeconds)
    return () => {
      clearInterval(iv)
      off()
    }
  }, [seconds, load])

  const range = widgetRange()
  const next = upcomingEvents(events, range.start, range.end).slice(0, MAX_ROWS)

  return (
    <Widget
      moduleLabel="Calendar"
      title="Upcoming events"
      actions={
        <button className="btn ghost small" onClick={onOpenCalendar}>
          Open calendar
        </button>
      }
    >
      {err ? (
        <Note err={err} />
      ) : loading ? (
        <p className="note">Loading events…</p>
      ) : next.length === 0 ? (
        <p className="note">Nothing coming up in the next two weeks.</p>
      ) : (
        <ul className="widget-events">
          {next.map((e) => (
            <li key={`${e.calendar_id}-${e.id}`} className="widget-event">
              <span
                className="widget-event-when"
                title={new Date(e.start).toLocaleString()}
              >
                {fmtWhen(e)}
              </span>
              <span className="widget-event-title">
                {e.summary || '(no title)'}
              </span>
              {e.calendar_label && (
                <span className="widget-event-cal">{e.calendar_label}</span>
              )}
            </li>
          ))}
        </ul>
      )}
    </Widget>
  )
}
