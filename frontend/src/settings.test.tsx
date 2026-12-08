import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { REFRESH_SECONDS_EVENT } from './refreshBus'
import { normalizeModulesState, type ModulesState } from './modules'
import { DEFAULT_IMMICH_URL } from './utils'
import type { ApiBoard, ApiConfig } from './types'
import type { Theme } from './theme'
import SettingsPage from './components/SettingsPage'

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
    views: { hidden: [], calendar_mode: 'month', ha_tiles: [] },
    modules: null,
    ha_embed: null,
    home_assistant: { url: 'https://ha.example.com', token_set: true },
    google: {
      service_account_file: '',
      domain: '',
      client_id: 'client@example.com',
      client_secret_set: true,
      redirect_uri: 'https://example.com/gcb',
      token_cache: '/tmp/gcb-token.json',
      access_token_set: false,
      endpoint: '',
    },
    hermes: {
      base_url: 'https://hermes.example.com',
      chat_path: '/chat',
      auth_header: 'Authorization',
      auth_value_set: true,
      push_token_set: false,
    },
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

interface PageProps {
  cfg?: ApiConfig | null
  theme?: Theme
  modules?: ModulesState
  onBoard?: (b: ApiBoard) => void
  onClearChat?: () => void
}

function renderPage(props: PageProps = {}) {
  const onThemeChange = vi.fn()
  const onThemeSetChange = vi.fn()
  const view = render(
    <SettingsPage
      cfg={props.cfg ?? fixtureConfig}
      theme={props.theme ?? 'dark'}
      onThemeChange={onThemeChange}
      themeSet="default"
      onThemeSetChange={onThemeSetChange}
      boardWeather={fixtureConfig.board.weather ?? null}
      weather={null}
      onWeatherRefresh={() => {}}
      modules={props.modules ?? normalizeModulesState(fixtureConfig.board.modules, fixtureConfig.board.views ?? null)}
      onBoard={props.onBoard}
      onClearChat={props.onClearChat}
    />,
  )
  return { ...view, onThemeChange, onThemeSetChange }
}

/** Renders the page wired the way App wires it: a save's answer is
 *  adopted into the config underneath the open page (onBoard), so the
 *  saved state re-renders live. */
function renderPageLive(initial: ApiConfig) {
  function Harness() {
    const [cfg, setCfg] = useState<ApiConfig | null>(initial)
    return (
      <SettingsPage
        cfg={cfg}
        theme="dark"
        onThemeChange={() => {}}
        themeSet="default"
        onThemeSetChange={() => {}}
        boardWeather={cfg?.board.weather ?? null}
        weather={null}
        onWeatherRefresh={() => {}}
        modules={normalizeModulesState(cfg?.board.modules, cfg?.board.views ?? null)}
        onBoard={(board) => setCfg((c) => (c ? { ...c, board } : c))}
      />
    )
  }
  return render(<Harness />)
}

