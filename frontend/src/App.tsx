import {
  lazy,
  Suspense,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ComponentType,
  type LazyExoticComponent,
  type ReactNode,
} from 'react'
import { api } from './api'
import type { ApiBoard, ApiConfig, HABoardTile } from './types'
import { normalizeModulesState, type ModuleId, type ModulesState } from './modules'
import { useTheme } from './useTheme'
import { useHAEntities } from './useHAEntities'
import BottomBar, { type MenuView } from './components/BottomBar'
import ChatOverlay from './components/ChatOverlay'
import DashboardHome from './components/DashboardHome'
import FullscreenButton from './components/FullscreenButton'
import { effectiveImmichSettings } from './utils'
import type { UiMsg } from './components/ChatPanel'

/**
 * A page chunk's dynamic import that survives a failed fetch: while the
 * chunk cannot be fetched (a network blip, a deploy in progress on the
 * always-on live board), the import is retried after a short pause
 * instead of rejecting — a rejected lazy chunk would unmount the whole
 * app (there is no error boundary above the tree), and a blank screen
 * there costs a manual reload. While a retry is pending, the page's
 * suspense fallback (the loading note) stays on screen. The promise is
 * cached: a page's first open starts exactly one in-flight fetch.
 */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
function lazyChunk<T extends ComponentType<any>>(
  factory: () => Promise<{ default: T }>,
): LazyExoticComponent<T> {
  let pending: Promise<{ default: T }> | null = null
  const load = (): Promise<{ default: T }> => {
    if (pending === null) {
      pending = factory().catch(() => {
        pending = null
        return new Promise<{ default: T }>((resolve, reject) => {
          setTimeout(() => {
            load().then(resolve, reject)
          }, 1000)
        })
      })
    }
    return pending
  }
  return lazy(() => load())
}

// The module pages and the settings page are lazy chunks: the dashboard
// home (the initial view) loads without carrying every module's page and
// the settings tree up front — a page fetches its own chunk on first open
// (the fallback is the app's loading note; the bottom bar stays live the
// whole time). The dashboard home, its widgets, and the bottom bar are
// the entry chunk.
const CalendarPage = lazyChunk(() => import('./components/CalendarPage'))
const HAPage = lazyChunk(() => import('./components/HAPage'))
const HermesPage = lazyChunk(() => import('./components/HermesPage'))
const ImmichPage = lazyChunk(() => import('./components/ImmichPage'))
const SettingsPage = lazyChunk(() => import('./components/SettingsPage'))

/** The page-loading note (the lazy chunks' suspense fallback). */
const pageFallback: ReactNode = <p className="note">Loading…</p>

/**
 * The module-based dashboard: the main page is the dashboard home (date
 * and time, quick-view information, and the widget slots where the
 * enabled modules' widgets render); the bottom menu bar carries the
 * dashboard home, one button per installed module (tapping one switches
 * the view to that module's page), and Settings (its own page, like the
 * module pages). The Hermes module's chat button (the floating orb) opens
 * the Siri-style voice overlay on top of whatever view is on screen,
 * without disturbing it.
 *
 * The four installed modules subsume the legacy board views: Calendar
 * (the calendar tile), Home Assistant (the HA tile views plus the Home
 * tile's dashboard embed), Hermes (the chat tile), and Immich (no legacy
 * view: the slideshow of an Immich photo server, configured in the
 * module's settings). The legacy "home" and "push" views are gone — their
 * stored data (the ha_embed settings, the Hermes push records, the legacy
 * tile-layout fields) is preserved in the board file and untouched.
 */
