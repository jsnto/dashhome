import type { ReactNode } from 'react'
import { enabledModules, type ModuleId, type ModulesState } from '../modules'

/** The menu-bar icons (the app's stroke-icon style). */
export const ICONS = {
  home: (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      aria-hidden="true"
    >
      <path d="M3 10.5 12 3l9 7.5" />
      <path d="M5 9.5V21h14V9.5" />
      <path d="M9 21v-6h6v6" />
    </svg>
  ),
  calendar: (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      aria-hidden="true"
    >
      <rect x="3" y="4.5" width="18" height="16" rx="2.5" />
      <path d="M3 9.5h18M8 2.5v4M16 2.5v4" />
    </svg>
  ),
  home_assistant: (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      aria-hidden="true"
    >
      <path d="M9 18h6M10 21h4" />
      <path d="M12 3a6 6 0 0 0-4 10.5c.7.6 1 1.5 1 2.5h6c0-1 .3-1.9 1-2.5A6 6 0 0 0 12 3Z" />
    </svg>
  ),
  hermes: (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      aria-hidden="true"
    >
      <path d="M21 11.5a8.5 8.5 0 0 1-8.5 8.5c-1.6 0-3.1-.4-4.4-1.2L3 20l1.2-5.1A8.5 8.5 0 1 1 21 11.5Z" />
      <path d="M8.5 11.5h.01M12 11.5h.01M15.5 11.5h.01" />
    </svg>
  ),
  immich: (
    <svg
      width="17"
      height="17"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      aria-hidden="true"
    >
      <rect x="3" y="3.5" width="18" height="17" rx="2.5" />
      <circle cx="9" cy="9" r="1.6" />
      <path d="m3.5 17.5 4.5-4.5 3.5 3.5 4-4 5 5" />
    </svg>
  ),
  settings: (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      aria-hidden="true"
    >
      <circle cx="12" cy="12" r="3" />
      <path d="M19.4 15a1.7 1.7 0 0 0 .34 1.87l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.7 1.7 0 0 0-1.87-.34 1.7 1.7 0 0 0-1 1.55V21a2 2 0 1 1-4 0v-.09a1.7 1.7 0 0 0-1-1.55 1.7 1.7 0 0 0-1.87.34l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.7 1.7 0 0 0 .34-1.87 1.7 1.7 0 0 0-1.55-1H3a2 2 0 1 1 0-4h.09a1.7 1.7 0 0 0 1.55-1 1.7 1.7 0 0 0-.34-1.87l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.7 1.7 0 0 0 1.87.34h.09a1.7 1.7 0 0 0 1-1.55V3a2 2 0 1 1 4 0v.09a1.7 1.7 0 0 0 1 1.55 1.7 1.7 0 0 0 1.87-.34l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.7 1.7 0 0 0-.34 1.87v.09a1.7 1.7 0 0 0 1.55 1H21a2 2 0 1 1 0 4h-.09a1.7 1.7 0 0 0-1.55 1Z" />
    </svg>
  ),
} as const

export type MenuView = 'home' | ModuleId | 'settings'

/**
 * The tile sub-labels (the short hint under each tile's label, the
 * reference's "calendar · photos" / "tasks · verses"). Presentation only:
 * the labels stay the modules' display names.
 */
const SUB_LABELS: Record<MenuView, string> = {
  home: 'the dashboard',
  calendar: 'events · month',
  home_assistant: 'tiles · dashboard',
  hermes: 'chat · voice',
  immich: 'photos · slideshow',
  settings: 'appearance · services',
}

/**
 * The bottom menu bar, as the wall's row of module tiles: one deep-green
 * tile for the dashboard home, one per installed (enabled) module -
 * tapping a tile switches the view to that module's page - and the
 * Settings tile (the settings page, its own view like the module pages).
 * Each tile carries a gold icon, a small-caps serif label, and a
 * sub-label; the active tile carries a gold glow. It is the app's only
 * navigation (the views are full pages, not board tiles).
 */
export default function BottomBar({
  view,
  modules,
  onHome,
  onModule,
  onSettings,
}: {
  /** The view on screen: the dashboard home, a module page, or the settings page. */
  view: MenuView
  modules: ModulesState
  onHome: () => void
  onModule: (id: ModuleId) => void
  onSettings: () => void
}) {
  const item = (
    active: boolean,
    label: string,
    sub: string,
    icon: ReactNode,
    onClick: () => void,
    key?: string,
  ) => (
    <button
      type="button"
      key={key}
      className={`bar-btn ${active ? 'on' : ''}`}
      aria-current={active ? 'page' : undefined}
      onClick={onClick}
    >
      {icon}
      <span className="bar-text">
        <span className="bar-label">{label}</span>
        {/* The sub-label is decorative: the tile's accessible name stays
            the label (tests and screen readers both key on it). */}
        <span className="bar-sub" aria-hidden="true">
          {sub}
        </span>
      </span>
    </button>
  )

  return (
    <nav className="bottombar" aria-label="Dashboard navigation">
      {item(view === 'home', 'Home', SUB_LABELS.home, ICONS.home, onHome)}
      {enabledModules(modules).map((m) =>
        item(
          view === m.id,
          m.label,
          SUB_LABELS[m.id],
          ICONS[m.id],
          () => onModule(m.id),
          m.id,
        ),
      )}
      {item(
        view === 'settings',
        'Settings',
        SUB_LABELS.settings,
        ICONS.settings,
        onSettings,
      )}
    </nav>
  )
}
