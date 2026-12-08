import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from './api'
import { useWeather, weatherEffect } from './useWeather'
import type { ApiWeather } from './types'

/** A minimal ok weather answer. */
function ok(condition: ApiWeather['condition']): ApiWeather {
  return {
    source: 'open-meteo',
    lat: 47.1,
    lon: 8.4,
    condition,
    temp_c: 2,
    fetched_at: '2026-02-09T06:00:00.000Z',
    status: 'ok',
  }
}

describe('weatherEffect', () => {
  it('maps the condition to the effect: snow and rain drive one, everything else stands down', () => {
    expect(weatherEffect(ok('snow'))).toBe('snow')
    expect(weatherEffect(ok('rain'))).toBe('rain')
    expect(weatherEffect(ok('clear'))).toBeNull()
    expect(weatherEffect(ok('partly'))).toBeNull()
    expect(weatherEffect(ok('cloudy'))).toBeNull()
    expect(weatherEffect(ok('fog'))).toBeNull()
    expect(weatherEffect(ok('unknown'))).toBeNull()
    expect(weatherEffect(null)).toBeNull()
  })
})

describe('useWeather', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    vi.useRealTimers()
  })

  it('polls the backend for the board weather', async () => {
    const spy = vi.spyOn(api, 'getWeather').mockResolvedValue(ok('snow'))
    const { result, unmount } = renderHook(() => useWeather())
    expect(result.current.weather).toBeNull()
    await waitFor(() => expect(result.current.weather).toEqual(ok('snow')))
    expect(spy).toHaveBeenCalledTimes(1)
    unmount()
  })

  it('a failed first fetch leaves no answer (null stands; the static theme shows, no error surface)', async () => {
    vi.spyOn(api, 'getWeather').mockRejectedValue(new Error('net'))
    const { result } = renderHook(() => useWeather())
    await new Promise((r) => setTimeout(r, 0))
    expect(result.current.weather).toBeNull()
  })

  it('keeps the previous answer when a later fetch fails', async () => {
    vi.spyOn(api, 'getWeather')
      .mockResolvedValueOnce(ok('rain'))
      .mockRejectedValueOnce(new Error('net'))
    const { result } = renderHook(() => useWeather())
    // The initial fetch resolves: the rain answer is in.
    await waitFor(() => expect(result.current.weather).toEqual(ok('rain')))
    // A later (manual) fetch rejects: the rain answer stands.
    act(() => {
      void result.current.refresh()
    })
    await new Promise((r) => setTimeout(r, 0))
    expect(result.current.weather).toEqual(ok('rain'))
  })

  it('exposes a manual refresh (used after a location save)', async () => {
    const spy = vi.spyOn(api, 'getWeather').mockResolvedValue(ok('clear'))
    const { result, unmount } = renderHook(() => useWeather())
    await waitFor(() => expect(spy).toHaveBeenCalledTimes(1))
    act(() => {
      void result.current.refresh()
    })
    await waitFor(() => expect(spy).toHaveBeenCalledTimes(2))
    unmount()
  })
})
