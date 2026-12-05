import { useEffect, useState, type FormEvent } from 'react'
import { ApiError, api, type ImmichAlbum } from '../../api'
import type { ApiBoard, ApiConfig, ImmichSettings } from '../../types'
import { DEFAULT_IMMICH_URL, effectiveImmichSettings } from '../../utils'

/**
 * The Immich module's configuration (Settings → Modules → Immich): the
 * server address (board.immich.url — an empty address resolves to the
 * home-lab default, and nothing else is discovered or guessed), the
 * optional API key (held server-side only and masked: the board surface
 * reports only whether one is stored, the input accepts a new key or a
 * clear, and a save sends the new value — the stored key never reaches
 * the browser), the slideshow's source (all of the library's photos and
 * videos, or one of the server's albums), the media source (the
 * full-size originals or the server's pre-generated versions — the
 * default, streamed directly for near-instant first views), the interval
 * between photo slides (a video slide rides its natural duration), the
 * shuffle, and the videos mix (photos and
 * videos together — the default; off shows photos only). Saved as a
 * complete section through PUT /api/config/immich.
 */
export default function ImmichModuleConfig({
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
  const stored = cfg.board.immich
  // The component's own saves are in flight (the `busy` prop only tracks
  // the modules-section save): a save must not issue while its own
  // previous one is still pending.
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  // The address seeds from the effective settings (the stored address, or
  // the home-lab default when none is stored).
  const [url, setUrl] = useState(effectiveImmichSettings(cfg.board).url)
  // The API key is a set/clear field (like the other board secrets): the
  // board surface reports only whether one is stored (api_key_set); the
  // input accepts a replacement (or a clear), and a save sends the new
  // value — an untouched key stays null (the stored key is kept).
  const [keyDraft, setKeyDraft] = useState({ value: '', dirty: false })
  const keySet = stored?.api_key_set === true
  const [source, setSource] = useState<'all' | 'album'>(
    stored?.source === 'album' ? 'album' : 'all',
  )
  const [albumId, setAlbumId] = useState(stored?.album_id ?? '')
  const [interval, setIntervalSec] = useState(
    String(stored?.interval_seconds ?? 8),
  )
  const [shuffle, setShuffle] = useState(stored?.shuffle !== false)
  // The videos mix (the default is on: an absent flag is the documented
  // default — a stored false is a deliberate off).
  const [videos, setVideos] = useState(stored?.videos !== false)
  // The media source (the default is transcoded — the server's
  // pre-generated versions: a stored "original" is a deliberate pick, an
  // absent value is the documented default).
  const [mediaSource, setMediaSource] = useState<'original' | 'transcoded'>(
    stored?.media_source === 'original' ? 'original' : 'transcoded',
  )
  // The album picker's options (the server is the source of truth).
  const [albums, setAlbums] = useState<ImmichAlbum[]>([])
  const [albumsLoaded, setAlbumsLoaded] = useState(false)
  const [albumsErr, setAlbumsErr] = useState<ApiError | null>(null)

  // The picker lists the SAVED server's albums (the stored address, or
  // the home-lab default when none is stored): the backend resolves the
  // address from the saved settings, so a typed-but-unsaved address
  // cannot be listed — save it first (the Refresh guard below).
  const savedUrl = effectiveImmichSettings(cfg.board).url
  const addressDirty =
    (url.trim() === '' ? DEFAULT_IMMICH_URL : url.trim()) !== savedUrl

  const loadAlbums = () => {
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

  // The picker loads the album list on mount and re-loads it whenever
  // the SAVED address changes (a save that changes the address must not
  // leave the previous server's list behind); Refresh re-loads it
  // manually — always against the saved address (a typed address is
  // listed only once it is saved).
  useEffect(() => {
    loadAlbums()
  }, [savedUrl])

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
      api_key: keyDraft.dirty ? keyDraft.value : null,
      source,
      album_id: source === 'album' ? albumId.trim() : '',
      media_source: mediaSource,
      interval_seconds: n,
      shuffle,
      videos,
    }
    api
      .setImmich(settings)
      .then((res) => {
        setKeyDraft({ value: '', dirty: false })
        // Adopt the saved board (App re-renders with the masked board —
        // the key pill and the saved-board value) and the integration
        // status (the module's status dot goes fresh).
        onBoard?.(res.board)
        onIntegrations?.(res.integrations)
      })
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
              the server. It is held server-side only and never shown back:
              entering a key replaces the stored one, Clear removes it, and
              leaving the field untouched keeps it. Leave blank for an
              open-access server.
            </div>
          </div>
          <div className="service-field-inputs">
            <span
              className={`dot ${keySet ? 'ok' : 'off'}`}
              title={keySet ? 'Key stored (server-side)' : 'No key stored'}
            >
              {keySet ? 'Set' : 'Not set'}
            </span>
            <input
              className="service-input"
              type="password"
              value={keyDraft.value}
              onChange={(e) =>
                setKeyDraft({ value: e.target.value, dirty: true })
              }
              placeholder="API key"
              aria-label="Immich API key"
              disabled={busy || saving}
            />
            {keySet && (
              <button
                type="button"
                className="btn small"
                disabled={busy || saving}
                onClick={() => setKeyDraft({ value: '', dirty: true })}
              >
                Clear
              </button>
            )}
          </div>
        </div>

        <div className="settings-row">
          <div>
            <div className="settings-row-label">Source</div>
            <div className="settings-row-desc">
              Which photos and videos the slideshow shows.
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
              All photos and videos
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
                <option key={a.id} value={a.id} label={a.name}>
                  {a.name}
                  {a.asset_count != null ? ` (${a.asset_count})` : ''}
                </option>
              ))}
            </datalist>
            <div className="settings-row">
              <div>
                <div className="settings-row-label">Album list</div>
                <div className="settings-row-desc">
                  {addressDirty
                    ? 'Save the address first — the picker lists the saved server’s albums.'
                    : albumsErr
                      ? `The album list could not be loaded (${albumsErr.code}).`
                      : albumsLoaded
                        ? `${albums.length} ${albums.length === 1 ? 'album' : 'albums'} on the server.`
                        : 'Loading the server’s albums…'}
                </div>
              </div>
              <button
                type="button"
                className="btn small"
                disabled={busy || saving || addressDirty}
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
              Seconds a photo slide is shown (2–600, default 8). Video slides
              play to their natural end.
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

        <div className="settings-row">
          <div>
            <div className="settings-row-label">Videos</div>
            <div className="settings-row-desc">
              Mix the source's videos into the slideshow (a video slide plays
              inline to its natural end — a stalled or broken video is skipped
              after its bounded hold; in the original media source a video the
              browser cannot play natively is transcoded once and cached by the
              backend). Off shows photos only.
            </div>
          </div>
          <label className="view-toggle">
            <input
              type="checkbox"
              checked={videos}
              onChange={(e) => setVideos(e.target.checked)}
              aria-label="Mix videos into the slideshow"
              disabled={busy || saving}
            />
            {videos ? 'On' : 'Off'}
          </label>
        </div>

        <div className="settings-row">
          <div>
            <div className="settings-row-label">Media source</div>
            <div className="settings-row-desc">
              Which versions of the photos and videos the slideshow serves.
              Transcoded (the default) streams the server's pre-generated
              versions — the pre-generated photo JPEGs and the already-
              transcoded video MP4s — with no board-side transcode, so first
              views are near-instant. Original serves the full-size originals
              (HEIC photos are converted to JPEG, and videos the browser cannot
              play are transcoded once, both cached per asset).
            </div>
          </div>
          <div className="tabs" role="group" aria-label="Media source">
            <button
              type="button"
              className={mediaSource === 'transcoded' ? 'tab on' : 'tab'}
              aria-pressed={mediaSource === 'transcoded'}
              disabled={busy || saving}
              onClick={() => setMediaSource('transcoded')}
            >
              Transcoded (default)
            </button>
            <button
              type="button"
              className={mediaSource === 'original' ? 'tab on' : 'tab'}
              aria-pressed={mediaSource === 'original'}
              disabled={busy || saving}
              onClick={() => setMediaSource('original')}
            >
              Original (full-size)
            </button>
          </div>
        </div>

        <button className="btn primary" type="submit" disabled={busy || saving}>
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
