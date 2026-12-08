import { useEffect, useRef, useState, type FormEvent } from 'react'
import { ApiError, api } from '../api'
import { emitRefreshSeconds } from '../refreshBus'
import type { ApiBoard, ApiConfig } from '../types'
import {
  MODULES,
  MODULE_IDS,
  type ModuleId,
  type ModulesState,
} from '../modules'
import type { Theme } from '../theme'
import type { ApiWeather } from '../types'
import SettingsAppearanceSection from './SettingsAppearanceSection'
import SettingsModulesSection from './SettingsModulesSection'
import SettingsUpdatesSection from './SettingsUpdatesSection'

interface Props {
  cfg: ApiConfig | null
  theme: Theme
  onThemeChange: (t: Theme) => void
  themeSet: string
  onThemeSetChange: (id: string) => void
  /** The board's saved weather location (board.weather; absent when unset). */
  boardWeather?: { lat: number; lon: number } | null
  /** The last weather answer (null = not fetched yet). */
  weather: ApiWeather | null
  /** Refresh the weather answer (after a location save). */
  onWeatherRefresh: () => void
  /** The effective module state (derived from the board by the caller). */
  modules: ModulesState
  /** Adopt a board just persisted server-side (keeps the dashboard in sync). */
  onBoard?: (board: ApiBoard) => void
  /** Adopt the integration status a save just changed (the effective
   *  configuration after a module's connection-settings save). */
  onIntegrations?: (integrations: ApiConfig['integrations']) => void
  /** Drop the shared Hermes transcript (the Hermes module's config). */
  onClearChat?: () => void
}

type SectionId = 'appearance' | 'modules' | 'updates'

const SECTIONS: { id: SectionId; label: string }[] = [
  { id: 'appearance', label: 'Appearance' },
  { id: 'modules', label: 'Modules' },
  { id: 'updates', label: 'Updates' },
]

/**
 * The settings page: its own view in the bottom menu bar, like the module
 * pages (the bar's Settings entry navigates to it; there is no settings
 * modal). A genuine page-level treatment: the page fills the content
 * area, its card is the page's single card (full width, like the other
 * pages), and the card's head is the page's title. The card body is a
 * left sidebar menu (Appearance, Modules, Updates) that navigates the
 * sections; under the Modules heading the individual
 * modules are listed as indented sub-pages — the Modules entry is the
 * overall view (every installed module: name, enabled state, widget
 * state), and each indented entry opens that module's own page (its
 * settings, with the existing save behavior and validation). Each
 * section is its own component (Settings*Section.tsx).
 */
export default function SettingsPage({
  cfg,
  theme,
  onThemeChange,
  themeSet,
  onThemeSetChange,
  boardWeather,
  weather,
  onWeatherRefresh,
  modules,
  onBoard,
  onIntegrations,
  onClearChat,
}: Props) {
  const [section, setSection] = useState<SectionId>('modules')
  // The module sub-page under the Modules heading (null = the overall
  // view of the modules).
  const [modulePage, setModulePage] = useState<ModuleId | null>(null)

  // The live-update interval, edited here and persisted server-side. The
  // field adopts the config value only while it still holds the value the
  // config last seeded: the Modules section's saves refresh the config
  // underneath an open page (App adopts the answer via onBoard), and
  // that must not clobber an in-progress edit.
  const [seconds, setSeconds] = useState('30')
  const seededRef = useRef('30')
  const [saving, setSaving] = useState(false)
  const [savedMsg, setSavedMsg] = useState<string | null>(null)
  const [saveErr, setSaveErr] = useState<ApiError | null>(null)

  useEffect(() => {
    if (!cfg) return
    const v = String(cfg.board.refresh_seconds || 30)
    if (seconds === seededRef.current) {
      seededRef.current = v
      setSeconds(v)
    }
    // `seconds` is deliberately not a dependency: the field is adopted
    // only on config changes, and re-running on every keystroke would
    // re-seed an untouched field mid-typing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [cfg])

  const save = async (e: FormEvent) => {
    e.preventDefault()
    const n = Number(seconds)
    if (!Number.isInteger(n)) {
      setSaveErr(
        new ApiError(0, 'bad_value', 'Enter a whole number of seconds.'),
      )
      return
    }
    setSaving(true)
    setSaveErr(null)
    setSavedMsg(null)
    try {
      const board = await api.setRefreshSeconds(n)
      const applied = board.refresh_seconds || n
      setSeconds(String(applied))
      seededRef.current = String(applied)
      setSavedMsg(
        `Saved — the calendar widget now refreshes every ${applied} seconds.`,
      )
      // Let the calendar widget re-arm its timer without a reload.
      emitRefreshSeconds(applied)
    } catch (err) {
      setSaveErr(
        err instanceof ApiError
          ? err
          : new ApiError(0, 'save_failed', String(err)),
      )
    } finally {
      setSaving(false)
    }
  }

  const openSection = (id: SectionId) => {
    setSection(id)
    setModulePage(null)
  }

  const openModule = (id: ModuleId) => {
    setSection('modules')
    setModulePage(id)
  }

  return (
    <div className="page page-settings">
      <section className="card settings">
        <div className="card-head">
          <h2>Settings</h2>
        </div>

        <div className="settings-page-body">
          <nav className="settings-nav" aria-label="Settings sections">
            {SECTIONS.map((s) => (
              <div key={s.id} className="settings-nav-group">
                <button
                  className={
                    section === s.id &&
                    (s.id !== 'modules' || modulePage === null)
                      ? 'on'
                      : ''
                  }
                  aria-current={
                    section === s.id &&
                    (s.id !== 'modules' || modulePage === null)
                      ? 'page'
                      : undefined
                  }
                  onClick={() => openSection(s.id)}
                >
                  {s.label}
                </button>
                {/* The individual module sub-pages, indented under the
                    Modules heading (the hierarchy: Modules is the overall
                    view, each entry is one module's own page). */}
                {s.id === 'modules' &&
                  MODULE_IDS.map((id) => (
                    <button
                      key={id}
                      className={`sub ${modulePage === id ? 'on' : ''}`}
                      aria-current={modulePage === id ? 'page' : undefined}
                      onClick={() => openModule(id)}
                    >
                      {MODULES[id].label}
                    </button>
                  ))}
              </div>
            ))}
          </nav>

          <div className="settings-content">
            {section === 'appearance' && (
              <SettingsAppearanceSection
                theme={theme}
                onThemeChange={onThemeChange}
                themeSet={themeSet}
                onThemeSetChange={onThemeSetChange}
                boardWeather={boardWeather}
                weather={weather}
                onWeatherRefresh={onWeatherRefresh}
                onBoard={onBoard}
              />
            )}

            {section === 'modules' && (
              <SettingsModulesSection
                cfg={cfg}
                modules={modules}
                onBoard={onBoard}
                onIntegrations={onIntegrations}
                onClearChat={onClearChat}
                open={modulePage}
                onOpen={setModulePage}
              />
            )}

            {section === 'updates' && (
              <SettingsUpdatesSection
                seconds={seconds}
                saving={saving}
                savedMsg={savedMsg}
                saveErr={saveErr}
                onSecondsChange={setSeconds}
                onSubmit={save}
              />
            )}
          </div>
        </div>
      </section>
    </div>
  )
}
