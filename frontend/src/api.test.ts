import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from './api'
import type { ApiBoard } from './types'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('api.setRefreshSeconds', () => {
  it('PUTs the interval and returns the persisted board', async () => {
    const board: ApiBoard = {
      ha_entities: [],
      ha_labels: {},
      calendars: [],
      refresh_seconds: 45,
    }
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ board }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.setRefreshSeconds(45)
    expect(got.refresh_seconds).toBe(45)

    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/refresh')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({ refresh_seconds: 45 })
  })

  it('surfaces backend validation errors as ApiError', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          error: 'bad_refresh_seconds',
          detail: 'refresh_seconds must be between 5 and 3600',
        }),
        { status: 400, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const p = api.setRefreshSeconds(3)
    await expect(p).rejects.toMatchObject({
      status: 400,
      code: 'bad_refresh_seconds',
    })
  })
})

describe('api.setViews', () => {
  it('PUTs the calendar page mode and returns the persisted board', async () => {
    const board: ApiBoard = {
      ha_entities: [],
      ha_labels: {},
      calendars: [],
      refresh_seconds: 45,
      views: { hidden: [], calendar_mode: 'schedule', ha_tiles: [] },
    }
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ board }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.setViews({ calendar_mode: 'schedule' })
    expect(got.views?.calendar_mode).toBe('schedule')

    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/views')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({ calendar_mode: 'schedule' })
  })

  it('sends the ha_tiles list (a full replacement)', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ board: { ha_entities: [], ha_labels: {}, calendars: [], refresh_seconds: 45 } }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    await api.setViews({
      ha_tiles: [
        { id: 'ha-livingroom', entity: 'light.living_room', kind: 'button' },
        { id: 'ha-temp', entity: 'sensor.living_room_temperature', kind: 'visual', label: 'Temp' },
      ],
    })
    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(JSON.parse(String(init.body))).toEqual({
      ha_tiles: [
        { id: 'ha-livingroom', entity: 'light.living_room', kind: 'button' },
        { id: 'ha-temp', entity: 'sensor.living_room_temperature', kind: 'visual', label: 'Temp' },
      ],
    })
  })

  it('surfaces backend validation errors as ApiError', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          error: 'bad_views',
          detail: 'views.ha_tiles: bad tile id',
        }),
        { status: 400, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const p = api.setViews({ ha_tiles: [{ id: 'nope', entity: 'light.x', kind: 'button' }] })
    await expect(p).rejects.toMatchObject({
      status: 400,
      code: 'bad_views',
    })
  })

  it('surfaces a 503 (no board file) as an ApiError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'no_board_file', detail: 'board file not found: dashhome.json' }), {
          status: 503,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    await expect(api.setViews({ calendar_mode: 'schedule' })).rejects.toMatchObject({
      status: 503,
      code: 'no_board_file',
    })
  })
})

describe('api.setModules', () => {
  it('PUTs the complete modules section and returns the persisted board', async () => {
    const section = {
      calendar: { enabled: true, widgets: { events: true } },
      home_assistant: { enabled: true, widgets: { tiles: false } },
      hermes: { enabled: true, widgets: { chat: true } },
    }
    const board: ApiBoard = {
      ha_entities: [],
      ha_labels: {},
      calendars: [],
      refresh_seconds: 45,
      modules: section,
    }
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ board }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.setModules(section)
    expect(got.modules).toEqual(section)

    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/modules')
    expect(init.method).toBe('PUT')
    // the section itself is the body (the backend stores it verbatim)
    expect(JSON.parse(String(init.body))).toEqual(section)
  })

  it('surfaces a 503 (no board file) as an ApiError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'no_board_file', detail: 'board file not found' }), {
          status: 503,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    await expect(api.setModules({})).rejects.toMatchObject({ status: 503, code: 'no_board_file' })
  })
})

describe('api.setCalendars', () => {
  it('PUTs the configured calendars (a full replacement) and returns the board', async () => {
    const board: ApiBoard = {
      ha_entities: [],
      ha_labels: {},
      calendars: [{ id: 'me@example.com', label: 'Work' }],
      refresh_seconds: 45,
    }
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ board }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.setCalendars([{ id: 'me@example.com', label: 'Work' }])
    expect(got.calendars).toEqual([{ id: 'me@example.com', label: 'Work' }])

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/calendars')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({
      calendars: [{ id: 'me@example.com', label: 'Work' }],
    })
  })
})

describe('api.setHAAEmbed', () => {
  it('PUTs the embed settings and returns the board', async () => {
    const board: ApiBoard = {
      ha_entities: [],
      ha_labels: {},
      calendars: [],
      refresh_seconds: 45,
      ha_embed: { url_path: 'energy', token_url: true },
    }
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ board }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    // An empty path is normalized to null by the caller (the HA module's
    // config); the api layer sends what it is given.
    const got = await api.setHAAEmbed({ url_path: 'energy', token_url: true })
    expect(got.ha_embed).toEqual({ url_path: 'energy', token_url: true })

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/ha-embed')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({ url_path: 'energy', token_url: true })
  })

  it('surfaces a board-file failure as an ApiError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({ error: 'no_board_file', detail: 'no board file configured (set CONFIG_FILE)' }),
          { status: 503, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    )
    await expect(api.setHAAEmbed({ url_path: 'energy', token_url: false })).rejects.toMatchObject({
      status: 503,
      code: 'no_board_file',
    })
  })
})

