// Package immich is a minimal read-only Immich client: the album list,
// the slideshow's slide lists, one asset's original bytes (the
// backend image and video routes' upstream calls in the original media
// source), one asset's pre-generated preview JPEG (the image route's
// upstream call in the transcoded media source), and one asset's
// pre-generated playback MP4 streamed through with byte ranges (the
// video route's upstream call in the transcoded media source), over the
// server's REST API. The upstream
// contract is pinned to the official Immich openapi spec (immich-app/
// immich v3.4.2, the current release — the /albums and
// /assets/{id}/original shapes verified across v1.119.1 through v3.4.2),
// mounted under /api by the server (the pinned spec's servers entry says
// /api — not /api/v1, which the home-lab server 404s):
// GET /albums, POST /search/metadata, GET /assets/{id}/original, GET
// /assets/{id}/thumbnail (the pre-generated preview — the pinned spec's
// AssetMediaSize, the size the home-lab server has pre-generated: the
// fullsize size 302-redirects to the original/preview on that server,
// so the preview is the pre-generated option available), and GET
// /assets/{id}/video/playback (the pre-generated playback MP4, byte-range
// capable).
// The search body uses the spec's modern structured shape only — the
// orderBy object, the size cap, and the filter.albumIds object in album
// mode: the deprecated flat order/page/albumIds fields are mutually
// exclusive with the modern fields in the pinned spec (its
// withShapeExclusivity validation 400s on any combination, the running
// server's exact error: “Deprecated field <field> cannot be combined
// with <new shape fields>”), and buildSlides re-orders and caps the
// response client-side, so the flat ordering fields buy nothing.
// Like the HA dashboard embed, the dashboard reaches the server from the
// backend; the slides stream to the browser through the dashboard's own
// image and video routes, so the optional API key — held in the settings
// and sent only by this client — never reaches the browser. In the
// original media source the image route serves each asset's ORIGINAL
// bytes as shot — except a HEIC/HEIF original, which the route transcodes
// to JPEG before the browser sees it (the viewer cannot decode HEIC — a
// home library's HEIC stills are the live slideshow's broken slides); in
// the transcoded media source (the default) the route serves the
// server's pre-generated preview JPEG instead, degrading to the original
// path when one is missing. So the deck keeps the assets the original
// path can present: the encodings the browser decodes in an <img> plus
// the transcodable HEIC/HEIF originals. Everything else (a TIFF, a
// camera RAW, a live photo's video part) would reach the viewer as a
// broken image there and drops.
package immich

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// SlideshowLimit caps the deck a load fetches: enough for a home
// slideshow (the shuffle re-serves variety on every load) without pulling
// the whole library off the server.
const SlideshowLimit = 200

// Album is one Immich album (the module settings' album picker options).
type Album struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	AssetCount int    `json:"asset_count"`
}

