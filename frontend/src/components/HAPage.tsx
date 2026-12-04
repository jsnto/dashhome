import { useEffect, useState } from 'react'
import { ApiError, api, type HAEntity } from '../api'
import type { HABoardTile } from '../types'
import HAFullPanel from './HAFullPanel'
import HATile from './HATile'
import Note from './Note'

/**
 * The Home Assistant module's page: the board's entity tiles (button and
 * visual, each bound to one entity, states polled through the backend)
 * and the real HA dashboard embedded in an iframe at the configured
 * url_path (board.ha_embed) — the embed URL comes from
 * /api/ha/embed-url (assembled server-side; the token only rides in the
 * URL when token_url is enabled), so the HA URL and token never reach
 * the browser except through the backend.
 *
 * A cross-origin frame can fail in ways the page cannot see (the browser
 * renders its own error page inside the iframe), so the header carries
 * the same "Open in new tab" action as the embed URL.
 */
export default function HAPage({
  tiles,
  entities,
  haOff,
  onService,
  haConfigured,
  haEmbedPath,
  haEmbedToken,
  configSaves,
}: {
  tiles: HABoardTile[]
  entities: Record<string, HAEntity>
  haOff: boolean
  onService: () => void
  /** From the integration status (GET /api/config). */
  haConfigured: boolean
  /** The saved embed settings (board.ha_embed); the embed URL re-fetches
   *  when they change (settings saves refresh the board, but nothing
   *  else would re-fetch the URL for a still-mounted page). */
  haEmbedPath: string
  haEmbedToken: boolean
  /** Module-settings-save counter from the app: a save may change the HA
   *  URL/token the server assembles the URL from (without changing the
   *  integration status), so the URL re-fetches in place. */
  configSaves: number
}) {
  const [url, setUrl] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [key, setKey] = useState(0)

  // The embed-URL lifecycle: fetch on mount, when the saved embed
  // settings or the HA module's connection settings change, or when a
  // reload is requested via the key; a failed fetch is a friendly note,
  // not a broken page.
  useEffect(() => {
    if (haOff || !haConfigured) return
    let cancelled = false
    setErr(null)
    api
      .getHAAEmbedURL()
      .then((u) => {
        if (!cancelled) setUrl(u)
      })
      .catch((e: unknown) => {
        if (!cancelled && e instanceof ApiError) setErr(e)
      })
    return () => {
      cancelled = true
    }
  }, [key, haOff, haConfigured, haEmbedPath, haEmbedToken, configSaves])

  return (
    <div className="page page-ha">
      <section className="card">
        <div className="card-head">
          <h2>Entity tiles</h2>
        </div>
        {haOff || !haConfigured ? (
          <Note
            err={
              new ApiError(
                503,
                'homeassistant_not_configured',
                'set HOMEASSISTANT_URL and HOMEASSISTANT_TOKEN in the settings UI or .env',
              )
            }
          />
        ) : tiles.length === 0 ? (
          <p className="note">
            No tiles yet. Add an entity tile (a button or a visual) in Settings
            → Modules → Home Assistant.
          </p>
        ) : (
          <div className="card-scroll page-ha-tiles">
            <div className="ha-page-grid">
              {tiles.map((tile) => (
                <HATile
                  key={tile.id}
                  tile={tile}
                  entity={entities[tile.entity] ?? null}
                  haOff={haOff}
                  onService={onService}
                />
              ))}
            </div>
          </div>
        )}
      </section>

      <section className="card page-ha-embed">
        <div className="card-head">
          <h2>Home Assistant dashboard</h2>
          {(url && !err) || err ? (
            <div className="card-head-actions">
              {url && !err && (
                <a
                  className="btn small"
                  href={url}
                  target="_blank"
                  rel="noreferrer"
                >
                  Open in new tab
                </a>
              )}
              <button
                className="btn ghost small"
                onClick={() => setKey((k) => k + 1)}
              >
                Reload
              </button>
            </div>
          ) : null}
        </div>
        {haOff || !haConfigured ? (
          <p className="note">
            Home Assistant is not configured. Set the Home Assistant URL and
            token in the module's Connection settings (Settings → Modules → Home
            Assistant).
          </p>
        ) : err ? (
          <Note err={err} />
        ) : url ? (
          <HAFullPanel key={key} url={url} />
        ) : (
          <p className="note">Loading…</p>
        )}
      </section>
    </div>
  )
}
