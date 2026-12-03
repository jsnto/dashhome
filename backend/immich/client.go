// Package immich is a minimal read-only Immich client: the album list,
// the slideshow's image lists, and one image's bytes (the backend image
// route's upstream call), over the server's v1 REST API. The upstream
// contract is pinned to the official Immich openapi spec (immich-app/
// immich v2.2.1, open-api/immich-openapi-specs.json — the same shapes
// hold in v1.119.1, v1.131.0, and v3.4.2), mounted under /api/v1 by the
// server: GET /albums, GET /albums/{id} (the assets inline),
// POST /search/metadata (MetadataSearchDto order/size/page body), and
// GET /assets/{id}/original. Like the HA dashboard embed, the dashboard
// reaches the server from the backend; the images stream to the browser
// through the dashboard's own image route, so the optional API key —
// held in the settings and sent only by this client — never reaches the
// browser.
package immich

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

// Slide is one image of the slideshow (its ID addresses the image
// endpoint the backend's image route streams through).
type Slide struct {
	ID string `json:"id"`
	// CreatedAt is the image's file-creation date (both sources carry
	// it; absent when the server sends none).
	CreatedAt *time.Time `json:"created_at,omitempty"`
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
}

// NewClient builds an Immich client with a fixed server base URL and API
// key.
func NewClient(baseURL, apiKey string) *Client {
	v := ClientSettings{BaseURL: baseURL, APIKey: apiKey}
	return &Client{
		Settings: func() ClientSettings { return v },
		HTTP:     &http.Client{Timeout: 15 * time.Second},
	}
}

// NewClientSettings builds an Immich client whose server settings resolve
// on every request (the settings-UI value, no restart needed).
func NewClientSettings(settings func() ClientSettings) *Client {
	return &Client{
		Settings: settings,
		HTTP:     &http.Client{Timeout: 15 * time.Second},
	}
}

// imageTypes are the asset types the slideshow serves: a live photo's
// image part loads like a regular image; video-only and other assets have
// no image at the image endpoint.
var imageTypes = map[string]bool{"IMAGE": true, "LIVE_PHOTO": true}

// isImageType reports whether the asset type (or absent type) carries a
// slideshow-able image.
func isImageType(t string) bool {
	if t == "" {
		return true
	}
	return imageTypes[t]
}

// base resolves the effective server base URL to a URL.
func (c *Client) base() (*url.URL, error) {
	base := strings.TrimSpace(c.Settings().BaseURL)
	if base == "" {
		return nil, fmt.Errorf("immich server address is not set (set it in Settings → Modules → Immich)")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid Immich server address %q", base)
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

// Image fetches one image's bytes from the server (GET
// /api/v1/assets/{id}/original, the spec's binary response — the
// backend image route's upstream call): the browser loads the
// slideshow's images through the dashboard's own route, and this call
// is where the optional API key rides — the key never reaches the
// browser.
func (c *Client) Image(ctx context.Context, id string) (contentType string, body []byte, err error) {
	base, err := c.base()
	if err != nil {
		return "", nil, err
	}
	u := *base
	u.Path = "/api/v1/assets/" + url.PathEscape(id) + "/original"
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

type rawAlbum struct {
	ID         string `json:"id"`
	// Name comes from the spec's albumName field (AlbumResponseDto has
	// no "name" field).
	Name       string `json:"albumName"`
	AssetCount int    `json:"assetCount"`
}

// Albums lists the server's albums (GET /api/v1/albums).
func (c *Client) Albums(ctx context.Context) ([]Album, error) {
	u, err := c.base()
	if err != nil {
		return nil, err
	}
	u.Path = "/api/v1/albums"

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

// Slides returns up to limit slideshow images: the assets of albumID,
// or (empty albumID) the library's most recent images. The list is
// ordered by file-creation date, newest first.
func (c *Client) Slides(ctx context.Context, albumID string, limit int) ([]Slide, error) {
	if limit <= 0 {
		limit = SlideshowLimit
	}
	u, err := c.base()
	if err != nil {
		return nil, err
	}
	if albumID = strings.TrimSpace(albumID); albumID != "" {
		return c.albumSlides(ctx, u, albumID, limit)
	}
	return c.librarySlides(ctx, u, limit)
}

// rawAsset is one asset entry of the spec's AssetResponseDto (the
// fields the slides need), as carried by both Slides sources (an
// album's assets or the search response's items).
type rawAsset struct {
	ID            string     `json:"id"`
	Type          string     `json:"type"`
	FileCreatedAt *time.Time `json:"fileCreatedAt"`
}

// albumSlides lists an album's image assets (GET /api/v1/albums/{id};
// the spec's AlbumResponseDto carries the assets inline — the endpoint
// takes no limit or ordering, so the client orders and caps).
func (c *Client) albumSlides(ctx context.Context, base *url.URL, albumID string, limit int) ([]Slide, error) {
	u := *base
	u.Path = "/api/v1/albums/" + url.PathEscape(albumID)

	var raw struct {
		Assets []rawAsset `json:"assets"`
	}
	if err := c.getJSON(ctx, &u, &raw); err != nil {
		return nil, err
	}
	return c.buildSlides(limit, raw.Assets)
}

// librarySlides lists the library's most recent images (POST
// /api/v1/search/metadata; the spec's MetadataSearchDto order/size/page
// body, the SearchResponseDto's assets — paged under assets.items).
func (c *Client) librarySlides(ctx context.Context, base *url.URL, limit int) ([]Slide, error) {
	u := *base
	u.Path = "/api/v1/search/metadata"
	size := limit
	if size > maxSearchSize {
		size = maxSearchSize
	}

	var raw struct {
		Assets struct {
			Items []rawAsset `json:"items"`
		} `json:"assets"`
	}
	body := map[string]any{"order": "desc", "size": size, "page": 1}
	if err := c.requestJSON(ctx, http.MethodPost, &u, body, &raw); err != nil {
		return nil, err
	}
	return c.buildSlides(limit, raw.Assets.Items)
}

// buildSlides turns a source's asset entries into up to limit slides,
// newest first: the image-type assets by file-creation date (assets
// without a date keep their server order, after the dated ones). The
// slide's ID addresses the image endpoint the backend's image route
// streams through; the browser-facing URL is assembled by the API
// layer.
func (c *Client) buildSlides(limit int, assets []rawAsset) ([]Slide, error) {
	sort.SliceStable(assets, func(i, j int) bool {
		a, b := assets[i].FileCreatedAt, assets[j].FileCreatedAt
		return a != nil && (b == nil || a.After(*b))
	})
	out := make([]Slide, 0, limit)
	for _, a := range assets {
		if !isImageType(a.Type) {
			continue
		}
		id := strings.TrimSpace(a.ID)
		if id == "" {
			continue
		}
		s := Slide{ID: id}
		if a.FileCreatedAt != nil {
			t := *a.FileCreatedAt
			s.CreatedAt = &t
		}
		out = append(out, s)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}
