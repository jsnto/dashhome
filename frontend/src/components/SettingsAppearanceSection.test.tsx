import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import SettingsAppearanceSection from './SettingsAppearanceSection'
import type { ApiBoard, ApiWeather } from '../types'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

/** Render with defaults (no board location, no weather answer yet). */
function renderSection(
  props: {
    themeSet?: string
    weather?: ApiWeather | null
    boardWeather?: { lat: number | null; lon: number | null } | null
    onThemeSetChange?: (id: string) => void
    onBoard?: (b: ApiBoard) => void
    onWeatherRefresh?: () => void
  } = {},
) {
  return render(
    <SettingsAppearanceSection
      theme="dark"
      onThemeChange={() => {}}
      themeSet={props.themeSet ?? 'default'}
      onThemeSetChange={props.onThemeSetChange ?? (() => {})}
      boardWeather={props.boardWeather ?? null}
      weather={props.weather ?? null}
      onWeatherRefresh={props.onWeatherRefresh ?? (() => {})}
      onBoard={props.onBoard}
    />,
  )
}

describe('SettingsAppearanceSection', () => {
  it('offers the registry themes in the dropdown and reports the default look as unchanged', () => {
    renderSection()
    const select = screen.getByRole('combobox', {
      name: 'Theme',
    }) as HTMLSelectElement
    expect(Array.from(select.options).map((o) => o.text)).toEqual([
      'Default',
      'Christmas',
      'Chinese New Year',
      'Halloween',
      'Aurora',
    ])
    expect(select.value).toBe('default')
  })

  it('reports the selected set in the dropdown', () => {
    renderSection({ themeSet: 'halloween' })
    const select = screen.getByRole('combobox', {
      name: 'Theme',
    }) as HTMLSelectElement
    expect(select.value).toBe('halloween')
  })

  it('a dropdown change invokes the set picker', () => {
    const onThemeSetChange = vi.fn()
    renderSection({ onThemeSetChange })
    fireEvent.change(screen.getByRole('combobox', { name: 'Theme' }), {
      target: { value: 'cny' },
    })
    expect(onThemeSetChange).toHaveBeenCalledWith('cny')
  })

  it('the light/dark tabs still render and pick a mode', () => {
    const onThemeChange = vi.fn()
    render(
      <SettingsAppearanceSection
        theme="dark"
        onThemeChange={onThemeChange}
        themeSet="default"
        onThemeSetChange={() => {}}
        weather={null}
        onWeatherRefresh={() => {}}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Light' }))
    expect(onThemeChange).toHaveBeenCalledWith('light')
  })

  it('no location set: the note says the weather effect is off until the location is saved', () => {
    renderSection({
      weather: {
        status: 'no_location',
        condition: 'unknown',
        source: 'open-meteo',
        lat: null,
        lon: null,
        temp_c: null,
        fetched_at: null,
      },
    })
    expect(
      screen.getByText(
        /No board location set — the weather effect is off until/,
      ),
    ).toBeTruthy()
  })

  it('an unavailable source: the note says the selected theme stands (no error surface)', () => {
    renderSection({
      weather: {
        status: 'unavailable',
        condition: 'unknown',
        source: 'open-meteo',
        lat: 47.1,
        lon: 8.4,
        temp_c: null,
        fetched_at: null,
      },
    })
    expect(
      screen.getByText(
        /Weather is unavailable right now — the selected theme stands\./,
      ),
    ).toBeTruthy()
  })

  it('a snowing answer: the note announces the snow effect', () => {
    renderSection({
      weather: {
        status: 'ok',
        condition: 'snow',
        source: 'open-meteo',
        lat: 47.1,
        lon: 8.4,
        temp_c: 1,
        fetched_at: '2026-01-05T06:00:00Z',
      },
    })
    expect(
      screen.getByText(/Snowing outside — snow is falling on the board\./),
    ).toBeTruthy()
  })

  it('a clear answer: the note says the selected theme stands', () => {
    renderSection({
      weather: {
        status: 'ok',
        condition: 'clear',
        source: 'open-meteo',
        lat: 47.1,
        lon: 8.4,
        temp_c: 8,
        fetched_at: '2026-01-05T06:00:00Z',
      },
    })
    expect(
      screen.getByText(
        /No weather effect right now — the selected theme stands\./,
      ),
    ).toBeTruthy()
  })

  it('seeds the form from the saved board location', () => {
    renderSection({ boardWeather: { lat: 47.1, lon: 8.4 } })
    expect(
      (screen.getByLabelText('Board latitude') as HTMLInputElement).value,
    ).toBe('47.1')
    expect(
      (screen.getByLabelText('Board longitude') as HTMLInputElement).value,
    ).toBe('8.4')
    // A complete section is a saved location: the clear affordance stands.
    expect(screen.queryByRole('button', { name: 'Clear location' })).toBeTruthy()
  })

  it('a one-sided stored location is not a saved location (empty fields, no clear)', () => {
    // A hand-edited one-sided section (either coordinate absent, null, or
    // non-finite) is dropped by the backend's WeatherLocation and the
    // app's parser (the environment fallback applies): the form must
    // treat it the same way - empty fields (not the literal "null") and
    // no clear affordance.
    renderSection({ boardWeather: { lat: 47.1, lon: null } })
    expect(
      (screen.getByLabelText('Board latitude') as HTMLInputElement).value,
    ).toBe('')
    expect(
      (screen.getByLabelText('Board longitude') as HTMLInputElement).value,
    ).toBe('')
    expect(screen.queryByRole('button', { name: 'Clear location' })).toBeNull()
  })

  it('saves a valid location (PUT both coordinates, adopts the board, refreshes the weather)', async () => {
    const onBoard = vi.fn()
    const onWeatherRefresh = vi.fn()
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(
          json({ board: { weather: { lat: 47.4, lon: 8.5 } } }),
        ),
    )
    renderSection({ onBoard, onWeatherRefresh })
    fireEvent.change(screen.getByLabelText('Board latitude'), {
      target: { value: '47.4' },
    })
    fireEvent.change(screen.getByLabelText('Board longitude'), {
      target: { value: '8.5' },
    })
    fireEvent.submit(screen.getByRole('button', { name: 'Save location' }))

    await waitFor(() =>
      expect(
        screen.getByText(/Saved — the board’s location is now 47.4, 8.5\./),
      ).toBeTruthy(),
    )
    expect(onBoard).toHaveBeenCalledWith({ weather: { lat: 47.4, lon: 8.5 } })
    expect(onWeatherRefresh).toHaveBeenCalled()

    const [url, init] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/config/weather')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({ lat: 47.4, lon: 8.5 })
  })

  it('rejects an out-of-range coordinate client-side (no network call)', async () => {
    vi.stubGlobal('fetch', vi.fn())
    renderSection()
    fireEvent.change(screen.getByLabelText('Board latitude'), {
      target: { value: '95' },
    })
    fireEvent.change(screen.getByLabelText('Board longitude'), {
      target: { value: '1' },
    })
    fireEvent.submit(screen.getByRole('button', { name: 'Save location' }))
    await waitFor(() =>
      expect(screen.getByText(/latitude \(−90 to 90\)/)).toBeTruthy(),
    )
    expect(vi.mocked(fetch)).not.toHaveBeenCalled()
  })

  it('surfaces a backend error (no board file) as the err note', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(
          json({ error: 'no_board_file', detail: 'set CONFIG_FILE' }, 503),
        ),
    )
    renderSection()
    fireEvent.change(screen.getByLabelText('Board latitude'), {
      target: { value: '1' },
    })
    fireEvent.change(screen.getByLabelText('Board longitude'), {
      target: { value: '2' },
    })
    fireEvent.submit(screen.getByRole('button', { name: 'Save location' }))
    await waitFor(() =>
      expect(screen.getByText(/no_board_file — set CONFIG_FILE/)).toBeTruthy(),
    )
    expect(vi.mocked(fetch)).toHaveBeenCalledTimes(1)
  })

  it('clears a saved location (PUT nulls, empties the form, adopts the board, refreshes the weather)', async () => {
    const onBoard = vi.fn()
    const onWeatherRefresh = vi.fn()
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(json({ board: { refresh_seconds: 30 } })),
    )
    renderSection({
      boardWeather: { lat: 47.1, lon: 8.4 },
      onBoard,
      onWeatherRefresh,
    })
    fireEvent.click(screen.getByRole('button', { name: 'Clear location' }))

    await waitFor(() =>
      expect(
        screen.getByText(
          /Cleared — the board’s location now falls back to/,
        ),
      ).toBeTruthy(),
    )
    // The cleared answer is reflected: the form stands empty (no saved
    // location to seed), the board is adopted, the weather answer is
    // refreshed (the route then answers the environment fallback).
    expect(
      (screen.getByLabelText('Board latitude') as HTMLInputElement).value,
    ).toBe('')
    expect(
      (screen.getByLabelText('Board longitude') as HTMLInputElement).value,
    ).toBe('')
    expect(onBoard).toHaveBeenCalledWith({ refresh_seconds: 30 })
    expect(onWeatherRefresh).toHaveBeenCalled()

    const [url, init] = vi.mocked(fetch).mock.calls[0] as [
      string,
      RequestInit,
    ]
    expect(url).toBe('/api/config/weather')
    expect(init.method).toBe('PUT')
    expect(JSON.parse(String(init.body))).toEqual({ lat: null, lon: null })
  })

  it('offers no clear affordance when the board carries no saved location', () => {
    renderSection()
    expect(screen.queryByRole('button', { name: 'Clear location' })).toBeNull()
  })
})