/** Navigate the sidebar to a section. */
function go(section: 'Appearance' | 'Modules' | 'Updates') {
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
 *  the three modules' connection settings (board.home_assistant /
 *  board.google / board.hermes, the secrets held server-side and masked
 *  on every answer), the Immich settings, and the HA/Immich metadata the
 *  module configs fetch. Every config-PUT answer carries the saved board
 *  (masked) and the integration status (the backend's contract). The
 *  Immich stub mirrors the backend's contract: a save is a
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
  // The secrets the (server-side) backend holds: the board surface never
  // exposes them, so the stub keeps them apart from the board (seeded to
  // match the fixture's set booleans).
  const initialKey = initial.immich?.api_key
  let immichKey = typeof initialKey === 'string' ? initialKey : ''
  let haToken = initial.home_assistant?.token_set ? 'stored-ha-token' : ''
  let googleClientSecret = initial.google?.client_secret_set ? 'stored-gs' : ''
  let googleAccessToken = initial.google?.access_token_set ? 'stored-at' : ''
  let hermesAuth = initial.hermes?.auth_value_set ? 'stored-av' : ''
  let hermesPush = initial.hermes?.push_token_set ? 'stored-pt' : ''
  // The integration status every config-PUT answer carries (the effective
  // configuration after the save; the stub does not re-resolve it — the
  // backend does, and the board-mask tests are the point).
  const integrations: ApiConfig['integrations'] = { ...fixtureConfig.integrations }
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
          hidden: [],
          calendar_mode: 'month',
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
        return json({ board, integrations })
      }
      if (url === '/api/config/home-assistant') {
        const b = body as { url?: unknown; token?: unknown }
        if (typeof b.token === 'string') haToken = b.token
        board.home_assistant = {
          url: typeof b.url === 'string' ? b.url.trim() : '',
          token_set: haToken !== '',
        }
        return json({ board, integrations })
      }
      if (url === '/api/config/google') {
        const b = body as Record<string, unknown>
        if (typeof b.client_secret === 'string') googleClientSecret = b.client_secret
        if (typeof b.access_token === 'string') googleAccessToken = b.access_token
        const s = (k: string) =>
          typeof b[k] === 'string' ? (b[k] as string).trim() : ''
        board.google = {
          service_account_file: s('service_account_file'),
          domain: s('domain'),
          client_id: s('client_id'),
          client_secret_set: googleClientSecret !== '',
          redirect_uri: s('redirect_uri'),
          token_cache: s('token_cache'),
          access_token_set: googleAccessToken !== '',
          endpoint: s('endpoint'),
        }
        return json({ board, integrations })
      }
      if (url === '/api/config/hermes') {
        const b = body as Record<string, unknown>
        if (typeof b.auth_value === 'string') hermesAuth = b.auth_value
        if (typeof b.push_token === 'string') hermesPush = b.push_token
        const s = (k: string) =>
          typeof b[k] === 'string' ? (b[k] as string).trim() : ''
        board.hermes = {
          base_url: s('base_url'),
          chat_path: s('chat_path'),
          auth_header: s('auth_header'),
          auth_value_set: hermesAuth !== '',
          push_token_set: hermesPush !== '',
        }
        return json({ board, integrations })
      }
      return json({ board, integrations })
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

/** The settings sidebar (the sections + the indented module entries). */
function settingsNav(): HTMLElement {
  const nav = document.querySelector('.settings-nav')
  expect(nav).toBeTruthy()
  return nav as HTMLElement
}

/** Open a module's sub-page from the sidebar (the indented entry under
 *  the Modules heading) and return the sub-page element. */
