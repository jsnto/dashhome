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
 * The Modules settings: the overall view (every installed module: its
 * name, its enabled state, and its widget state) and each module's own
 * sub-page (the module's settings — e.g. the Immich module's server
 * address, source, interval, and shuffle — with the existing save
 * behavior and validation). The sub-pages are reached from the sidebar
 * (the module entries indented under the Modules heading) and from a
 * row's Open button; the back button returns to the overall view.
 *
 * A module is a plugin-like unit — a menu-bar button, a full page, and
 * a widget option for the dashboard home — and the user can add it to
 * (enable) or remove it from (disable) the dashboard, toggle its widget,
 * and edit its configuration (the section's per-module config component).
 * The toggles act from both surfaces (the overall view and the module's
 * own page) through the same save.
 *
 * The state persists in the board file's modules section (PUT
 * /api/config/modules, the backend stores the section verbatim); the
 * per-module configurations live in their own board-file fields (the
 * calendar mode and calendars, the HA tiles and embed settings, each
 * module's connection settings) and save through their own endpoints.
 */
export default function SettingsModulesSection({
  cfg,
  modules,
  onBoard,
  onIntegrations,
  onClearChat,
  open,
  onOpen,
}: {
  cfg: ApiConfig | null
  modules: ModulesState
  onBoard?: (board: ApiBoard) => void
  /** Adopt the integration status a connection-settings save just
   *  changed (passed to the module's config). */
  onIntegrations?: (integrations: ApiConfig['integrations']) => void
  onClearChat?: () => void
  /** The module sub-page under the Modules heading (null = the overall
   *  view of the modules). */
  open: ModuleId | null
  /** Open a module's sub-page (or the overall view, with null). */
  onOpen: (id: ModuleId | null) => void
}) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)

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

  // The module's enabled and widget toggles (the same save from both
  // surfaces: the overall view and the module's own page).
  const toggles = (id: ModuleId) => {
    const spec = MODULES[id]
    const s = modules.byId[id]
    const widgetKey = spec.widget.key
    return (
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
        {statusDot(id)}
      </div>
    )
  }

  // The module's configuration (its per-module config component).
  const config = (id: ModuleId) => {
    switch (id) {
      case 'calendar':
        return (
          <CalendarModuleConfig
            cfg={cfg}
            busy={busy}
            onBoard={onBoard}
            onIntegrations={onIntegrations}
          />
        )
      case 'home_assistant':
        return (
          <HAModuleConfig
            cfg={cfg}
            busy={busy}
            onBoard={onBoard}
            onIntegrations={onIntegrations}
          />
        )
      case 'hermes':
        return (
          <HermesModuleConfig
            cfg={cfg}
            busy={busy}
            onBoard={onBoard}
            onClearChat={onClearChat}
            onIntegrations={onIntegrations}
          />
        )
      case 'immich':
        return (
          <ImmichModuleConfig
            cfg={cfg}
            busy={busy}
            onBoard={onBoard}
            onIntegrations={onIntegrations}
          />
        )
    }
  }

  // The module's own page (the sub-page under the Modules heading): the
  // module's name and state, its toggles, and its settings.
  if (open !== null) {
    const spec = MODULES[open]
    return (
      <section className="settings-section module-page">
        <div className="module-page-head">
          <button
            type="button"
            className="btn ghost small module-page-back"
            aria-label="Back to the modules list"
            onClick={() => onOpen(null)}
          >
            ←&ensp;Modules
          </button>
          <h3 className="module-page-title">{spec.label}</h3>
        </div>
        <p className="note">{spec.description}</p>

        {err && (
          <p className="note err">
            {err.code} — {err.detail}
          </p>
        )}

        <div className="module-page-state">{toggles(open)}</div>
        <div className="module-config">{spec.widget.description}</div>
        {config(open)}
      </section>
    )
  }

  // The overall view: every installed module — its name, its enabled
  // state (Installed/Removed), and its widget state (the widget toggle) —
  // with a shortcut to the module's own page.
  return (
    <section className="settings-section">
      <h3>Modules</h3>
      <p className="note">
        Each module is a plugin-like unit: a button in the menu bar, a page of
        its own, and a widget option for the dashboard home. Add or remove
        modules (their menu buttons and widgets), toggle each widget, and open a
        module's page for its settings.
      </p>

      {err && (
        <p className="note err">
          {err.code} — {err.detail}
        </p>
      )}

      {MODULE_IDS.map((id) => {
        const spec = MODULES[id]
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
                  checked={modules.byId[id].enabled}
                  disabled={busy}
                  aria-label={`${spec.label} module installed`}
                  onChange={(e) => withPatch(id, { enabled: e.target.checked })}
                />
                {modules.byId[id].enabled ? 'Installed' : 'Removed'}
              </label>
              <label className="view-toggle">
                <input
                  type="checkbox"
                  checked={modules.byId[id].widgets[spec.widget.key] === true}
                  disabled={busy || !modules.byId[id].enabled}
                  aria-label={`${spec.label} ${spec.widget.label} widget`}
                  onChange={(e) => withPatch(id, { widget: e.target.checked })}
                />
                Widget: {spec.widget.label}
              </label>
              <button
                type="button"
                className="btn small"
                aria-label={`Open ${spec.label} settings`}
                onClick={() => onOpen(id)}
              >
                Open
              </button>
            </div>
          </div>
        )
      })}
    </section>
  )
}