// Slide is one slide of the slideshow (a photo or a video; its ID
// addresses the asset, which the backend's image or video route streams
// through per the slide's kind — the version (the original or the
// server's pre-generated one) the module's media source picks).
type Slide struct {
	ID string `json:"id"`
	// Kind is the slide's media kind (SlideKindPhoto or SlideKindVideo):
	// it selects the dashboard route the API layer assembles into the
	// slide's URL (the image route or the video route).
	Kind string `json:"kind"`
	// CreatedAt is the asset's file-creation date (both sources carry
	// it; absent when the server sends none).
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// Dropped is the source's assets the deck drops because the browser
// cannot present them: the image gate's undecodable originals (a TIFF,
// a camera RAW, a live photo's video part — see presentableMime) and,
// when the deck includes videos, the video gate's unplayable VIDEO
// assets (see playableVideoOriginal). They are the honest empty-deck
// message's signal — a source with assets but no slides is not empty,
// it has content the viewer cannot show (the board's "No images yet" is
// the lie they prevent). The counts cover the whole fetched window
// (every dropped asset the search returned, capped or not — exact when
// the deck is empty, the only case the board reads them).
type Dropped struct {
	// Photos: the image assets the image gate dropped (the
	// undecodable originals).
	Photos int `json:"photos"`
	// Videos: the VIDEO assets the video gate dropped (counted only
	// when the deck includes videos — with videos off the deck is
	// photos only, and the source's videos are not the deck's gap).
	Videos int `json:"videos"`
}

// ClientSettings is the effective Immich server the client talks to:
// the base URL and the optional API key.
type ClientSettings struct {
	// BaseURL is the server's base URL (e.g. http://10.10.20.210:2283).
	BaseURL string
	// APIKey is the optional API key presented to the server (the
	// X-Api-Key header); empty = the server is open access.
	APIKey string
}

// Client is the HTTP implementation.
type Client struct {
	// Settings resolves the effective server (base URL and API key) on
	// every request, so a value changed in the settings UI takes effect
	// without a restart. NewClient wraps a fixed value.
	Settings func() ClientSettings
	HTTP     *http.Client
	// maxOriginalBytes bounds DownloadOriginal's streamed original (an
	// original at or over the bound is refused); the constructors set
	// the default (maxVideoBytes).
	maxOriginalBytes int64
	// downloadDeadline bounds one DownloadOriginal (a stalled upstream
	// must fail the download, not block the route and the slide's hold
	// indefinitely); the constructors set the default
	// (maxOriginalDownload).
	downloadDeadline time.Duration
}

// NewClient builds an Immich client with a fixed server base URL and API
// key.
func NewClient(baseURL, apiKey string) *Client {
	v := ClientSettings{BaseURL: baseURL, APIKey: apiKey}
	return &Client{
		Settings:         func() ClientSettings { return v },
		HTTP:             &http.Client{Timeout: 15 * time.Second},
		maxOriginalBytes: maxVideoBytes,
		downloadDeadline: maxOriginalDownload,
	}
}

// NewClientSettings builds an Immich client whose server settings resolve
// on every request (the settings-UI value, no restart needed).
func NewClientSettings(settings func() ClientSettings) *Client {
	return &Client{
		Settings:         settings,
		HTTP:             &http.Client{Timeout: 15 * time.Second},
		maxOriginalBytes: maxVideoBytes,
		downloadDeadline: maxOriginalDownload,
	}
}

// imageTypes are the asset types the slideshow serves at the image
// endpoint: the regular IMAGE assets and LIVE_PHOTO (whose original file
// is the live photo's video part — a LIVE_PHOTO whose original is a
// still image is served like a regular image; the deck's mime gate
// decides what the image route can actually present to the browser, so
// the video-part live photos drop there, not here). Video-only and other
// assets have no image at the image endpoint.
var imageTypes = map[string]bool{"IMAGE": true, "LIVE_PHOTO": true}

// assetTypeVideo is the search response's asset type of the server's
// video assets (the deck's video slides when the videos setting is on).
const assetTypeVideo = "VIDEO"

// The slide's media kinds: a photo (the image route presents the version
// the module's media source picks — the original, a HEIC/HEIF one
// transcoded to JPEG, or the server's pre-generated preview JPEG) or a
// video (the video route presents the original — the H.264/MP4 subset
// natively, the rest transcoded once to H.264/MP4 — or the server's
// pre-generated playback MP4).
const (
	SlideKindPhoto = "photo"
	SlideKindVideo = "video"
)

// isVideoType reports whether the asset type is the server's video
// assets (the deck's video gate and the video route's probe/transcode
// decide what the browser can actually play).
func isVideoType(t string) bool {
	return t == assetTypeVideo
}

// isImageType reports whether the asset type (or absent type) carries a
// slideshow-able image.
func isImageType(t string) bool {
	if t == "" {
		return true
	}
	return imageTypes[t]
}

// presentableMime are the original-file mime types the deck keeps (the
// encodings the image route's original path can present to the browser):
// the encodings the browser decodes in an <img> as-is, plus HEIC/HEIF —
// the original media source transcodes those originals to JPEG (the
// browser cannot decode them; the transcoded media source serves the
// server's pre-generated preview for them), so they reach the viewer
// too. An asset the server reports without a
// type (absent or empty originalMimeType) keeps the current behavior
// (served as-is); an original the route cannot present (a TIFF, a
// camera RAW, a live photo's video part) would reach the viewer as a
// broken image and is not in the set.
//
// For the video slides no such encoding list is needed: the video route
// presents any video original (the H.264/MP4 subset natively, the rest
// through a one-time transcode to H.264/MP4), so the deck's video gate
// is the mime family (playableVideoOriginal), not an encoding list.
var presentableMime = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/gif":  true,
	"image/webp": true,
	"image/avif": true,
	"image/bmp":  true,
	"image/heic": true,
	"image/heif": true,
}

