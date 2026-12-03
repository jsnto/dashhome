import { useEffect, useState, type FormEvent } from 'react'
import { ApiError, api, type ImmichAlbum } from '../../api'
import type { ApiBoard, ApiConfig, ImmichSettings } from '../../types'
import { effectiveImmichSettings } from '../../utils'

/**
 * The Immich module's configuration (Settings → Modules → Immich): the
 * server address (board.immich.url — an empty address resolves to the
 * home-lab default, and nothing else is discovered or guessed), the
 * optional API key (held server-side only: the slideshow's images load
 * through the dashboard's backend image route, where the key rides, so
 * it never reaches the browser), the slideshow's source (all of the
 * library's images, or one of the server's albums), the interval between
 * slides, and the shuffle. Saved as a complete section through
 * PUT /api/config/immich.
 */
export default function ImmichModuleConfig({
  cfg,
  busy,
  onBoard,
}: {
  cfg: ApiConfig
  busy: boolean
  onBoard?: (board: ApiBoard) => void
}) {
  const stored = cfg.board.immich
  // The component's own saves are in flight (the `busy` prop only tracks
  // the modules-section save): a save must not issue while its own
  // previous one is still pending.
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  // The address seeds from the effective settings (the stored address, or
  // the home-lab default when none is stored).
  const [url, setUrl] = useState(effectiveImmichSettings(cfg.board).url)
  const [apiKey, setApiKey] = useState(stored?.api_key ?? '')
  const [source, setSource] = useState<'all' | 'album'>(
    stored?.source === 'album' ? 'album' : 'all',
  )
  const [albumId, setAlbumId] = useState(stored?.album_id ?? '')
  const [interval, setIntervalSec] = useState(
    String(stored?.interval_seconds ?? 8),
  )
  const [shuffle, setShuffle] = useState(stored?.shuffle !== false)
  // The album picker's options (the server is the source of truth).
  const [albums, setAlbums] = useState<ImmichAlbum[]>([])
  const [albumsLoaded, setAlbumsLoaded] = useState(false)
  const [albumsErr, setAlbumsErr] = useState<ApiError | null>(null)

  const loadAlbums = () => {
    if (url.trim() === '') {
      setAlbums([])
      setAlbumsLoaded(false)
      setAlbumsErr(null)
      return
    }
    api
      .getImmichAlbums()
      .then((a) => {
        setAlbums(a)
        setAlbumsLoaded(true)
        setAlbumsErr(null)
      })
      .catch((e: unknown) => {
        setAlbumsErr(e instanceof ApiError ? e : null)
        setAlbumsLoaded(true)
      })
  }

  // The picker loads the album list once on mount when the stored address
  // is set (Refresh re-loads it against the typed address).
  useEffect(() => {
    if ((stored?.url ?? '').trim() !== '') {
      loadAlbums()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const save = (e: FormEvent) => {
    e.preventDefault()
    if (busy || saving) return
    const u = url.trim()
    const n = Number(interval)
    if (!Number.isInteger(n) || n < 2 || n > 600) {
      setErr(
        new ApiError(
          0,
          'bad_interval',
          'Enter a whole number of seconds between 2 and 600.',
        ),
      )
      return
    }
    if (source === 'album' && albumId.trim() === '') {
      setErr(new ApiError(0, 'bad_album', 'Pick (or type) an album.'))
      return
    }
    setErr(null)
    setSaving(true)
    const settings: ImmichSettings = {
      url: u,
      api_key: apiKey.trim(),
      source,
      album_id: source === 'album' ? albumId.trim() : '',
      interval_seconds: n,
      shuffle,
    }
    api
      .setImmich(settings)
      .then((board) => onBoard?.(board))
      .catch((e: unknown) =>
        setErr(
          e instanceof ApiError ? e : new ApiError(0, 'save_failed', String(e)),
        ),
      )
      .finally(() => setSaving(false))
  }

  const configured = cfg.integrations.immich === true

  return (
    <div className="module-config-body">
      <form className="module-immich" noValidate onSubmit={save}>
        <div className="settings-row">
          <div>
            <div className="settings-row-label">Server address</div>
            <div className="settings-row-desc">
              The Immich server's base URL. Defaults to the home-lab server
              (http://10.10.20.210:2283) when left blank; point the module at
              another server by typing its address here.
            </div>
          </div>
          <div className="service-field-inputs">
            <span className={`dot ${configured ? 'ok' : 'off'}`}>
              {configured ? 'Configured' : 'Not configured'}
            </span>
            <input
              className="service-input"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="http://10.10.20.210:2283"
              aria-label="Immich server address"
              disabled={busy || saving}
            />
          </div>
        </div>

        <div className="settings-row">
          <div>
            <div className="settings-row-label">API key</div>
            <div className="settings-row-desc">
              Optional. The Immich API key the dashboard's backend presents to
              the server. It is held server-side only: the slideshow's images
              load through the dashboard's own image route (where the key
              rides), so the key never reaches the browser. Leave blank for an
              open-access server.
            </div>
          </div>
          <input
            className="service-input"
            value={apiKey}
            onChange={(e) => setApiKey(e.target.value)}
            placeholder="API key"
            aria-label="Immich API key"
            disabled={busy || saving}
          />
        </div>

        <div className="settings-row">
          <div>
            <div className="settings-row-label">Source</div>
            <div className="settings-row-desc">
              Which images the slideshow shows.
            </div>
          </div>
          <div className="tabs" role="group" aria-label="Slideshow source">
            <button
              type="button"
              className={source === 'all' ? 'tab on' : 'tab'}
              aria-pressed={source === 'all'}
              disabled={busy || saving}
              onClick={() => setSource('all')}
            >
              All images
            </button>
            <button
              type="button"
              className={source === 'album' ? 'tab on' : 'tab'}
              aria-pressed={source === 'album'}
              disabled={busy || saving}
              onClick={() => setSource('album')}
            >
              Album
            </button>
          </div>
        </div>

        {source === 'album' && (
          <>
            <div className="settings-row">
              <div>
                <div className="settings-row-label">Album</div>
                <div className="settings-row-desc">
                  The album the slideshow shows (type to search the server's
                  albums).
                </div>
              </div>
              <input
                className="service-input"
                list="immich-album-options"
                value={albumId}
                onChange={(e) => setAlbumId(e.target.value)}
                placeholder="Album id"
                aria-label="Album"
                disabled={busy || saving}
              />
            </div>
            <datalist id="immich-album-options">
              {albums.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                  {a.asset_count != null ? ` (${a.asset_count})` : ''}
                </option>
              ))}
            </datalist>
            <div className="settings-row">
              <div>
                <div className="settings-row-label">Album list</div>
                <div className="settings-row-desc">
                  {albumsErr
                    ? `The album list could not be loaded (${albumsErr.code}).`
                    : albumsLoaded
                      ? `${albums.length} ${albums.length === 1 ? 'album' : 'albums'} on the server.`
                      : 'The server’s albums load when you refresh.'}
                </div>
              </div>
              <button
                type="button"
                className="btn small"
                disabled={busy || saving || url.trim() === ''}
                onClick={loadAlbums}
              >
                {busy || saving ? '…' : 'Refresh albums'}
              </button>
            </div>
          </>
        )}

        <div className="settings-row">
          <div>
            <div className="settings-row-label">Interval</div>
            <div className="settings-row-desc">
              Seconds between slides (2–600, default 8).
            </div>
          </div>
          <input
            type="number"
            min={2}
            max={600}
            step={1}
            className="service-input immich-interval-input"
            value={interval}
            onChange={(e) => setIntervalSec(e.target.value)}
            aria-label="Interval (seconds)"
            disabled={busy || saving}
          />
        </div>

        <div className="settings-row">
          <div>
            <div className="settings-row-label">Shuffle</div>
            <div className="settings-row-desc">
              Randomize the slide order on every load.
            </div>
          </div>
          <label className="view-toggle">
            <input
              type="checkbox"
              checked={shuffle}
              onChange={(e) => setShuffle(e.target.checked)}
              aria-label="Shuffle the slides"
              disabled={busy || saving}
            />
            {shuffle ? 'On' : 'Off'}
          </label>
        </div>

        <button className="btn" type="submit" disabled={busy || saving}>
          {busy || saving ? 'Saving…' : 'Save Immich settings'}
        </button>
      </form>

      {err && (
        <p className="note err">
          {err.code} — {err.detail}
        </p>
      )}
    </div>
  )
}
