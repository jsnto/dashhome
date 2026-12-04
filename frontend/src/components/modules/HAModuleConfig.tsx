import { useEffect, useState } from 'react'
import { ApiError, api, type HAEntity } from '../../api'
import type { ApiBoard, ApiConfig, HABoardTile, HAKind } from '../../types'
import { nextHATileId, tileName } from '../../utils'

/**
 * The Home Assistant module's configuration (Settings → Modules → Home
 * Assistant): the module's connection settings (board.home_assistant —
 * the server URL and the long-lived access token, saved through the
 * module's settings endpoint; they override the .env values, and the
 * token is held server-side only: the board surface reports only whether
 * one is stored, and a save carries a set/clear statement), the module's
 * entity tiles (board.views.ha_tiles — a button or a visual tile bound
 * to one HA entity each, picked from GET /api/ha/entities; saved through
 * the existing board-views endpoint) and the dashboard embed
 * (board.ha_embed: which HA dashboard the module page embeds, and
 * whether the token rides in the embed URL — the token itself is
 * assembled server-side and never reaches the browser).
 */
export default function HAModuleConfig({
  cfg,
  busy,
  onBoard,
  onIntegrations,
}: {
  cfg: ApiConfig
  busy: boolean
  onBoard?: (board: ApiBoard) => void
  onIntegrations?: (integrations: ApiConfig['integrations']) => void
}) {
  const tiles = cfg.board.views?.ha_tiles ?? []
  const [entities, setEntities] = useState<HAEntity[] | null>(null)
  const [haOff, setHaOff] = useState(false)
  // The component's own saves are in flight (the `busy` prop only tracks
  // the modules-section save): a full-list save must not issue while its
  // own previous one is still pending (it would be built from the same
  // stale board and last-write-wins would drop it).
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [entity, setEntity] = useState('')
  const [kind, setKind] = useState<HAKind>('button')
  const [label, setLabel] = useState('')
  // The connection settings draft (seeded from the masked board section:
  // the URL value; the token is a set/clear field — the board surface
  // reports only whether one is stored, and the input accepts a
  // replacement or a clear).
  const stored = cfg.board.home_assistant
  const [connUrl, setConnUrl] = useState(stored?.url ?? '')
  const [connToken, setConnToken] = useState({ value: '', dirty: false })
  const connTokenSet = stored?.token_set === true
  const [connSaving, setConnSaving] = useState(false)
  // The embed settings draft (seeded from the board; saved as a pair).
  const [embedPath, setEmbedPath] = useState(cfg.board.ha_embed?.url_path ?? '')
  const [embedToken, setEmbedToken] = useState(
    cfg.board.ha_embed?.token_url === true,
  )
  const [dashboards, setDashboards] = useState<
    { url_path: string; title: string }[]
  >([])

  // The entity picker's source (and the honest "not configured" state).
  useEffect(() => {
    let on = true
    api
      .getHAEntities()
      .then((r) => {
        if (!on) return
        setEntities(r.entities)
        setHaOff(false)
      })
      .catch((e) => {
        if (!on) return
        if (
          e instanceof ApiError &&
          e.code === 'homeassistant_not_configured'
        ) {
          setHaOff(true)
        }
      })
    return () => {
      on = false
    }
  }, [])

  // The embed dashboard picker's options (metadata only, read-only
  // proxy); a failure just leaves the freehand input usable.
  useEffect(() => {
    let on = true
    api
      .getHADashboards()
      .then((ds) => {
        if (!on) return
        setDashboards(
          ds
            .filter((d) => !d.require_admin)
            .map((d) => ({ url_path: d.url_path, title: d.title })),
        )
      })
      .catch(() => {
        /* the freehand input stays the way in */
      })
    return () => {
      on = false
    }
  }, [])

  // The connection settings' dirty state (a URL change, or a changed
  // token value — the untouched token sends null and keeps the stored
  // one).
  const connDirty = connUrl.trim() !== (stored?.url ?? '') || connToken.dirty

  const saveConnection = () => {
    if (busy || connSaving || !connDirty) return
    setErr(null)
    setConnSaving(true)
    api
      .setHomeAssistant({
        url: connUrl.trim(),
        token: connToken.dirty ? connToken.value : null,
      })
      .then((res) => {
        setConnToken({ value: '', dirty: false })
        onBoard?.(res.board)
        onIntegrations?.(res.integrations)
      })
      .catch((e) =>
        setErr(
          e instanceof ApiError ? e : new ApiError(0, 'save_failed', String(e)),
        ),
      )
      .finally(() => setConnSaving(false))
  }

  // Persist the full ha_tiles list (the endpoint replaces the list). The
  // list renders from the board, so a failed save needs no rollback: the
  // board is unchanged server-side, and the error surfaces below.
  const persistTiles = (next: HABoardTile[]) => {
    if (busy || saving) return
    setErr(null)
    setSaving(true)
    api
      .setViews({ ha_tiles: next })
      .then((board) => {
        onBoard?.(board)
        setEntity('')
        setLabel('')
      })
      .catch((e) =>
        setErr(
          e instanceof ApiError ? e : new ApiError(0, 'save_failed', String(e)),
        ),
      )
      .finally(() => setSaving(false))
  }

  const add = () => {
    const entityId = entity.trim()
    if (entityId === '' || haOff) return
    const id = nextHATileId(tiles)
    persistTiles([
      ...tiles,
      {
        id,
        entity: entityId,
        ...(label.trim() !== '' ? { label: label.trim() } : {}),
        kind,
      },
    ])
  }

  const remove = (id: string) => {
    persistTiles(tiles.filter((t) => t.id !== id))
  }

  const saveEmbed = () => {
    if (busy || saving) return
    setErr(null)
    setSaving(true)
    const path = embedPath.trim()
    api
      .setHAAEmbed({
        url_path: path === '' ? null : path,
        token_url: embedToken,
      })
      .then((board) => onBoard?.(board))
      .catch((e) =>
        setErr(
          e instanceof ApiError ? e : new ApiError(0, 'save_failed', String(e)),
        ),
      )
      .finally(() => setSaving(false))
  }

  const embedDirty =
    (cfg.board.ha_embed?.url_path ?? '') !== embedPath.trim() ||
    (cfg.board.ha_embed?.token_url === true) !== embedToken

  return (
    <div className="module-config-body">
      <h3>Connection</h3>
      <p className="note">
        Stored in the dashboard config file, where they override the .env values
        (settings UI &gt; .env &gt; default). Changes are live on the next
        request — no restart. The token shows only whether a value is stored;
        saving a new value replaces the stored one.
      </p>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Server URL</div>
          <div className="settings-row-desc">
            Base URL of the Home Assistant server, e.g. https://ha.example.com.
          </div>
        </div>
        <div className="service-field-inputs">
          <input
            className="service-input"
            value={connUrl}
            placeholder="https://ha.example.com"
            disabled={busy || connSaving}
            aria-label="Home Assistant server URL"
            onChange={(e) => setConnUrl(e.target.value)}
          />
        </div>
      </div>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Access token</div>
          <div className="settings-row-desc">
            Long-lived access token (HA → Profile → Security). Held server-side
            only — entering a token replaces the stored one, Clear removes it,
            and leaving the field untouched keeps it.
          </div>
        </div>
        <div className="service-field-inputs">
          <span
            className={`dot ${connTokenSet ? 'ok' : 'off'}`}
            title={
              connTokenSet ? 'Token stored (server-side)' : 'No token stored'
            }
          >
            {connTokenSet ? 'Set' : 'Not set'}
          </span>
          <input
            className="service-input"
            type="password"
            value={connToken.value}
            placeholder="Access token"
            disabled={busy || connSaving}
            aria-label="Home Assistant access token"
            onChange={(e) =>
              setConnToken({ value: e.target.value, dirty: true })
            }
          />
          {connTokenSet && (
            <button
              type="button"
              className="btn small"
              disabled={busy || connSaving}
              onClick={() => setConnToken({ value: '', dirty: true })}
            >
              Clear
            </button>
          )}
        </div>
      </div>
      <button
        className="btn primary"
        type="button"
        disabled={busy || connSaving || !connDirty}
        onClick={saveConnection}
      >
        {busy || connSaving ? 'Saving…' : 'Save connection'}
      </button>

      <h3>Entity tiles</h3>
      <p className="note">
        A <em>button</em> tile fires the allowlisted action (toggle) on its
        entity, a <em>visual</em> tile shows the entity's state. Each tile binds
        to exactly one entity; states are polled, never stored.
      </p>

      {tiles.length > 0 && (
        <div className="ha-list">
          {tiles.map((t) => (
            <div className="view-row ha-row" key={t.id}>
              <div style={{ flex: 1, minWidth: 0 }}>
                <div className="view-name">
                  {tileName(t.id, { ha_tiles: tiles })}
                  <span className="view-ha-badge">{t.kind}</span>
                </div>
                <div className="view-size" title={t.entity}>
                  {t.entity}
                </div>
              </div>
              <div className="view-controls">
                <button
                  className="btn small danger"
                  disabled={busy || saving}
                  onClick={() => remove(t.id)}
                  aria-label={`Remove ${tileName(t.id, { ha_tiles: tiles })} tile`}
                >
                  Remove
                </button>
              </div>
            </div>
          ))}
        </div>
      )}

      {haOff ? (
        <p className="note">
          Home Assistant is not configured. Set the Home Assistant URL and token
          in the Connection settings above to add tiles.
        </p>
      ) : (
        <form
          className="ha-add"
          onSubmit={(e) => {
            e.preventDefault()
            add()
          }}
        >
          <div className="settings-row">
            <div>
              <div className="settings-row-label">Entity</div>
              <div className="settings-row-desc">
                The HA entity this tile binds to (type to search the entity
                list).
              </div>
            </div>
            <input
              className="ha-entity-input"
              list="ha-entity-options"
              value={entity}
              onChange={(e) => setEntity(e.target.value)}
              placeholder="light.kitchen"
              aria-label="Home Assistant entity"
              required
              disabled={busy || saving}
            />
          </div>
          <datalist id="ha-entity-options">
            {(entities ?? []).map((e) => (
              <option key={e.entity_id} value={e.entity_id}>
                {e.label || e.entity_id}
              </option>
            ))}
          </datalist>
          <div className="settings-row">
            <div>
              <div className="settings-row-label">Tile kind</div>
            </div>
            <div className="tabs" role="group" aria-label="Tile kind">
              <button
                type="button"
                className={kind === 'button' ? 'tab on' : 'tab'}
                aria-pressed={kind === 'button'}
                onClick={() => setKind('button')}
                disabled={busy || saving}
              >
                Button
              </button>
              <button
                type="button"
                className={kind === 'visual' ? 'tab on' : 'tab'}
                aria-pressed={kind === 'visual'}
                onClick={() => setKind('visual')}
                disabled={busy || saving}
              >
                Visual
              </button>
            </div>
          </div>
          <div className="settings-row">
            <div>
              <div className="settings-row-label">Label (optional)</div>
              <div className="settings-row-desc">
                Shown on the tile instead of the entity's own label.
              </div>
            </div>
            <input
              className="ha-label-input"
              value={label}
              onChange={(e) => setLabel(e.target.value)}
              placeholder="Kitchen"
              aria-label="Tile label"
              disabled={busy || saving}
            />
          </div>
          <button
            className="btn primary"
            type="submit"
            disabled={busy || saving || entity.trim() === ''}
          >
            {busy || saving ? 'Saving…' : 'Add tile'}
          </button>
        </form>
      )}

      <h3>Dashboard embed</h3>
      <p className="note">
        The Home Assistant dashboard the module page embeds in an iframe (loaded
        by the viewer's browser at the HA origin). An empty path embeds HA's
        default dashboard; when the token is passed in the URL, the token is
        added server-side and never reaches the board file.
      </p>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Dashboard</div>
          <div className="settings-row-desc">
            The dashboard's url_path (type to search the instance's dashboards).
          </div>
        </div>
        <input
          className="service-input"
          list="ha-dashboard-options"
          value={embedPath}
          onChange={(e) => setEmbedPath(e.target.value)}
          placeholder="Default dashboard"
          aria-label="Embedded HA dashboard url_path"
          disabled={busy || saving || haOff}
        />
      </div>
      <datalist id="ha-dashboard-options">
        {dashboards.map((d) => (
          <option key={d.url_path} value={d.url_path}>
            {d.title}
          </option>
        ))}
      </datalist>
      <div className="settings-row">
        <div>
          <div className="settings-row-label">Pass the token in the URL</div>
          <div className="settings-row-desc">
            Off (the default): the iframe relies on the browser's HA session.
            On: the embed URL carries the long-lived token, assembled
            server-side.
          </div>
        </div>
        <label className="view-toggle">
          <input
            type="checkbox"
            checked={embedToken}
            onChange={(e) => setEmbedToken(e.target.checked)}
            aria-label="Pass the token in the embed URL"
            disabled={busy || saving || haOff}
          />
          {embedToken ? 'On' : 'Off'}
        </label>
      </div>
      <button
        className="btn primary"
        type="button"
        disabled={busy || saving || !embedDirty || haOff}
        onClick={saveEmbed}
      >
        {busy || saving ? 'Saving…' : 'Save embed settings'}
      </button>

      {err && (
        <p className="note err">
          {err.code} — {err.detail}
        </p>
      )}
    </div>
  )
}
