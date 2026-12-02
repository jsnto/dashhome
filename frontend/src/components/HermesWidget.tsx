import type { UiMsg } from './ChatPanel'
import Widget from './Widget'

const MAX_ROWS = 3

/**
 * The Hermes module's dashboard-home widget: the tail of the shared chat
 * transcript (the conversation the backend is stateless about, so the
 * in-memory copy is the only one) with a button into the voice chat
 * overlay. It renders no polling of its own — the transcript updates as
 * the conversation does.
 */
export default function HermesWidget({
  msgs,
  onOpenChat,
  onOpenHermes,
}: {
  msgs: UiMsg[]
  /** Open the voice chat overlay (the module's chat button). */
  onOpenChat: () => void
  /** Open the Hermes module's page (the full conversation). */
  onOpenHermes: () => void
}) {
  const tail = msgs.slice(-MAX_ROWS)

  return (
    <Widget
      moduleLabel="Hermes"
      title="Conversation"
      actions={
        <button className="btn ghost small" onClick={onOpenHermes}>
          Open chat
        </button>
      }
    >
      {tail.length === 0 ? (
        <>
          <p className="note">No conversation yet — ask Hermes anything.</p>
          <button className="btn" onClick={onOpenChat}>
            Ask Hermes
          </button>
        </>
      ) : (
        <>
          <ul className="widget-hermes">
            {tail.map((m) => (
              <li
                key={m.id}
                className={`widget-hermes-msg ${m.role} ${m.error ? 'error' : ''}`}
              >
                <span className="widget-hermes-role">
                  {m.role === 'user' ? 'You' : 'Hermes'}
                </span>
                <span className="widget-hermes-text">{m.content}</span>
              </li>
            ))}
          </ul>
          <button className="btn" onClick={onOpenChat}>
            Ask Hermes
          </button>
        </>
      )}
    </Widget>
  )
}