// presentableOriginal reports whether the asset's original-file mime
// type (the spec's originalMimeType field) is one the image route can
// present to the browser (decodable as-is, or transcodable — see
// presentableMime); an absent type reports true (the proven path: what
// the deck has always served).
func presentableOriginal(mime string) bool {
	if mime = strings.ToLower(strings.TrimSpace(mime)); mime == "" {
		return true
	}
	return presentableMime[mime]
}

// base resolves the effective server base URL to the API root: the
// spec's endpoints are mounted under /api, joined onto the base's
// existing path (a base with a mount path — a reverse-proxied
// deployment — keeps it; an origin-only base lands at /api).
func (c *Client) base() (*url.URL, error) {
	base := strings.TrimSpace(c.Settings().BaseURL)
	if base == "" {
		return nil, fmt.Errorf("immich server address is not set (set it in Settings → Modules → Immich)")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid Immich server address %q", base)
	}
	u.Path = path.Join(strings.Trim(u.Path, "/"), "api")
	if u.Path[0] != '/' {
		u.Path = "/" + u.Path
	}
	return u, nil
}

// maxSearchSize is the spec's MetadataSearchDto.size maximum (the
// search page cap).
const maxSearchSize = 1000

// getJSON issues a GET and decodes the JSON response into into (the
// spec's read-only endpoints that take no body), with the module's
// error surface: an auth failure (check the API key), or a generic
// upstream error (status + short body) for everything else. The
// optional API key rides along as the X-Api-Key header.
func (c *Client) getJSON(ctx context.Context, u *url.URL, into any) error {
	return c.requestJSON(ctx, http.MethodGet, u, nil, into)
}

