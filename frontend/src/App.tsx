import {
  Component,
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
import { useThemeSet } from './useThemeSet'
import { useWeather, weatherEffect } from './useWeather'
import { useHAEntities } from './useHAEntities'
import BottomBar, { type MenuView } from './components/BottomBar'
import ChatOverlay from './components/ChatOverlay'
import DashboardHome from './components/DashboardHome'
import FullscreenButton from './components/FullscreenButton'
import WeatherOverlay from './components/WeatherOverlay'
import { effectiveImmichSettings } from './utils'
import type { UiMsg } from './components/ChatPanel'

/** The chunk fetch's retry budget: a failed chunk fetch retries once per
 *  second, this many times, before the page gives up (its terminal
 *  state) — a bounded window that gets through a network blip or a
 *  deploy in progress, and stops a permanently gone chunk (a deploy
 *  replaced its hash while the board was open) from fetching in the
 *  background forever. */
const CHUNK_FETCH_RETRIES = 3
const CHUNK_FETCH_RETRY_DELAY_MS = 1000

/**
 * A page chunk's dynamic import that survives failed fetches: while the
 * chunk cannot be fetched (a network blip, a deploy in progress on the
 * always-on live board), the import is retried after a short pause
 * instead of rejecting — a rejected lazy chunk would unmount the whole
 * app, and a blank screen there costs a manual reload. While a retry is
 * pending, the page's suspense fallback (the loading note) stays on
 * screen. When the budget above is exhausted the promise rejects into
 * the page area's error boundary (PageBoundary) — its terminal state —
 * whose Reload re-attempts the chunk fetch fresh. The promise is
 * cached: a page's first open starts exactly one in-flight fetch.
 */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
function lazyChunk<T extends ComponentType<any>>(
  factory: () => Promise<{ default: T }>,
): LazyExoticComponent<T> {
  let pending: Promise<{ default: T }> | null = null
  const load = (retriesLeft: number): Promise<{ default: T }> => {
    if (pending !== null) return pending
    pending = factory().catch((error) => {
      pending = null
      if (retriesLeft === 0) throw error
      return new Promise<{ default: T }>((resolve, reject) => {
        setTimeout(() => {
          load(retriesLeft - 1).then(resolve, reject)
        }, CHUNK_FETCH_RETRY_DELAY_MS)
      })
    })
    return pending
  }
  return lazy(() => load(CHUNK_FETCH_RETRIES))
}

/**
 * The page area's error boundary: a lazy page chunk that exhausts its
 * retry budget rejects the page's render into here — without the
 * boundary the rejected render would unmount the whole app (a blank
 * board). It shows the terminal state: the note with a Reload that
 * re-attempts the chunk fetch fresh (the app regenerates the lazy
 * definitions — a fresh fetch with a fresh budget), while the bottom
 * bar stays live, so the board is never left blank.
 */
class PageBoundary extends Component<{ onRetry: () => void; children: ReactNode }> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  private handleRetry = () => {
    this.setState({ failed: false })
    this.props.onRetry()
  }
  render() {
    if (this.state.failed) {
      return (
        <p className="note warn">
          This page didn't load. Click Reload to try again.
          <button type="button" className="btn ghost small" onClick={this.handleRetry}>
            Reload
          </button>
        </p>
      )
    }
    return this.props.children
  }
}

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
  // The theme set (the board's look): the registry's default is the
  // current look; the pick persists in localStorage (this surface's
  // settings persistence) and every surface renders in it.
  const [themeSet, pickThemeSet] = useThemeSet()
  // The dynamic weather theme: the board's current weather, polled for
  // the effect (snowing -> snow on the UI, raining -> rain; everything
  // else - and every degraded state - leaves the selected theme
  // standing, with no error surface).
  const { weather, refresh: refreshWeather } = useWeather()
  const [view, setView] = useState<MenuView>('home')
  const [chatOverlayOpen, setChatOverlayOpen] = useState(false)
  // How many times a module's settings saved: the server assembles the HA
  // embed URL from the saved HA URL/token, so the HA page re-fetches it on
  // every settings save (the booleans in the integration status may not
  // change, and the secrets never reach the browser).
  const [configSaves, setConfigSaves] = useState(0)

  // The module pages and the settings page are lazy chunks: the dashboard
  // home (the initial view) loads without carrying every module's page and
  // the settings tree up front — a page fetches its own chunk on first
  // open (the fallback is the app's loading note; the bottom bar stays
  // live the whole time). The dashboard home, its widgets, and the bottom
  // bar are the entry chunk. The terminal state's Reload regenerates the
  // lazy definitions (a fresh fetch with a fresh budget): a lazy
  // component's first promise is its only one, so a re-attempt needs a
  // fresh component.
  const [chunkEpoch, setChunkEpoch] = useState(0)
  const pages = useMemo(
    () => ({
      calendar: lazyChunk(() => import('./components/CalendarPage')),
      homeAssistant: lazyChunk(() => import('./components/HAPage')),
      hermes: lazyChunk(() => import('./components/HermesPage')),
      immich: lazyChunk(() => import('./components/ImmichPage')),
      settings: lazyChunk(() => import('./components/SettingsPage')),
    }),
    [chunkEpoch], // eslint-disable-line react-hooks/exhaustive-deps
  )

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
        <PageBoundary key={currentView} onRetry={() => setChunkEpoch((e) => e + 1)}>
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
              <pages.settings
                cfg={cfg}
                theme={theme}
                onThemeChange={setTheme}
                themeSet={themeSet}
                onThemeSetChange={pickThemeSet}
                boardWeather={cfg.board.weather ?? null}
                weather={weather}
                onWeatherRefresh={refreshWeather}
                modules={modules}
                onBoard={onBoard}
                onIntegrations={onIntegrations}
                onClearChat={() => setChatMsgs([])}
              />
            </Suspense>
          ) : currentView === 'calendar' ? (
            <Suspense fallback={pageFallback}>
              <pages.calendar mode={calendarMode} />
            </Suspense>
          ) : currentView === 'home_assistant' ? (
            <Suspense fallback={pageFallback}>
              <pages.homeAssistant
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
              <pages.immich
                configured={cfg.integrations.immich === true}
                settings={effectiveImmichSettings(cfg.board)}
              />
            </Suspense>
          ) : (
            <Suspense fallback={pageFallback}>
              <pages.hermes msgs={chatMsgs} onAppend={appendChatMsg} />
            </Suspense>
          )}
        </PageBoundary>
      </main>

      <BottomBar
        view={currentView}
        modules={modules}
        onHome={() => setView('home')}
        onModule={(id) => setView(id)}
        onSettings={() => setView('settings')}
      />

      {/* The dynamic weather theme's effect layer (the selected theme's
          snow/rain, worn on top of every surface): fixed and
          pointer-transparent, so it never shifts or obscures content;
          rendered under the chat overlay (the conversation stays
          readable). No effect mounts when there is nothing to show. */}
      <WeatherOverlay effect={weatherEffect(weather)} />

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
