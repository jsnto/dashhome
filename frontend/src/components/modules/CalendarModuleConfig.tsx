import { useState, type FormEvent } from 'react'
import { ApiError, api } from '../../api'
import type { ApiBoard, ApiConfig, CalendarMode } from '../../types'

/**
 * The Calendar module's configuration (Settings → Modules → Calendar):
 * how the module's page renders (board.views.calendar_mode — carried over
 * from the board file's calendar tile mode, saved through the existing
 * board-views endpoint) and which calendars the module shows
 * (board.calendars, the configured list; empty = every calendar visible
 * to the credentials).
 */
export default function CalendarModuleConfig({
  cfg,
  busy,
  onBoard,
}: {
  cfg: ApiConfig
  busy: boolean
  onBoard?: (board: ApiBoard) => void
}) {
  const mode: CalendarMode =
    cfg.board.views?.calendar_mode === 'schedule' ? 'schedule' : 'month'
  const calendars = cfg.board.calendars ?? []
  // The component's own saves are in flight (the `busy` prop only tracks
  // the modules-section save): a full-list save must not issue while its
  // own previous one is still pending (it would be built from the same
  // stale board and last-write-wins would drop it).
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [calId, setCalId] = useState('')
  const [calLabel, setCalLabel] = useState('')

  const setMode = (m: CalendarMode) => {
    if (busy || saving || m === mode) return
    setErr(null)
    setSaving(true)
    api
      .setViews({ calendar_mode: m })
      .then((board) => onBoard?.(board))
      .catch((e) =>
        setErr(
          e instanceof ApiError ? e : new ApiError(0, 'save_failed', String(e)),
        ),
      )
      .finally(() => setSaving(false))
  }

  const removeCalendar = (id: string) => {
    if (busy || saving) return
    setErr(null)
    setSaving(true)
    api
      .setCalendars(calendars.filter((c) => c.id !== id))
      .then((board) => onBoard?.(board))
      .catch((e) =>
        setErr(
          e instanceof ApiError ? e : new ApiError(0, 'save_failed', String(e)),
        ),
      )
      .finally(() => setSaving(false))
  }

  const addCalendar = (e: FormEvent) => {
    e.preventDefault()
    const id = calId.trim()
    if (id === '' || busy || saving) return
    setErr(null)
    setSaving(true)
    api
      .setCalendars([...calendars, { id, label: calLabel.trim() }])
      .then((board) => {
        onBoard?.(board)
        setCalId('')
        setCalLabel('')
      })
      .catch((e) =>
        setErr(
          e instanceof ApiError ? e : new ApiError(0, 'save_failed', String(e)),
        ),
      )
      .finally(() => setSaving(false))
  }

  return (
    <div className="module-config-body">
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Page view</div>
          <div className="settings-row-desc">
            How the Calendar page renders: the month grid, or a chronological
            schedule of upcoming events.
          </div>
        </div>
        <div className="tabs" role="group" aria-label="Calendar page view">
          <button
            type="button"
            className={mode === 'month' ? 'tab on' : 'tab'}
            aria-pressed={mode === 'month'}
            disabled={busy || saving}
            onClick={() => setMode('month')}
          >
            Month grid
          </button>
          <button
            type="button"
            className={mode === 'schedule' ? 'tab on' : 'tab'}
            aria-pressed={mode === 'schedule'}
            disabled={busy || saving}
            onClick={() => setMode('schedule')}
          >
            Schedule
          </button>
        </div>
      </div>

      <div className="settings-row">
        <div>
          <div className="settings-row-label">Calendars</div>
          <div className="settings-row-desc">
            The calendars the module shows, in order. An empty list shows every
            calendar visible to the credentials.
          </div>
        </div>
      </div>

      {calendars.length > 0 ? (
        <ul className="module-calendars">
          {calendars.map((c) => (
            <li key={c.id} className="module-calendar-row">
              <span className="module-calendar-label">{c.label || c.id}</span>
              <span className="module-calendar-id" title={c.id}>
                {c.id}
              </span>
              <button
                className="btn small danger"
                disabled={busy || saving}
                onClick={() => removeCalendar(c.id)}
                aria-label={`Remove calendar ${c.label || c.id}`}
              >
                Remove
              </button>
            </li>
          ))}
        </ul>
      ) : (
        <p className="note">
          No calendars pinned — every calendar visible to the credentials is
          shown.
        </p>
      )}

      <form className="module-calendars-add" onSubmit={addCalendar}>
        <input
          className="service-input"
          value={calId}
          onChange={(e) => setCalId(e.target.value)}
          placeholder="Calendar id (email address)"
          aria-label="Calendar id"
          required
          disabled={busy || saving}
        />
        <input
          className="service-input"
          value={calLabel}
          onChange={(e) => setCalLabel(e.target.value)}
          placeholder="Label (optional)"
          aria-label="Calendar label"
          disabled={busy || saving}
        />
        <button
          className="btn primary"
          type="submit"
          disabled={busy || saving || calId.trim() === ''}
        >
          {busy || saving ? 'Saving…' : 'Add calendar'}
        </button>
      </form>

      {err && (
        <p className="note err">
          {err.code} — {err.detail}
        </p>
      )}
    </div>
  )
}
