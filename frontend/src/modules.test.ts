import { describe, expect, it } from 'vitest'
import {
  enabledModules,
  MODULES,
  normalizeModulesState,
  modulesPayload,
  widgetOn,
  type ModulesState,
} from './modules'

/** The fresh-board state: every module installed; the Calendar and
 *  Hermes widgets on, the Home Assistant and Immich widgets off (no
 *  tiles to show / no legacy view to derive the slideshow from). */
const freshBoard: ModulesState = {
  byId: {
    calendar: { enabled: true, widgets: { events: true } },
    home_assistant: { enabled: true, widgets: { tiles: false } },
    hermes: { enabled: true, widgets: { chat: true } },
    immich: { enabled: true, widgets: { slideshow: false } },
  },
}

describe('the module specs', () => {
  it('installs the four modules, each with a single widget option', () => {
    expect(Object.keys(MODULES).sort()).toEqual([
      'calendar',
      'hermes',
      'home_assistant',
      'immich',
    ])
    for (const id of Object.keys(MODULES) as (keyof typeof MODULES)[]) {
      const spec = MODULES[id]
      expect(spec.id).toBe(id)
      expect(spec.label.length).toBeGreaterThan(0)
      expect(spec.description.length).toBeGreaterThan(0)
      expect(spec.widget.key.length).toBeGreaterThan(0)
      expect(spec.widget.label.length).toBeGreaterThan(0)
    }
  })
})

describe('normalizeModulesState', () => {
  it('with no section and no legacy board: every module installed, Calendar and Hermes widgets on, HA widget off (no tiles)', () => {
    expect(normalizeModulesState(undefined, null)).toEqual(freshBoard)
    expect(normalizeModulesState('garbage', null)).toEqual(freshBoard)
  })

  it('derives the first-load state from the legacy board (what it was showing)', () => {
    // The legacy board hid the calendar tile, had one visible and one
    // hidden HA tile, and hid the chat tile:
    expect(
      normalizeModulesState(undefined, {
        hidden: ['calendar', 'chat', 'ha-gone'],
        ha_tiles: [
          { id: 'ha-gone', entity: 'light.x', kind: 'button' },
          { id: 'ha-stay', entity: 'light.y', kind: 'button' },
        ],
      } as never),
    ).toEqual({
      byId: {
        calendar: { enabled: true, widgets: { events: false } },
        home_assistant: { enabled: true, widgets: { tiles: true } },
        hermes: { enabled: true, widgets: { chat: false } },
        // Immich has no legacy view: installed, widget off.
        immich: { enabled: true, widgets: { slideshow: false } },
      },
    })
    // …and a legacy board with no HA tiles at all leaves the HA widget off.
    expect(
      normalizeModulesState(undefined, {
        hidden: ['ha-1'],
        ha_tiles: [],
      } as never).byId.home_assistant.widgets.tiles,
    ).toBe(false)
  })

  it('repairs a freehand-edited section (missing values fall back, junk is dropped)', () => {
    const s = normalizeModulesState(
      {
        calendar: { widgets: { events: 'yes' } }, // non-boolean flag → repair
        hermes: 'nope', // not an object → repair to the legacy default
      } as never,
      null,
    )
    expect(s).toEqual(freshBoard)
  })

  it('honors the section: disabled modules and off widgets', () => {
    const s = normalizeModulesState(
      {
        calendar: { enabled: false, widgets: { events: false } },
        home_assistant: { enabled: true, widgets: { tiles: false } },
        hermes: { enabled: true, widgets: { chat: true } },
      } as never,
      {
        hidden: [],
        ha_tiles: [{ id: 'ha-1', entity: 'light.x', kind: 'button' }],
      } as never,
    )
    expect(s.byId.calendar.enabled).toBe(false)
    expect(s.byId.calendar.widgets.events).toBe(false)
    expect(s.byId.home_assistant.widgets.tiles).toBe(false)
    expect(s.byId.hermes).toEqual({ enabled: true, widgets: { chat: true } })
  })

  it('ignores unknown module ids (a hand-edited section must not crash the board)', () => {
    const s = normalizeModulesState({ bogus: { enabled: true } } as never, null)
    expect(s).toEqual(freshBoard)
    expect('bogus' in s.byId).toBe(false)
  })

  it('keeps the legacy derivation as the fallback for widget flags the section omits', () => {
    const s = normalizeModulesState(
      { calendar: { enabled: false } } as never,
      { hidden: ['chat'], ha_tiles: [] } as never,
    )
    // The section says nothing about the widgets: the legacy board was
    // hiding the chat tile and had no HA tiles → those widgets stay off.
    expect(s.byId.hermes.widgets.chat).toBe(false)
    expect(s.byId.home_assistant.widgets.tiles).toBe(false)
    expect(s.byId.calendar.widgets.events).toBe(true) // nothing hid the calendar tile
  })
})

describe('modulesPayload', () => {
  it('persists every installed module with its full widget key set', () => {
    const state: ModulesState = {
      byId: {
        calendar: { enabled: true, widgets: { events: true } },
        home_assistant: { enabled: false, widgets: { tiles: true } },
        hermes: { enabled: true, widgets: { chat: false } },
        immich: { enabled: true, widgets: { slideshow: false } },
      },
    }
    expect(modulesPayload(state)).toEqual({
      calendar: { enabled: true, widgets: { events: true } },
      // a disabled module keeps its widget choice (the flag is persisted
      // as-is; widgetOn gates on the module being installed)
      home_assistant: { enabled: false, widgets: { tiles: true } },
      hermes: { enabled: true, widgets: { chat: false } },
      immich: { enabled: true, widgets: { slideshow: false } },
    })
  })

  it('round-trips through normalizeModulesState', () => {
    const state: ModulesState = {
      byId: {
        calendar: { enabled: false, widgets: { events: true } },
        home_assistant: { enabled: true, widgets: { tiles: true } },
        hermes: { enabled: true, widgets: { chat: true } },
        immich: { enabled: true, widgets: { slideshow: true } },
      },
    }
    expect(normalizeModulesState(modulesPayload(state), null)).toEqual(state)
  })
})

describe('widgetOn / enabledModules', () => {
  it('a widget is on only when its module is installed and the option is enabled', () => {
    expect(widgetOn(freshBoard, 'calendar')).toBe(true)
    const s = normalizeModulesState(
      { home_assistant: { enabled: false, widgets: { tiles: true } } } as never,
      null,
    )
    expect(widgetOn(s, 'home_assistant')).toBe(false)
    const off = normalizeModulesState(
      { hermes: { enabled: true, widgets: { chat: false } } } as never,
      null,
    )
    expect(widgetOn(off, 'hermes')).toBe(false)
  })

  it('the menu-bar modules are the installed ones, in menu order', () => {
    expect(enabledModules(freshBoard).map((m) => m.id)).toEqual([
      'calendar',
      'home_assistant',
      'hermes',
      'immich',
    ])
    const s = normalizeModulesState(
      { calendar: { enabled: false } } as never,
      null,
    )
    expect(enabledModules(s).map((m) => m.id)).toEqual([
      'home_assistant',
      'hermes',
      'immich',
    ])
  })
})
