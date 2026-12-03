import type { KeyboardEvent, MouseEvent, ReactNode } from 'react'

/**
 * A dashboard-home widget card: the module's name and the widget's label
 * in the head, and the widget's content below. The dashboard home renders
 * one of these per enabled module widget; each module's page keeps its own
 * full view.
 *
 * The card itself is the shortcut to the module's page: the whole card is
 * one navigable surface (link semantics — focusable, tap- and
 * keyboard-activatable, the app's view navigation) and there is no
 * per-widget "Open …" button. Interactive content inside a card (the
 * Home Assistant widget's tile toggles, the Hermes widget's chat button)
 * keeps its own actions: a press that lands on it does not also fire the
 * card's shortcut.
 */
export default function Widget({
  moduleLabel,
  title,
  onOpen,
  children,
}: {
  /** The owning module's name (e.g. "Calendar"). */
  moduleLabel: string
  /** The widget's label (e.g. "Upcoming events"). */
  title: string
  /** Open the module's page (the card is the shortcut). */
  onOpen: () => void
  children: ReactNode
}) {
  // The card's shortcut fires only for presses that land on the card's own
  // surface: a press inside interactive content (a button, a link, a
  // field) is that content's action, not the card's.
  const onClick = (e: MouseEvent<HTMLElement>) => {
    const el = e.target as HTMLElement
    if (el.closest('button, a, input, select, textarea')) return
    onOpen()
  }

  // Link activation from the keyboard (Enter, and Space as the app's
  // buttons accept it), only while the card itself is focused — the key
  // events of focused inner controls stay with them.
  const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    if (e.target !== e.currentTarget) return
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      onOpen()
    }
  }

  return (
    <section
      className="card widget"
      role="link"
      tabIndex={0}
      aria-label={`Open the ${moduleLabel} page`}
      onClick={onClick}
      onKeyDown={onKeyDown}
    >
      <div className="card-head">
        <h2>
          <span className="widget-module">{moduleLabel}</span>
          <span className="widget-sep" aria-hidden="true">
            ·
          </span>{' '}
          {title}
        </h2>
      </div>
      <div className="widget-body">{children}</div>
    </section>
  )
}