// requestJSON issues a JSON request (a GET with no body, or a POST with
// the JSON body) and decodes the response into into, with the module's
// error surface: an auth failure (check the API key), or a generic
// upstream error (status + short body) for everything else. The
// optional API key rides along as the X-Api-Key header.
func (c *Client) requestJSON(ctx context.Context, method string, u *url.URL, body any, into any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode immich request: %w", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	setAPIKey(req, c.Settings().APIKey)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("immich request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("immich auth failed (status %d): check the API key in Settings → Modules → Immich", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("immich returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		return fmt.Errorf("decode immich response: %w", err)
	}
	return nil
}

// setAPIKey presents the optional API key on req (the X-Api-Key header;
// a blank key sends no auth header — an open-access server).
func setAPIKey(req *http.Request, key string) {
	if key = strings.TrimSpace(key); key != "" {
		req.Header.Set("X-Api-Key", key)
	}
}

// maxImageBytes bounds the image bytes the image route buffers (a slide
// photo, comfortably above any home-lab full-size image).
const maxImageBytes = 64 << 20

// maxVideoBytes is the default bound on the video original the video
// route downloads (a home-lab video, comfortably above any slide clip:
// the route streams the original to a temp file — never into memory —
// and removes it after the slide is served or transcoded). An original
// at or over the bound is refused (a truncated original must not be
// served or cached as the complete file).
const maxVideoBytes = 2 << 30

// maxOriginalDownload is the default deadline for one original download
// (minutes-scale: a 2 GiB home-LAN transfer is far shorter — the
// deadline catches a stalled upstream, which otherwise blocks the body
// read, the route, and the slide's hold indefinitely).
const maxOriginalDownload = 10 * time.Minute

// Image fetches one image's bytes from the server (GET
// /api/assets/{id}/original, the spec's binary response — the
// backend image route's upstream call in the original media source):
// the browser loads the slideshow's photo slides through the
// dashboard's own route, and this call is where the optional API key
// rides — the key never reaches the browser.
func (c *Client) Image(ctx context.Context, id string) (contentType string, body []byte, err error) {
	base, err := c.base()
	if err != nil {
		return "", nil, err
	}
	u := *base
	u.Path += "/assets/" + url.PathEscape(id) + "/original"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Accept", "image/*")
	setAPIKey(req, c.Settings().APIKey)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("immich image request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", nil, fmt.Errorf("immich auth failed (status %d): check the API key in Settings → Modules → Immich", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", nil, fmt.Errorf("immich image returned status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes))
	if err != nil {
		return "", nil, fmt.Errorf("read immich image: %w", err)
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/jpeg"
	}
	return ct, data, nil
}

// ImagePreview fetches one asset's pre-generated preview JPEG (GET
// /api/assets/{id}/thumbnail?size=preview — the spec's AssetMediaSize
// preview, the pre-generated version the server keeps for every photo
// asset): the backend image route's upstream call in the transcoded
// media source. The preview streams directly to the browser (no
// board-side HEIC transcode — the server already made the JPEG), so a
// photo's first view is near-instant. An empty preview (the generation
// is still pending, or the asset has no preview) is an error, not an
// empty answer: the route degrades to the original path (with the
// existing HEIC transcode where needed) rather than the deck losing a
// slide. The optional API key rides as in Image — it never reaches the
// browser.
func (c *Client) ImagePreview(ctx context.Context, id string) (contentType string, body []byte, err error) {
	base, err := c.base()
	if err != nil {
		return "", nil, err
	}
	u := *base
	u.Path += "/assets/" + url.PathEscape(id) + "/thumbnail"
	u.RawQuery = "size=preview"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Accept", "image/*")
	setAPIKey(req, c.Settings().APIKey)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("immich preview request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", nil, fmt.Errorf("immich auth failed (status %d): check the API key in Settings → Modules → Immich", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", nil, fmt.Errorf("immich preview returned status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes))
	if err != nil {
		return "", nil, fmt.Errorf("read immich preview: %w", err)
	}
	if len(data) == 0 {
		return "", nil, fmt.Errorf("immich preview is empty (the pre-generated file may still be pending)")
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/jpeg"
	}
	return ct, data, nil
}

// DownloadOriginal fetches one asset's original file from the server
// (GET /api/assets/{id}/original, the same upstream call as Image) into
// a temp file — streamed, so a large video original never sits in
// memory — and returns it with the upstream's content type: the video
// route's upstream call (the optional API key rides along as in Image;
// the key never reaches the browser). The download streams without the
// client's global deadline: the request's context (a browser abort) and
// the client's own download deadline bound it (minutes-scale — a 2 GiB
// home-LAN transfer is far shorter, while a stalled upstream must fail
// the download, not block the route and the slide's hold indefinitely),
// and an original at or over the client's size bound is an error (a
// truncated original must not be served or cached as the complete
// file). The caller removes the file.
func (c *Client) DownloadOriginal(ctx context.Context, id string) (contentType string, file *os.File, err error) {
	ctx, cancel := context.WithTimeout(ctx, c.downloadDeadline)
	defer cancel()
	base, err := c.base()
	if err != nil {
		return "", nil, err
	}
	u := *base
	u.Path += "/assets/" + url.PathEscape(id) + "/original"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Accept", "*/*")
	setAPIKey(req, c.Settings().APIKey)

	// No client deadline here: the download's own deadline (wrapped into
	// the request's context above) bounds it — a large original at
	// home-LAN speeds can exceed the 15s JSON/image deadline.
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("immich original request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", nil, fmt.Errorf("immich auth failed (status %d): check the API key in Settings → Modules → Immich", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", nil, fmt.Errorf("immich original returned status %d", resp.StatusCode)
	}

	f, err := os.CreateTemp("", "dashhome-immich-*.orig")
	if err != nil {
		return "", nil, fmt.Errorf("create the original temp file: %w", err)
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, c.maxOriginalBytes))
	if cerr := f.Close(); err == nil {
		// The close flushes the written bytes; the file is reopened
		// below (a seek on the closed handle would fail).
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", nil, fmt.Errorf("download immich original: %w", err)
	}
	if n == 0 {
		os.Remove(f.Name())
		return "", nil, fmt.Errorf("immich original is empty")
	}
	if n >= c.maxOriginalBytes {
		os.Remove(f.Name())
		return "", nil, fmt.Errorf("immich original exceeds the %d byte bound", c.maxOriginalBytes)
	}
	f, err = os.Open(f.Name())
	if err != nil {
		os.Remove(f.Name())
		return "", nil, fmt.Errorf("open the downloaded original: %w", err)
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	return ct, f, nil
}

// OpenPlayback opens one asset's pre-generated playback MP4 (GET
// /api/assets/{id}/video/playback — Immich's already-transcoded
// lower-resolution MP4 for every video asset) for streaming: the
// backend video route's upstream call in the transcoded media source.
// The caller's Range header (the browser's, passed through) requests a
// byte slice — the server answers 206 with the slice (or 416 when the
// range is unsatisfiable), so the video element's fetches and the
// deck's preload head fetch stream only the bytes they need, with no
// board-side download, transcode, or cache: the file never sits on the
// board and the first view is near-instant.
//
// It returns the upstream's status (http.StatusOK or
// http.StatusPartialContent with a non-nil body the caller streams and
// closes, or http.StatusRequestedRangeNotSatisfiable with a nil body
// and the server's Content-Range when one is sent), the content type
// ("video/mp4" when the server declares none), the declared body length
// (negative when undeclared), and the upstream's Content-Range header.
// Any other non-2xx (the pre-generated file is missing, or its
// generation is still pending) is an error: the route degrades to the
// original path (the deck never loses a slide to the media source).
//
// Like DownloadOriginal, the transfer runs without the client's global
// deadline (a playback file at slow-link speeds must not be cut off
// mid-body): the request's context (a browser abort and the client's
// own download deadline) bounds it. The optional API key rides as in
// DownloadOriginal — it never reaches the browser.
func (c *Client) OpenPlayback(ctx context.Context, id, rangeHeader string) (status int, contentType string, length int64, contentRange string, body io.ReadCloser, err error) {
	ctx, cancel := context.WithTimeout(ctx, c.downloadDeadline)
	base, err := c.base()
	if err != nil {
		cancel()
		return 0, "", 0, "", nil, err
	}
	u := *base
	u.Path += "/assets/" + url.PathEscape(id) + "/video/playback"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		cancel()
		return 0, "", 0, "", nil, err
	}
	req.Header.Set("Accept", "video/*")
	if rng := strings.TrimSpace(rangeHeader); rng != "" {
		req.Header.Set("Range", rng)
	}
	setAPIKey(req, c.Settings().APIKey)

	// No client deadline here: the download's own deadline (wrapped into
	// the request's context above) bounds it — as with DownloadOriginal,
	// a large playback file at home-LAN speeds can exceed the 15s
	// JSON/image deadline. The deadline is held until the body is closed
	// (the caller streams it after this returns): a deferred cancel
	// would abort the body read the caller is about to make.
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		cancel()
		return 0, "", 0, "", nil, fmt.Errorf("immich playback request: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusPartialContent:
		ct := resp.Header.Get("Content-Type")
		if ct == "" {
			ct = "video/mp4"
		}
		return resp.StatusCode, ct, resp.ContentLength, resp.Header.Get("Content-Range"),
			&cancelingBody{ReadCloser: resp.Body, cancel: cancel}, nil
	case http.StatusRequestedRangeNotSatisfiable:
		// A protocol answer, not an upstream failure: the route mirrors
		// it (the video element re-requests within the file's bounds).
		defer resp.Body.Close()
		defer cancel()
		return resp.StatusCode, "video/mp4", resp.ContentLength, resp.Header.Get("Content-Range"), nil, nil
	default:
		defer resp.Body.Close()
		defer cancel()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return 0, "", 0, "", nil, fmt.Errorf("immich auth failed (status %d): check the API key in Settings → Modules → Immich", resp.StatusCode)
		}
		return 0, "", 0, "", nil, fmt.Errorf("immich playback returned status %d", resp.StatusCode)
	}
}

