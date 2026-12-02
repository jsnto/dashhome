// Package immich is a minimal read-only Immich client: the album list and
// the slideshow's image lists, over the server's documented v1 REST API.
// Like the HA dashboard embed, the dashboard reaches the server from the
// backend; the images themselves load in the browser from the server's
// own image URLs (assembled here, never stored).
package immich

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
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

// Slide is one image of the slideshow.
type Slide struct {
	ID   string `json:"id"`
	URL  string `json:"url"`
	// CreatedAt is the image's file-creation date (known for the album
	// source; the global search result carries no date).
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// Client is the HTTP implementation.
type Client struct {
	// Settings resolves the effective server base URL on every request,
	// so a value changed in the settings UI takes effect without a
	// restart. NewClient wraps a fixed base URL.
	Settings func() string
	HTTP     *http.Client
}

// NewClient builds an Immich client with a fixed server base URL.
func NewClient(baseURL string) *Client {
	return &Client{
		Settings: func() string { return baseURL },
		HTTP:     &http.Client{Timeout: 15 * time.Second},
	}
}

// NewClientSettings builds an Immich client whose server base URL resolves
// on every request (the settings-UI value, no restart needed).
func NewClientSettings(settings func() string) *Client {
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
	base := strings.TrimSpace(c.Settings())
	if base == "" {
		return nil, fmt.Errorf("immich server address is not set (set it in Settings → Modules → Immich)")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid Immich server address %q", base)
	}
	return u, nil
}

// getJSON fetches u and decodes the JSON response into into, with the
// module's error surface: an auth failure, or a generic upstream error
// (status + short body) for everything else.
func (c *Client) getJSON(ctx context.Context, u *url.URL, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("immich request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("immich auth failed (status %d): the server rejected the request", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("immich returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		return fmt.Errorf("decode immich response: %w", err)
	}
	return nil
}

type rawAlbum struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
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

// rawImage is one image entry from either of the Slides sources (an album
// asset or a global search result), normalized to the fields the slides
// need.
type rawImage struct {
	ID   string
	At   *time.Time
}

// Slides returns up to limit slideshow images: the assets of albumID, or
// (empty albumID) the library's most recent images. The server orders the
// list by creation date, newest first.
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

type rawAsset struct {
	ID            string     `json:"id"`
	Type          string     `json:"type"`
	FileCreatedAt *time.Time `json:"fileCreatedAt"`
}

// albumSlides lists an album's image assets (GET
// /api/v1/album/{id}/assets), newest first.
func (c *Client) albumSlides(ctx context.Context, base *url.URL, albumID string, limit int) ([]Slide, error) {
	u := *base
	u.Path = "/api/v1/album/" + url.PathEscape(albumID) + "/assets"
	q := u.Query()
	q.Set("limit", strconv.Itoa(limit))
	q.Set("orderBy", "fileCreatedAt")
	q.Set("order", "desc")
	u.RawQuery = q.Encode()

	var raw []rawAsset
	if err := c.getJSON(ctx, &u, &raw); err != nil {
		return nil, err
	}
	images := make([]rawImage, 0, len(raw))
	for _, a := range raw {
		if !isImageType(a.Type) {
			continue
		}
		images = append(images, rawImage{ID: a.ID, At: a.FileCreatedAt})
	}
	return c.buildSlides(base, images)
}

// rawSearchImage is one entry of the global image search (GET
// /api/v1/search/images): the asset's id (and, for image assets, the
// same id as imageId).
type rawSearchImage struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	ImageID string `json:"imageId"`
}

// librarySlides lists the library's most recent images (GET
// /api/v1/search/images), newest first.
func (c *Client) librarySlides(ctx context.Context, base *url.URL, limit int) ([]Slide, error) {
	u := *base
	u.Path = "/api/v1/search/images"
	q := u.Query()
	q.Set("limit", strconv.Itoa(limit))
	q.Set("type", "all")
	q.Set("size", "L")
	q.Set("sortField", "fileCreatedAt")
	q.Set("order", "desc")
	u.RawQuery = q.Encode()

	var raw []rawSearchImage
	if err := c.getJSON(ctx, &u, &raw); err != nil {
		return nil, err
	}
	images := make([]rawImage, 0, len(raw))
	for _, a := range raw {
		if !isImageType(a.Type) {
			continue
		}
		// The image endpoint is addressed by the image id; the search
		// result carries it (falling back to the asset id).
		id := strings.TrimSpace(a.ImageID)
		if id == "" {
			id = strings.TrimSpace(a.ID)
		}
		images = append(images, rawImage{ID: id})
	}
	return c.buildSlides(base, images)
}

// buildSlides turns normalized image entries into slides: the image URL
// is assembled here (the browser loads it directly, like the HA embed
// loads from the HA origin).
func (c *Client) buildSlides(base *url.URL, images []rawImage) ([]Slide, error) {
	out := make([]Slide, 0, len(images))
	for _, im := range images {
		id := strings.TrimSpace(im.ID)
		if id == "" {
			continue
		}
		u := *base
		u.Path = "/api/v1/assets/image/" + url.PathEscape(id)
		s := Slide{ID: id, URL: u.String()}
		if im.At != nil {
			t := *im.At
			s.CreatedAt = &t
		}
		out = append(out, s)
	}
	return out, nil
}
