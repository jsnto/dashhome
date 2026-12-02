import type { UiMsg } from './ChatPanel'
import ChatPanel from './ChatPanel'

/**
 * The Hermes module's page: the full conversation with the Hermes agent
 * (typed or spoken input; the reply is read aloud for spoken questions).
 * The module's chat button — the floating orb, available on every page —
 * opens the voice chat overlay on top of whatever view is on screen.
 */
export default function HermesPage({
  msgs,
  onAppend,
}: {
  /** The shared transcript (owned by the app so it survives view switches). */
  msgs: UiMsg[]
  onAppend: (m: Omit<UiMsg, 'id'>) => void
}) {
  return (
    <div className="page page-fill">
      <ChatPanel msgs={msgs} onAppend={onAppend} />
    </div>
  )
}