// cancelingBody is a response body whose Close releases the deadline's
// cancel (the playback transfer's context bounds the whole stream: it
// lives from the request until the route is done streaming the body,
// not until OpenPlayback returns — a cancel at the return would abort
// the body read the caller makes next).
type cancelingBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

// Close cancels the transfer's deadline and closes the upstream body.
func (b *cancelingBody) Close() error {
	b.cancel()
	return b.ReadCloser.Close()
}

type rawAlbum struct {
	ID string `json:"id"`
	// Name comes from the spec's albumName field (AlbumResponseDto has
	// no "name" field).
	Name       string `json:"albumName"`
	AssetCount int    `json:"assetCount"`
}

// Albums lists the server's albums (GET /api/albums).
func (c *Client) Albums(ctx context.Context) ([]Album, error) {
	u, err := c.base()
	if err != nil {
		return nil, err
	}
	u.Path += "/albums"

	var raw []rawAlbum
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	out := make([]Album, 0, len(raw))
	for _, a := range raw {
		if strings.TrimSpace(a.ID) == "" {
			continue // a malformed entry cannot be selected
		}
		out = append(out, Album(a))
	}
	return out, nil
}

// Slides returns up to limit slideshow slides: the assets of albumID,
// or (empty albumID) the library's most recent assets. The list is
// ordered by file-creation date, newest first. When includeVideos, the
// source's video assets ride the deck alongside its photos (mixed in
// file-creation order — the same source, the same key and API path);
// otherwise the deck is photos only. It also returns the source's
// assets the deck drops because the browser cannot present them (the
// deck's dropped counts — the honest empty-deck message's signal,
// see Dropped).
func (c *Client) Slides(ctx context.Context, albumID string, limit int, includeVideos bool) ([]Slide, Dropped, error) {
	if limit <= 0 {
		limit = SlideshowLimit
	}
	u, err := c.base()
	if err != nil {
		return nil, Dropped{}, err
	}
	return c.searchSlides(ctx, u, strings.TrimSpace(albumID), limit, includeVideos)
}