function openModulePage(label: string): HTMLElement {
  fireEvent.click(within(settingsNav()).getByRole('button', { name: label }))
  const page = document.querySelector('.module-page')
  expect(page).toBeTruthy()
  return page as HTMLElement
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('settings: page and sidebar', () => {
  it('opens on the Modules section and navigates the sections from the sidebar', () => {
    renderPage()
    // The sidebar lists every section.
    for (const label of ['Appearance', 'Modules', 'Updates']) {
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

  it('is a page, not a modal: no backdrop, no dialog role, no Close button', () => {
    renderPage()
    expect(document.querySelector('.settings-wrap')).toBeNull()
    expect(document.querySelector('[role="dialog"]')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Close' })).toBeNull()
    // The page carries the settings card (the sidebar and the card head).
    const page = document.querySelector('.page-settings') as HTMLElement
    expect(page).toBeTruthy()
    const card = document.querySelector('.card.settings') as HTMLElement
    expect(card).toBeTruthy()
    expect(page.contains(card)).toBe(true)
    expect(screen.getByRole('heading', { name: 'Settings' })).toBeTruthy()
  })
})

describe('settings: the Modules page', () => {
  it('lists the installed modules with their installed and widget toggles', () => {
    renderPage()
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
    renderPageLive(fixtureConfig)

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
    renderPage({ onBoard })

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

  it('the overall view lists every installed module and opens its sub-page', () => {
    renderPage()
    // The overall view: every installed module (name, enabled state, and
    // its widget state), with a shortcut to the module's own page.
    expect(screen.getByRole('heading', { name: 'Modules' })).toBeTruthy()
    expect(document.querySelectorAll('.module')).toHaveLength(4)
    expect(screen.getByRole('button', { name: 'Open Calendar settings' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Open Immich settings' })).toBeTruthy()

    // The module's sub-page: its settings (the Immich module's server
    // address, source, interval, shuffle) with the module's own heading.
    fireEvent.click(screen.getByRole('button', { name: 'Open Immich settings' }))
    const page = document.querySelector('.module-page') as HTMLElement
    expect(page).toBeTruthy()
    expect(within(page).getByRole('heading', { name: 'Immich' })).toBeTruthy()
    expect(within(page).getByLabelText('Immich server address')).toBeTruthy()
    expect(within(page).getByRole('button', { name: 'All photos and videos' })).toBeTruthy()
    expect(within(page).getByRole('button', { name: 'Album' })).toBeTruthy()
    expect(within(page).getByLabelText('Interval (seconds)')).toBeTruthy()
    expect(within(page).getByLabelText('Shuffle the slides')).toBeTruthy()
    // The videos mix (the default is on — the deck mixes the source's
    // photos and videos).
    expect(
      (within(page).getByLabelText('Mix videos into the slideshow') as HTMLInputElement).checked,
    ).toBe(true)
    // The overall view is gone (the sub-page replaced it) …
    expect(document.querySelectorAll('.module')).toHaveLength(0)
    // …and the back affordance returns to it.
    fireEvent.click(within(page).getByRole('button', { name: 'Back to the modules list' }))
    expect(screen.getByRole('heading', { name: 'Modules' })).toBeTruthy()
  })

  it('indents the individual modules under the Modules heading in the sidebar', () => {
    renderPage()
    const nav = settingsNav()
    // The Modules entry is a section entry; the individual modules are
    // indented sub-entries under it (the hierarchy is visible).
    expect(within(nav).getByRole('button', { name: 'Modules' }).className).not.toContain('sub')
    for (const label of ['Calendar', 'Home Assistant', 'Hermes', 'Immich']) {
      const entry = within(nav).getByRole('button', { name: label })
      expect(entry.className).toContain('sub')
      // Each entry sits in the nav group under the Modules entry.
      expect(entry.closest('.settings-nav-group')).toBe(
        within(nav).getByRole('button', { name: 'Modules' }).closest('.settings-nav-group'),
      )
    }
  })

  it('the module sub-page toggles act through the same modules save', async () => {
    const { calls } = stubModuleApis(fixtureConfig.board)
    renderPageLive(fixtureConfig)

    const page = openModulePage('Home Assistant')
    fireEvent.click(
      within(page).getByRole('checkbox', { name: 'Home Assistant Entity tiles widget' }),
    )
    await waitFor(() =>
      expect(calls.find((c) => c.url === '/api/config/modules')?.body).toMatchObject({
        home_assistant: { enabled: true, widgets: { tiles: true } },
      }),
    )
  })

  it('gives the module settings’ save button the theme’s accent treatment', () => {
    stubModuleApis(fixtureConfig.board)
    renderPage()

    const page = openModulePage('Immich')
    const save = within(page).getByRole('button', { name: 'Save Immich settings' })
    expect(save.className).toContain('primary')
  })

  it('the Calendar page view switches and saves calendar_mode from the module page', async () => {
    const { board, calls } = stubModuleApis(fixtureConfig.board)
    renderPage()

    // The Calendar module's page: the page view tabs and the
    // configured-calendars list are visible.
    const page = openModulePage('Calendar')
    expect(within(page).getByRole('button', { name: 'Schedule' })).toBeTruthy()
    expect(within(page).getByRole('button', { name: 'Month grid' })).toBeTruthy()
    expect(within(page).getByText('Family')).toBeTruthy()

    fireEvent.click(within(page).getByRole('button', { name: 'Schedule' }))
    await waitFor(() => expect(board.views).toMatchObject({ calendar_mode: 'schedule' }))
    expect(calls.find((c) => c.url === '/api/config/views')?.body).toEqual({
      calendar_mode: 'schedule',
    })
  })

  it('adds and removes a calendar from the configured list', async () => {
    const { board, calls } = stubModuleApis(fixtureConfig.board)
    renderPageLive(fixtureConfig)

    const page = openModulePage('Calendar')
    fireEvent.change(within(page).getByLabelText('Calendar id'), {
      target: { value: 'me@example.com' },
    })
    fireEvent.change(within(page).getByLabelText('Calendar label'), {
      target: { value: 'Mine' },
    })
    fireEvent.click(within(page).getByRole('button', { name: 'Add calendar' }))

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

    fireEvent.click(within(page).getByRole('button', { name: 'Remove calendar Mine' }))
    await waitFor(() =>
      expect(board.calendars).toEqual([{ id: 'c1@example.com', label: 'Family' }]),
    )
  })

  it('the Home Assistant module page adds an entity tile and saves the embed settings', async () => {
    const { board, calls } = stubModuleApis(fixtureConfig.board)
    renderPage()

    // The Home Assistant module's page (its own sub-page under the
    // Modules heading).
    const page = openModulePage('Home Assistant')
    expect(within(page).getByRole('heading', { name: 'Entity tiles' })).toBeTruthy()
    expect(within(page).getByRole('heading', { name: 'Dashboard embed' })).toBeTruthy()

    // Add a button tile for the entity (the picker is fed by the backend).
    await within(page).findByText('Kitchen')
    fireEvent.change(within(page).getByLabelText('Home Assistant entity'), {
      target: { value: 'light.kitchen' },
    })
    fireEvent.click(within(page).getByRole('button', { name: 'Add tile' }))
    await waitFor(() =>
      expect(board.views).toMatchObject({
        ha_tiles: [{ id: 'ha-1', entity: 'light.kitchen', kind: 'button' }],
      }),
    )
    expect(calls.find((c) => c.url === '/api/config/views')?.body).toEqual({
      ha_tiles: [{ id: 'ha-1', entity: 'light.kitchen', kind: 'button' }],
    })

    // Save the embed settings: the path is sent as-is, the token flag off.
    fireEvent.change(within(page).getByLabelText('Embedded HA dashboard url_path'), {
      target: { value: 'energy' },
    })
    fireEvent.click(within(page).getByRole('button', { name: 'Save embed settings' }))
    await waitFor(() =>
      expect(board.ha_embed).toEqual({ url_path: 'energy', token_url: false }),
    )
    expect(calls.find((c) => c.url === '/api/config/ha-embed')?.body).toEqual({
      url_path: 'energy',
      token_url: false,
    })
  })

  it('the Hermes module page clears the shared conversation', () => {
    stubModuleApis(fixtureConfig.board)
    const onClearChat = vi.fn()
    renderPage({ onClearChat })

    const page = openModulePage('Hermes')
    fireEvent.click(within(page).getByRole('button', { name: 'Clear conversation' }))
    expect(onClearChat).toHaveBeenCalledTimes(1)
    expect(within(page).getByText('Conversation cleared.')).toBeTruthy()
  })

  it('the Immich module page saves the address, source, interval, and shuffle', async () => {
    const { board, calls, responses, albumsCalls } = stubModuleApis(fixtureConfig.board)
    renderPageLive(fixtureConfig)

    // The Immich module's page (its own sub-page under the Modules
    // heading).
    const page = openModulePage('Immich')
    // The status dot (in the address row) reports the module configured
    // out of the box (the home-lab default applies when nothing is
    // stored).
    const addrRow = within(page)
      .getByLabelText('Immich server address')
      .closest('.settings-row') as HTMLElement
    expect(within(addrRow).getByText('Configured')).toBeTruthy()
    // The address seeds from the effective settings: no address is stored
    // for this fixture, so the home-lab default is pre-filled.
    expect(
      (within(page).getByLabelText('Immich server address') as HTMLInputElement).value,
    ).toBe(DEFAULT_IMMICH_URL)

    // Select the album source: the picker lists the SAVED server's
    // albums (nothing is stored yet, so the default server's).
    fireEvent.click(within(page).getByRole('button', { name: 'Album' }))
    await within(page).findByText('Vacation (12)')
    expect(within(page).getByText('Kids (3)')).toBeTruthy()
    expect(within(page).getByText('2 albums on the server.')).toBeTruthy()

    // A typed-but-unsaved address cannot refresh the picker (the backend
    // lists the saved server, never the typed one): Refresh is disabled
    // until the address is saved.
    fireEvent.change(within(page).getByLabelText('Immich server address'), {
      target: { value: 'http://immich.local:2283' },
    })
    expect(
      (within(page).getByRole('button', { name: 'Refresh albums' }) as HTMLButtonElement).disabled,
    ).toBe(true)
    expect(within(page).getByText(/Save the address first/)).toBeTruthy()

    // Set the API key (the masked field: the value is sent only when
    // changed), the interval, the shuffle, and save the new address (all
    // photos and videos for now — the album is picked once the address
    // is saved). The media source is untouched: the default (transcoded)
    // rides the save as a complete section.
    fireEvent.change(within(page).getByLabelText('Immich API key'), {
      target: { value: 'key-1' },
    })
    expect(
      within(page).getByRole('button', { name: 'Transcoded (default)' }).getAttribute('aria-pressed'),
    ).toBe('true')
    fireEvent.change(within(page).getByLabelText('Interval (seconds)'), {
      target: { value: '12' },
    })
    fireEvent.click(within(page).getByLabelText('Shuffle the slides'))
    fireEvent.click(within(page).getByRole('button', { name: 'All photos and videos' }))
    fireEvent.click(within(page).getByRole('button', { name: 'Save Immich settings' }))

    await waitFor(() =>
      expect(board.immich).toEqual({
        url: 'http://immich.local:2283',
        source: 'all',
        album_id: '',
        media_source: 'transcoded',
        interval_seconds: 12,
        shuffle: false,
        videos: true,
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
      media_source: 'transcoded',
      interval_seconds: 12,
      shuffle: false,
      videos: true,
    })
    const firstSave = responses.find((r) => r.url === '/api/config/immich')
    expect(firstSave?.immich).not.toHaveProperty('api_key')
    expect(firstSave?.immich?.api_key_set).toBe(true)

    // The address is saved now: the SAVED address changed, so the picker
    // re-fetches automatically (no manual Refresh) and lists that
    // server's albums (replacing the default server's).
    fireEvent.click(within(page).getByRole('button', { name: 'Album' }))
    await within(page).findByText('Beach (5)')
    expect(within(page).queryByText('Vacation (12)')).toBeNull()
    expect(within(page).getByText('1 album on the server.')).toBeTruthy()
    // The re-fetch was a real re-request (the mount load plus the
    // saved-address change — no manual Refresh was clicked).
    expect(albumsCalls()).toBe(2)
    expect(
      (within(page).getByRole('button', { name: 'Refresh albums' }) as HTMLButtonElement).disabled,
    ).toBe(false)

    // Pick the album and save the complete section: the untouched key is
    // kept (the body sends null), the answer still reports it set.
    fireEvent.change(within(page).getByLabelText('Album'), { target: { value: 'b1' } })
    fireEvent.click(within(page).getByRole('button', { name: 'Save Immich settings' }))
    await waitFor(() =>
      expect(board.immich).toMatchObject({ source: 'album', album_id: 'b1' }),
    )
    const saves = calls.filter((c) => c.url === '/api/config/immich')
    expect((saves[saves.length - 1].body as { api_key: unknown }).api_key).toBe(null)
    expect(responses[responses.length - 1]?.immich?.api_key_set).toBe(true)
    expect(responses[responses.length - 1]?.immich).not.toHaveProperty('api_key')

    // The 'All photos and videos' source drops the album from the saved section.
    fireEvent.click(within(page).getByRole('button', { name: 'All photos and videos' }))
    fireEvent.click(within(page).getByRole('button', { name: 'Save Immich settings' }))
    await waitFor(() =>
      expect(board.immich).toMatchObject({ source: 'all', album_id: '' }),
    )

    // An out-of-bounds interval is blocked client-side with a message.
    fireEvent.change(within(page).getByLabelText('Interval (seconds)'), {
      target: { value: '9000' },
    })
    fireEvent.click(within(page).getByRole('button', { name: 'Save Immich settings' }))
    expect(within(page).getByText(/bad_interval/)).toBeTruthy()

    // The videos mix off is a deliberate off: the save stores the
    // false (a complete statement of the section), and the control
    // reflects it.
    fireEvent.change(within(page).getByLabelText('Interval (seconds)'), {
      target: { value: '12' },
    })
    fireEvent.click(within(page).getByLabelText('Mix videos into the slideshow'))
    fireEvent.click(within(page).getByRole('button', { name: 'Save Immich settings' }))
    await waitFor(() =>
      expect((board.immich as { videos?: boolean }).videos).toBe(false),
    )
    expect(
      (within(page).getByLabelText('Mix videos into the slideshow') as HTMLInputElement).checked,
    ).toBe(false)

    // The media source: a pick of the full-size originals is a
    // deliberate one — the save stores it (a complete statement of the
    // section), and the control reflects it.
    fireEvent.click(within(page).getByRole('button', { name: 'Original (full-size)' }))
    expect(
      within(page).getByRole('button', { name: 'Original (full-size)' }).getAttribute('aria-pressed'),
    ).toBe('true')
    fireEvent.click(within(page).getByRole('button', { name: 'Save Immich settings' }))
    await waitFor(() =>
      expect((board.immich as { media_source?: string }).media_source).toBe('original'),
    )
    const mediaSaves = calls.filter((c) => c.url === '/api/config/immich')
    expect(
      (mediaSaves[mediaSaves.length - 1].body as { media_source: unknown }).media_source,
    ).toBe('original')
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
    renderPage({ cfg: { ...fixtureConfig, board: immichBoard } })

    const page = openModulePage('Immich')
    // The stored settings are seeded into the form…
    expect(
      (within(page).getByLabelText('Immich server address') as HTMLInputElement).value,
    ).toBe('http://immich.local:2283')
    expect(
      (within(page).getByLabelText('Interval (seconds)') as HTMLInputElement).value,
    ).toBe('8')
    expect(within(page).getByRole('button', { name: 'Album' }).getAttribute('aria-pressed')).toBe('true')
    expect(
      (within(page).getByRole('checkbox', { name: 'Shuffle the slides' }) as HTMLInputElement).checked,
    ).toBe(true)
    // …and the picker loads the stored server's albums on mount (the
    // saved address resolves them; the typed one matches it, so Refresh
    // stays enabled).
    await within(page).findByText('Beach (5)')
    expect(within(page).getByText('1 album on the server.')).toBeTruthy()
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
    renderPage()

    const page = openModulePage('Home Assistant')
    await within(page).findByText(/Home Assistant is not configured/)
    expect(within(page).queryByRole('button', { name: 'Add tile' })).toBeNull()
  })
})

describe('settings: the modules\u2019 connection settings', () => {
  it('saves the Home Assistant connection (URL and token set/clear) from the module page', async () => {
    const { board, calls } = stubModuleApis(fixtureConfig.board)
    renderPageLive(fixtureConfig)

    // The module's page: the Connection section seeds from the masked
    // board section \u2014 the URL value, the token only as the set pill.
    const page = openModulePage('Home Assistant')
    expect(
      (within(page).getByLabelText('Home Assistant server URL') as HTMLInputElement).value,
    ).toBe('https://ha.example.com')
    expect(within(page).getByText('Set')).toBeTruthy()

    // Change the URL and enter a replacement token, then save: the body
    // carries both (a complete statement of the section, the token
    // excepted only when untouched), and the answer re-masks.
    fireEvent.change(within(page).getByLabelText('Home Assistant server URL'), {
      target: { value: 'https://ha2.example.com' },
    })
    fireEvent.change(within(page).getByLabelText('Home Assistant access token'), {
      target: { value: 'token-2' },
    })
    fireEvent.click(within(page).getByRole('button', { name: 'Save connection' }))
    await waitFor(() =>
      expect(
        calls.find((c) => c.url === '/api/config/home-assistant')?.body,
      ).toEqual({ url: 'https://ha2.example.com', token: 'token-2' }),
    )
    await waitFor(() =>
      expect(board.home_assistant).toEqual({
        url: 'https://ha2.example.com',
        token_set: true,
      }),
    )

    // The stored token rides a later save untouched: the body's token is
    // null (keep), the answer still reports it set.
    fireEvent.change(within(page).getByLabelText('Home Assistant server URL'), {
      target: { value: 'https://ha3.example.com' },
    })
    fireEvent.click(within(page).getByRole('button', { name: 'Save connection' }))
    await waitFor(() =>
      expect(
        calls
          .filter((c) => c.url === '/api/config/home-assistant')
          .pop()?.body,
      ).toEqual({ url: 'https://ha3.example.com', token: null }),
    )

    // Clear removes the stored token: the body's token is "" (clear), and
    // the pill reports Not set once the answer is adopted.
    fireEvent.click(within(page).getByRole('button', { name: 'Clear' }))
    fireEvent.click(within(page).getByRole('button', { name: 'Save connection' }))
    await waitFor(() =>
      expect(board.home_assistant?.token_set).toBe(false),
    )
    await waitFor(() => expect(within(page).getByText('Not set')).toBeTruthy())
    expect(
      (
        calls.filter((c) => c.url === '/api/config/home-assistant').pop()
      )?.body).toEqual({ url: 'https://ha3.example.com', token: '' })
  })

  it('saves the Google credentials (secrets set/clear) from the module page', async () => {
    const { board, calls } = stubModuleApis(fixtureConfig.board)
    renderPageLive(fixtureConfig)

    const page = openModulePage('Calendar')
    // The credential fields seed from the stored values, and the status
    // row carries the sign-in link (the fixture's Google is configured,
    // awaiting the one-time sign-in).
    expect(
      (within(page).getByLabelText('OAuth client ID') as HTMLInputElement).value,
    ).toBe('client@example.com')
    expect(within(page).getByRole('link', { name: 'Sign-in required' })).toBeTruthy()
    // The client secret shows only the set pill (no value).
    expect(within(page).getByText('Set')).toBeTruthy()

    // Change a credential and enter a replacement secret; the other
    // secret stays untouched (its body value is null \u2014 keep).
    fireEvent.change(within(page).getByLabelText('OAuth client ID'), {
      target: { value: 'client2@example.com' },
    })
    fireEvent.change(within(page).getByLabelText('OAuth client secret'), {
      target: { value: 'secret-2' },
    })
    fireEvent.click(
      within(page).getByRole('button', { name: 'Save Google credentials' }),
    )
    await waitFor(() =>
      expect(calls.find((c) => c.url === '/api/config/google')?.body).toEqual({
        service_account_file: '',
        domain: '',
        client_id: 'client2@example.com',
        client_secret: 'secret-2',
        redirect_uri: 'https://example.com/gcb',
        token_cache: '/tmp/gcb-token.json',
        access_token: null,
        endpoint: '',
      }),
    )
    await waitFor(() =>
      expect(board.google).toMatchObject({
        client_id: 'client2@example.com',
        client_secret_set: true,
        access_token_set: false,
      }),
    )
  })

  it('offers the Google credentials form when the board has no google section', async () => {
    // A board file that never saved the section (a fresh board, or one
    // whose legacy services values never produced it): GET /api/config
    // omits board.google, and the form must still be usable — seeded
    // from the absent section, not stuck on a loading placeholder.
    const board0: ApiBoard = { ...fixtureConfig.board, google: undefined }
    const { board, calls } = stubModuleApis(board0)
    renderPageLive({
      ...fixtureConfig,
      board: board0,
      integrations: {
        ...fixtureConfig.integrations,
        google: { configured: false, login_required: false, login_url: '' },
      },
    })

    const page = openModulePage('Calendar')
    // The credentials form renders from the (empty) seeded draft.
    expect(within(page).queryByText('Loading…')).toBeNull()
    const rowOf = (label: string) =>
      within(page).getByText(label).closest('.settings-row') as HTMLElement
    expect(within(rowOf('Status')).getByText('Not configured')).toBeTruthy()
    const secret = within(page).getByLabelText(
      'OAuth client secret',
    ) as HTMLInputElement
    expect(secret.value).toBe('')
    // Nothing dirty yet: the save stays idle.
    expect(
      (within(page).getByRole('button', { name: 'Save Google credentials' }) as HTMLButtonElement).disabled,
    ).toBe(true)

    // Credentials entered against the empty section save the complete
    // section (a typed secret sets it, the untouched one sends null).
    fireEvent.change(within(page).getByLabelText('OAuth client ID'), {
      target: { value: 'client@example.com' },
    })
    fireEvent.change(secret, { target: { value: 'new-gs' } })
    fireEvent.click(
      within(page).getByRole('button', { name: 'Save Google credentials' }),
    )
    await waitFor(() =>
      expect(calls.find((c) => c.url === '/api/config/google')?.body).toEqual({
        service_account_file: '',
        domain: '',
        client_id: 'client@example.com',
        client_secret: 'new-gs',
        redirect_uri: '',
        token_cache: '',
        access_token: null,
        endpoint: '',
      }),
    )
    await waitFor(() =>
      expect(board.google).toMatchObject({
        client_id: 'client@example.com',
        client_secret_set: true,
      }),
    )
  })

  it('clears the Google secret fields after a successful save', async () => {
    const { board, calls } = stubModuleApis(fixtureConfig.board)
    renderPageLive(fixtureConfig)

    const page = openModulePage('Calendar')
    const secret = within(page).getByLabelText(
      'OAuth client secret',
    ) as HTMLInputElement
    // The stored secret shows only the set pill (the input starts empty).
    expect(within(page).getByText('Set')).toBeTruthy()
    expect(secret.value).toBe('')

    // Replace the stored secret and save.
    fireEvent.change(secret, { target: { value: 'replaced-gs' } })
    fireEvent.click(
      within(page).getByRole('button', { name: 'Save Google credentials' }),
    )
    await waitFor(() =>
      expect(
        calls.find((c) => c.url === '/api/config/google')?.body,
      ).toMatchObject({ client_secret: 'replaced-gs', access_token: null }),
    )
    // The just-typed secret no longer sits in the input and the form is
    // back to the saved state (the pill still reports Set): a later save
    // sends null (keep the stored one), not the value again.
    await waitFor(() => expect(secret.value).toBe(''))
    await waitFor(() =>
      expect(
        (within(page).getByRole('button', { name: 'Save Google credentials' }) as HTMLButtonElement).disabled,
      ).toBe(true),
    )
    expect(board.google).toMatchObject({ client_secret_set: true })
  })

  it('saves the Hermes connection (the chat fields and the two secrets) from the module page', async () => {
    const { board, calls } = stubModuleApis(fixtureConfig.board)
    renderPageLive(fixtureConfig)

    const page = openModulePage('Hermes')
    // The fields seed from the masked board section; the secrets show
    // only the set pills (the fixture: auth stored, push not); the
    // status dots report both connections (the fixture: both off).
    expect(
      (within(page).getByLabelText('Hermes API base URL') as HTMLInputElement).value,
    ).toBe('https://hermes.example.com')
    expect(
      (within(page).getByLabelText('Hermes chat path') as HTMLInputElement).value,
    ).toBe('/chat')
    // The status dots report both connections (the fixture: both off) —
    // scoped to their rows (the module-page header carries its own
    // module-state dot).
    const rowOf = (label: string) =>
      within(page).getByText(label).closest('.settings-row') as HTMLElement
    expect(within(rowOf('Chat status')).getByText('Not configured')).toBeTruthy()
    expect(within(rowOf('Push status')).getByText('Not configured')).toBeTruthy()

    // Change the base URL and enter a new auth value and push token,
    // then save: the body carries all five fields (a complete
    // statement of the section, the secrets excepted only when
    // untouched), and the answer re-masks.
    fireEvent.change(within(page).getByLabelText('Hermes API base URL'), {
      target: { value: 'https://hermes2.example.com' },
    })
    fireEvent.change(within(page).getByLabelText('Hermes auth value'), {
      target: { value: 'auth-2' },
    })
    fireEvent.change(within(page).getByLabelText('Hermes push token'), {
      target: { value: 'push-2' },
    })
    fireEvent.click(within(page).getByRole('button', { name: 'Save connection' }))
    await waitFor(() =>
      expect(calls.find((c) => c.url === '/api/config/hermes')?.body).toEqual({
        base_url: 'https://hermes2.example.com',
        chat_path: '/chat',
        auth_header: 'Authorization',
        auth_value: 'auth-2',
        push_token: 'push-2',
      }),
    )
    await waitFor(() =>
      expect(board.hermes).toEqual({
        base_url: 'https://hermes2.example.com',
        chat_path: '/chat',
        auth_header: 'Authorization',
        auth_value_set: true,
        push_token_set: true,
      }),
    )
  })

  // The backend stores the connection fields trimmed (SetHomeAssistant /
  // SetGoogle / SetHermes): a whitespace-padded value must settle at the
  // saved state once the answer is adopted — the save idles again, not
  // re-enable on a phantom change.
  it('does not leave the HA connection dirty after saving a padded URL', async () => {
    const { board } = stubModuleApis(fixtureConfig.board)
    renderPageLive(fixtureConfig)

    const page = openModulePage('Home Assistant')
    const url = within(page).getByLabelText(
      'Home Assistant server URL',
    ) as HTMLInputElement
    const save = within(page).getByRole('button', {
      name: 'Save connection',
    }) as HTMLButtonElement
    fireEvent.change(url, { target: { value: 'https://ha2.example.com ' } })
    fireEvent.click(save)
    await waitFor(() =>
      expect(board.home_assistant?.url).toBe('https://ha2.example.com'),
    )
    await waitFor(() => expect(save.disabled).toBe(true))
  })

  it('does not leave the Google credentials dirty after saving a padded field', async () => {
    const { board } = stubModuleApis(fixtureConfig.board)
    renderPageLive(fixtureConfig)

    const page = openModulePage('Calendar')
    const clientId = within(page).getByLabelText(
      'OAuth client ID',
    ) as HTMLInputElement
    const save = within(page).getByRole('button', {
      name: 'Save Google credentials',
    }) as HTMLButtonElement
    fireEvent.change(clientId, { target: { value: 'client2@example.com ' } })
    fireEvent.click(save)
    await waitFor(() =>
      expect(board.google?.client_id).toBe('client2@example.com'),
    )
    await waitFor(() => expect(save.disabled).toBe(true))
  })

  it('does not leave the Hermes connection dirty after saving a padded URL', async () => {
    const { board } = stubModuleApis(fixtureConfig.board)
    renderPageLive(fixtureConfig)

    const page = openModulePage('Hermes')
    const url = within(page).getByLabelText(
      'Hermes API base URL',
    ) as HTMLInputElement
    const save = within(page).getByRole('button', {
      name: 'Save connection',
    }) as HTMLButtonElement
    fireEvent.change(url, { target: { value: 'https://hermes2.example.com ' } })
    fireEvent.click(save)
    await waitFor(() =>
      expect(board.hermes?.base_url).toBe('https://hermes2.example.com'),
    )
    await waitFor(() => expect(save.disabled).toBe(true))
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

    renderPage()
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

    renderPage()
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
    const { onThemeChange } = renderPage({ theme: 'dark' })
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
