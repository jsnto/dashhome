import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App'
import type { ApiBoard } from './types'

// How many times the settings page's chunk fetch (the module import) was
// attempted: observed from the hoisted mock below.
const chunkFetches = vi.hoisted(() => ({ settings: 0 }))

// Simulate a page chunk that fails to fetch (a transient network blip, or
// a deploy in progress, on the live board's first open of the page): the
// chunk's import rejects, on every attempt.
vi.mock('./components/SettingsPage', () => {
  chunkFetches.settings++
  throw new Error('chunk fetch failed')
})

/**
 * Minimal in-memory backend for the app shell: the board and the
 * integration status (everything the app fetches on mount, when entering
 * the settings page, and when returning to the home).
 */
function stubServer() {
  const board: ApiBoard = {
    ha_entities: [],
    ha_labels: {},
    calendars: [],
    refresh_seconds: 30,
    views: { hidden: [], calendar_mode: 'month', ha_tiles: [] } as never,
    modules: null,
    ha_embed: null,
    immich: null,
  }
  const fetchMock = vi.fn(async (input: unknown) => {
    if (String(input) === '/api/config') {
      return new Response(
        JSON.stringify({
          board,
          integrations: {
            homeassistant: false,
            google: { configured: false, login_required: false, login_url: '' },
            hermes_chat: false,
            hermes_push: false,
            immich: false,
          },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }
    return new Response(JSON.stringify({ error: 'not_configured' }), {
      status: 503,
      headers: { 'Content-Type': 'application/json' },
    })
  })
  vi.stubGlobal('fetch', fetchMock)
}

beforeEach(() => {
  // jsdom does not implement scrollIntoView or matchMedia.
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

describe('a page chunk that fails to fetch', () => {
  it('does not unmount the app: the page keeps its loading note, the app keeps working, and the chunk is re-fetched', async () => {
    stubServer()
    render(<App />)
    await waitFor(() =>
      expect(document.querySelector('.home-time')).toBeTruthy(),
    )

    // The first open of the settings page: the chunk fetch fails.
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))

    // Let the failed fetch settle: before the fix it rejected the app's
    // render and unmounted the whole tree (a white screen that only a
    // reload recovers).
    await new Promise((resolve) => setTimeout(resolve, 100))

    // The app is still mounted: the page shows the loading note…
    expect(document.querySelector('.app')).toBeTruthy()
    expect(screen.getByText('Loading…')).toBeTruthy()
    // …the bottom bar is still on screen…
    expect(
      screen.getByRole('navigation', { name: 'Dashboard navigation' }),
    ).toBeTruthy()
    // …and the rest of the app still works: back on the dashboard home.
    fireEvent.click(screen.getByRole('button', { name: 'Home' }))
    await waitFor(() =>
      expect(document.querySelector('.home-time')).toBeTruthy(),
    )

    // The failed chunk is re-fetched (the transient blip heals without a
    // reload): a second attempt happens after the pause.
    await waitFor(
      () => expect(chunkFetches.settings).toBeGreaterThanOrEqual(2),
      {
        timeout: 3000,
      },
    )
  })
})
