import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import WeatherOverlay from './WeatherOverlay'

describe('WeatherOverlay', () => {
  it('snow: renders the bounded snow layer (three fixed, pointer-transparent layers)', () => {
    const { container } = render(<WeatherOverlay effect="snow" />)
    const root = container.firstElementChild as HTMLElement
    expect(root.className).toBe('wx wx-snow')
    expect(root.getAttribute('aria-hidden')).toBe('true')
    // Bounded by construction: exactly three layers (no per-flake DOM).
    expect(root.querySelectorAll(':scope > i')).toHaveLength(3)
  })

  it('rain: renders the bounded rain layer (two layers)', () => {
    const { container } = render(<WeatherOverlay effect="rain" />)
    const root = container.firstElementChild as HTMLElement
    expect(root.className).toBe('wx wx-rain')
    expect(root.querySelectorAll(':scope > i')).toHaveLength(2)
  })

  it('nothing (clear / partly / cloudy / fog / degraded / no answer): renders no effect at all (the selected static theme stands)', () => {
    const { container } = render(<WeatherOverlay effect={null} />)
    expect(container.firstElementChild).toBeNull()
    expect(screen.queryByTestId('none')).toBeNull()
  })
})
