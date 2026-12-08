import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  applyTheme,
  applyThemeSet,
  DEFAULT_THEME_SET,
  initialTheme,
  initialThemeSet,
  isThemeSetId,
  osTheme,
  readStoredTheme,
  readStoredThemeSet,
  storeTheme,
  storeThemeSet,
  THEME_SETS,
  THEME_SET_STORAGE_KEY,
  THEME_STORAGE_KEY,
  themeSet,
} from './theme'
import { useTheme } from './useTheme'
import { useThemeSet } from './useThemeSet'

/** Stub window.matchMedia with the given OS preference. */
function stubOS(os: 'light' | 'dark') {
  const addEventListener = vi.fn()
  const removeEventListener = vi.fn()
  const mql = {
    matches: os === 'light',
    addEventListener,
    removeEventListener,
  } as unknown as MediaQueryList
  window.matchMedia = vi.fn(() => mql)
  return { mql, addEventListener }
}

describe('theme helpers', () => {
  beforeEach(() => {
    localStorage.clear()
  })
  afterEach(() => {
    cleanup()
    document.documentElement.removeAttribute('data-theme')
  })

  it('defaults to the OS preference', () => {
    stubOS('light')
    expect(osTheme()).toBe('light')
    expect(initialTheme()).toBe('light')
    stubOS('dark')
    expect(osTheme()).toBe('dark')
    expect(initialTheme()).toBe('dark')
  })

  it('falls back to dark when matchMedia is unavailable', () => {
    delete (window as unknown as { matchMedia?: unknown }).matchMedia
    expect(osTheme()).toBe('dark')
  })

  it('persists the user choice, which wins over the OS default', () => {
    stubOS('light')
    storeTheme('dark')
    expect(readStoredTheme()).toBe('dark')
    expect(initialTheme()).toBe('dark')
    // Garbage in storage is treated as "no choice".
    localStorage.setItem(THEME_STORAGE_KEY, 'auto')
    expect(readStoredTheme()).toBeNull()
    expect(initialTheme()).toBe('light')
  })

  it('applyTheme sets the data-theme attribute', () => {
    applyTheme('light')
    expect(document.documentElement.getAttribute('data-theme')).toBe('light')
    applyTheme('dark')
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')
  })
})

describe('useTheme', () => {
  beforeEach(() => {
    localStorage.clear()
  })
  afterEach(() => {
    cleanup()
    document.documentElement.removeAttribute('data-theme')
  })

  it('starts from the OS preference, applies it, and persists a user pick', () => {
    stubOS('dark')
    const { result, unmount } = renderHook(() => useTheme())
    expect(result.current[0]).toBe('dark')
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')

    act(() => {
      result.current[1]('light')
    })
    expect(document.documentElement.getAttribute('data-theme')).toBe('light')
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light')

    // A fresh mount reads the persisted choice, not the OS preference.
    unmount()
    const again = renderHook(() => useTheme())
    expect(again.result.current[0]).toBe('light')
    expect(document.documentElement.getAttribute('data-theme')).toBe('light')
    again.unmount()
  })

  it('follows OS changes only until the user makes a pick', () => {
    const { addEventListener } = stubOS('dark')
    const { result, unmount } = renderHook(() => useTheme())
    expect(result.current[0]).toBe('dark')

    const handler = addEventListener.mock.calls[0][1] as (e: MediaQueryListEvent) => void
    // No user choice yet: the OS flipping to light is followed.
    act(() => {
      handler({ matches: true } as MediaQueryListEvent)
    })
    expect(result.current[0]).toBe('light')

    // User picks dark: later OS flips are ignored.
    act(() => {
      result.current[1]('dark')
    })
    act(() => {
      handler({ matches: true } as MediaQueryListEvent)
    })
    expect(result.current[0]).toBe('dark')
    unmount()
  })
})

// --- the theme set registry --------------------------------------------------

