import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { REFRESH_SECONDS_EVENT } from './refreshBus'
import { normalizeModulesState, type ModulesState } from './modules'
import { DEFAULT_IMMICH_URL } from './utils'
import type { ApiBoard, ApiConfig } from './types'
import type { Theme } from './theme'
import SettingsPanel from './components/SettingsPanel'

/** Fixture: HA configured, Google configured but awaiting sign-in, chat
 *  and push off, and the integrations view reports Immich on (the home-lab
 *  default address applies when no address is stored, so the module is
 *  configured out of the box — the mock mirrors the backend). */
const fixtureConfig: ApiConfig = {
  board: {
    ha_entities: [],
    ha_labels: {},
    calendars: [{ id: 'c1@example.com', label: 'Family' }],
    refresh_seconds: 30,
    views: { order: [], hidden: [], calendar_mode: 'month', sizes: {}, ha_tiles: [] },
    modules: null,
    ha_embed: null,
    immich: null,
  },
  integrations: {
    homeassistant: true,
    google: {
      configured: true,
      mode: 'oauth',
      login_required: true,
      login_url: 'https://accounts.example.com/login',
    },
    hermes_chat: false,
    hermes_push: false,
    immich: true,
  },
}

interface PanelProps {
  cfg?: ApiConfig | null
  theme?: Theme
  modules?: ModulesState
  onBoard?: (b: ApiBoard) => void
  onClearChat?: () => void
  onClose?: () => void
}

function renderPanel(props: PanelProps = {}) {
  const onThemeChange = vi.fn()
  const onClose = props.onClose ?? vi.fn()
  const view = render(
    <SettingsPanel
      cfg={props.cfg ?? fixtureConfig}
      theme={props.theme ?? 'dark'}
      onThemeChange={onThemeChange}
      modules={props.modules ?? normalizeModulesState(fixtureConfig.board.modules, fixtureConfig.board.views ?? null)}
      onBoard={props.onBoard}
      onClearChat={props.onClearChat}
      onClose={onClose}
    />,
  )
  return { ...view, onThemeChange, onClose }
}

/** Renders the panel wired the way App wires it: a save's answer is
 *  adopted into the config underneath the open panel (onBoard), so the
 *  saved state re-renders live. */
function renderPanelLive(initial: ApiConfig) {
  function Harness() {
    const [cfg, setCfg] = useState<ApiConfig | null>(initial)
    return (
      <SettingsPanel
        cfg={cfg}
        theme="dark"
        onThemeChange={() => {}}
        modules={normalizeModulesState(cfg?.board.modules, cfg?.board.views ?? null)}
        onBoard={(board) => setCfg((c) => (c ? { ...c, board } : c))}
        onClose={() => {}}
      />
    )
  }
  return render(<Harness />)
}

