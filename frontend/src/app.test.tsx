import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App'
import type { HAEntity } from './api'
import type { ApiBoard, ApiEvent } from './types'

const integrations = {
  homeassistant: false,
  google: { configured: false, login_required: false, login_url: '' },
  hermes_chat: false,
  hermes_push: false,
  immich: false,
}

/** Events in the future (so the dashboard's quick view lists them:
 *  the quick view drops events that have already ended). */
function upcomingEvents(): ApiEvent[] {
  const now = new Date()
  const at = (h: number, min: number) => new Date(now.getTime() + (h * 60 + min) * 60_000).toISOString()
  return [
    {
      calendar_id: 'c1@example.com',
      calendar_label: 'Family',
      id: 'e1',
      summary: 'Standup',
      start: at(1, 0),
      end: at(2, 0),
      all_day: false,
    },
    {
      calendar_id: 'c2@example.com',
      calendar_label: 'Work',
      id: 'e2',
      summary: 'Dinner with Sam',
      start: at(3, 0),
      end: at(4, 0),
      all_day: false,
    },
  ]
}

function haEntity(): HAEntity {
  return {
    entity_id: 'light.living_room',
    label: 'Living room',
    friendly: 'Living room light',
    state: 'on',
    attributes: {},
    last_updated: '2026-01-01T00:00:00Z',
    last_changed: '2026-01-01T00:00:00Z',
  }
}

/**
 * In-memory stand-in for the backend: the board persists across requests,
 * and the module endpoints behave like the server (the modules section is
 * stored verbatim; the views merge updates calendar_mode/ha_tiles; the
 * HA and Hermes endpoints serve the stubbed fixtures).
 */
function stubServer(opts: {
  integrations?: Partial<typeof integrations>
  views?: Record<string, unknown> | null
  modules?: Record<string, unknown> | null
  events?: ApiEvent[]
  haEntities?: HAEntity[]
  immichSlides?: { slides: unknown[]; dropped: { photos: number; videos: number } }
} = {}) {
  const board: ApiBoard = {
    ha_entities: [],
    ha_labels: {},
    calendars: [],
    refresh_seconds: 30,
    // The real API always sends a complete, normalized views section
    // (never null): a fresh board has no hidden tiles and no HA tiles.
    views: (opts.views ?? {
      hidden: [],
      calendar_mode: 'month',
      ha_tiles: [],
    }) as never,
    modules: opts.modules ?? null,
    ha_embed: null,
    immich: null,
  }
  const integrationsEff = { ...integrations, ...opts.integrations }
  const events = opts.events ?? upcomingEvents()
  const haEntities = (opts.haEntities ?? []) as HAEntity[]
  const calls: string[] = []
  const haServiceCalls: Array<{ entity_id?: string; action?: string }> = []
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  const fetchMock = vi.fn(async (input: unknown, init?: RequestInit) => {
    const url = String(input)
    const method = init?.method ?? 'GET'
    calls.push(`${method} ${url}`)
    if (url === '/api/config') {
      return json({ board, integrations: integrationsEff })
    }
    if (url === '/api/config/modules' && init?.method === 'PUT') {
      // The section is stored verbatim (the backend does not interpret it).
      board.modules = JSON.parse(String(init.body))
      return json({ board })
    }
    if (url === '/api/config/views' && init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as {
        calendar_mode?: 'month' | 'schedule'
        ha_tiles?: unknown
      }
      const cur = (board.views ?? {
        hidden: [],
        calendar_mode: 'month',
        ha_tiles: [],
      }) as Record<string, unknown>
      if (body.calendar_mode !== undefined) cur.calendar_mode = body.calendar_mode
      if (body.ha_tiles !== undefined) cur.ha_tiles = body.ha_tiles
      board.views = cur as never
      return json({ board })
    }
    if (url === '/api/config/ha-embed' && init?.method === 'PUT') {
      board.ha_embed = JSON.parse(String(init.body)) as never
      return json({ board })
    }
    if (url === '/api/config/immich' && init?.method === 'PUT') {
      board.immich = JSON.parse(String(init.body)) as never
      return json({ board })
    }
    if (url === '/api/config/refresh' && init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as { refresh_seconds?: number }
      board.refresh_seconds = body.refresh_seconds ?? 30
      return json({ board })
    }
    if (url === '/api/calendars') {
      return json({
        calendars: [
          { id: 'c1@example.com', summary: 'Family', label: 'Family' },
          { id: 'c2@example.com', summary: 'Work', label: 'Work' },
        ],
      })
    }
    if (url.startsWith('/api/events')) return json({ events })
    if (url === '/api/ha/entities') return json({ entities: haEntities, total: haEntities.length })
    if (url === '/api/ha/service' && init?.method === 'POST') {
      const req = JSON.parse(String(init.body)) as { entity_id?: string; action?: string }
      haServiceCalls.push(req)
      const ent = haEntities.find((e) => e.entity_id === req.entity_id)
      if (!ent) return json({ error: 'entity_not_found', detail: 'entity_not_found' }, 404)
      if (req.action === 'toggle') ent.state = ent.state === 'on' ? 'off' : 'on'
      return json({ ok: true, entity_id: ent.entity_id, action: req.action, result: { state: ent.state } })
    }
    if (url === '/api/ha/embed-url') return json({ url: 'https://ha.local/dashboard' })
    if (url === '/api/immich/slideshow') {
      if (!integrationsEff.immich) {
        return json({ error: 'immich_not_configured', detail: 'set the Immich server address' }, 503)
      }
      if (opts.immichSlides) return json(opts.immichSlides)
      return json({
        slides: [
          { id: '1', kind: 'photo', url: '/api/immich/image/1', created_at: '2024-06-01T10:00:00Z' },
          { id: '2', kind: 'photo', url: '/api/immich/image/2' },
          { id: 'v1', kind: 'video', url: '/api/immich/video/v1', created_at: '2024-06-03T10:00:00Z' },
        ],
        dropped: { photos: 0, videos: 0 },
      })
    }
    if (url === '/api/immich/albums') {
      return json({ albums: [{ id: 'a1', name: 'Vacation', asset_count: 12 }] })
    }
    if (url === '/api/hermes/chat' && init?.method === 'POST') {
      const body = JSON.parse(String(init.body)) as { message?: string }
      return json({ reply: `reply to: ${body.message}` })
    }
    return json({ error: 'not_configured', detail: 'integration not configured' }, 503)
  })
  vi.stubGlobal('fetch', fetchMock)
  return { fetchMock, board, calls, haServiceCalls }
}

