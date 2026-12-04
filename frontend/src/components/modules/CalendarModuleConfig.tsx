import { useState, type FormEvent } from 'react'
import { ApiError, api } from '../../api'
import type { ApiBoard, ApiConfig, CalendarMode } from '../../types'

/**
 * The Calendar module's configuration (Settings → Modules → Calendar):
 * the module's Google credentials (board.google — the credential fields,
 * saved through the module's settings endpoint; they override the .env
 * values, and the secrets are held server-side only: the board surface
 * reports only whether each is stored, and a save carries a set/clear
 * statement), the module's Google login state and credential mode (from
 * the integration status), how the module's page renders
 * (board.views.calendar_mode — carried over from the board file's
 * calendar tile mode, saved through the existing board-views endpoint)
 * and which calendars the module shows (board.calendars, the configured
 * list; empty = every calendar visible to the credentials).
 */
export default function CalendarModuleConfig({
  cfg,
  busy,
  onBoard,
  onIntegrations,
}: {
  cfg: ApiConfig
  busy: boolean
  onBoard?: (board: ApiBoard) => void
  onIntegrations?: (integrations: ApiConfig['integrations']) => void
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

  // The Google credentials' draft, seeded from the masked board section:
  // non-secret fields carry their stored value; secret fields never expose
  // a value, so their draft starts empty (a typed value replaces the
  // stored one on save, an untouched one keeps it).
  const storedGoogle = cfg.board.google
  interface CredDraft {
    value: string
    dirty: boolean
  }
  const seedGoogleDrafts = (
    g: typeof storedGoogle,
  ): Record<string, CredDraft> => {
    const d: Record<string, CredDraft> = {}
    const put = (key: string, value: string | undefined, secret: boolean) => {
      d[key] = { value: secret ? '' : (value ?? ''), dirty: false }
    }
    put('service_account_file', g?.service_account_file, false)
    put('domain', g?.domain, false)
    put('client_id', g?.client_id, false)
    put('client_secret', undefined, true)
    put('redirect_uri', g?.redirect_uri, false)
    put('token_cache', g?.token_cache, false)
    put('access_token', undefined, true)
    put('endpoint', g?.endpoint, false)
    return d
  }
  const [googleDrafts, setGoogleDrafts] = useState<Record<
    string,
    CredDraft
  > | null>(storedGoogle === undefined ? null : seedGoogleDrafts(storedGoogle))
  const [googleSaving, setGoogleSaving] = useState(false)

  const setGoogleField = (key: string, value: string) => {
    setGoogleDrafts((d) => (d ? { ...d, [key]: { value, dirty: true } } : d))
  }

  // The save's dirty state: a non-secret field changed since the board
  // seeded it, or a secret draft changed (an untouched secret sends null
  // and keeps the stored value).
  const nonSecretKeys = [
    'service_account_file',
    'domain',
    'client_id',
    'redirect_uri',
    'token_cache',
    'endpoint',
  ] as const
  const googleDirty =
    googleDrafts !== null &&
    (nonSecretKeys.some(
      (k) => googleDrafts[k].value !== (storedGoogle?.[k] ?? ''),
    ) ||
      googleDrafts['client_secret'].dirty ||
      googleDrafts['access_token'].dirty)

  const saveGoogle = () => {
    if (busy || googleSaving || googleDrafts === null || !googleDirty) return
    setErr(null)
    setGoogleSaving(true)
    const v = (k: string) =>
      googleDrafts[k].dirty ? googleDrafts[k].value : null
    api
      .setGoogle({
        service_account_file: googleDrafts['service_account_file'].value,
        domain: googleDrafts['domain'].value,
        client_id: googleDrafts['client_id'].value,
        client_secret: v('client_secret'),
        redirect_uri: googleDrafts['redirect_uri'].value,
        token_cache: googleDrafts['token_cache'].value,
        access_token: v('access_token'),
        endpoint: googleDrafts['endpoint'].value,
      })
      .then((res) => {
        onBoard?.(res.board)
        onIntegrations?.(res.integrations)
      })
      .catch((e) =>
        setErr(
          e instanceof ApiError ? e : new ApiError(0, 'save_failed', String(e)),
        ),
      )
      .finally(() => setGoogleSaving(false))
  }

  // One editable credential row: the label and description on the left,
  // the input on the right. Non-secret fields show the stored value;
  // secret fields show only the set pill — the input accepts a
  // replacement, and Clear (while one is stored) sends the empty string
  // back to the .env fallback.
  const credRow = (
    key: string,
    label: string,
    desc: string,
    set: boolean,
    secret: boolean,
    type: 'text' | 'password' = 'text',
  ) => {
    const draft = googleDrafts?.[key]
    if (!draft) return null
    return (
      <div className="settings-row">
        <div>
          <div className="settings-row-label">{label}</div>
          {desc !== '' && <div className="settings-row-desc">{desc}</div>}
        </div>
        <div className="service-field-inputs">
          {secret && (
            <span
              className={`dot ${set ? 'ok' : 'off'}`}
              title={set ? 'Stored (server-side)' : 'Not stored'}
            >
              {set ? 'Set' : 'Not set'}
            </span>
          )}
          <input
            className="service-input"
            type={type}
            value={draft.value}
            disabled={busy || googleSaving}
            aria-label={label}
            onChange={(e) => setGoogleField(key, e.target.value)}
          />
          {secret && set && (
            <button
              type="button"
              className="btn small"
              disabled={busy || googleSaving}
              onClick={() => setGoogleField(key, '')}
            >
              Clear
            </button>
          )}
        </div>
      </div>
    )
  }

  // The Google login state and credential mode (from the integration
  // status the backend resolves from the effective settings).
  const google = cfg.integrations.google
  const modeLabel =
    google.mode === 'service_account'
      ? 'service account'
      : google.mode === 'oauth'
        ? 'OAuth sign-in'
        : google.mode === 'static'
          ? 'static token'
          : undefined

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
      <h3>Google credentials</h3>
      <p className="note">
        Stored in the dashboard config file, where they override the .env values
        (settings UI &gt; .env &gt; default). Changes are live on the next
        request — no restart. Credential modes, when several are set: static
        access token, then service account, then the OAuth client. Secrets show
        only whether a value is stored; saving a new value replaces the stored
        one.
      </p>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Status</div>
          <div className="settings-row-desc">
            The Google Calendar login state and credential mode, as the backend
            resolves them.
          </div>
        </div>
        {!google.configured ? (
          <span className="dot off">Not configured</span>
        ) : google.login_required ? (
          <span className="dot warn">
            {google.login_url ? (
              <a href={google.login_url} target="_blank" rel="noreferrer">
                Sign-in required
              </a>
            ) : (
              'Sign-in required'
            )}
          </span>
        ) : (
          <span className="dot ok">
            {modeLabel ? `Configured · ${modeLabel}` : 'Configured'}
          </span>
        )}
      </div>
      {googleDrafts === null ? (
        <p className="note">Loading…</p>
      ) : (
        <>
          {credRow(
            'service_account_file',
            'Service account key',
            'Key file path of the Google service account (a file the backend can read).',
            false,
            false,
          )}
          {credRow(
            'domain',
            'Domain',
            'Workspace domain for domain-wide delegation, e.g. user@workspace.com.',
            false,
            false,
          )}
          {credRow(
            'client_id',
            'OAuth client ID',
            'The OAuth client used for the one-time sign-in.',
            false,
            false,
          )}
          {credRow(
            'client_secret',
            'OAuth client secret',
            '',
            storedGoogle?.client_secret_set === true,
            true,
            'password',
          )}
          {credRow(
            'redirect_uri',
            'OAuth redirect URI',
            'The redirect URI the sign-in flow returns to.',
            false,
            false,
          )}
          {credRow(
            'token_cache',
            'Token cache',
            'Path of the OAuth token cache file.',
            false,
            false,
          )}
          {credRow(
            'access_token',
            'Static access token',
            'A Calendar API access token (development).',
            storedGoogle?.access_token_set === true,
            true,
            'password',
          )}
          {credRow(
            'endpoint',
            'API endpoint',
            'Calendar API base URL override (advanced).',
            false,
            false,
          )}
          <button
            className="btn primary"
            type="button"
            disabled={busy || googleSaving || !googleDirty}
            onClick={saveGoogle}
          >
            {busy || googleSaving ? 'Saving…' : 'Save Google credentials'}
          </button>
        </>
      )}

      <h3>Page view</h3>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Render</div>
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