/** Navigate the sidebar to a section. */
function go(section: 'Appearance' | 'Modules' | 'Services' | 'Updates') {
  fireEvent.click(screen.getByRole('button', { name: section }))
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

const haEntity = {
  entity_id: 'light.kitchen',
  label: 'Kitchen',
  friendly: 'Kitchen light',
  state: 'on',
  attributes: {},
  last_updated: '2026-01-01T00:00:00Z',
  last_changed: '2026-01-01T00:00:00Z',
}

/** Stub the module-related endpoints against a mutable in-memory board:
 *  the modules section (stored verbatim), the views merge
 *  (calendar_mode / ha_tiles), the calendar list, the HA embed settings,
 *  the Immich settings, and the HA/Immich metadata the module configs
 *  fetch. The Immich stub mirrors the backend's contract: a save is a
 *  complete section, the API key excepted (null/omitted keeps the stored
 *  key, "" clears it, a value sets it — the key itself is held
 *  server-side by the stub and masked on every answer, like the
 *  backend's board surface); the album list resolves the SAVED address
 *  the way the backend does (the stored address, or the home-lab
 *  default when none is stored), against that server's albums. */
function stubModuleApis(initial: ApiBoard) {
  const board: ApiBoard = { ...initial }
  const calls: { url: string; body: unknown }[] = []
  const responses: { url: string; immich: Record<string, unknown> | null }[] = []
  // The two servers' album lists (the oracle: a saved-address change must
  // make the picker re-list against the new server, not the old one).
  const albumsByServer: Record<string, { id: string; name: string; asset_count: number }[]> = {
    [DEFAULT_IMMICH_URL]: [
      { id: 'a1', name: 'Vacation', asset_count: 12 },
      { id: 'a2', name: 'Kids', asset_count: 3 },
    ],
    'http://immich.local:2283': [{ id: 'b1', name: 'Beach', asset_count: 5 }],
  }
  // The key the (server-side) backend holds: the board surface never
  // exposes it, so the stub keeps it apart from the board.
  const initialKey = initial.immich?.api_key
  let immichKey = typeof initialKey === 'string' ? initialKey : ''
  let albumsCalls = 0
  const savedImmichUrl = () => {
    const u = board.immich?.url
    return typeof u === 'string' && u.trim() !== '' ? u.trim() : DEFAULT_IMMICH_URL
  }
  const fetchMock = vi.fn(async (input: unknown, init?: RequestInit) => {
    const url = String(input)
    if (init?.method === 'PUT' && url.startsWith('/api/config/')) {
      const body = JSON.parse(String(init.body))
      calls.push({ url, body })
      if (url === '/api/config/modules') board.modules = body
      if (url === '/api/config/views') {
        const cur = (board.views ?? {
          order: [],
          hidden: [],
          calendar_mode: 'month',
          sizes: {},
          ha_tiles: [],
        }) as Record<string, unknown>
        if (body.calendar_mode !== undefined) cur.calendar_mode = body.calendar_mode
        if (body.ha_tiles !== undefined) cur.ha_tiles = body.ha_tiles
        board.views = cur as never
      }
      if (url === '/api/config/calendars') board.calendars = body.calendars as never
      if (url === '/api/config/ha-embed') board.ha_embed = body as never
      if (url === '/api/config/immich') {
        const b = body as Record<string, unknown>
        if (b.api_key != null) immichKey = String(b.api_key)
        const section: Record<string, unknown> = { ...b }
        delete section.api_key
        if (immichKey !== '') section.api_key_set = true
        board.immich = section as never
        responses.push({ url, immich: section })
      }
      return json({ board })
    }
    if (url === '/api/ha/entities') return json({ entities: [haEntity], total: 1 })
    if (url === '/api/ha/dashboards') {
      return json({ dashboards: [{ url_path: 'energy', title: 'Energy' }] })
    }
    if (url === '/api/immich/albums') {
      albumsCalls++
      return json({ albums: albumsByServer[savedImmichUrl()] ?? [] })
    }
    return json({ error: 'not_configured', detail: 'integration not configured' }, 503)
  })
  vi.stubGlobal('fetch', fetchMock)
  return { board, calls, responses, albumsCalls: () => albumsCalls }
}

/** The module row in the Modules section (menu-bar order: Calendar, Home
 *  Assistant, Hermes, Immich). */
function moduleRow(index: number): HTMLElement {
  const rows = document.querySelectorAll('.module')
  expect(rows.length).toBeGreaterThanOrEqual(index + 1)
  return rows[index] as HTMLElement
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('settings: page and sidebar', () => {
  it('opens on the Modules section and navigates the sections from the sidebar', () => {
    renderPanel()
    // The sidebar lists every section.
    for (const label of ['Appearance', 'Modules', 'Services', 'Updates']) {
      expect(screen.getByRole('button', { name: label })).toBeTruthy()
    }
    // The Modules section is the default.
    expect(screen.getByRole('heading', { name: 'Modules' })).toBeTruthy()
    expect(screen.queryByRole('heading', { name: 'Updates' })).toBeNull()

    go('Updates')
    expect(screen.getByRole('heading', { name: 'Updates' })).toBeTruthy()
    expect(screen.queryByRole('heading', { name: 'Modules' })).toBeNull()

    go('Appearance')
    expect(screen.getByRole('heading', { name: 'Appearance' })).toBeTruthy()
  })

  it('closes when the user clicks the backdrop outside the card', () => {
    const onClose = vi.fn()
    renderPanel({ onClose })
    const wrap = document.querySelector('.settings-wrap') as HTMLElement
    const card = document.querySelector('.card.settings') as HTMLElement
    expect(wrap).toBeTruthy()
    expect(card).toBeTruthy()

    // A click on the backdrop area itself (not the card) closes.
    fireEvent.pointerDown(wrap)
    fireEvent.click(wrap)
    expect(onClose).toHaveBeenCalledTimes(1)

    // A click inside the card does not close.
    fireEvent.click(card)
    expect(onClose).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole('heading', { name: 'Settings' }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('keeps the panel open when a press starts inside the card and releases on the backdrop', () => {
    const onClose = vi.fn()
    renderPanel({ onClose })
    const wrap = document.querySelector('.settings-wrap') as HTMLElement
    const card = document.querySelector('.card.settings') as HTMLElement

    // A text-selection drag: the press starts inside the card, the click
    // lands on the backdrop (the common ancestor) — the panel must stay
    // open.
    fireEvent.pointerDown(card)
    fireEvent.click(wrap)
    expect(onClose).not.toHaveBeenCalled()

    // A plain press starting on the backdrop still closes.
    fireEvent.pointerDown(wrap)
    fireEvent.click(wrap)
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('still closes from the Close button and on Escape', () => {
    const onClose = vi.fn()
    renderPanel({ onClose })
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(onClose).toHaveBeenCalledTimes(1)
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(2)
  })
})

describe('settings: the Modules page', () => {
  it('lists the installed modules with their installed and widget toggles', () => {
    renderPanel()
    // One row per installed module, in menu-bar order.
    expect(document.querySelectorAll('.module')).toHaveLength(4)
    expect(screen.getByRole('checkbox', { name: 'Calendar module installed' })).toBeTruthy()
    expect(screen.getByRole('checkbox', { name: 'Calendar Upcoming events widget' })).toBeTruthy()
    expect(screen.getByRole('checkbox', { name: 'Home Assistant module installed' })).toBeTruthy()
    expect(screen.getByRole('checkbox', { name: 'Home Assistant Entity tiles widget' })).toBeTruthy()
    expect(screen.getByRole('checkbox', { name: 'Hermes module installed' })).toBeTruthy()
    expect(screen.getByRole('checkbox', { name: 'Hermes Conversation widget' })).toBeTruthy()
    expect(screen.getByRole('checkbox', { name: 'Immich module installed' })).toBeTruthy()
    expect(screen.getByRole('checkbox', { name: 'Immich Slideshow widget' })).toBeTruthy()
    // The legacy fixture showed every legacy view except the (absent) HA
    // tiles: every module installed, the Calendar and Hermes widgets on,
    // the HA widget off (the legacy board had no HA tiles to show), the
    // Immich widget off (no legacy view to derive it from).
    expect((screen.getByRole('checkbox', { name: 'Calendar module installed' }) as HTMLInputElement).checked).toBe(true)
    expect((screen.getByRole('checkbox', { name: 'Calendar Upcoming events widget' }) as HTMLInputElement).checked).toBe(true)
    expect((screen.getByRole('checkbox', { name: 'Home Assistant module installed' }) as HTMLInputElement).checked).toBe(true)
    expect((screen.getByRole('checkbox', { name: 'Home Assistant Entity tiles widget' }) as HTMLInputElement).checked).toBe(false)
    expect((screen.getByRole('checkbox', { name: 'Hermes module installed' }) as HTMLInputElement).checked).toBe(true)
    expect((screen.getByRole('checkbox', { name: 'Hermes Conversation widget' }) as HTMLInputElement).checked).toBe(true)
    expect((screen.getByRole('checkbox', { name: 'Immich module installed' }) as HTMLInputElement).checked).toBe(true)
    expect((screen.getByRole('checkbox', { name: 'Immich Slideshow widget' }) as HTMLInputElement).checked).toBe(false)
  })

  it('removing a module uninstalls it and persists the complete section', async () => {
    const { calls } = stubModuleApis(fixtureConfig.board)
    renderPanelLive(fixtureConfig)

    fireEvent.click(screen.getByRole('checkbox', { name: 'Home Assistant module installed' }))

    // The complete section (every installed module) is the persisted body…
    await waitFor(() =>
      expect(
        calls.find((c) => c.url === '/api/config/modules')?.body,
      ).toEqual({
        calendar: { enabled: true, widgets: { events: true } },
        // the HA widget derives off for this fixture (the legacy board had
        // no HA tiles), and the flag persists as-is
        home_assistant: { enabled: false, widgets: { tiles: false } },
        hermes: { enabled: true, widgets: { chat: true } },
        // the Immich widget derives off (no legacy view), persisted as-is
        immich: { enabled: true, widgets: { slideshow: false } },
      }),
    )
    // …and the saved state re-renders live: the row reads Removed and the
    // widget toggle is disabled (the module is off the dashboard).
    await waitFor(() => expect(within(moduleRow(1)).getByText('Removed')).toBeTruthy())
    expect(
      (
        within(moduleRow(1)).getByRole('checkbox', {
          name: 'Home Assistant Entity tiles widget',
        }) as HTMLInputElement
      ).disabled,
    ).toBe(true)
  })

  it('toggling a widget option persists the section with the option flipped', async () => {
    stubModuleApis(fixtureConfig.board)
    const onBoard = vi.fn()
    renderPanel({ onBoard })

    fireEvent.click(screen.getByRole('checkbox', { name: 'Calendar Upcoming events widget' }))

    await waitFor(() => expect(onBoard).toHaveBeenCalledTimes(1))
    const section = (onBoard.mock.calls[0][0] as ApiBoard).modules as Record<
      string,
      { enabled: boolean; widgets: Record<string, boolean> }
    >
    expect(section.calendar).toEqual({ enabled: true, widgets: { events: false } })
    // The other modules are untouched.
    expect(section.hermes).toEqual({ enabled: true, widgets: { chat: true } })
  })

  it('the Calendar configuration (open by default) switches the page view and saves calendar_mode', async () => {
    const { board, calls } = stubModuleApis(fixtureConfig.board)
    renderPanel()

    // The Calendar row's configuration is expanded by default: the page
    // view tabs and the configured-calendars list are visible.
    expect(within(moduleRow(0)).getByRole('button', { name: 'Schedule' })).toBeTruthy()
    expect(within(moduleRow(0)).getByRole('button', { name: 'Month grid' })).toBeTruthy()
    expect(within(moduleRow(0)).getByText('Family')).toBeTruthy()

    fireEvent.click(within(moduleRow(0)).getByRole('button', { name: 'Schedule' }))
    await waitFor(() => expect(board.views).toMatchObject({ calendar_mode: 'schedule' }))
    expect(calls.find((c) => c.url === '/api/config/views')?.body).toEqual({
      calendar_mode: 'schedule',
    })
  })

  it('adds and removes a calendar from the configured list', async () => {
    const { board, calls } = stubModuleApis(fixtureConfig.board)
    renderPanelLive(fixtureConfig)

    const row = moduleRow(0)
    fireEvent.change(within(row).getByLabelText('Calendar id'), {
      target: { value: 'me@example.com' },
    })
    fireEvent.change(within(row).getByLabelText('Calendar label'), {
      target: { value: 'Mine' },
    })
    fireEvent.click(within(row).getByRole('button', { name: 'Add calendar' }))

    await waitFor(() =>
      expect(board.calendars).toEqual([
        { id: 'c1@example.com', label: 'Family' },
        { id: 'me@example.com', label: 'Mine' },
      ]),
    )
    expect(calls.find((c) => c.url === '/api/config/calendars')?.body).toEqual({
      calendars: [
        { id: 'c1@example.com', label: 'Family' },
        { id: 'me@example.com', label: 'Mine' },
      ],
    })

    fireEvent.click(within(row).getByRole('button', { name: 'Remove calendar Mine' }))
    await waitFor(() =>
      expect(board.calendars).toEqual([{ id: 'c1@example.com', label: 'Family' }]),
    )
  })

  it('the Home Assistant configuration adds an entity tile and saves the embed settings', async () => {
    const { board, calls } = stubModuleApis(fixtureConfig.board)
    renderPanel()

    // Expand the Home Assistant row's configuration.
    const row = moduleRow(1)
    fireEvent.click(within(row).getByRole('button', { name: 'Edit configuration' }))
    expect(within(row).getByRole('heading', { name: 'Entity tiles' })).toBeTruthy()
    expect(within(row).getByRole('heading', { name: 'Dashboard embed' })).toBeTruthy()

    // Add a button tile for the entity (the picker is fed by the backend).
    await within(row).findByText('Kitchen')
    fireEvent.change(within(row).getByLabelText('Home Assistant entity'), {
      target: { value: 'light.kitchen' },
    })
    fireEvent.click(within(row).getByRole('button', { name: 'Add tile' }))
    await waitFor(() =>
      expect(board.views).toMatchObject({
        ha_tiles: [{ id: 'ha-1', entity: 'light.kitchen', kind: 'button' }],
      }),
    )
    expect(calls.find((c) => c.url === '/api/config/views')?.body).toEqual({
      ha_tiles: [{ id: 'ha-1', entity: 'light.kitchen', kind: 'button' }],
    })

    // Save the embed settings: the path is sent as-is, the token flag off.
    fireEvent.change(within(row).getByLabelText('Embedded HA dashboard url_path'), {
      target: { value: 'energy' },
    })
    fireEvent.click(within(row).getByRole('button', { name: 'Save embed settings' }))
    await waitFor(() =>
      expect(board.ha_embed).toEqual({ url_path: 'energy', token_url: false }),
    )
    expect(calls.find((c) => c.url === '/api/config/ha-embed')?.body).toEqual({
      url_path: 'energy',
      token_url: false,
    })
  })

  it('the Hermes configuration clears the shared conversation', () => {
    stubModuleApis(fixtureConfig.board)
    const onClearChat = vi.fn()
    renderPanel({ onClearChat })

    const row = moduleRow(2)
    fireEvent.click(within(row).getByRole('button', { name: 'Edit configuration' }))
    fireEvent.click(within(row).getByRole('button', { name: 'Clear conversation' }))
    expect(onClearChat).toHaveBeenCalledTimes(1)
    expect(within(row).getByText('Conversation cleared.')).toBeTruthy()
  })

  it('the Immich configuration saves the address, source, interval, and shuffle', async () => {
    const { board, calls, responses, albumsCalls } = stubModuleApis(fixtureConfig.board)
    renderPanelLive(fixtureConfig)

    // Expand the Immich row's configuration (the fourth row).
    const row = moduleRow(3)
    fireEvent.click(within(row).getByRole('button', { name: 'Edit configuration' }))
    // The status dot (in the address row) reports the module configured
    // out of the box (the home-lab default applies when nothing is
    // stored).
    const addrRow = within(row)
      .getByLabelText('Immich server address')
      .closest('.settings-row') as HTMLElement
    expect(within(addrRow).getByText('Configured')).toBeTruthy()
    // The address seeds from the effective settings: no address is stored
    // for this fixture, so the home-lab default is pre-filled.
    expect(
      (within(row).getByLabelText('Immich server address') as HTMLInputElement).value,
    ).toBe(DEFAULT_IMMICH_URL)

    // Select the album source: the picker lists the SAVED server's
    // albums (nothing is stored yet, so the default server's).
    fireEvent.click(within(row).getByRole('button', { name: 'Album' }))
    await within(row).findByText('Vacation (12)')
    expect(within(row).getByText('Kids (3)')).toBeTruthy()
    expect(within(row).getByText('2 albums on the server.')).toBeTruthy()

    // A typed-but-unsaved address cannot refresh the picker (the backend
    // lists the saved server, never the typed one): Refresh is disabled
    // until the address is saved.
    fireEvent.change(within(row).getByLabelText('Immich server address'), {
      target: { value: 'http://immich.local:2283' },
    })
    expect(
      (within(row).getByRole('button', { name: 'Refresh albums' }) as HTMLButtonElement).disabled,
    ).toBe(true)
    expect(within(row).getByText(/Save the address first/)).toBeTruthy()

    // Set the API key (the masked field: the value is sent only when
    // changed), the interval, the shuffle, and save the new address (all
    // images for now — the album is picked once the address is saved).
    fireEvent.change(within(row).getByLabelText('Immich API key'), {
      target: { value: 'key-1' },
    })
    fireEvent.change(within(row).getByLabelText('Interval (seconds)'), {
      target: { value: '12' },
    })
    fireEvent.click(within(row).getByLabelText('Shuffle the slides'))
    fireEvent.click(within(row).getByRole('button', { name: 'All images' }))
    fireEvent.click(within(row).getByRole('button', { name: 'Save Immich settings' }))

    await waitFor(() =>
      expect(board.immich).toEqual({
        url: 'http://immich.local:2283',
        source: 'all',
        album_id: '',
        interval_seconds: 12,
        shuffle: false,
        api_key_set: true,
      }),
    )
    // The save body carries the key (it changed) — the answer must not:
    // the masked surface reports only that one is stored.
    expect(calls.find((c) => c.url === '/api/config/immich')?.body).toEqual({
      url: 'http://immich.local:2283',
      api_key: 'key-1',
      source: 'all',
      album_id: '',
      interval_seconds: 12,
      shuffle: false,
    })
    const firstSave = responses.find((r) => r.url === '/api/config/immich')
    expect(firstSave?.immich).not.toHaveProperty('api_key')
    expect(firstSave?.immich?.api_key_set).toBe(true)

    // The address is saved now: the SAVED address changed, so the picker
    // re-fetches automatically (no manual Refresh) and lists that
    // server's albums (replacing the default server's).
    fireEvent.click(within(row).getByRole('button', { name: 'Album' }))
    await within(row).findByText('Beach (5)')
    expect(within(row).queryByText('Vacation (12)')).toBeNull()
    expect(within(row).getByText('1 album on the server.')).toBeTruthy()
    // The re-fetch was a real re-request (the mount load plus the
    // saved-address change — no manual Refresh was clicked).
    expect(albumsCalls()).toBe(2)
    expect(
      (within(row).getByRole('button', { name: 'Refresh albums' }) as HTMLButtonElement).disabled,
    ).toBe(false)

    // Pick the album and save the complete section: the untouched key is
    // kept (the body sends null), the answer still reports it set.
    fireEvent.change(within(row).getByLabelText('Album'), { target: { value: 'b1' } })
    fireEvent.click(within(row).getByRole('button', { name: 'Save Immich settings' }))
    await waitFor(() =>
      expect(board.immich).toMatchObject({ source: 'album', album_id: 'b1' }),
    )
    const saves = calls.filter((c) => c.url === '/api/config/immich')
    expect((saves[saves.length - 1].body as { api_key: unknown }).api_key).toBe(null)
    expect(responses[responses.length - 1]?.immich?.api_key_set).toBe(true)
    expect(responses[responses.length - 1]?.immich).not.toHaveProperty('api_key')

    // The 'All images' source drops the album from the saved section.
    fireEvent.click(within(row).getByRole('button', { name: 'All images' }))
    fireEvent.click(within(row).getByRole('button', { name: 'Save Immich settings' }))
    await waitFor(() =>
      expect(board.immich).toMatchObject({ source: 'all', album_id: '' }),
    )

    // An out-of-bounds interval is blocked client-side with a message.
    fireEvent.change(within(row).getByLabelText('Interval (seconds)'), {
      target: { value: '9000' },
    })
    fireEvent.click(within(row).getByRole('button', { name: 'Save Immich settings' }))
    expect(within(row).getByText(/bad_interval/)).toBeTruthy()
  })

  it('the Immich configuration shows the album list from the server', async () => {
    const immichBoard: ApiBoard = {
      ...fixtureConfig.board,
      immich: {
        url: 'http://immich.local:2283',
        source: 'album',
        album_id: 'b1',
        interval_seconds: 8,
        shuffle: true,
      },
    }
    stubModuleApis(immichBoard)
    renderPanel({ cfg: { ...fixtureConfig, board: immichBoard } })

    const row = moduleRow(3)
    fireEvent.click(within(row).getByRole('button', { name: 'Edit configuration' }))
    // The stored settings are seeded into the form…
    expect(
      (within(row).getByLabelText('Immich server address') as HTMLInputElement).value,
    ).toBe('http://immich.local:2283')
    expect(
      (within(row).getByLabelText('Interval (seconds)') as HTMLInputElement).value,
    ).toBe('8')
    expect(within(row).getByRole('button', { name: 'Album' }).getAttribute('aria-pressed')).toBe('true')
    expect(
      (within(row).getByRole('checkbox', { name: 'Shuffle the slides' }) as HTMLInputElement).checked,
    ).toBe(true)
    // …and the picker loads the stored server's albums on mount (the
    // saved address resolves them; the typed one matches it, so Refresh
    // stays enabled).
    await within(row).findByText('Beach (5)')
    expect(within(row).getByText('1 album on the server.')).toBeTruthy()
  })

  it('shows the not-configured note in the HA configuration when HA is off', async () => {
    const fetchMock = vi.fn(async (input: unknown) => {
      if (String(input) === '/api/ha/entities') {
        return json(
          { error: 'homeassistant_not_configured', detail: 'set HOMEASSISTANT_URL and HOMEASSISTANT_TOKEN' },
          503,
        )
      }
      return json({ error: 'not_configured' }, 503)
    })
    vi.stubGlobal('fetch', fetchMock)
    renderPanel()

    const row = moduleRow(1)
    fireEvent.click(within(row).getByRole('button', { name: 'Edit configuration' }))
    await within(row).findByText(/Home Assistant is not configured/)
    expect(within(row).queryByRole('button', { name: 'Add tile' })).toBeNull()
  })
})

describe('settings: updates interval round-trip', () => {
  it('PUTs the new interval and adopts the server answer without a reload', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      json({ board: { ...fixtureConfig.board, refresh_seconds: 12 } }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const events: number[] = []
    window.addEventListener(REFRESH_SECONDS_EVENT, (e) => {
      events.push((e as CustomEvent<number>).detail)
    })

    renderPanel()
    go('Updates')
    const input = screen.getByRole('spinbutton', { name: /refresh interval/i }) as HTMLInputElement
    expect(input.value).toBe('30')

    fireEvent.change(input, { target: { value: '12' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await screen.findByText(/Saved — the calendar widget now refreshes every 12 seconds\./)

    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/refresh')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({ refresh_seconds: 12 })
    // The widgets re-arm their timers via the in-page event.
    expect(events).toEqual([12])
    // The input shows the value the server persisted.
    expect(input.value).toBe('12')
  })

  it('shows the backend error for an invalid interval and does not emit', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      json(
        { error: 'bad_refresh_seconds', detail: 'refresh_seconds must be between 5 and 3600' },
        400,
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const events: number[] = []
    window.addEventListener(REFRESH_SECONDS_EVENT, (e) => {
      events.push((e as CustomEvent<number>).detail)
    })

    renderPanel()
    go('Updates')
    const input = screen.getByRole('spinbutton', { name: /refresh interval/i }) as HTMLInputElement
    // Out-of-range values are also blocked by the browser's own constraint
    // validation; submit the form directly to exercise the server error.
    fireEvent.change(input, { target: { value: '3' } })
    fireEvent.submit(
      screen.getByRole('button', { name: 'Save' }).closest('form') as HTMLFormElement,
    )

    await screen.findByText(/bad_refresh_seconds — refresh_seconds must be between 5 and 3600/)
    expect(events).toEqual([])
  })
})

describe('settings: theme toggle', () => {
  it('offers light/dark and reports the pick to the app', () => {
    const { onThemeChange } = renderPanel({ theme: 'dark' })
    go('Appearance')
    const light = screen.getByRole('button', { name: 'Light' })
    const dark = screen.getByRole('button', { name: 'Dark' })
    expect(light.getAttribute('aria-pressed')).toBe('false')
    expect(dark.getAttribute('aria-pressed')).toBe('true')

    fireEvent.click(light)
    expect(onThemeChange).toHaveBeenCalledTimes(1)
    expect(onThemeChange).toHaveBeenCalledWith('light')
  })
})