describe('the theme set registry', () => {
  beforeEach(() => {
    localStorage.clear()
  })
  afterEach(() => {
    cleanup()
    document.documentElement.removeAttribute('data-set')
    document.documentElement.removeAttribute('data-theme')
  })

  it('is the five sets: the default look plus the three seasons and the ambient aurora', () => {
    expect(THEME_SETS.map((s) => s.id)).toEqual([
      'default',
      'christmas',
      'cny',
      'halloween',
      'aurora',
    ])
    expect(DEFAULT_THEME_SET).toBe('default')
    // Every set has a non-empty label and blurb (the dropdown's copy).
    for (const s of THEME_SETS) {
      expect(s.label.length).toBeGreaterThan(0)
      expect(s.blurb.length).toBeGreaterThan(0)
    }
  })

  it('isThemeSetId accepts exactly the registry ids', () => {
    for (const s of THEME_SETS) expect(isThemeSetId(s.id)).toBe(true)
    expect(isThemeSetId('nope')).toBe(false)
    expect(isThemeSetId('')).toBe(false)
    expect(isThemeSetId(null)).toBe(false)
    expect(isThemeSetId(undefined)).toBe(false)
  })

  it('themeSet() looks up by id and falls back to the default set for anything unknown', () => {
    expect(themeSet('cny').id).toBe('cny')
    expect(themeSet('nope').id).toBe('default')
    expect(themeSet(null).id).toBe('default')
    expect(themeSet(undefined).id).toBe('default')
  })

  it('persists only registry ids and reads them back', () => {
    expect(readStoredThemeSet()).toBeNull()
    storeThemeSet('halloween')
    expect(localStorage.getItem(THEME_SET_STORAGE_KEY)).toBe('halloween')
    expect(readStoredThemeSet()).toBe('halloween')
    // An out-of-registry id is not stored (and reads back null).
    storeThemeSet('nope')
    expect(readStoredThemeSet()).toBe('halloween')
    localStorage.setItem(THEME_SET_STORAGE_KEY, 'bogus')
    expect(readStoredThemeSet()).toBeNull()
  })

  it('initialThemeSet: the persisted choice wins, otherwise the default set', () => {
    expect(initialThemeSet()).toBe('default')
    storeThemeSet('aurora')
    expect(initialThemeSet()).toBe('aurora')
  })

  it('applyThemeSet sets the data-set attribute on the document root', () => {
    applyThemeSet('christmas')
    expect(document.documentElement.getAttribute('data-set')).toBe('christmas')
    // Unknown ids normalize to the registry's entry (never a bogus
    // attribute that would silently mean the default).
    applyThemeSet('nope')
    expect(document.documentElement.getAttribute('data-set')).toBe('default')
  })

  it('useThemeSet: starts from the persisted choice, applies, and persists a pick', () => {
    const { result, unmount } = renderHook(() => useThemeSet())
    expect(result.current[0]).toBe('default')
    expect(document.documentElement.getAttribute('data-set')).toBe('default')

    act(() => {
      result.current[1]('cny')
    })
    expect(result.current[0]).toBe('cny')
    expect(document.documentElement.getAttribute('data-set')).toBe('cny')
    expect(localStorage.getItem(THEME_SET_STORAGE_KEY)).toBe('cny')
    unmount()

    const again = renderHook(() => useThemeSet())
    expect(again.result.current[0]).toBe('cny')
    expect(document.documentElement.getAttribute('data-set')).toBe('cny')
    again.unmount()
  })

  it('useThemeSet: a pick of an unknown id is ignored (nothing is set or stored)', () => {
    const { result } = renderHook(() => useThemeSet())
    act(() => {
      result.current[1]('nope')
    })
    expect(result.current[0]).toBe('default')
    expect(document.documentElement.getAttribute('data-set')).toBe('default')
    expect(localStorage.getItem(THEME_SET_STORAGE_KEY)).toBeNull()
  })
})
