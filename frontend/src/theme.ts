/**
 * Theme (light/dark) helpers. The theme is a CSS-variable switch on a
 * `data-theme` attribute on <html>; the user's choice persists in
 * localStorage and the OS preference is the default.
 *
 * The theme SET (registry below) is an orthogonal dimension: which look
 * the board wears (the default family-portal wall theme, or a seasonal /
 * ambient variant). The set is a CSS-variable switch on a `data-set`
 * attribute; the default set is the current look, unchanged (no CSS
 * overrides exist for it). A set's look is one localized CSS block per
 * light/dark mode (frontend/src/index.css, the `THEME SETS` section), so
 * adding a new theme is a registry entry plus that one CSS block.
 */
export type Theme = 'light' | 'dark'

export const THEME_STORAGE_KEY = 'dashhome-theme'

/** Read the persisted user choice, or null when the user never picked. */
export function readStoredTheme(): Theme | null {
  try {
    const t = localStorage.getItem(THEME_STORAGE_KEY)
    return t === 'light' || t === 'dark' ? t : null
  } catch {
    return null
  }
}

/** Persist the user's choice. */
export function storeTheme(theme: Theme): void {
  try {
    localStorage.setItem(THEME_STORAGE_KEY, theme)
  } catch {
    /* storage unavailable (private mode); the choice just won't persist */
  }
}

/** The OS preferred theme. Falls back to dark when matchMedia is absent. */
export function osTheme(): Theme {
  if (typeof window.matchMedia !== 'function') return 'dark'
  return window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
}

/** Persisted choice wins; otherwise follow the OS. */
export function initialTheme(): Theme {
  return readStoredTheme() ?? osTheme()
}

/** Apply the theme to the document root immediately. */
export function applyTheme(theme: Theme): void {
  document.documentElement.setAttribute('data-theme', theme)
}

// --- the theme set registry ------------------------------------------------

/**
 * One theme set: a complete look the board can wear (its palettes are the
 * `data-set` overrides in index.css; the default set has none - it IS the
 * current look). The registry is the single source of truth for the
 * settings dropdown (both the web's and the app's, which mirrors this
 * list): adding a new theme is an entry here plus its CSS block.
 */
export interface ThemeSet {
  /** The stable id (the `data-set` attribute value, the storage value). */
  id: string
  /** The settings dropdown's label. */
  label: string
  /** The dropdown's short description of the look. */
  blurb: string
}

/**
 * The theme set registry: the default look (the current family-portal
 * theme, unchanged) plus the seasonal sets (Christmas, Chinese New Year,
 * Halloween) and one ambient non-seasonal set (Aurora - the night sky).
 */
export const THEME_SETS: ThemeSet[] = [
  {
    id: 'default',
    label: 'Default',
    blurb: 'The dashhome look: the warm wall, cream cards, gold accents.',
  },
  {
    id: 'christmas',
    label: 'Christmas',
    blurb: 'Pine ground, holly-red accents, cream cards.',
  },
  {
    id: 'cny',
    label: 'Chinese New Year',
    blurb: 'Lacquer ground, new-year gold accents, cream cards.',
  },
  {
    id: 'halloween',
    label: 'Halloween',
    blurb: 'Plum ground, pumpkin accents, bone cards.',
  },
  {
    id: 'aurora',
    label: 'Aurora',
    blurb: 'The night sky: midnight ground, aurora accents, a slow glow.',
  },
]

export const DEFAULT_THEME_SET = 'default'

export const THEME_SET_STORAGE_KEY = 'dashhome-theme-set'

/** True when id names a set in the registry. */
export function isThemeSetId(id: string | null | undefined): boolean {
  return THEME_SETS.some((s) => s.id === id)
}

/** Look up one set by id (the default for anything unknown). */
export function themeSet(id: string | null | undefined): ThemeSet {
  return THEME_SETS.find((s) => s.id === id) ?? THEME_SETS[0]
}

/** Read the persisted set choice, or null when the user never picked. */
export function readStoredThemeSet(): string | null {
  try {
    const s = localStorage.getItem(THEME_SET_STORAGE_KEY)
    return s !== null && isThemeSetId(s) ? s : null
  } catch {
    return null
  }
}

/** Persist the set choice (only ids in the registry are stored). */
export function storeThemeSet(id: string): void {
  if (!isThemeSetId(id)) return
  try {
    localStorage.setItem(THEME_SET_STORAGE_KEY, id)
  } catch {
    /* storage unavailable (private mode); the choice just won't persist */
  }
}

/** Persisted choice wins; otherwise the default set. */
export function initialThemeSet(): string {
  return readStoredThemeSet() ?? DEFAULT_THEME_SET
}

/** Apply the set to the document root immediately. */
export function applyThemeSet(id: string): void {
  document.documentElement.setAttribute('data-set', themeSet(id).id)
}
