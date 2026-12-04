import { useState } from 'react'
import type { ApiBoard, ApiConfig } from '../../types'
import { api, ApiError } from '../../api'

/**
 * The Hermes module's configuration (Settings → Modules → Hermes): the
 * module's connection settings (board.hermes — the chat connection's
 * base URL, chat path, auth header, and the auth value and push token
 * (secrets), saved through the module's settings endpoint; they
 * override the .env values, and the secrets are held server-side only:
 * the board surface reports only whether each is stored, and a save
 * carries a set/clear statement), the module's chat and push status
 * dots (from the integration status), its chat button (the floating orb:
 * the Siri-style voice overlay), and a clear for the browser's
 * conversation.
 */
export default function HermesModuleConfig({
  cfg,
  busy,
  onBoard,
  onClearChat,
  onIntegrations,
}: {
  cfg: ApiConfig
  busy: boolean
  onBoard?: (board: ApiBoard) => void
  onClearChat?: () => void
  onIntegrations?: (integrations: ApiConfig['integrations']) => void
}) {
  const chat = cfg.integrations.hermes_chat
  const push = cfg.integrations.hermes_push

  // The connection draft, seeded from the masked board section: the
  // non-secret fields carry their stored values; the secrets never expose
  // a value, so their drafts start empty (a typed value replaces the
  // stored one on save, an untouched one keeps it, and Clear sends ""
  // back to the .env fallback).
  const stored = cfg.board.hermes
  const [baseUrl, setBaseUrl] = useState(stored?.base_url ?? '')
  const [chatPath, setChatPath] = useState(stored?.chat_path ?? '')
  const [authHeader, setAuthHeader] = useState(stored?.auth_header ?? '')
  const [authValue, setAuthValue] = useState({ value: '', dirty: false })
  const [pushToken, setPushToken] = useState({ value: '', dirty: false })
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)

  const dirty =
    baseUrl.trim() !== (stored?.base_url ?? '') ||
    chatPath.trim() !== (stored?.chat_path ?? '') ||
    authHeader.trim() !== (stored?.auth_header ?? '') ||
    authValue.dirty ||
    pushToken.dirty

  const save = () => {
    if (busy || saving || !dirty) return
    setErr(null)
    setSaving(true)
    api
      .setHermes({
        base_url: baseUrl.trim(),
        chat_path: chatPath.trim(),
        auth_header: authHeader.trim(),
        auth_value: authValue.dirty ? authValue.value : null,
        push_token: pushToken.dirty ? pushToken.value : null,
      })
      .then((res) => {
        setAuthValue({ value: '', dirty: false })
        setPushToken({ value: '', dirty: false })
        onBoard?.(res.board)
        onIntegrations?.(res.integrations)
      })
      .catch((e) =>
        setErr(
          e instanceof ApiError ? e : new ApiError(0, 'save_failed', String(e)),
        ),
      )
      .finally(() => setSaving(false))
  }

  const [cleared, setCleared] = useState(false)

  return (
    <div className="module-config-body">
      <h3>Connection</h3>
      <p className="note">
        Stored in the dashboard config file, where they override the .env values
        (settings UI &gt; .env &gt; default). Changes are live on the next
        request — no restart. The backend owns the address and credentials — the
        browser never calls Hermes directly. Secrets show only whether a value
        is stored; saving a new value replaces the stored one.
      </p>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Chat status</div>
          <div className="settings-row-desc">
            The chat API's connection state, as the backend resolves it.
          </div>
        </div>
        <span className={`dot ${chat ? 'ok' : 'off'}`}>
          {chat ? 'Configured' : 'Not configured'}
        </span>
      </div>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Base URL</div>
          <div className="settings-row-desc">The Hermes API's base URL.</div>
        </div>
        <div className="service-field-inputs">
          <input
            className="service-input"
            value={baseUrl}
            placeholder="https://hermes.example.com"
            disabled={busy || saving}
            aria-label="Hermes API base URL"
            onChange={(e) => setBaseUrl(e.target.value)}
          />
        </div>
      </div>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Chat path</div>
          <div className="settings-row-desc">
            The chat endpoint's path (relative to the base URL).
          </div>
        </div>
        <div className="service-field-inputs">
          <input
            className="service-input"
            value={chatPath}
            placeholder="/chat"
            disabled={busy || saving}
            aria-label="Hermes chat path"
            onChange={(e) => setChatPath(e.target.value)}
          />
        </div>
      </div>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Auth header</div>
          <div className="settings-row-desc">
            The header the auth value rides in (e.g. Authorization).
          </div>
        </div>
        <div className="service-field-inputs">
          <input
            className="service-input"
            value={authHeader}
            placeholder="Authorization"
            disabled={busy || saving}
            aria-label="Hermes auth header"
            onChange={(e) => setAuthHeader(e.target.value)}
          />
        </div>
      </div>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Auth value</div>
          <div className="settings-row-desc">
            The chat API's authentication value. Held server-side only —
            entering a value replaces the stored one, Clear removes it, and
            leaving the field untouched keeps it.
          </div>
        </div>
        <div className="service-field-inputs">
          <span
            className={`dot ${stored?.auth_value_set ? 'ok' : 'off'}`}
            title={
              stored?.auth_value_set ? 'Stored (server-side)' : 'Not stored'
            }
          >
            {stored?.auth_value_set ? 'Set' : 'Not set'}
          </span>
          <input
            className="service-input"
            type="password"
            value={authValue.value}
            placeholder="Auth value"
            disabled={busy || saving}
            aria-label="Hermes auth value"
            onChange={(e) =>
              setAuthValue({ value: e.target.value, dirty: true })
            }
          />
          {stored?.auth_value_set && (
            <button
              type="button"
              className="btn small"
              disabled={busy || saving}
              onClick={() => setAuthValue({ value: '', dirty: true })}
            >
              Clear
            </button>
          )}
        </div>
      </div>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Push token</div>
          <div className="settings-row-desc">
            The push notifications' token. Held server-side only — entering a
            value replaces the stored one, Clear removes it, and leaving the
            field untouched keeps it.
          </div>
        </div>
        <div className="service-field-inputs">
          <span
            className={`dot ${stored?.push_token_set ? 'ok' : 'off'}`}
            title={
              stored?.push_token_set ? 'Stored (server-side)' : 'Not stored'
            }
          >
            {stored?.push_token_set ? 'Set' : 'Not set'}
          </span>
          <input
            className="service-input"
            type="password"
            value={pushToken.value}
            placeholder="Push token"
            disabled={busy || saving}
            aria-label="Hermes push token"
            onChange={(e) =>
              setPushToken({ value: e.target.value, dirty: true })
            }
          />
          {stored?.push_token_set && (
            <button
              type="button"
              className="btn small"
              disabled={busy || saving}
              onClick={() => setPushToken({ value: '', dirty: true })}
            >
              Clear
            </button>
          )}
        </div>
      </div>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Push status</div>
          <div className="settings-row-desc">
            The push notifications' connection state, as the backend resolves
            it.
          </div>
        </div>
        <span className={`dot ${push ? 'ok' : 'off'}`}>
          {push ? 'Configured' : 'Not configured'}
        </span>
      </div>
      <button
        className="btn primary"
        type="button"
        disabled={busy || saving || !dirty}
        onClick={save}
      >
        {busy || saving ? 'Saving…' : 'Save connection'}
      </button>
      {err && <p className="note error">{err.detail ?? err.message}</p>}

      <h3>Chat button</h3>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Overlay</div>
          <div className="settings-row-desc">
            The floating button on the dashboard opens the voice chat overlay
            (Siri-style): it listens to your question, answers, and captions
            both — without leaving the page you are on.
          </div>
        </div>
      </div>

      <h3>Conversation</h3>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Clear</div>
          <div className="settings-row-desc">
            The conversation is kept for this browser session (the backend is
            stateless). Clearing it drops the history; new questions start a
            fresh thread.
          </div>
        </div>
        <button
          className="btn"
          type="button"
          disabled={busy}
          onClick={() => {
            onClearChat?.()
            setCleared(true)
          }}
        >
          Clear conversation
        </button>
      </div>
      {cleared && <p className="note saved">Conversation cleared.</p>}
    </div>
  )
}
