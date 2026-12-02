import { useState } from 'react'
import { ApiError, api } from '../api'
import type { ApiBoard, ApiConfig } from '../types'
import {
  MODULES,
  MODULE_IDS,
  type ModuleId,
  type ModulesState,
  modulesPayload,
} from '../modules'
import CalendarModuleConfig from './modules/CalendarModuleConfig'
import HAModuleConfig from './modules/HAModuleConfig'
import HermesModuleConfig from './modules/HermesModuleConfig'
import ImmichModuleConfig from './modules/ImmichModuleConfig'

/**
 * The Modules page: the installed modules, one row each. A module is a
 * plugin-like unit — a menu-bar button, a full page, and a widget option
 * for the dashboard home — and the user can add it to (enable) or remove
 * it from (disable) the dashboard here, toggle its widget, and edit its
 * configuration (the section's per-module config component).
 *
 * The state persists in the board file's modules section (PUT
 * /api/config/modules, the backend stores the section verbatim); the
 * per-module configurations live in their own board-file fields (the
 * calendar mode and calendars, the HA tiles and embed settings) and save
 * through their own endpoints.
 */
export default function SettingsModulesSection({
  cfg,
  modules,
  onBoard,
  onClearChat,
}: {
  cfg: ApiConfig | null
  modules: ModulesState
  onBoard?: (board: ApiBoard) => void
  onClearChat?: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [open, setOpen] = useState<ModuleId | null>('calendar')

  if (cfg === null) {
    return (
      <section className="settings-section">
        <h3>Modules</h3>
        <p className="note">Loading…</p>
      </section>
    )
  }

  // Persist the complete module state (every installed module) through
  // the modules-section endpoint. The server's answer (the saved board,
  // with the section verbatim) is adopted by the caller, so the toggles
  // re-render from the persisted state.
  const saveState = (next: ModulesState) => {
    if (busy) return
    setBusy(true)
    setErr(null)
    api
      .setModules(modulesPayload(next))
      .then((board) => onBoard?.(board))
      .catch((e) =>
        setErr(
          e instanceof ApiError ? e : new ApiError(0, 'save_failed', String(e)),
        ),
      )
      .finally(() => setBusy(false))
  }

  const withPatch = (
    id: ModuleId,
    patch: Partial<{ enabled: boolean; widget: boolean }>,
  ) => {
    const s = modules.byId[id]
    const key = MODULES[id].widget.key
    saveState({
      byId: {
        ...modules.byId,
        [id]: {
          enabled: patch.enabled ?? s.enabled,
          widgets: { ...s.widgets, [key]: patch.widget ?? s.widgets[key] },
        },
      },
    })
  }

  // The module's connection status dot (from the integration status).
  const statusDot = (id: ModuleId) => {
    const i = cfg.integrations
    const ok =
      id === 'calendar'
        ? i.google.configured
        : id === 'home_assistant'
          ? i.homeassistant
          : id === 'hermes'
            ? i.hermes_chat
            : i.immich
    return (
      <span
        className={`dot ${ok ? 'ok' : 'off'}`}
        title={ok ? 'Configured' : 'Not configured'}
      >
        {ok ? 'Configured' : 'Not configured'}
      </span>
    )
  }

  return (
    <section className="settings-section">
      <h3>Modules</h3>
      <p className="note">
        Each module is a plugin-like unit: a button in the menu bar, a page of
        its own, and a widget option for the dashboard home. Add or remove
        modules (their menu buttons and widgets), and edit each one's
        configuration.
      </p>

      {err && (
        <p className="note err">
          {err.code} — {err.detail}
        </p>
      )}

      {MODULE_IDS.map((id) => {
        const spec = MODULES[id]
        const s = modules.byId[id]
        const widgetKey = spec.widget.key
        const isOpen = open === id
        return (
          <div className="module" key={id}>
            <div className="module-head">
              <div className="module-title">
                <span className="module-name">{spec.label}</span>
                {statusDot(id)}
              </div>
              <div className="module-desc">{spec.description}</div>
            </div>

            <div className="module-controls">
              <label className="view-toggle">
                <input
                  type="checkbox"
                  checked={s.enabled}
                  disabled={busy}
                  aria-label={`${spec.label} module installed`}
                  onChange={(e) => withPatch(id, { enabled: e.target.checked })}
                />
                {s.enabled ? 'Installed' : 'Removed'}
              </label>
              <label className="view-toggle">
                <input
                  type="checkbox"
                  checked={s.widgets[widgetKey] === true}
                  disabled={busy || !s.enabled}
                  aria-label={`${spec.label} ${spec.widget.label} widget`}
                  onChange={(e) => withPatch(id, { widget: e.target.checked })}
                />
                Widget: {spec.widget.label}
              </label>
              <button
                type="button"
                className="btn ghost small"
                aria-expanded={isOpen}
                onClick={() => setOpen(isOpen ? null : id)}
              >
                {isOpen ? 'Hide configuration' : 'Edit configuration'}
              </button>
            </div>

            {isOpen && (
              <div className="module-config">
                {spec.widget.description}
                {id === 'calendar' && (
                  <CalendarModuleConfig
                    cfg={cfg}
                    busy={busy}
                    onBoard={onBoard}
                  />
                )}
                {id === 'home_assistant' && (
                  <HAModuleConfig cfg={cfg} busy={busy} onBoard={onBoard} />
                )}
                {id === 'hermes' && (
                  <HermesModuleConfig
                    cfg={cfg}
                    busy={busy}
                    onClearChat={onClearChat}
                  />
                )}
                {id === 'immich' && (
                  <ImmichModuleConfig cfg={cfg} busy={busy} onBoard={onBoard} />
                )}
              </div>
            )}
          </div>
        )
      })}
    </section>
  )
}
