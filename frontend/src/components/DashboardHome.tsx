import { useClock } from '../useClock'
import type { ApiConfig } from '../types'
import {
  MODULE_IDS,
  type ModuleId,
  type ModulesState,
  widgetOn,
} from '../modules'
import { effectiveImmichSettings } from '../utils'
import type { HAEntity } from '../api'
import type { UiMsg } from './ChatPanel'
import CalendarWidget from './CalendarWidget'
import HAWidget from './HAWidget'
import HermesWidget from './HermesWidget'
import ImmichWidget from './ImmichWidget'

/**
 * The dashboard home (the main page): the date and time up top, the
 * quick-view information (integration status), and the widget slots —
 * one card per enabled module widget. The module pages (one per
 * installed module, chosen from the bottom menu bar) hold the full
 * views; this page holds the quick view.
 */
export default function DashboardHome({
  cfg,
  modules,
  chatMsgs,
  tiles,
  entities,
  haOff,
  onHAService,
  onOpenModule,
  onOpenChat,
}: {
  cfg: ApiConfig
  modules: ModulesState
  /** The shared Hermes transcript (the in-memory copy). */
  chatMsgs: UiMsg[]
  /** The Home Assistant module's tiles (board.views.ha_tiles). */
  tiles: import('../types').HABoardTile[]
  entities: Record<string, HAEntity>
  haOff: boolean
  onHAService: () => void
  onOpenModule: (id: ModuleId) => void
  onOpenChat: () => void
}) {
  const now = useClock()
  const time = now.toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
  })
  const seconds = String(now.getSeconds()).padStart(2, '0')
  const date = now.toLocaleDateString(undefined, {
    weekday: 'long',
    month: 'long',
    day: 'numeric',
    year: 'numeric',
  })

  const calOk = cfg.integrations.google.configured
  const haOk = cfg.integrations.homeassistant
  const hermesOk = cfg.integrations.hermes_chat
  const immichOk = cfg.integrations.immich
  const anyWidget = MODULE_IDS.some((id) => widgetOn(modules, id))

  return (
    <div className="home">
      <section className="home-clock" aria-label="Date and time">
        <div className="home-date">{date}</div>
        <div className="home-time">
          {time}
          <span className="home-seconds" aria-hidden="true">
            :{seconds}
          </span>
        </div>
      </section>

      <div className="home-status" aria-label="Integration status">
        <span className={`dot ${calOk ? 'ok' : 'off'}`} title="Google Calendar">
          {calOk ? 'Calendar' : 'Calendar — not configured'}
        </span>
        <span className={`dot ${haOk ? 'ok' : 'off'}`} title="Home Assistant">
          {haOk ? 'Home Assistant' : 'Home Assistant — not configured'}
        </span>
        <span className={`dot ${hermesOk ? 'ok' : 'off'}`} title="Hermes">
          {hermesOk ? 'Hermes' : 'Hermes — not configured'}
        </span>
        <span className={`dot ${immichOk ? 'ok' : 'off'}`} title="Immich">
          {immichOk ? 'Immich' : 'Immich — not configured'}
        </span>
      </div>

      <section className="home-widgets" aria-label="Widgets">
        {anyWidget ? (
          <>
            {widgetOn(modules, 'calendar') && (
              <CalendarWidget
                refreshSeconds={cfg.board.refresh_seconds || 30}
                onOpenCalendar={() => onOpenModule('calendar')}
              />
            )}
            {widgetOn(modules, 'home_assistant') && (
              <HAWidget
                tiles={tiles}
                entities={entities}
                haOff={haOff}
                onService={onHAService}
                onOpenHA={() => onOpenModule('home_assistant')}
              />
            )}
            {widgetOn(modules, 'hermes') && (
              <HermesWidget
                msgs={chatMsgs}
                onOpenChat={onOpenChat}
                onOpenHermes={() => onOpenModule('hermes')}
              />
            )}
            {widgetOn(modules, 'immich') && (
              <ImmichWidget
                configured={cfg.integrations.immich === true}
                settings={effectiveImmichSettings(cfg.board)}
                onOpenImmich={() => onOpenModule('immich')}
              />
            )}
          </>
        ) : (
          <p className="note home-empty">
            No widgets are enabled. Open Settings → Modules to enable one of
            your modules' widgets on the dashboard home.
          </p>
        )}
      </section>
    </div>
  )
}
