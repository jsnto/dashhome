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
// flag decides whether the fetch fails (a network blip).
const chunk = vi.hoisted(() => ({ fail: true }))

vi.mock('./components/SettingsPage', () => {
  if (chunk.fail) throw new Error('chunk fetch failed')
  // The recovered chunk: a stand-in page with its own marker.
  return { default: () => <div>settings-page-recovered</div> }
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
  chunk.fail = true
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView
})

describe('a page chunk that fails to fetch', () => {
  it('retries the fetch and renders the page once the chunk is back (a transient blip heals without a reload)', async () => {
    stubServer()
    render(<App />)
    await waitFor(() =>
      expect(document.querySelector('.home-time')).toBeTruthy(),
    )

    // The first open of the settings page: the chunk fetch fails (the
    // blip). The app stays mounted, the page holds on the loading note,
    // the bottom bar is still on screen…
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    await new Promise((resolve) => setTimeout(resolve, 100))
    expect(document.querySelector('.app')).toBeTruthy()
    expect(screen.getByText('Loading…')).toBeTruthy()
    expect(
      screen.getByRole('navigation', { name: 'Dashboard navigation' }),
    ).toBeTruthy()

    // The chunk is back: the retried fetch succeeds and the page
    // renders (a retry that never settled the page's promise would sit
    // on the loading note forever).
    chunk.fail = false
    await screen.findByText('settings-page-recovered', undefined, {
      timeout: 3000,
    })
    expect(screen.queryByText('Loading…')).toBeNull()
  })
})
