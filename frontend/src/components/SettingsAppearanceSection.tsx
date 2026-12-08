import { useState, type FormEvent } from 'react'
import { api, ApiError } from '../api'
import { THEME_SETS, type Theme } from '../theme'
import type { ApiBoard, ApiWeather } from '../types'

/**
 * The Appearance section: the theme set (the board's look — the default
 * family theme or a seasonal / ambient one; the registry in theme.ts
 * drives the dropdown, so a new theme is a registry entry plus its CSS
 * block), the light/dark mode (the OS preference applies until a mode is
 * picked; the pick persists), and the dynamic weather theme's board
 * location (persisted server-side — the backend resolves the current
 * weather from the keyless Open-Meteo endpoint and the route's answer
 * drives the snow/rain effect on every surface; a degraded source leaves
 * the selected theme standing, with no error surface here either; the
 * clear returns the board to the WEATHER_LAT / WEATHER_LON environment
 * fallback).
 */
export default function SettingsAppearanceSection({
  theme,
  onThemeChange,
  themeSet,
  onThemeSetChange,
  boardWeather,
  weather,
  onWeatherRefresh,
  onBoard,
}: {
  theme: Theme
  onThemeChange: (t: Theme) => void
  themeSet: string
  onThemeSetChange: (id: string) => void
  /** The board's saved weather location (board.weather; absent when unset
   *  - a one-sided section, either coordinate absent, null, or non-finite,
   *  is treated as absent, the way the backend and the app's parser do). */
  boardWeather?: { lat: number | null; lon: number | null } | null
  /** The last weather answer (null = not fetched yet). */
  weather: ApiWeather | null
  /** Refresh the weather answer (after a location save). */
  onWeatherRefresh: () => void
  /** Adopt a board just persisted server-side. */
  onBoard?: (board: ApiBoard) => void
}) {
  // The effective saved location (the backend's WeatherLocation and the
  // app's parser drop rule): a section is a saved location only when both
  // coordinates are present and finite - a one-sided hand edit is not (the
  // backend falls back to the environment value), so the form seeds empty
  // and offers no clear for it.
  const saved =
    boardWeather != null &&
    typeof boardWeather.lat === 'number' &&
    Number.isFinite(boardWeather.lat) &&
    typeof boardWeather.lon === 'number' &&
    Number.isFinite(boardWeather.lon)
      ? boardWeather
      : null

  const [lat, setLat] = useState(saved != null ? String(saved.lat) : '')
  const [lon, setLon] = useState(saved != null ? String(saved.lon) : '')
  const [saving, setSaving] = useState(false)
  const [savedMsg, setSavedMsg] = useState<string | null>(null)
  const [saveErr, setSaveErr] = useState<ApiError | null>(null)

  const saveLocation = (e: FormEvent) => {
    e.preventDefault()
    setSaving(true)
    setSavedMsg(null)
    setSaveErr(null)
    const la = Number(lat)
    const lo = Number(lon)
    if (
      lat.trim() === '' ||
      lon.trim() === '' ||
      !Number.isFinite(la) ||
      !Number.isFinite(lo) ||
      la < -90 ||
      la > 90 ||
      lo < -180 ||
      lo > 180
    ) {
      setSaving(false)
      setSaveErr(
        new ApiError(
          0,
          'bad_value',
          'Enter the board’s latitude (−90 to 90) and longitude (−180 to 180).',
        ),
      )
      return
    }
    api
      .setWeatherLocation(la, lo)
      .then((board) => {
        onBoard?.(board)
        onWeatherRefresh()
        setSavedMsg(`Saved — the board’s location is now ${la}, ${lo}.`)
      })
      .catch((err: unknown) => {
        setSaveErr(
          err instanceof ApiError
            ? err
            : new ApiError(0, 'save_failed', String(err)),
        )
      })
      .finally(() => setSaving(false))
  }

  const clearLocation = () => {
    setSaving(true)
    setSavedMsg(null)
    setSaveErr(null)
    api
      .setWeatherLocation(null, null)
      .then((board) => {
        onBoard?.(board)
        onWeatherRefresh()
        setLat('')
        setLon('')
        setSavedMsg(
          'Cleared — the board’s location now falls back to WEATHER_LAT / WEATHER_LON.',
        )
      })
      .catch((err: unknown) => {
        setSaveErr(
          err instanceof ApiError
            ? err
            : new ApiError(0, 'save_failed', String(err)),
        )
      })
      .finally(() => setSaving(false))
  }

  return (
    <section className="settings-section">
      <h3>Appearance</h3>

      {/* The theme set (the board's look). The registry drives the
          options; the default set is the current look, unchanged. */}
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Theme</div>
          <div className="settings-row-desc">
            Every surface renders in the one selected theme. The default is the
            current look.
          </div>
        </div>
        <select
          className="settings-select"
          value={themeSet}
          onChange={(e) => onThemeSetChange(e.target.value)}
          aria-label="Theme"
          title={THEME_SETS.find((s) => s.id === themeSet)?.blurb}
        >
          {THEME_SETS.map((s) => (
            <option key={s.id} value={s.id}>
              {s.label}
            </option>
          ))}
        </select>
      </div>

      {/* The light/dark mode: the OS preference applies until a mode is
          picked here; the pick persists. */}
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Light / Dark</div>
          <div className="settings-row-desc">
            Follows your OS preference until you pick one here.
          </div>
        </div>
        <div className="tabs" role="group" aria-label="Light / Dark">
          <button
            className={theme === 'light' ? 'tab on' : 'tab'}
            onClick={() => onThemeChange('light')}
            aria-pressed={theme === 'light'}
          >
            Light
          </button>
          <button
            className={theme === 'dark' ? 'tab on' : 'tab'}
            onClick={() => onThemeChange('dark')}
            aria-pressed={theme === 'dark'}
          >
            Dark
          </button>
        </div>
      </div>

      {/* The dynamic weather theme: the board's location (persisted
          server-side; the backend fetches the keyless Open-Meteo
          current weather for it) and the last answer's state. */}
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Weather theme</div>
          <div className="settings-row-desc">{weatherNote(weather)}</div>
        </div>
        <form
          className="settings-weather"
          onSubmit={saveLocation}
          aria-label="Board location"
        >
          <input
            className="settings-weather-input"
            type="number"
            step="any"
            inputMode="decimal"
            placeholder="Latitude"
            value={lat}
            onChange={(e) => setLat(e.target.value)}
            aria-label="Board latitude"
          />
          <input
            className="settings-weather-input"
            type="number"
            step="any"
            inputMode="decimal"
            placeholder="Longitude"
            value={lon}
            onChange={(e) => setLon(e.target.value)}
            aria-label="Board longitude"
          />
          <button className="btn small" type="submit" disabled={saving}>
            {saving ? 'Saving…' : 'Save location'}
          </button>
          {saved != null && (
            <button
              className="btn small"
              type="button"
              onClick={clearLocation}
              disabled={saving}
            >
              Clear location
            </button>
          )}
        </form>
      </div>
      {savedMsg && <p className="note saved">{savedMsg}</p>}
      {saveErr && (
        <p className="note err">
          {saveErr.code} — {saveErr.detail}
        </p>
      )}
    </section>
  )
}

/**
 * The weather row's state note (the graceful-degradation story in
 * plain words): a degraded answer or a sky with no precipitation leaves
 * the selected static theme standing — there is never an error surface.
 */
function weatherNote(weather: ApiWeather | null): string {
  if (weather === null) {
    return 'Snow or rain outside shows on the board, checked every 30 minutes.'
  }
  switch (weather.status) {
    case 'no_location':
      return 'No board location set — the weather effect is off until the latitude and longitude are saved.'
    case 'unavailable':
      return 'Weather is unavailable right now — the selected theme stands.'
    default:
      break
  }
  switch (weather.condition) {
    case 'snow':
      return 'Snowing outside — snow is falling on the board.'
    case 'rain':
      return 'Raining outside — rain is falling on the board.'
    default:
      return 'No weather effect right now — the selected theme stands.'
  }
}