// rawAsset is one asset entry of the spec's AssetResponseDto (the
// fields the slides need), as carried by the search response's items.
type rawAsset struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// OriginalMimeType is the asset's original file's mime type (the
	// spec's originalMimeType field): the deck's gate against the
	// originals the image route cannot present (see presentableMime).
	OriginalMimeType string     `json:"originalMimeType"`
	FileCreatedAt    *time.Time `json:"fileCreatedAt"`
}

// searchSlides lists the slideshow's slides from the spec's search
// endpoint (POST /api/search/metadata): the assets of albumID (the
// MetadataSearchDto's modern album filter — the filter.albumIds object)
// or, with no album, the library's most recent assets (the modern orderBy
// object). Only the modern fields ride along: the pinned spec's
// MetadataSearchDto marks the flat order/page/albumIds fields deprecated
// and its validation refuses any of them combined with a modern field
// (the running server 400s the old dual-send), while buildSlides re-
// orders and caps the response client-side. The response's assets arrive
// paged under assets.items, and the client orders and caps.
func (c *Client) searchSlides(ctx context.Context, base *url.URL, albumID string, limit int, includeVideos bool) ([]Slide, Dropped, error) {
	u := *base
	u.Path += "/search/metadata"
	size := limit
	if size > maxSearchSize {
		size = maxSearchSize
	}
	body := map[string]any{
		"orderBy": map[string]any{"field": "fileCreatedAt", "direction": "desc"},
		"size":    size,
	}
	if albumID != "" {
		body["filter"] = map[string]any{"albumIds": map[string]any{"all": []string{albumID}}}
	}

	var raw struct {
		Assets struct {
			Items []rawAsset `json:"items"`
		} `json:"assets"`
	}
	if err := c.requestJSON(ctx, http.MethodPost, &u, body, &raw); err != nil {
		return nil, Dropped{}, err
	}
	return c.buildSlides(limit, raw.Assets.Items, includeVideos)
}

