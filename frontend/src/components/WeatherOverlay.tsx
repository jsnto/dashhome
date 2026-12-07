/**
 * The dynamic weather theme's effect layer: when the board's weather is
 * snowing, snow falls on the UI (on top of whatever theme is selected);
 * when it is raining, rain does. Pure CSS (no per-frame JS): a few fixed,
 * pointer-transparent layers whose patterned backgrounds translate
 * vertically (compositor work, bounded by design) — the guardrails for
 * the always-on board:
 *   - bounded: at most three (snow) / two (rain) fixed full-screen
 *     layers, each a small repeating tile; no JS, no canvas;
 *   - no layout shift: position: fixed + pointer-events: none, so the
 *     effect never moves or covers content;
 *   - reduced motion honored: under prefers-reduced-motion the layers
 *     render a static, faint still (no animation).
 * No effect is rendered at all when there is nothing to show (the
 * selected static theme stands).
 */
export default function WeatherOverlay({
  effect,
}: {
  effect: 'snow' | 'rain' | null
}) {
  if (effect === 'snow') {
    return (
      <div className="wx wx-snow" aria-hidden="true">
        <i className="wx-snow-1" />
        <i className="wx-snow-2" />
        <i className="wx-snow-3" />
      </div>
    )
  }
  if (effect === 'rain') {
    return (
      <div className="wx wx-rain" aria-hidden="true">
        <i className="wx-rain-1" />
        <i className="wx-rain-2" />
      </div>
    )
  }
  return null
}
