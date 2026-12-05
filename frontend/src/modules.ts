import type { HABoardTile, LegacyViews } from './types'

/**
 * The dashboard's module architecture: a module is a menu-bar button, a
 * full page, and a dashboard-home widget the user can enable. The four
 * installed modules subsume the legacy board views: the Calendar module
 * the calendar tile, the Home Assistant module the HA tile views (and the
 * Home tile's dashboard embed), the Hermes module the chat tile, and the
 * Immich module has no legacy view (it is a new integration: the
 * slideshow of an Immich photo server). The legacy "home" and "push" views
 * have no module — their stored data is preserved by the backend but no
 * longer rendered.
 *
 * The state of the installed modules (which are enabled, which widgets
 * are on) persists in the board file's `modules` section — an opaque
 * JSON value the backend stores and passes through but does not
 * interpret. This file is the single owner of the section's shape:
 * normalizeModulesState repairs whatever the board file holds (a freehand
 * surface, plus older board files without the section at all), and
 * modulesPayload builds the complete section a save persists.
 */

export const MODULE_IDS = [
  'calendar',
  'home_assistant',
  'hermes',
  'immich',
] as const

export type ModuleId = (typeof MODULE_IDS)[number]

/** One of a module's dashboard-home widget options. */
export interface ModuleWidgetSpec {
  /** The widget's key in the modules section. */
  key: string
  /** The widget's name (settings UI). */
  label: string
  /** What the widget shows (settings UI). */
  description: string
}

export interface ModuleSpec {
  id: ModuleId
  /** The module's display name (menu bar and settings). */
  label: string
  /** What the module does (settings UI). */
  description: string
  /** The module's widget option for the dashboard home. */
  widget: ModuleWidgetSpec
}

/** The installed modules, in menu-bar order. */
export const MODULES: Record<ModuleId, ModuleSpec> = {
  calendar: {
    id: 'calendar',
    label: 'Calendar',
    description:
      'Your Google calendars: a month view or a schedule of events, with the calendars the board is configured for.',
    widget: {
      key: 'events',
      label: 'Upcoming events',
      description:
        'The next events from your calendars, on the dashboard home.',
    },
  },
  home_assistant: {
    id: 'home_assistant',
    label: 'Home Assistant',
    description:
      'Your Home Assistant: entity tiles (buttons and live states) and the HA dashboard, reached only through the backend.',
    widget: {
      key: 'tiles',
      label: 'Entity tiles',
      description: 'Your Home Assistant tiles, on the dashboard home.',
    },
  },
  hermes: {
    id: 'hermes',
    label: 'Hermes',
    description:
      'Your Hermes agent: a chat page and the voice chat overlay (speak a question, get a captioned answer).',
    widget: {
      key: 'chat',
      label: 'Conversation',
      description: 'The latest Hermes messages, on the dashboard home.',
    },
  },
  immich: {
    id: 'immich',
    label: 'Immich',
    description:
      'Your Immich photo and video library: a slideshow of its photos and videos (all of them, or one album), photos cycled at the configured interval and videos played to their natural end, with optional shuffle.',
    widget: {
      key: 'slideshow',
      label: 'Slideshow',
      description:
        'The slideshow, cycling your Immich images, on the dashboard home.',
    },
  },
}

/** One installed module's state. */
export interface ModuleState {
  /** The module is installed: it has a menu-bar button and a page. */
  enabled: boolean
  /** The module's widget options, keyed by widget key. */
  widgets: Record<string, boolean>
}

/** The effective state of every installed module. */
export interface ModulesState {
  byId: Record<ModuleId, ModuleState>
}

const isPlainObject = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v)

/**
 * What the legacy board was showing (the first-load derivation when the
 * board file has no modules section yet): the Calendar tile visible ⇒ the
 * Calendar widget on; some Home Assistant tile visible ⇒ the Home
 * Assistant widget on; the chat tile visible ⇒ the Hermes widget on. A
 * fresh board (no legacy views at all) shows the Calendar and Hermes
 * widgets; the Home Assistant widget stays off until tiles are
 * configured (a pure tile display with no tiles has nothing to show), and
 * the Immich widget stays off until the module is configured (no server
 * address, no images to show).
 */
function legacyWidgetOn(legacy: LegacyViews | null): Record<ModuleId, boolean> {
  const lv = legacy ?? {}
  const hidden = Array.isArray(lv.hidden) ? lv.hidden : []
  const tiles: HABoardTile[] = Array.isArray(lv.ha_tiles) ? lv.ha_tiles : []
  return {
    calendar: !hidden.includes('calendar'),
    home_assistant: tiles.some(
      (t) => typeof t?.id === 'string' && t.id !== '' && !hidden.includes(t.id),
    ),
    hermes: !hidden.includes('chat'),
    // Immich has no legacy view: nothing to derive from.
    immich: false,
  }
}

/**
 * Repair the board file's modules section into a valid module state:
 *
 * - section absent (or not a JSON object): the first-load derivation —
 *   every module installed (enabled) and each module's widget following
 *   what the legacy board was showing;
 * - section present: per known module id, enabled (a missing or
 *   non-boolean value repairs to true) and each widget option (a missing
 *   or non-boolean value repairs to the legacy derivation, so a section
 *   written before a widget option existed keeps the legacy default);
 *   unknown module ids are dropped (a freehand-edited section must not
 *   crash the board).
 */
export function normalizeModulesState(
  raw: unknown,
  legacy: LegacyViews | null,
): ModulesState {
  const hasSection = isPlainObject(raw)
  const inherited = legacyWidgetOn(legacy)
  const byId = {} as Record<ModuleId, ModuleState>
  for (const id of MODULE_IDS) {
    const spec = MODULES[id]
    let enabled = true
    let widget: boolean = inherited[id]
    if (hasSection) {
      const m = raw[id]
      if (isPlainObject(m)) {
        if (typeof m.enabled === 'boolean') enabled = m.enabled
        const w = m.widgets
        if (isPlainObject(w)) {
          const flag = w[spec.widget.key]
          if (typeof flag === 'boolean') widget = flag
        }
      }
    }
    byId[id] = { enabled, widgets: { [spec.widget.key]: widget } }
  }
  return { byId }
}

/**
 * The complete modules section a save persists: every installed module,
 * with its enabled flag and its widget options (a module always persists
 * the full key set, so the section is the authoritative state once
 * written).
 */
export function modulesPayload(
  state: ModulesState,
): Record<string, { enabled: boolean; widgets: Record<string, boolean> }> {
  const out: Record<
    string,
    { enabled: boolean; widgets: Record<string, boolean> }
  > = {}
  for (const id of MODULE_IDS) {
    const s = state.byId[id]
    const key = MODULES[id].widget.key
    out[id] = {
      enabled: s.enabled,
      widgets: { [key]: s.widgets[key] === true },
    }
  }
  return out
}

/** The modules the menu bar shows, in menu order. */
export function enabledModules(state: ModulesState): ModuleSpec[] {
  return MODULE_IDS.filter((id) => state.byId[id].enabled).map(
    (id) => MODULES[id],
  )
}

/** A module's widget is on: the module is installed and the option is enabled. */
export function widgetOn(state: ModulesState, id: ModuleId): boolean {
  const s = state.byId[id]
  return s.enabled && s.widgets[MODULES[id].widget.key] === true
}
