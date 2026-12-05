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

// The settings page's chunk fetch (its module import) under test: the
// counter observes the fetch attempts. The chunk fails to fetch on every
// attempt — it is gone for good (a deploy replaced its hash while the
// board was open).
const chunk = vi.hoisted(() => ({ fetches: 0 }))

vi.mock('./components/SettingsPage', () => {
  chunk.fetches++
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
  chunk.fetches = 0
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView
})

describe('a page chunk whose fetch fails permanently', () => {
  it('gives up after the retry budget (no fetches after it, no sitting on the note) and offers a Reload that re-attempts the fetch', async () => {
    stubServer()
    render(<App />)
    await waitFor(() =>
      expect(document.querySelector('.home-time')).toBeTruthy(),
    )

    // Every fetch of the chunk fails. While the bounded retries run,
    // the page holds on the loading note and the app stays mounted…
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    await new Promise((resolve) => setTimeout(resolve, 100))
    expect(document.querySelector('.app')).toBeTruthy()
    expect(screen.getByText('Loading…')).toBeTruthy()

    // …and once the budget is exhausted (3 retries, one per second),
    // the page shows its terminal state instead of sitting on the note.
    await screen.findByText(/This page didn't load/, undefined, {
      timeout: 6000,
    })
    expect(screen.queryByText('Loading…')).toBeNull()

    // No further fetches run in the background after the budget.
    const fetchesAtTerminal = chunk.fetches
    await new Promise((resolve) => setTimeout(resolve, 1200))
    expect(chunk.fetches, 'no fetches after the budget').toBe(fetchesAtTerminal)

    // The terminal state's Reload re-attempts the chunk fetch fresh.
    fireEvent.click(screen.getByRole('button', { name: 'Reload' }))
    await waitFor(() =>
      expect(chunk.fetches).toBeGreaterThan(fetchesAtTerminal),
    )
  }, 15000)
})