beforeEach(() => {
  // jsdom does not implement scrollIntoView (ChatPanel calls it on mount)
  // or matchMedia (the theme hook probes it).
  Element.prototype.scrollIntoView = () => {}
  const mql = {
    matches: false,
    media: 'prefers-color-scheme: light',
    onchange: null,
    addEventListener() {},
    removeEventListener() {},
    addListener() {},
    removeListener() {},
    dispatchEvent() {
      return false
    },
  } as unknown as MediaQueryList
  vi.stubGlobal('matchMedia', () => mql)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView
})

describe('the dashboard home (the main page)', () => {
  it('shows the date and time, the integration status, and the widgets of the enabled modules', async () => {
    stubServer({ events: upcomingEvents(), haEntities: [haEntity()] })
    render(<App />)

    // A fresh board (no modules section, no legacy views) installs every
    // module: the Calendar and Hermes widgets are on; the Home Assistant
    // widget is off until tiles are configured (no tiles to show).
    await screen.findByText('Upcoming events')
    await screen.findByText('Standup')

    // The date and time (the home page's quick-view information).
    expect(document.querySelector('.home-date')).toBeTruthy()
    expect(document.querySelector('.home-time')).toBeTruthy()

    // The quick-view integration status.
    expect(screen.getByText('Calendar — not configured')).toBeTruthy()
    expect(screen.getByText('Home Assistant — not configured')).toBeTruthy()
    expect(screen.getByText('Hermes — not configured')).toBeTruthy()
    expect(screen.getByText('Standup').closest('.widget-events')).toBeTruthy()
    expect(screen.queryByText('Tiles')).toBeNull()
    expect(screen.getByText('Conversation')).toBeTruthy()

    // The bottom menu bar: the home, the four module buttons, Settings.
    const nav = screen.getByRole('navigation', { name: 'Dashboard navigation' })
    for (const name of ['Home', 'Calendar', 'Home Assistant', 'Hermes', 'Immich', 'Settings']) {
      expect(within(nav).getByRole('button', { name })).toBeTruthy()
    }
  })

  it('shows an empty note when no widget is enabled', async () => {
    stubServer({
      views: {
        hidden: ['calendar', 'chat', 'ha-1'],
        calendar_mode: 'month',
        ha_tiles: [{ id: 'ha-1', entity: 'light.x', kind: 'button' }],
      },
    })
    render(<App />)
    // The legacy derivation (the widgets followed the hidden legacy tiles)
    // turns every widget off.
    await screen.findByText(/No widgets are enabled/)
    expect(screen.queryByText('Upcoming events')).toBeNull()
  })
})