describe('api.getHAAEmbedURL', () => {
  it('GETs the server-assembled embed URL', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ url: 'https://ha.local/' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const url = await api.getHAAEmbedURL()
    expect(url).toBe('https://ha.local/')
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(String(fetchMock.mock.calls[0][0])).toBe('/api/ha/embed-url')
  })
})

describe('api.getHAEntities', () => {
  it('GETs /api/ha/entities and returns the entity list', async () => {
    const entities = [
      {
        entity_id: 'light.living_room',
        label: 'Living room',
        friendly: 'Living room light',
        state: 'on',
        attributes: {},
        last_updated: '2026-01-01T00:00:00Z',
        last_changed: '2026-01-01T00:00:00Z',
      },
    ]
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ entities, total: 1 }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.getHAEntities()
    expect(got.total).toBe(1)
    expect(got.entities[0].entity_id).toBe('light.living_room')
    const [url] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/ha/entities')
  })

  it('surfaces the 503 not-configured as code homeassistant_not_configured', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({ error: 'homeassistant_not_configured', detail: 'set HOMEASSISTANT_URL and HOMEASSISTANT_TOKEN' }),
        { status: 503, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    await expect(api.getHAEntities()).rejects.toMatchObject({
      status: 503,
      code: 'homeassistant_not_configured',
    })
  })
})

describe('api.callHAService', () => {
  it('POSTs the allowlisted action for the entity and returns the result', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({ ok: true, entity_id: 'light.living_room', action: 'toggle', result: { state: 'off' } }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.callHAService('light.living_room', 'toggle')
    expect(got.ok).toBe(true)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/ha/service')
    expect(init.method).toBe('POST')
    expect(JSON.parse(String(init.body))).toEqual({ entity_id: 'light.living_room', action: 'toggle' })
  })

  it('surfaces an unknown entity as a 4xx ApiError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'entity_not_found', detail: 'entity_not_found' }), {
          status: 404,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    await expect(api.callHAService('light.nope', 'toggle')).rejects.toMatchObject({
      status: 404,
      code: 'entity_not_found',
    })
  })

  it('surfaces a 502 upstream failure (HA unreachable)', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'homeassistant_unreachable', detail: 'dial tcp: no such host' }), {
          status: 502,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    await expect(api.callHAService('light.living_room', 'turn_on')).rejects.toMatchObject({
      status: 502,
      code: 'homeassistant_unreachable',
    })
  })
})

describe('api.getImmichAlbums', () => {
  it('GETs /api/immich/albums and returns the album list', async () => {
    const albums = [
      { id: 'a1', name: 'Vacation', asset_count: 12 },
      { id: 'a2', name: 'Kids' },
    ]
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ albums }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.getImmichAlbums()
    expect(got).toEqual(albums)
    const [url] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/immich/albums')
  })

  it('surfaces the 503 (module not configured) as code immich_not_configured', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'immich_not_configured', detail: 'set the Immich server address' }), {
          status: 503,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    await expect(api.getImmichAlbums()).rejects.toMatchObject({ status: 503, code: 'immich_not_configured' })
  })

  it('surfaces a 502 upstream failure (Immich unreachable)', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'immich_unavailable', detail: 'connection refused' }), {
          status: 502,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    await expect(api.getImmichAlbums()).rejects.toMatchObject({ status: 502, code: 'immich_unavailable' })
  })
})

describe('api.getImmichSlides', () => {
  it('GETs /api/immich/slideshow and returns the deck and the dropped counts', async () => {
    const slides = [
      { id: '1', url: '/api/immich/image/1', created_at: '2024-06-01T10:00:00Z' },
      { id: '2', url: '/api/immich/image/2' },
    ]
    const dropped = { photos: 3, videos: 0 }
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ slides, dropped }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.getImmichSlides()
    expect(got).toEqual({ slides, dropped })
    const [url] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/immich/slideshow')
  })
})

