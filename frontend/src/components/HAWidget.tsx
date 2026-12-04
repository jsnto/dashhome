import { useState } from 'react'
import { ApiError, api, type HAEntity } from '../api'
import type { HABoardTile } from '../types'
import { haTileLabel, haTileState } from '../utils'
import Note from './Note'
import Widget from './Widget'

/**
 * The Home Assistant module's dashboard-home widget: a quick view of the
 * board's entity tiles — a row per tile (button or visual) with the
 * entity's polled state, and a toggle for button tiles (through the
 * backend's allowlisted service endpoint). The whole card is the shortcut
 * to the module's page, which keeps the full tiles plus the HA dashboard
 * embed (a press on a tile's toggle fires the action only, never the
 * card's shortcut).
 */
export default function HAWidget({
  tiles,
  entities,
  haOff,
  onService,
  onOpenHA,
}: {
  tiles: HABoardTile[]
  entities: Record<string, HAEntity>
  haOff: boolean
  /** Fired after a service action lands (the board re-polls the states). */
  onService: () => void
  onOpenHA: () => void
}) {
  const [err, setErr] = useState<ApiError | null>(null)

  const toggle = (tile: HABoardTile) => {
    api
      .callHAService(tile.entity, 'toggle')
      .then(() => {
        setErr(null)
        onService()
      })
      .catch((e: unknown) => {
        setErr(
          e instanceof ApiError
            ? e
            : new ApiError(0, 'toggle_failed', String(e)),
        )
      })
  }

  return (
    <Widget moduleLabel="Home Assistant" title="Tiles" onOpen={onOpenHA}>
      {haOff ? (
        <p className="note">
          Home Assistant is not configured. Set the Home Assistant URL and token
          in the module's Connection settings (Settings → Modules → Home
          Assistant).
        </p>
      ) : tiles.length === 0 ? (
        <p className="note">
          No Home Assistant tiles yet — add some in Settings → Modules.
        </p>
      ) : (
        <>
          <ul className="widget-ha">
            {tiles.map((tile) => {
              const entity = entities[tile.entity] ?? null
              const isButton = tile.kind === 'button'
              return (
                <li key={tile.id} className="widget-ha-row">
                  <span className="widget-ha-label" title={tile.entity}>
                    {haTileLabel(tile, entity)}
                  </span>
                  <span className="widget-ha-state">
                    {entity ? haTileState(entity.state) : '—'}
                  </span>
                  {isButton && (
                    <button
                      className="btn small"
                      disabled={!entity || haOff}
                      title={entity ? `Toggle ${tile.entity}` : tile.entity}
                      onClick={() => toggle(tile)}
                    >
                      {entity?.state === 'on' ? 'Off' : 'On'}
                    </button>
                  )}
                </li>
              )
            })}
          </ul>
          {err && <Note err={err} />}
        </>
      )}
    </Widget>
  )
}