describe('dashboard home: the widget cards are the shortcuts to the module pages', () => {
  it('the whole card is a navigable link; the per-widget Open buttons are gone', async () => {
    stubServer({
      events: upcomingEvents(),
      haEntities: [haEntity()],
      modules: {
        calendar: { enabled: true, widgets: { events: true } },
        home_assistant: { enabled: true, widgets: { tiles: true } },
        hermes: { enabled: true, widgets: { chat: true } },
        immich: { enabled: true, widgets: { slideshow: true } },
      },
    })
    render(<App />)
    await screen.findByText('Upcoming events')

    // Every enabled widget's card is a link to its module's page…
    const cards = [
      screen.getByRole('link', { name: 'Open the Calendar page' }),
      screen.getByRole('link', { name: 'Open the Home Assistant page' }),
      screen.getByRole('link', { name: 'Open the Hermes page' }),
      screen.getByRole('link', { name: 'Open the Immich page' }),
    ]
    for (const card of cards) {
      expect(card.classList.contains('widget')).toBe(true)
    }
    // …and the per-widget “Open …” buttons are gone.
    expect(screen.queryByRole('button', { name: 'Open calendar' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Open Home Assistant' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Open chat' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Open slideshow' })).toBeNull()

    // Tapping the card's body (not just its head) opens the module's page.
    fireEvent.click(
      within(cards[3]).getByText(/Set the Immich server address/),
    )
    await screen.findByText(/Immich is not configured/)
    expect(document.querySelector('.home-time')).toBeNull()
  })

  it('the slideshow card says so when the source has photos the browser cannot show', async () => {
    stubServer({
      integrations: { immich: true },
      modules: { immich: { enabled: true, widgets: { slideshow: true } } },
      immichSlides: { slides: [], dropped: { photos: 2, videos: 0 } },
    })
    render(<App />)
    await screen.findByText('Upcoming events')

    // The board's card (the dashboard home's empty state): the honest
    // message, not the generic "No images yet" (the source has photos,
    // none in a format the browser can show).
    const card = screen.getByRole('link', { name: 'Open the Immich page' })
    await screen.findByText(
      'The library has photos, but none in a format your browser can show.',
    )
    expect(within(card).getByText(/has photos, but none/)).toBeTruthy()
    expect(screen.queryByText(/No photos or videos in the library yet/)).toBeNull()
  })

  it('keyboard-activates from the card, and the inner controls keep their own actions', async () => {
    const { calls } = stubServer({
      integrations: { homeassistant: true },
      views: {
        hidden: [],
        calendar_mode: 'month',
        ha_tiles: [{ id: 'ha-1', entity: 'light.living_room', kind: 'button' }],
      },
      haEntities: [haEntity()],
    })
    render(<App />)
    const haCard = await screen.findByRole('link', {
      name: 'Open the Home Assistant page',
    })
    expect(screen.queryByRole('button', { name: 'Open Home Assistant' })).toBeNull()

    // A press on the card's inner toggle fires the service action only —
    // the card's shortcut does not (still on the dashboard home).
    fireEvent.click(within(haCard).getByRole('button', { name: 'Off' }))
    await waitFor(() => expect(calls).toContain('POST /api/ha/service'))
    expect(document.querySelector('.home-time')).toBeTruthy()

    // The card itself is keyboard-activatable: Enter opens the page.
    fireEvent.keyDown(haCard, { key: 'Enter' })
    await screen.findByRole('heading', { name: 'Entity tiles' })
  })
})

describe('the bottom menu bar switches the view to a module page', () => {
  it('each module button opens that module’s page; Home returns to the dashboard', async () => {
    stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')

    // Calendar: the full calendar view (the month grid by default).
    fireEvent.click(screen.getByRole('button', { name: 'Calendar' }))
    await screen.findByRole('heading', { name: 'Calendar' })
    await waitFor(() => expect(document.querySelector('.month-grid')).toBeTruthy())
    // The dashboard home is no longer on screen.
    expect(document.querySelector('.home-time')).toBeNull()

    // Hermes: the full conversation.
    fireEvent.click(screen.getByRole('button', { name: 'Hermes' }))
    await screen.findByPlaceholderText('Message Hermes…')

    // Home Assistant: the module page (entity tiles + the dashboard embed).
    fireEvent.click(screen.getByRole('button', { name: 'Home Assistant' }))
    await screen.findByRole('heading', { name: 'Entity tiles' })
    expect(screen.getByRole('heading', { name: 'Home Assistant dashboard' })).toBeTruthy()

    // Home: the dashboard is back.
    fireEvent.click(screen.getByRole('button', { name: 'Home' }))
    await waitFor(() => expect(document.querySelector('.home-time')).toBeTruthy())
  })

  it('keeps the active bar button in sync with the view', async () => {
    stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')
    expect(
      screen.getByRole('button', { name: 'Home', hidden: true }).getAttribute('aria-current'),
    ).toBe('page')

    fireEvent.click(screen.getByRole('button', { name: 'Calendar' }))
    await screen.findByRole('heading', { name: 'Calendar' })
    expect(screen.getByRole('button', { name: 'Calendar' }).getAttribute('aria-current')).toBe(
      'page',
    )
    expect(screen.getByRole('button', { name: 'Home' }).getAttribute('aria-current')).toBeNull()

    // The settings page is a bar view too: its tile carries the active
    // state while on screen.
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    await screen.findByRole('heading', { name: 'Settings' })
    expect(screen.getByRole('button', { name: 'Settings' }).getAttribute('aria-current')).toBe(
      'page',
    )
  })
})

describe('Hermes: the chat button (the voice overlay)', () => {
  it('opens the overlay on top of the current view without disturbing it; the question and answer are captioned', async () => {
    stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')

    // The chat button: the floating orb, available on every view.
    fireEvent.click(screen.getByRole('button', { name: 'Chat with Hermes (voice)' }))
    const overlay = screen.getByRole('dialog', { name: 'Ask Hermes' })
    // The dashboard home is still on screen underneath (untouched).
    expect(document.querySelector('.home-time')).toBeTruthy()
    expect(screen.getByText('Upcoming events')).toBeTruthy()

    // Type a question (the fallback input; the mic is hidden without
    // SpeechRecognition) and send.
    fireEvent.change(within(overlay).getByLabelText('Type a question'), {
      target: { value: 'What time is it?' },
    })
    fireEvent.click(within(overlay).getByRole('button', { name: 'Send' }))

    // The answer is captioned (and the question with it).
    await within(overlay).findByText('reply to: What time is it?')
    expect(within(overlay).getByText('What time is it?')).toBeTruthy()

    // The question and answer landed in the shared transcript (the
    // dashboard home’s Hermes widget shows them).
    await within(overlay).getByRole('button', { name: 'Close the chat overlay' }).click()
    expect(screen.queryByRole('dialog', { name: 'Ask Hermes' })).toBeNull()
    expect(document.querySelector('.home-time')).toBeTruthy()
    await screen.findByText('What time is it?')
    expect(screen.getByText('reply to: What time is it?')).toBeTruthy()
  })

  it('does not open the overlay when the Hermes module is removed', async () => {
    const { board } = stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')
    expect(screen.getByRole('button', { name: 'Chat with Hermes (voice)' })).toBeTruthy()

    // Remove the Hermes module (Settings → Modules is the default section).
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Hermes module installed' }))
    await waitFor(() =>
      expect(
        (board.modules as Record<string, { enabled: boolean }> | null)?.hermes?.enabled,
      ).toBe(false),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Home' }))
    expect(screen.queryByRole('button', { name: 'Chat with Hermes (voice)' })).toBeNull()
  })
})

describe('Hermes: the conversation survives view switches', () => {
  it('the transcript is kept when the module’s page is left and re-entered', async () => {
    stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')

    // Chat from the Hermes page.
    fireEvent.click(screen.getByRole('button', { name: 'Hermes' }))
    const input = await screen.findByPlaceholderText('Message Hermes…')
    fireEvent.change(input, { target: { value: 'hello' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    await screen.findByText('reply to: hello')

    // Leave for the dashboard home: the widget shows the transcript tail.
    fireEvent.click(screen.getByRole('button', { name: 'Home' }))
    await screen.findByText('hello')
    expect(screen.getByText('reply to: hello')).toBeTruthy()

    // Back to the Hermes page: the whole thread is still there (the
    // backend is stateless — this in-memory copy is the only one).
    fireEvent.click(screen.getByRole('button', { name: 'Hermes' }))
    await screen.findByPlaceholderText('Message Hermes…')
    expect(screen.getByText('hello')).toBeTruthy()
    expect(screen.getByText('reply to: hello')).toBeTruthy()
  })
})

describe('Home Assistant: the module reaches HA only through the backend', () => {
  it('the page shows the entity tiles and the backend-assembled dashboard embed', async () => {
    const { calls } = stubServer({
      integrations: { homeassistant: true },
      views: {
        hidden: [],
        calendar_mode: 'month',
        ha_tiles: [{ id: 'ha-1', entity: 'light.living_room', kind: 'button' }],
      },
      haEntities: [haEntity()],
    })
    render(<App />)
    await screen.findByText('Tiles') // the widget settles

    fireEvent.click(screen.getByRole('button', { name: 'Home Assistant' }))
    await screen.findByRole('heading', { name: 'Entity tiles' })

    // The button tile fires the allowlisted action through the backend.
    fireEvent.click(screen.getByRole('button', { name: 'Turn off' }))
    await waitFor(() => expect(calls).toContain('POST /api/ha/service'))

    // The embed section loads the server-assembled URL (the token rides in
    // it server-side; the browser never calls HA for the URL).
    await waitFor(() => {
      const frame = document.querySelector('.ha-iframe') as HTMLIFrameElement | null
      expect(frame?.src).toBe('https://ha.local/dashboard')
    })
    expect(calls).toContain('GET /api/ha/embed-url')
  })

  it('a button tile on the dashboard home widget toggles the entity through the backend', async () => {
    const { calls } = stubServer({
      integrations: { homeassistant: true },
      views: {
        hidden: [],
        calendar_mode: 'month',
        ha_tiles: [{ id: 'ha-1', entity: 'light.living_room', kind: 'button' }],
      },
      haEntities: [haEntity()],
    })
    render(<App />)
    const toggle = await screen.findByRole('button', { name: 'Off', hidden: true })
    fireEvent.click(toggle)
    await waitFor(() => expect(calls).toContain('POST /api/ha/service'))
  })
})

describe('Immich: the slideshow page', () => {
  it('shows the not-configured note until the server address is set', async () => {
    stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText(/Immich is not configured/)
    expect(document.querySelector('.slideshow-img')).toBeNull()
  })

  it('says so when the source has photos the browser cannot show (the honest empty deck)', async () => {
    const { board } = stubServer({
      integrations: { immich: true },
      immichSlides: { slides: [], dropped: { photos: 2, videos: 0 } },
    })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    // The deck is empty, but the source is not: the note says the
    // source has photos, none in a format the browser can show — not
    // the generic "No images yet" (which would be a lie).
    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText(
      'The library has photos, but none in a format your browser can show.',
    )
    expect(screen.queryByText(/No photos or videos in the library yet/)).toBeNull()
    expect(document.querySelector('.slideshow-img')).toBeNull()
  })

  it('keeps the generic note for a source with nothing at all', async () => {
    const { board } = stubServer({
      integrations: { immich: true },
      immichSlides: { slides: [], dropped: { photos: 0, videos: 0 } },
    })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    // An empty source (no slides, no drops): the existing generic note.
    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText('No photos or videos in the library yet.')
    expect(screen.queryByText(/has photos, but none/)).toBeNull()
    expect(document.querySelector('.slideshow-img')).toBeNull()
  })

  it('cycles the configured source’s images under the module’s settings', async () => {
    const { board, calls } = stubServer({ integrations: { immich: true } })
    // The module's settings: all photos and videos, a short interval, no
    // shuffle (a
    // stable deck order for the test).
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText('1 / 3')
    const img = () => document.querySelector('.slideshow-img') as HTMLImageElement
    expect(img().src).toContain('/api/immich/image/1')
    expect(calls).toContain('GET /api/immich/slideshow')

    // The arrows on the image move the slide (the counter follows).
    fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
    await waitFor(() => expect(screen.getByText('2 / 3')).toBeTruthy())
    expect(img().src).toContain('/api/immich/image/2')
    fireEvent.click(screen.getByRole('button', { name: 'Previous image' }))
    await waitFor(() => expect(screen.getByText('1 / 3')).toBeTruthy())
    expect(img().src).toContain('/api/immich/image/1')

    // The arrow keys navigate too (left and right on the image).
    fireEvent.keyDown(window, { key: 'ArrowRight' })
    await waitFor(() => expect(screen.getByText('2 / 3')).toBeTruthy())
    fireEvent.keyDown(window, { key: 'ArrowLeft' })
    await waitFor(() => expect(screen.getByText('1 / 3')).toBeTruthy())

    // The progress bar tracks the interval the slideshow uses (the
    // configured 2 seconds) and the caption carries the slide's date
    // (the API's metadata, e.g. 2024-06-01). The photo has loaded (the
    // slide's media is ready), so the bar runs for the interval the
    // slide is on screen.
    fireEvent.load(document.querySelector('img.slideshow-img') as HTMLElement)
    const fill = document.querySelector(
      '.slideshow-progress-fill',
    ) as HTMLElement
    expect(fill).toBeTruthy()
    expect(fill.style.animationDuration).toBe('2s')
    expect(screen.getByText('June 1, 2024')).toBeTruthy()
  })

  it('keeps the slide when the arrow key starts in an editable element', async () => {
    const { board } = stubServer({ integrations: { immich: true } })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText('1 / 3')

    // A key press that starts in an editable element (the Hermes chat's
    // text input, opened over the page, auto-focuses when voice is
    // blocked) moves the text cursor — the slide does not step.
    const input = document.createElement('input')
    document.body.appendChild(input)
    input.focus()
    fireEvent.keyDown(input, { key: 'ArrowRight' })
    expect(screen.queryByText('2 / 3')).toBeNull()
    fireEvent.keyDown(input, { key: 'ArrowLeft' })
    expect(screen.getByText('1 / 3')).toBeTruthy()
    input.remove()

    // A key press from the page itself still navigates.
    fireEvent.keyDown(document.body, { key: 'ArrowRight' })
    await screen.findByText('2 / 3')
  })

  it('plays a video slide inline, with the kind badge and its route', async () => {
    const { board } = stubServer({ integrations: { immich: true } })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText('1 / 3')
    // A photo slide first (an img in the stage).
    expect(document.querySelector('img.slideshow-img')).toBeTruthy()
    expect(screen.queryByText('Video')).toBeNull()

    // Step to the video slide (the deck's third slide): a video plays
    // inline where the photo showed (muted, inline autoplay), the
    // caption carries the kind badge, and the slide rides the video
    // route.
    fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
    fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
    await waitFor(() => expect(screen.getByText('3 / 3')).toBeTruthy())
    const video = document.querySelector('video.slideshow-img') as HTMLVideoElement
    expect(video).toBeTruthy()
    expect(video.muted).toBe(true)
    expect(video.hasAttribute('playsinline')).toBe(true)
    expect(video.src).toContain('/api/immich/video/v1')
    expect(screen.getByText('Video')).toBeTruthy()
    // The slide's date metadata carries over to the video slide.
    expect(screen.getByText('June 3, 2024')).toBeTruthy()
  })

  it('holds a slide until its media can play (a transcoding video is not skipped)', async () => {
    const { board } = stubServer({ integrations: { immich: true } })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText('1 / 3')

    // Fake timers only once the deck has loaded with real timers (a
    // leak of the fakes would stall the rest of the suite).
    vi.useFakeTimers()
    try {
      // Step to the video slide (the deck's third slide).
      fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
      fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
      expect(screen.getByText('3 / 3')).toBeTruthy()
      const video = document.querySelector('video.slideshow-img') as HTMLVideoElement
      expect(video).toBeTruthy()

      // The video has not reached can-play yet (its first transcode is
      // still running on the backend): the slideshow holds — the whole
      // interval elapses, the slide does not move (no skipped,
      // unplayed video slide).
      await act(async () => {
        await vi.advanceTimersByTime(2500)
      })
      expect(screen.getByText('3 / 3')).toBeTruthy()

      // It can play now: the slide rides the video's natural duration —
      // the interval no longer cuts it off (the whole interval elapses,
      // the video is still playing, the deck does not move) …
      Object.defineProperty(video, 'duration', { value: 5, configurable: true })
      fireEvent(video, new Event('canplay'))
      await act(async () => {
        await vi.advanceTimersByTime(2500)
      })
      expect(screen.getByText('3 / 3')).toBeTruthy()

      // …and the deck advances when the video finishes playing (its
      // ended event), wrapping the deck.
      fireEvent(video, new Event('ended'))
      expect(screen.getByText('1 / 3')).toBeTruthy()
    } finally {
      vi.useRealTimers()
    }
  })

  it('advances a short video on its natural end, before the interval (the clock no longer governs it)', async () => {
    const { board } = stubServer({ integrations: { immich: true } })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText('1 / 3')

    // Fake timers only once the deck has loaded with real timers (a
    // leak of the fakes would stall the rest of the suite).
    vi.useFakeTimers()
    try {
      // Step to the video slide (the deck's third slide).
      fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
      fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
      expect(screen.getByText('3 / 3')).toBeTruthy()
      const video = document.querySelector('video.slideshow-img') as HTMLVideoElement
      expect(video).toBeTruthy()

      // A 1s clip (shorter than the 2s interval): its metadata is in by
      // can-play, and it ends before the interval would have advanced
      // the deck.
      Object.defineProperty(video, 'duration', { value: 1, configurable: true })
      fireEvent(video, new Event('canplay'))
      await act(async () => {
        await vi.advanceTimersByTime(1000)
      })
      expect(screen.getByText('3 / 3')).toBeTruthy()
      // It ends at its natural end (before the interval): the deck
      // advances on the ended event — a short video does not wait out
      // the clock.
      fireEvent(video, new Event('ended'))
      expect(screen.getByText('1 / 3')).toBeTruthy()
    } finally {
      vi.useRealTimers()
    }
  })

  it('skips a video slide whose media cannot decode (its error skips it at once)', async () => {
    const { board } = stubServer({ integrations: { immich: true } })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText('1 / 3')

    vi.useFakeTimers()
    try {
      // Step to the video slide (the deck's third slide). Its media
      // cannot decode (the fetch served unplayable bytes, or the asset
      // is gone): the error skips the slide at once (the safety net —
      // a broken video is not held for its end, which never comes), and
      // the deck cycles on.
      fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
      fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
      expect(screen.getByText('3 / 3')).toBeTruthy()
      const video = document.querySelector('video.slideshow-img') as HTMLVideoElement
      expect(video).toBeTruthy()
      fireEvent(video, new Event('error'))
      expect(screen.getByText('1 / 3')).toBeTruthy()
    } finally {
      vi.useRealTimers()
    }
  })

  it('fills the progress bar for the natural duration of a video slide (the photo keeps the interval)', async () => {
    const { board } = stubServer({ integrations: { immich: true } })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText('1 / 3')

    // The photo's bar: the configured interval (the photo's semantics
    // stand — loaded, the fill runs for the interval).
    fireEvent.load(document.querySelector('img.slideshow-img') as HTMLElement)
    const fill = () =>
      document.querySelector('.slideshow-progress-fill') as HTMLElement
    expect(fill().style.animationDuration).toBe('2s')
    expect(fill().classList.contains('loading')).toBe(false)

    // Step to the video slide: while it decodes, the bar sweeps
    // indeterminate (its duration is not known yet) …
    fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
    fireEvent.click(screen.getByRole('button', { name: 'Next image' }))
    await waitFor(() => expect(screen.getByText('3 / 3')).toBeTruthy())
    expect(fill().classList.contains('loading')).toBe(true)

    // …and once its metadata is in (can-play), the fill runs for the
    // video's natural duration (the slide advances at its natural end,
    // so the bar runs for the duration the slide is actually on
    // screen) — not for the interval.
    const video = document.querySelector('video.slideshow-img') as HTMLVideoElement
    Object.defineProperty(video, 'duration', { value: 5, configurable: true })
    fireEvent(video, new Event('canplay'))
    expect(fill().classList.contains('loading')).toBe(false)
    expect(fill().style.animationDuration).toBe('5s')
  })

  it('advances past a slide whose media cannot decode (the hold releases on error)', async () => {
    const { board } = stubServer({ integrations: { immich: true } })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Immich' }))
    await screen.findByText('1 / 3')

    // Fake timers only once the deck has loaded with real timers (a
    // leak of the fakes would stall the rest of the suite).
    vi.useFakeTimers()
    try {
      // The current photo cannot decode (its fetch served unplayable
      // bytes, or the asset is gone): the error releases the hold — the
      // interval runs and the slideshow advances past the broken slide
      // (it is shown, broken, for the interval, and the deck cycles on).
      const img = document.querySelector('img.slideshow-img') as HTMLImageElement
      expect(img).toBeTruthy()
      fireEvent.error(img)
      await act(async () => {
        await vi.advanceTimersByTime(2500)
      })
      expect(screen.getByText('2 / 3')).toBeTruthy()
    } finally {
      vi.useRealTimers()
    }
  })
})

describe('Immich: the dashboard-home widget', () => {
  it('advances past a slide whose media cannot decode (the hold releases on error)', async () => {
    const { board } = stubServer({
      events: upcomingEvents(),
      integrations: { immich: true },
      modules: {
        calendar: { enabled: true, widgets: { events: true } },
        home_assistant: { enabled: true, widgets: { tiles: true } },
        hermes: { enabled: true, widgets: { chat: true } },
        immich: { enabled: true, widgets: { slideshow: true } },
      },
    })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    // The widget's first slide has not decoded (the card holds on a
    // slide until its media can play) …
    const img = () => document.querySelector('.widget-slideshow-img') as HTMLImageElement
    await waitFor(() => expect(img()).toBeTruthy())
    expect(img().src).toContain('/api/immich/image/1')

    vi.useFakeTimers()
    try {
      // … and the media fails: the error releases the hold, the
      // interval runs, and the card advances to the next slide.
      fireEvent.error(img())
      await act(async () => {
        await vi.advanceTimersByTime(2500)
      })
      expect(img().src).toContain('/api/immich/image/2')
    } finally {
      vi.useRealTimers()
    }
  })

  it('advances a video slide on its natural end (the card rides the video, not the interval)', async () => {
    const { board } = stubServer({
      events: upcomingEvents(),
      integrations: { immich: true },
      modules: {
        calendar: { enabled: true, widgets: { events: true } },
        home_assistant: { enabled: true, widgets: { tiles: true } },
        hermes: { enabled: true, widgets: { chat: true } },
        immich: { enabled: true, widgets: { slideshow: true } },
      },
    })
    board.immich = {
      url: 'http://immich.local:2283',
      source: 'all',
      interval_seconds: 2,
      shuffle: false,
    }
    render(<App />)
    await screen.findByText('Upcoming events')

    const el = () => document.querySelector('.widget-slideshow-img') as HTMLMediaElement
    await waitFor(() => expect(el()).toBeTruthy())
    expect(el().src).toContain('/api/immich/image/1')

    vi.useFakeTimers()
    try {
      // The card's photos ride the interval (the existing rhythm) …
      fireEvent.load(el() as HTMLElement)
      await act(async () => {
        await vi.advanceTimersByTime(2000)
      })
      expect(el().src).toContain('/api/immich/image/2')
      fireEvent.load(el() as HTMLElement)
      await act(async () => {
        await vi.advanceTimersByTime(2000)
      })
      // …and the deck cycles to the video slide (the deck's third).
      expect(el().src).toContain('/api/immich/video/v1')

      // The video rides its natural duration: a 1s clip ends before the
      // 2s interval, and the card advances on its ended event (the
      // interval clock never governs a video — and never cuts it off),
      // wrapping the deck.
      const video = el()
      Object.defineProperty(video, 'duration', { value: 1, configurable: true })
      fireEvent(video, new Event('canplay'))
      await act(async () => {
        await vi.advanceTimersByTime(1000)
      })
      expect(el().src).toContain('/api/immich/video/v1')
      fireEvent(video, new Event('ended'))
      expect(el().src).toContain('/api/immich/image/1')
      expect((el() as HTMLElement).tagName).toBe('IMG')
    } finally {
      vi.useRealTimers()
    }
  })
})

describe('Settings: the Modules page', () => {
  it('opens on the Modules section, listing the installed modules with their toggles', async () => {
    stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    // The settings page (its own view in the bar, like the module pages).
    await screen.findByRole('heading', { name: 'Settings' })
    // The Modules section is the default.
    expect(screen.getByRole('checkbox', { name: 'Calendar module installed' })).toBeTruthy()
    expect(screen.getByRole('checkbox', { name: 'Home Assistant Entity tiles widget' })).toBeTruthy()
    expect(screen.getByRole('checkbox', { name: 'Hermes Conversation widget' })).toBeTruthy()
  })

  it('removing a module uninstalls it: the menu button, the page, and the widget leave the dashboard', async () => {
    const { board, calls } = stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Calendar module installed' }))

    // The complete modules section is persisted verbatim.
    await waitFor(() =>
      expect(
        (board.modules as Record<string, { enabled: boolean; widgets: Record<string, boolean> }>)
          .calendar.enabled,
      ).toBe(false),
    )
    expect(calls).toContain('PUT /api/config/modules')

    // The menu button is gone and the widget card left the dashboard
    // (leaving the settings page for the home).
    fireEvent.click(screen.getByRole('button', { name: 'Home' }))
    expect(screen.queryByRole('button', { name: 'Calendar' })).toBeNull()
    expect(screen.queryByText('Upcoming events')).toBeNull()
    // The other modules are untouched.
    expect(screen.getByRole('button', { name: 'Hermes' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Home Assistant' })).toBeTruthy()
  })

  it('disabling a widget keeps the module installed (the menu button stays)', async () => {
    const { board } = stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')

    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Calendar Upcoming events widget' }))
    await waitFor(() =>
      expect(
        (board.modules as Record<string, { widgets: Record<string, boolean> }>).calendar.widgets
          .events,
      ).toBe(false),
    )

    fireEvent.click(screen.getByRole('button', { name: 'Home' }))
    // The widget card is off the dashboard home…
    expect(screen.queryByText('Upcoming events')).toBeNull()
    // …but the module keeps its menu button and page.
    fireEvent.click(screen.getByRole('button', { name: 'Calendar' }))
    await screen.findByRole('heading', { name: 'Calendar' })
  })

  it('falls back to the dashboard home when the on-screen module is removed', async () => {
    const { board } = stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')

    // On the Calendar page, remove the Calendar module.
    fireEvent.click(screen.getByRole('button', { name: 'Calendar' }))
    await screen.findByRole('heading', { name: 'Calendar' })
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Calendar module installed' }))
    await waitFor(() =>
      expect(
        (board.modules as Record<string, { enabled: boolean }>).calendar.enabled,
      ).toBe(false),
    )

    // Back on screen: the dashboard home, not the removed module's page.
    fireEvent.click(screen.getByRole('button', { name: 'Home' }))
    await waitFor(() => expect(document.querySelector('.home-time')).toBeTruthy())
    expect(document.querySelector('.month-grid')).toBeNull()

    // Re-enabling the removed module in the same session must not
    // re-activate its page without a click (the raw view state fell back
    // to the dashboard home when the module was removed).
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Calendar module installed' }))
    await waitFor(() =>
      expect(
        (board.modules as Record<string, { enabled: boolean }>).calendar.enabled,
      ).toBe(true),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Home' }))
    await waitFor(() => expect(document.querySelector('.home-time')).toBeTruthy())
    expect(document.querySelector('.month-grid')).toBeNull()
  })

  it('persists the module config edits through the module’s own endpoints', async () => {
    const { board, calls } = stubServer({})
    render(<App />)
    await screen.findByText('Upcoming events')

    // The Calendar module's page (the sub-page under the Modules
    // heading): switch its page view to the schedule summary
    // (board.views.calendar_mode).
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    await screen.findByRole('heading', { name: 'Settings' })
    const settingsNav = document.querySelector('.settings-nav') as HTMLElement
    expect(settingsNav).toBeTruthy()
    fireEvent.click(
      within(settingsNav).getByRole('button', { name: 'Calendar' }),
    )
    await screen.findByRole('heading', { name: 'Calendar' })
    fireEvent.click(screen.getByRole('button', { name: 'Schedule' }))
    await waitFor(() =>
      expect((board.views as { calendar_mode?: string }).calendar_mode).toBe('schedule'),
    )
    expect(calls).toContain('PUT /api/config/views')

    // The Home Assistant module's page: add an entity tile
    // (board.views.ha_tiles).
    fireEvent.click(
      within(settingsNav).getByRole('button', { name: 'Home Assistant' }),
    )
    await screen.findByRole('heading', { name: 'Home Assistant' })
    fireEvent.change(screen.getByLabelText('Home Assistant entity'), {
      target: { value: 'light.living_room' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Add tile' }))
    await waitFor(() =>
      expect(
        ((board.views as { ha_tiles?: unknown[] }).ha_tiles ?? []).length,
      ).toBeGreaterThan(0),
    )
    expect(calls).toContain('PUT /api/config/views')
  })
})
