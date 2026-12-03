import type { ReactNode } from 'react'

/**
 * A dashboard-home widget card: the module's name and the widget's label
 * in the head (with optional actions on the right), and the widget's
 * content below. The dashboard home renders one of these per enabled
 * module widget; each module's page keeps its own full view.
 */
export default function Widget({
  moduleLabel,
  title,
  actions,
  children,
}: {
  /** The owning module's name (e.g. "Calendar"). */
  moduleLabel: string
  /** The widget's label (e.g. "Upcoming events"). */
  title: string
  /** Actions on the right of the head (e.g. a link to the module's page). */
  actions?: ReactNode
  children: ReactNode
}) {
  return (
    <section className="card widget">
      <div className="card-head">
        <h2>
          <span className="widget-module">{moduleLabel}</span>
          <span className="widget-sep" aria-hidden="true">
            ·
          </span>{' '}
          {title}
        </h2>
        {actions && <div className="card-head-actions">{actions}</div>}
      </div>
      <div className="widget-body">{children}</div>
    </section>
  )
}
