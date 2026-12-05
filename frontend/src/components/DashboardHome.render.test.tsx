import { act, render } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ApiConfig } from '../types'
import { normalizeModulesState } from '../modules'
import DashboardHome from './DashboardHome'

/**
 * The dashboard home's render cost across the clock's ticks (the 1 Hz
 * wall-clock that drives the date + time display): a clock tick
 * re-renders the clock alone — the home's widget cards (the modules'
 * quick views) do not re-render on a tick.
 *
 * The widget render counts are measured with spy wrappers around the
 * real widgets (the wrapper re-renders exactly when the home re-renders
 * its card, and the real widget re-renders with it — nothing here is
 * memoized): one count per render of the card. The harness runs on fake
 * timers (two whole seconds = two clock ticks) with every module's
 * widget enabled and the widgets' data settled before the window, so
 * the only updates in the window are the clock's ticks (the widgets'
 * own timers — the calendar's 300 s poll, the slideshow's 8 s interval
 * — never fire within the window).
 */

// The render counters (hoisted: the mock factories below run before the
// module body).
const renders = vi.hoisted(() => ({
  calendar: 0,
  ha: 0,
  hermes: 0,
  immich: 0,
}))

vi.mock('./CalendarWidget', async (importOriginal) => {
  const real = (await importOriginal()) as { default: (p: unknown) => unknown }
  const Wrapper = (props: unknown) => {
    renders.calendar++
    return real.default(props as never)
  }
  Wrapper.displayName = 'CalendarWidgetSpy'
  return { default: Wrapper }
})

vi.mock('./HAWidget', async (importOriginal) => {
  const real = (await importOriginal()) as { default: (p: unknown) => unknown }
  const Wrapper = (props: unknown) => {
    renders.ha++
    return real.default(props as never)
  }
  Wrapper.displayName = 'HAWidgetSpy'
  return { default: Wrapper }
})

vi.mock('./HermesWidget', async (importOriginal) => {
  const real = (await importOriginal()) as { default: (p: unknown) => unknown }
  const Wrapper = (props: unknown) => {
    renders.hermes++
    return real.default(props as never)
  }
  Wrapper.displayName = 'HermesWidgetSpy'
  return { default: Wrapper }
})

vi.mock('./ImmichWidget', async (importOriginal) => {
  const real = (await importOriginal()) as { default: (p: unknown) => unknown }
  const Wrapper = (props: unknown) => {
    renders.immich++
    return real.default(props as never)
  }
  Wrapper.displayName = 'ImmichWidgetSpy'
  return { default: Wrapper }
})

const cfg: ApiConfig = {
  board: {
    ha_entities: ['light.kitchen'],
    ha_labels: { 'light.kitchen': 'Kitchen' },
    calendars: [],
    refresh_seconds: 300,
    views: { hidden: [], calendar_mode: 'month', ha_tiles: [] },
    modules: {
      calendar: { enabled: true, widgets: { events: true } },
      home_assistant: { enabled: true, widgets: { tiles: true } },
      hermes: { enabled: true, widgets: { chat: true } },
      immich: { enabled: true, widgets: { slideshow: true } },
    },
  },
  integrations: {
    homeassistant: true,
    google: { configured: true, login_required: false, login_url: '' },
    hermes_chat: true,
    hermes_push: true,
    immich: true,
  },
}

// The effective module state the app derives for the board above.
const modules = normalizeModulesState(
  cfg.board.modules,
  cfg.board.views ?? null,
)

function homeProps() {
  const entities = {
    'light.kitchen': {
      entity_id: 'light.kitchen',
      label: 'Kitchen',
      friendly: 'Kitchen Light',
      state: 'on',
      attributes: {},
    },
  }
  return {
    cfg,
    modules,
    chatMsgs: [
      { id: 1, role: 'user' as const, content: 'What is on today?' },
      { id: 2, role: 'assistant' as const, content: 'Nothing on the list.' },
    ],
    tiles: [
      {
        id: 'ha-1',
        entity: 'light.kitchen',
        label: 'Kitchen',
        kind: 'button' as const,
      },
    ],
    entities,
    haOff: false,
    onHAService: () => {},
    onOpenModule: () => {},
    onOpenChat: () => {},
  }
}

const fetchStub =
  () =>
  async (input: RequestInfo | URL): Promise<Response> => {
    const url = String(input)
    if (url.includes('/api/events')) {
      return new Response(JSON.stringify({ events: [] }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    }
    if (url.includes('/api/immich/slideshow')) {
      return new Response(
        JSON.stringify({
          slides: [
            { id: 's1', kind: 'photo', url: '/api/immich/image/s1' },
            { id: 's2', kind: 'photo', url: '/api/immich/image/s2' },
          ],
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }
    // The photo preload fetches: a tiny image body.
    if (url.includes('/api/immich/image/')) {
      return new Response(new Uint8Array([0xff, 0xd8, 0xff, 0xd9]), {
        status: 200,
        headers: { 'Content-Type': 'image/jpeg' },
      })
    }
    return new Response('not found', { status: 404 })
  }

describe('the dashboard home across the clock ticks', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('fetch', fetchStub())
    renders.calendar = 0
    renders.ha = 0
    renders.hermes = 0
    renders.immich = 0
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('re-renders only the clock on a tick: the widget cards stand', async () => {
    const { container } = render(<DashboardHome {...homeProps()} />)

    // Settle the widgets' initial fetches (the events list, the
    // slideshow deck, the preload window) before the window opens.
    await act(async () => {
      vi.advanceTimersByTime(0)
    })
    await act(async () => {
      vi.advanceTimersByTime(0)
    })

    const t0 = container.querySelector('.home-time')?.textContent
    expect(t0).toBeTruthy()
    // Every widget card is mounted (the harness measures all four).
    expect(renders.calendar).toBeGreaterThanOrEqual(1)
    expect(renders.ha).toBeGreaterThanOrEqual(1)
    expect(renders.hermes).toBeGreaterThanOrEqual(1)
    expect(renders.immich).toBeGreaterThanOrEqual(1)

    const before = { ...renders }

    // Two whole seconds: two clock ticks.
    act(() => {
      vi.advanceTimersByTime(2000)
    })

    const t1 = container.querySelector('.home-time')?.textContent
    // The clock visibly ticked (the test actually observed the ticks).
    expect(t1).not.toBe(t0)

    console.log(
      JSON.stringify({
        before,
        after: { ...renders },
        deltas: {
          calendar: renders.calendar - before.calendar,
          ha: renders.ha - before.ha,
          hermes: renders.hermes - before.hermes,
          immich: renders.immich - before.immich,
        },
      }),
    )

    // The clock ticks re-render the clock alone: the home's widget
    // cards stand (a tick is not a re-render of the cards they live in).
    expect(renders.calendar - before.calendar, 'calendar').toBe(0)
    expect(renders.ha - before.ha, 'ha').toBe(0)
    expect(renders.hermes - before.hermes, 'hermes').toBe(0)
    expect(renders.immich - before.immich, 'immich').toBe(0)
  })
})