export default function App() {
  const [cfg, setCfg] = useState<ApiConfig | null>(null)
  const [theme, setTheme] = useTheme()
  const [view, setView] = useState<MenuView>('home')
  const [chatOverlayOpen, setChatOverlayOpen] = useState(false)
  // How many times a module's settings saved: the server assembles the HA
  // embed URL from the saved HA URL/token, so the HA page re-fetches it on
  // every settings save (the booleans in the integration status may not
  // change, and the secrets never reach the browser).
  const [configSaves, setConfigSaves] = useState(0)

  // The Hermes chat transcript lives here rather than in any view: the
  // backend is stateless (the client sends the whole history on every
  // call), so this in-memory copy is the only one, and switching views,
  // or opening the overlay over another view, must not drop the thread.
  const [chatMsgs, setChatMsgs] = useState<UiMsg[]>([])
  const chatIdRef = useRef(0)
  const appendChatMsg = (m: Omit<UiMsg, 'id'>) => {
    const id = chatIdRef.current++
    setChatMsgs((cur) => [...cur, { ...m, id }])
  }

  // The effective module state: the board file's modules section (opaque
  // to the backend) repaired, or — on board files predating the section
  // — derived from the legacy board (every module installed, each widget
  // following what the legacy board was showing).
  const modules = useMemo<ModulesState>(
    () => (cfg ? normalizeModulesState(cfg.board.modules, cfg.board.views ?? null) : normalizeModulesState(undefined, null)),
    [cfg],
  )

  // The Home Assistant module's tiles (board.views.ha_tiles, carried over
  // from the board file).
  const haTiles: HABoardTile[] = useMemo(() => cfg?.board.views?.ha_tiles ?? [], [cfg])

  // A module whose page is on screen gets removed (from Settings →
  // Modules): fall back to the dashboard home instead of sitting on a
  // page with no menu button. The settings page is its own view, not a
  // module's.
  const currentView: MenuView =
    view === 'home' || view === 'settings' || modules.byId[view as ModuleId]?.enabled
      ? view
      : 'home'

  // Home Assistant entity states are polled while the HA module is on
  // screen: its page, or its dashboard-home widget (the effective view,
  // so a removed module's stale page never keeps the poll alive).
  const haActive =
    cfg !== null &&
    ((currentView === 'home' &&
      modules.byId.home_assistant.enabled &&
      modules.byId.home_assistant.widgets.tiles === true) ||
      currentView === 'home_assistant')
  const { entities, haOff, refresh: refreshHA } = useHAEntities(haActive)

  // The raw view state cannot outlive the module it names: when the
  // on-screen module is removed, fall the state back to the dashboard
  // home as well, so re-enabling the module in the same session cannot
  // re-activate its page without a click. (The settings page is not a
  // module's: it is not subject to this fallback.)
  useEffect(() => {
    if (view !== 'home' && view !== 'settings' && !modules.byId[view as ModuleId]?.enabled) {
      setView('home')
    }
  }, [modules, view])

  useEffect(() => {
    api
      .getConfig()
      .then(setCfg)
      .catch(() => {})
  }, [])

  // Entering or leaving the settings page (possibly after saving the
  // board): refresh.
  const prevViewRef = useRef<MenuView>(view)
  useEffect(() => {
    const prev = prevViewRef.current
    prevViewRef.current = view
    if (prev === view) return
    if (prev !== 'settings' && view !== 'settings') return
    api
      .getConfig()
      .then(setCfg)
      .catch(() => {})
  }, [view])

  const onBoard = (board: ApiBoard) => setCfg((c) => (c ? { ...c, board } : c))
  // A module's settings save answers with the saved board and the
  // integration status: adopt both (the HA page also re-fetches its embed
  // URL, which the server assembles from the saved HA settings).
  const onIntegrations = (integrations: ApiConfig['integrations']) => {
    setCfg((c) => (c ? { ...c, integrations } : c))
    setConfigSaves((n) => n + 1)
  }

  const calendarMode = cfg?.board.views?.calendar_mode === 'schedule' ? 'schedule' : 'month'
  const hermesModuleOn = modules.byId.hermes.enabled

  return (
    <div className="app">
      {/* The brand bar is the module pages' header. The dashboard home
          carries its own wall header (brand, the quick-view status, and
          the large date + clock) inside its content, so the pages share
          one look without a doubled header. */}
      {currentView !== 'home' && (
        <header className="top">
          <h1 className="logo">
            dash<span>home</span>
            <span className="logo-sub">family dashboard</span>
          </h1>
          <div className="head-actions">
            <FullscreenButton />
          </div>
        </header>
      )}

      <main className="content">
        {cfg === null ? (
          <p className="note">Loading…</p>
        ) : currentView === 'home' ? (
          <DashboardHome
            cfg={cfg}
            modules={modules}
            chatMsgs={chatMsgs}
            tiles={haTiles}
            entities={entities}
            haOff={haOff}
            onHAService={refreshHA}
            onOpenModule={(id) => setView(id)}
            onOpenChat={() => setChatOverlayOpen(true)}
          />
        ) : currentView === 'settings' ? (
          <Suspense fallback={pageFallback}>
            <SettingsPage
              cfg={cfg}
              theme={theme}
              onThemeChange={setTheme}
              modules={modules}
              onBoard={onBoard}
              onIntegrations={onIntegrations}
              onClearChat={() => setChatMsgs([])}
            />
          </Suspense>
        ) : currentView === 'calendar' ? (
          <Suspense fallback={pageFallback}>
            <CalendarPage mode={calendarMode} />
          </Suspense>
        ) : currentView === 'home_assistant' ? (
          <Suspense fallback={pageFallback}>
            <HAPage
              tiles={haTiles}
              entities={entities}
              haOff={haOff}
              onService={refreshHA}
              haConfigured={cfg.integrations.homeassistant}
              haEmbedPath={cfg.board.ha_embed?.url_path ?? ''}
              haEmbedToken={cfg.board.ha_embed?.token_url === true}
              configSaves={configSaves}
            />
          </Suspense>
        ) : currentView === 'immich' ? (
          <Suspense fallback={pageFallback}>
            <ImmichPage
              configured={cfg.integrations.immich === true}
              settings={effectiveImmichSettings(cfg.board)}
            />
          </Suspense>
        ) : (
          <Suspense fallback={pageFallback}>
            <HermesPage msgs={chatMsgs} onAppend={appendChatMsg} />
          </Suspense>
        )}
      </main>

      <BottomBar
        view={currentView}
        modules={modules}
        onHome={() => setView('home')}
        onModule={(id) => setView(id)}
        onSettings={() => setView('settings')}
      />

      {cfg !== null && hermesModuleOn && !chatOverlayOpen && (
        <button
          className="hermes-orb"
          onClick={() => setChatOverlayOpen(true)}
          title="Chat with Hermes"
          aria-label="Chat with Hermes (voice)"
        >
          <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
            <rect x="9" y="2" width="6" height="12" rx="3" />
            <path d="M5 10v1a7 7 0 0 0 14 0v-1M12 18v3" />
          </svg>
        </button>
      )}

      {chatOverlayOpen && (
        <ChatOverlay
          msgs={chatMsgs}
          onAppend={appendChatMsg}
          onClose={() => setChatOverlayOpen(false)}
        />
      )}
    </div>
  )
}
