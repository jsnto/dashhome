import type { ApiConfig } from '../types'
import {
  MODULE_IDS,
  type ModuleId,
  type ModulesState,
  widgetOn,
} from '../modules'
import { effectiveImmichSettings } from '../utils'
import { useClock } from '../useClock'
import type { HAEntity } from '../api'
import type { UiMsg } from './ChatPanel'
import CalendarWidget from './CalendarWidget'
import FullscreenButton from './FullscreenButton'
import HAWidget from './HAWidget'
import HermesWidget from './HermesWidget'
import ImmichWidget from './ImmichWidget'

/**
 * The wall header's date + clock: the 1 Hz tick is confined to this
 * component — the home re-renders only when its own inputs change, and
 * a tick re-renders the clock alone, not the home's widget cards.
 */
function HomeClock() {
  const now = useClock()
  const time = now.toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
  })
  const seconds = String(now.getSeconds()).padStart(2, '0')
  // The wall clock's date: the day, without the year (the reference's
  // "Saturday 28 November").
  const date = now.toLocaleDateString(undefined, {
    weekday: 'long',
    day: 'numeric',
    month: 'long',
  })

  return (
    <section className="home-clock" aria-label="Date and time">
      <div className="home-date">{date}</div>
      <div className="home-time">
        {time}
        <span className="home-seconds" aria-hidden="true">
          :{seconds}
        </span>
      </div>
    </section>
  )
}

/**
 * The dashboard home (the main page): the wall header - the brand at the
 * left, the quick-view integration status in the center, and the large
 * date + clock at the right (the wall-style reference's header
 * composition, mapped onto the home's content) - over the widget slots:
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
  const calOk = cfg.integrations.google.configured
  const haOk = cfg.integrations.homeassistant
  const hermesOk = cfg.integrations.hermes_chat
  const immichOk = cfg.integrations.immich
  const anyWidget = MODULE_IDS.some((id) => widgetOn(modules, id))

  return (
    <div className="home">
      <header className="home-head">
        <div className="home-brand">
          <h1 className="logo">
            dash<span>home</span>
            <span className="logo-sub">family dashboard</span>
          </h1>
        </div>

        <div className="home-status" aria-label="Integration status">
          <span
            className={`dot ${calOk ? 'ok' : 'off'}`}
            title="Google Calendar"
          >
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

        <div className="head-actions">
          <FullscreenButton />
        </div>

        <HomeClock />
      </header>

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
