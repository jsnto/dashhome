import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from './api'
import type { ApiWeather } from './types'

/**
 * How often the board polls the backend for the current weather. The
 * backend caches the upstream fetch for fifteen minutes, so the poll is
 * cheap server-side (and the upstream sees at most ~96 fetches a day);
 * the cadence only bounds how soon a condition change reaches the board.
 */
export const WEATHER_POLL_MS = 30 * 60 * 1000

/**
 * The board's current weather, polled for the dynamic weather theme
 * (snowing -> snow on the UI, raining -> rain; clear/partly cloudy and
 * every degraded state leave the selected static theme standing). The
 * fetch is failure-tolerant by contract: any error (network, backend)
 * leaves the previous answer in place when there is one, or "no answer"
 * (null) when there never was one — the selected static theme stands
 * and no error surface is shown (the route itself never errors either;
 * it answers the degraded state as condition "unknown").
 */
export function useWeather(): {
  weather: ApiWeather | null
  refresh: () => void
} {
  const [weather, setWeather] = useState<ApiWeather | null>(null)
  const inFlight = useRef(false)

  const refresh = useCallback(async () => {
    if (inFlight.current) return
    inFlight.current = true
    try {
      const w = await api.getWeather()
      setWeather(w)
    } catch {
      // Graceful degradation: keep the previous answer (or null). The
      // static theme stands; there is no error surface for this.
    } finally {
      inFlight.current = false
    }
  }, [])

  useEffect(() => {
    void refresh()
    const id = setInterval(() => void refresh(), WEATHER_POLL_MS)
    return () => clearInterval(id)
  }, [refresh])

  return { weather, refresh }
}

/**
 * The weather effect the selected theme wears on top: "snow" when it is
 * snowing outside, "rain" when it is raining, null otherwise (clear /
 * partly / cloudy / fog / degraded / no location — the static theme
 * stands, unobscured).
 */
export function weatherEffect(
  weather: ApiWeather | null,
): 'snow' | 'rain' | null {
  if (!weather) return null
  if (weather.condition === 'snow') return 'snow'
  if (weather.condition === 'rain') return 'rain'
  return null
}