// buildSlides turns a source's asset entries into up to limit slides,
// newest first: the photo slides (the image-type assets) and, when
// includeVideos, the video slides (the VIDEO assets), mixed by
// file-creation date (assets without a date keep their server order,
// after the dated ones). The slide's ID and kind address the image or
// video endpoint the backend's routes stream through; the browser-facing
// URL is assembled by the API layer. The gate's drops count in the
// returned Dropped (the whole fetched window — the loop scans every
// asset, the cap only stops adding slides — so an empty deck with a
// non-zero count is the source's undecodable content, not an empty
// source; the board's honest empty-deck message reads it).
func (c *Client) buildSlides(limit int, assets []rawAsset, includeVideos bool) ([]Slide, Dropped, error) {
	sort.SliceStable(assets, func(i, j int) bool {
		a, b := assets[i].FileCreatedAt, assets[j].FileCreatedAt
		return a != nil && (b == nil || a.After(*b))
	})
	out := make([]Slide, 0, limit)
	var dropped Dropped
	for _, a := range assets {
		kind := ""
		switch {
		case isImageType(a.Type):
			// The image route presents the version the module's media
			// source picks: the original bytes in the original media source
			// (HEIC/HEIF originals transcoded to JPEG, everything else
			// as-is) or the server's pre-generated preview JPEG in the
			// transcoded media source (degrading to the original path): keep
			// only the encodings the original path can present — an encoding
			// it cannot (a TIFF, a camera RAW, a live photo's video part)
			// would reach the viewer as a broken image there.
			if presentableOriginal(a.OriginalMimeType) {
				kind = SlideKindPhoto
			} else {
				dropped.Photos++
			}
		case includeVideos && isVideoType(a.Type):
			// The video route presents the version the module's media
			// source picks: the original in the original media source
			// (natively, the H.264/MP4 subset, or transcoded once to
			// H.264/MP4 — the rest of the common encodings) or the server's
			// pre-generated playback MP4 in the transcoded media source
			// (degrading to the original path): keep every original that is
			// a video (or untyped — the route probes it on the way through)
			// and drop the rest, so no dead cards (a VIDEO asset whose
			// original is not a video cannot play).
			if playableVideoOriginal(a.OriginalMimeType) {
				kind = SlideKindVideo
			} else {
				dropped.Videos++
			}
		}
		if kind == "" {
			continue
		}
		id := strings.TrimSpace(a.ID)
		if id == "" {
			continue
		}
		s := Slide{ID: id, Kind: kind}
		if a.FileCreatedAt != nil {
			t := *a.FileCreatedAt
			s.CreatedAt = &t
		}
		if len(out) < limit {
			out = append(out, s)
		}
	}
	return out, dropped, nil
}

// playableVideoOriginal reports whether a VIDEO asset's original is a
// candidate for the video route's presentation: a video mime (any
// container the original media source plays natively, remuxes, or
// transcodes; the transcoded media source streams the server's
// pre-generated playback MP4) or an empty/unknown mime (the route probes
// the original on the way through, as the image route serves untyped
// images). A non-video mime on a VIDEO asset is a data anomaly the
// slideshow cannot present — the deck drops it (no dead cards).
func playableVideoOriginal(mime string) bool {
	if mime = strings.ToLower(strings.TrimSpace(mime)); mime == "" {
		return true
	}
	return strings.HasPrefix(mime, "video/")
}