describe('api.setImmich', () => {
  it('PUTs the complete section and returns the persisted board and integration status', async () => {
    const board: ApiBoard = {
      ha_entities: [],
      ha_labels: {},
      calendars: [],
      refresh_seconds: 45,
      immich: { url: 'http://immich.local:2283', source: 'album', album_id: 'a1', interval_seconds: 12, shuffle: false },
    }
    const integrations = { homeassistant: true, google: { configured: true, login_required: false, login_url: '' }, hermes_chat: true, hermes_push: true, immich: true }
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ board, integrations }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.setImmich({
      url: 'http://immich.local:2283',
      source: 'album',
      album_id: 'a1',
      interval_seconds: 12,
      shuffle: false,
    })
    expect(got.board.immich).toEqual({
      url: 'http://immich.local:2283',
      source: 'album',
      album_id: 'a1',
      interval_seconds: 12,
      shuffle: false,
    })
    expect(got.integrations).toEqual(integrations)

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/immich')
    expect(init.method).toBe('PUT')
    // the section itself is the body (the backend stores it verbatim)
    expect(JSON.parse(String(init.body))).toEqual({
      url: 'http://immich.local:2283',
      source: 'album',
      album_id: 'a1',
      interval_seconds: 12,
      shuffle: false,
    })
  })

  it('surfaces backend validation errors as ApiError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({ error: 'bad_immich', detail: 'immich.interval_seconds must be between 2 and 600' }),
          { status: 400, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    )
    await expect(
      api.setImmich({ url: 'http://immich.local:2283', source: 'all', interval_seconds: 9000, shuffle: true }),
    ).rejects.toMatchObject({ status: 400, code: 'bad_immich' })
  })

  it('surfaces a 503 (no board file) as an ApiError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'no_board_file', detail: 'board file not found' }), {
          status: 503,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    await expect(
      api.setImmich({ url: 'http://immich.local:2283', source: 'all', interval_seconds: 8, shuffle: true }),
    ).rejects.toMatchObject({ status: 503, code: 'no_board_file' })
  })
})


describe('api.setHomeAssistant', () => {
  it('PUTs the connection section and returns the persisted board and integration status', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          board: { home_assistant: { url: 'http://ha.local', token_set: true } },
          integrations: { homeassistant: true },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.setHomeAssistant({ url: 'http://ha.local', token: 'tok' })
    expect(got.board.home_assistant).toEqual({ url: 'http://ha.local', token_set: true })
    expect(got.integrations).toMatchObject({ homeassistant: true })

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/home-assistant')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({ url: 'http://ha.local', token: 'tok' })
  })

  it('surfaces backend validation errors as ApiError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'bad_home_assistant', detail: 'nope' }), {
          status: 400,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    await expect(api.setHomeAssistant({ url: 'http://ha.local', token: null })).rejects.toMatchObject({
      status: 400,
      code: 'bad_home_assistant',
    })
  })
})

describe('api.setGoogle', () => {
  it('PUTs the credentials section and returns the persisted board and integration status', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          board: { google: { client_id: 'c', client_secret_set: true, access_token_set: false } },
          integrations: { google: { configured: true, login_required: false, login_url: '' } },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.setGoogle({
      service_account_file: '',
      domain: '',
      client_id: 'c',
      client_secret: 's',
      redirect_uri: 'http://cb',
      token_cache: '/tmp/t',
      access_token: null,
      endpoint: '',
    })
    expect(got.board.google?.client_secret_set).toBe(true)
    expect(got.integrations.google?.configured).toBe(true)

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/google')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toMatchObject({ client_id: 'c', client_secret: 's', access_token: null })
  })
})

describe('api.setHermes', () => {
  it('PUTs the connection section and returns the persisted board and integration status', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          board: { hermes: { base_url: 'http://hermes.local', auth_value_set: true, push_token_set: true } },
          integrations: { hermes_chat: true, hermes_push: true },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.setHermes({
      base_url: 'http://hermes.local',
      chat_path: '/chat',
      auth_header: 'Authorization',
      auth_value: 'av',
      push_token: 'pt',
    })
    expect(got.board.hermes).toEqual({
      base_url: 'http://hermes.local',
      auth_value_set: true,
      push_token_set: true,
    })
    expect(got.integrations).toMatchObject({ hermes_chat: true, hermes_push: true })

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/hermes')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toMatchObject({
      base_url: 'http://hermes.local',
      auth_value: 'av',
      push_token: 'pt',
    })
  })
})

describe('api.getWeather', () => {
  it('GETs /api/weather and returns the weather answer', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          source: 'open-meteo',
          lat: 47.1,
          lon: 8.4,
          condition: 'snow',
          temp_c: 1.5,
          fetched_at: '2026-02-09T06:00:00.000Z',
          status: 'ok',
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.getWeather()
    expect(got.condition).toBe('snow')
    expect(got.status).toBe('ok')

    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/weather')
    expect(init.method).toBeUndefined()
  })
})

describe('api.setWeatherLocation', () => {
  it('PUTs the coordinates together and returns the persisted board', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          board: { weather: { lat: 47.1, lon: 8.4 } },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.setWeatherLocation(47.1, 8.4)
    expect(got.weather).toEqual({ lat: 47.1, lon: 8.4 })

    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/weather')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({ lat: 47.1, lon: 8.4 })
  })

  it('PUTs both-null to clear the location (back to the environment fallback)', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ board: { weather: null } }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const got = await api.setWeatherLocation(null, null)
    expect(got.weather).toBeNull()
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/weather')
    expect(JSON.parse(String(init.body))).toEqual({ lat: null, lon: null })
  })

  it('surfaces backend validation errors as ApiError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({ error: 'bad_value', detail: 'lat out of range' }),
          { status: 400, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    )

    await expect(api.setWeatherLocation(91, 0)).rejects.toMatchObject({
      code: 'bad_value',
    })
  })
})
