import { useState } from 'react'
import type { ApiConfig } from '../../types'

/**
 * The Hermes module's configuration (Settings → Modules → Hermes): the
 * module's connection settings (the Hermes API base URL and auth) live in
 * the Services section — the same board.services surface the credentials
 * have always used — so this page links there, explains the module's
 * chat button (the floating orb: the Siri-style voice overlay), and
 * offers to clear the shared conversation.
 */
export default function HermesModuleConfig({
  cfg,
  busy,
  onClearChat,
}: {
  cfg: ApiConfig
  busy: boolean
  onClearChat?: () => void
}) {
  const [cleared, setCleared] = useState(false)

  return (
    <div className="module-config-body">
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Connection</div>
          <div className="settings-row-desc">
            The Hermes API's base URL and auth are edited in Settings → Services
            (the backend owns the address and credentials; the browser never
            calls Hermes directly).
          </div>
        </div>
        <span className={`dot ${cfg.integrations.hermes_chat ? 'ok' : 'off'}`}>
          {cfg.integrations.hermes_chat ? 'Configured' : 'Not configured'}
        </span>
      </div>

      <div className="settings-row">
        <div>
          <div className="settings-row-label">Chat button</div>
          <div className="settings-row-desc">
            The floating button on the dashboard opens the voice chat overlay
            (Siri-style): it listens to your question, answers, and captions
            both — without leaving the page you are on.
          </div>
        </div>
      </div>

      <div className="settings-row">
        <div>
          <div className="settings-row-label">Conversation</div>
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
