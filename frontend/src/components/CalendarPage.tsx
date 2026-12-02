import type { CalendarMode } from '../types'
import CalendarSection from './CalendarSection'

/**
 * The Calendar module's page: the full calendar view (the month grid or
 * the schedule summary, per the module's configured render mode
 * board.views.calendar_mode, with the Summary/per-calendar tabs and month
 * navigation). The module's dashboard-home widget keeps the quick view
 * of the next events.
 */
export default function CalendarPage({ mode }: { mode: CalendarMode }) {
  return (
    <div className="page page-fill">
      <CalendarSection mode={mode} />
    </div>
  )
}
