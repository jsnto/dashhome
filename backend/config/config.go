// Package config loads dashhome runtime configuration from environment
// variables and an optional local dashboard configuration file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/jsnto/dashhome/backend/calendar"
)

// Board is the local dashboard configuration: what the dashboard shows.
// It is deliberately kept separate from secrets (which come from the
// environment) so it can be edited freely. See dashhome.example.json.
type Board struct {
	// HAEntityIDs is the set of Home Assistant entity IDs the entity API
	// returns (GET /api/ha/entities), in order. Empty means "all entities".
	HAEntityIDs []string `json:"ha_entities"`
	// HALabels maps an entity ID to a friendlier display label.
	HALabels map[string]string `json:"ha_labels"`
	// Calendars is the set of Google calendars shown, in tab order.
	// Empty means "show every calendar visible to the credentials".
	Calendars []CalendarRef `json:"calendars"`
	// RefreshSeconds is a hint for UI polling intervals. Default 30.
	RefreshSeconds int `json:"refresh_seconds"`
	// HAEmbed configures the full-dashboard iframe section. Optional;
	// missing means "embed the default dashboard, no token in the URL".
	HAEmbed *HAEmbed `json:"ha_embed,omitempty"`
	// Grid is the tile grid's dimensions (columns x rows). Optional;
	// missing (or an invalid stored value) means the default 12x12.
	Grid *BoardGrid `json:"grid,omitempty"`
	// Views configures the dashboard's tile layout: which tiles are shown,
	// in what order, how the Calendar tile renders, and how big each tile
	// is. Optional; missing means the default board (all four tiles in the
	// original order, month-grid calendar, every tile at the default
	// size).
	Views *Views `json:"views,omitempty"`
	// HomeAssistant holds the Home Assistant module's connection settings
	// (board.home_assistant, saved from the module's settings page): an
	// optional override of the HOMEASSISTANT_URL / HOMEASSISTANT_TOKEN
	// environment values (the UI value wins when set, the environment
	// value is the fallback, and an empty stored value falls back to it).
	// The token is a secret: the board surface masks it (reporting only
	// TokenSet) and a save carries a set/clear statement, like the Immich
	// API key. Secrets live in the board file with the same local trust
	// boundary as .env: the file is git-ignored and never leaves the host.
	HomeAssistant *HomeAssistantSettings `json:"home_assistant,omitempty"`
	// Google holds the Calendar module's Google credential settings
	// (board.google, saved from the Calendar module's settings page): an
	// optional override of the GOOGLE_* environment values (same
	// precedence as HomeAssistant). The client secret and the static
	// access token are secrets, masked and set/clear like the Home
	// Assistant token.
	Google *GoogleSettingsBoard `json:"google,omitempty"`
	// Hermes holds the Hermes module's connection settings (board.hermes,
	// saved from the Hermes module's settings page): the chat connection
	// (an override of HERMES_BASE_URL / HERMES_CHAT_PATH /
	// HERMES_AUTH_HEADER / HERMES_AUTH_VALUE) and the push token (an
	// override of HERMES_PUSH_TOKEN), with the same precedence as
	// HomeAssistant. The auth value and the push token are secrets,
	// masked and set/clear like the Home Assistant token.
	Hermes *HermesSettings `json:"hermes,omitempty"`
	// Modules is the dashboard's module state (which of the app's modules
	// are installed/enabled and which of their widgets are on), as owned
	// and interpreted by the web frontend. The backend treats it as an
	// opaque JSON value: it loads it from the board file and preserves it
	// across every board-file write (a save through any config endpoint
	// must not drop it), but never reads or validates its contents. An
	// absent section (older board files) simply stays absent until the
	// frontend persists one (PUT /api/config/modules).
	Modules json.RawMessage `json:"modules,omitempty"`
	// Immich configures the Immich module's slideshow (board.immich): the
	// server address, the slide source, the API key, the interval, the
	// shuffle, the videos mix. An absent section (board files predating
	// the module) or an empty address repairs to the documented defaults
	// (the home-lab server's address, all photos and videos, eight
	// seconds, shuffle on, videos on); an explicit address always wins.
	Immich *ImmichSettings `json:"immich,omitempty"`
	// Weather holds the board's location for the dynamic weather theme
	// (board.weather): the latitude/longitude the backend resolves the
	// current weather for (fetched server-side from the keyless
	// Open-Meteo endpoint; no credential rides the route). The effective
	// location is the stored value, else the WEATHER_LAT / WEATHER_LON
	// environment values; with none set the weather route reports
	// "no_location" (condition "unknown" - the dynamic theme stays off
	// until a location is saved or the environment values are set).
	Weather *WeatherSettings `json:"weather,omitempty"`
}

// WeatherSettings is the board's weather location (board.weather): the
// latitude and longitude of the board (the physical board the app runs
// on). Non-secret: the coordinates ride the board surface as-is.
type WeatherSettings struct {
	Lat *float64 `json:"lat"`
	Lon *float64 `json:"lon"`
}

// HomeAssistantSettings is the Home Assistant module's connection
// settings (board.home_assistant): the server base URL (an override of
// HOMEASSISTANT_URL; empty = the environment value) and the long-lived
// access token (an override of HOMEASSISTANT_TOKEN, held server-side only
// — the board surface blanks it, reporting only TokenSet, and a save
// carries a set/clear statement, never the stored value).
type HomeAssistantSettings struct {
	URL string `json:"url"`
	// Token is the long-lived access token (a secret; nil/omitted in a
	// save keeps the stored token, "" clears it, a value sets it).
	Token *string `json:"token,omitempty"`
	// TokenSet is the masked board-surface view of Token (boardJSON blanks
	// the token itself and reports only whether one is stored). It is
	// derived on the way out and never persisted.
	TokenSet bool `json:"token_set,omitempty"`
}

// GoogleSettingsBoard is the Calendar module's Google credential settings
// (board.google): the UI override of the GOOGLE_* credential settings, one
// field per environment value (empty = the environment value). Credential
// mode precedence when several are set (mirroring NewGoogle): static
// access token, then service account, then OAuth client. The client
// secret and the static access token are secrets, masked and set/clear
// like HomeAssistantSettings.Token.
type GoogleSettingsBoard struct {
	ServiceAccountFile string `json:"service_account_file"`
	Domain             string `json:"domain"`
	ClientID           string `json:"client_id"`
	// ClientSecret is the OAuth client secret (a secret; nil/omitted in a
	// save keeps the stored secret, "" clears it, a value sets it).
	ClientSecret *string `json:"client_secret,omitempty"`
	RedirectURI  string  `json:"redirect_uri"`
	TokenCache   string  `json:"token_cache"`
	// AccessToken is the static OAuth access token (a secret; set/clear
	// like ClientSecret).
	AccessToken *string `json:"access_token,omitempty"`
	Endpoint    string  `json:"endpoint"`
	// ClientSecretSet and AccessTokenSet are the masked board-surface
	// views of the secret fields (derived on the way out, never
	// persisted).
	ClientSecretSet bool `json:"client_secret_set,omitempty"`
	AccessTokenSet  bool `json:"access_token_set,omitempty"`
}

// HermesSettings is the Hermes module's connection settings (board.hermes):
// the chat connection (overrides of HERMES_BASE_URL / HERMES_CHAT_PATH /
// HERMES_AUTH_HEADER / HERMES_AUTH_VALUE; empty = the environment values)
// and the push token (an override of HERMES_PUSH_TOKEN). The auth value
// and the push token are secrets, masked and set/clear like
// HomeAssistantSettings.Token.
type HermesSettings struct {
	BaseURL    string `json:"base_url"`
	ChatPath   string `json:"chat_path"`
	AuthHeader string `json:"auth_header"`
	// AuthValue is the full chat auth header value (a secret; nil/omitted
	// in a save keeps the stored value, "" clears it, a value sets it).
	AuthValue *string `json:"auth_value,omitempty"`
	// PushToken is the shared push auth token (a secret; set/clear like
	// AuthValue).
	PushToken *string `json:"push_token,omitempty"`
	// AuthValueSet and PushTokenSet are the masked board-surface views of
	// the secret fields (derived on the way out, never persisted).
	AuthValueSet bool `json:"auth_value_set,omitempty"`
	PushTokenSet bool `json:"push_token_set,omitempty"`
}

// CalendarRef names one Google calendar by ID with an optional label.
type CalendarRef struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// SetModules stores the dashboard's module state (board.modules) verbatim
// and persists the whole board to the board file. The value is a JSON
// object owned by the web frontend (the handler validates the shape); the
// backend does not interpret it, so new module fields need no backend
// change. Mirrors SetRefreshSeconds: the in-memory board is updated only
// after the write succeeds, and a persistence failure is wrapped in
// ErrBoardFileNotWritable (an absent board file path is ErrNoBoardFile).
func (c *Config) SetModules(raw json.RawMessage) error {
	if c.BoardFile == "" {
		return ErrNoBoardFile
	}
	stored := make(json.RawMessage, len(raw))
	copy(stored, raw)
	c.boardMu.Lock()
	updated := c.Board
	updated.Modules = stored
	err := WriteBoardFile(c.BoardFile, updated)
	if err == nil {
		c.Board = updated
	}
	c.boardMu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBoardFileNotWritable, err)
	}
	return nil
}

// SetCalendars replaces the configured calendar list (board.calendars)
// with refs, persists the whole board to the board file, and updates the
// in-memory board only after the write succeeds, so a failed write leaves
// the running config (and the file) unchanged. An empty list is valid: it
// restores "show every calendar visible to the credentials". Mirrors
// SetRefreshSeconds: a persistence failure is wrapped in
// ErrBoardFileNotWritable (an absent board file path is ErrNoBoardFile).
func (c *Config) SetCalendars(refs []CalendarRef) error {
	if c.BoardFile == "" {
		return ErrNoBoardFile
	}
	out := make([]CalendarRef, 0, len(refs))
	seen := make(map[string]bool, len(refs))
	for _, r := range refs {
		id := strings.TrimSpace(r.ID)
		if id == "" || seen[id] {
			continue // drop blank/duplicate IDs; CalendarFilter dedupes anyway
		}
		seen[id] = true
		out = append(out, CalendarRef{ID: id, Label: r.Label})
	}
	c.boardMu.Lock()
	updated := c.Board
	updated.Calendars = out
	err := WriteBoardFile(c.BoardFile, updated)
	if err == nil {
		c.Board = updated
	}
	c.boardMu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBoardFileNotWritable, err)
	}
	return nil
}

// SetImmich validates and persists the Immich module's settings
// (board.immich): the server address (an empty address resolves to the
// home-lab default), the API key (omitted keeps the stored key; a present
// value sets it, or clears it when empty — the stored key is masked on
// the board surface, so a save carries only a set/clear statement), the
// source ("all" or "album" - the album source needs a non-empty album
// id), the media source ("original" or "transcoded"), and the interval
// (within the bounds). A save is a complete statement of the section, the
// key excepted (a set/clear field, like the services' secrets). Mirrors
// SetHAEmbed: a validation error is returned as-is, the in-memory board is
// updated only after the write succeeds, and a persistence failure is
// wrapped in ErrBoardFileNotWritable (an absent board file path is
// ErrNoBoardFile).
func (c *Config) SetImmich(s ImmichSettings) error {
	if s.Source != ImmichSourceAll && s.Source != ImmichSourceAlbum {
		return fmt.Errorf("immich.source must be %q or %q", ImmichSourceAll, ImmichSourceAlbum)
	}
	if s.Source == ImmichSourceAlbum && strings.TrimSpace(s.AlbumID) == "" {
		return fmt.Errorf("immich.album_id is required when the source is %q", ImmichSourceAlbum)
	}
	if s.MediaSource != ImmichMediaSourceOriginal && s.MediaSource != ImmichMediaSourceTranscoded {
		return fmt.Errorf("immich.media_source must be %q or %q", ImmichMediaSourceOriginal, ImmichMediaSourceTranscoded)
	}
	if s.IntervalSeconds < ImmichIntervalMin || s.IntervalSeconds > ImmichIntervalMax {
		return fmt.Errorf("immich.interval_seconds must be between %d and %d", ImmichIntervalMin, ImmichIntervalMax)
	}
	if c.BoardFile == "" {
		return ErrNoBoardFile
	}
	c.boardMu.Lock()
	updated := c.Board
	if s.APIKey == nil {
		if cur := updated.Immich; cur != nil {
			s.APIKey = cur.APIKey // an omitted key keeps the stored one
		}
	}
	stored := normalizeImmich(&s)
	updated.Immich = &stored
	err := WriteBoardFile(c.BoardFile, updated)
	if err == nil {
		c.Board = updated
	}
	c.boardMu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBoardFileNotWritable, err)
	}
	return nil
}

// SetHAEmbed replaces the full-dashboard embed settings (board.ha_embed)
// with embed, persists the whole board to the board file, and updates the
// in-memory board only after the write succeeds, so a failed write leaves
// the running config (and the file) unchanged. A nil embed stores "no
// embed section" (the default dashboard, no token in the URL). Mirrors
// SetRefreshSeconds: a persistence failure is wrapped in
// ErrBoardFileNotWritable (an absent board file path is ErrNoBoardFile).
func (c *Config) SetHAEmbed(embed *HAEmbed) error {
	if c.BoardFile == "" {
		return ErrNoBoardFile
	}
	c.boardMu.Lock()
	updated := c.Board
	if embed != nil {
		e := *embed
		if e.URLPath != nil && strings.TrimSpace(*e.URLPath) == "" {
			e.URLPath = nil // an empty path means the default dashboard
		}
		updated.HAEmbed = &e
	} else {
		updated.HAEmbed = nil
	}
	err := WriteBoardFile(c.BoardFile, updated)
	if err == nil {
		c.Board = updated
	}
	c.boardMu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBoardFileNotWritable, err)
	}
	return nil
}

// ImmichSettings configures the Immich module's slideshow: the Immich
// server the slides come from (an empty address resolves to the home-lab
// default, ImmichDefaultURL), the optional API key the backend presents
// to the server, the source (all of the library's photos and videos, or
// one album), the media source (the full-size originals or the
// server's pre-generated versions), the interval between slides, the
// shuffle, and the videos mix. The board file is a freehand-editable
// surface, so the effective accessor repairs a stored section to a valid
// setting.
type ImmichSettings struct {
	// URL is the Immich server's base URL (e.g. http://10.10.20.210:2283).
	// Empty resolves to ImmichDefaultURL.
	URL string `json:"url"`
	// APIKey is the optional Immich API key the backend presents to the
	// server (the X-Api-Key header; nil = the server is open access). It
	// is held server-side only: the board surface blanks it (reporting
	// only APIKeySet), the slideshow's slides load through the
	// dashboard's backend image and video routes, and the key never
	// reaches the browser.
	APIKey *string `json:"api_key,omitempty"`
	// APIKeySet is the masked board-surface view of APIKey (boardJSON
	// blanks the key itself and reports only whether one is stored). It
	// is derived on the way out and never persisted: a stored section
	// holds the key itself, and normalizeImmich drops the flag.
	APIKeySet bool `json:"api_key_set,omitempty"`
	// Source selects the slideshow's slides: ImmichSourceAll (the
	// library's most recent photos and videos) or ImmichSourceAlbum
	// (one album).
	Source string `json:"source"`
	// AlbumID is the album's ID when Source is ImmichSourceAlbum.
	AlbumID string `json:"album_id,omitempty"`
	// MediaSource selects the versions of the photos and videos the
	// slideshow serves: ImmichMediaSourceOriginal (the full-size
	// originals — HEIC photos transcoded to JPEG board-side and videos
	// the browser cannot play transcoded once to H.264/MP4, both cached
	// per asset) or ImmichMediaSourceTranscoded (the server's
	// pre-generated versions — the preview JPEGs and the playback MP4s,
	// streamed directly, no board-side prep). Empty or unknown repairs
	// to the default (transcoded) in normalizeImmich.
	MediaSource string `json:"media_source"`
	// IntervalSeconds is the slideshow's interval between photo slides (a
	// video slide rides its natural duration and advances at its end).
	IntervalSeconds int `json:"interval_seconds"`
	// Shuffle randomizes the slide order on every load.
	Shuffle bool `json:"shuffle"`
	// Videos mixes the source's video assets into the slideshow deck
	// (a nil flag repairs to the default: on — the deck carries photos
	// and videos alike; a stored false is a deliberate off).
	Videos *bool `json:"videos,omitempty"`
}

// The Immich module's slideshow sources, media sources, defaults, and
// interval bounds.
const (
	ImmichSourceAll   = "all"
	ImmichSourceAlbum = "album"

	// The Immich module's media sources: the full-size originals
	// (original) or the server's pre-generated versions (transcoded —
	// the pre-generated preview JPEGs and the playback MP4s, streamed
	// directly so the first views are near-instant). The default is
	// transcoded: a stored (or freehand) section without a valid media
	// source repairs to it.
	ImmichMediaSourceOriginal   = "original"
	ImmichMediaSourceTranscoded = "transcoded"

	// ImmichDefaultURL is the home-lab Immich server's base URL: the
	// default the module's settings resolve to when no address is stored
	// (the captain provided the server's address; the settings entry can
	// still point the module at another server).
	ImmichDefaultURL = "http://10.10.20.210:2283"

	ImmichIntervalDefault = 8
	ImmichIntervalMin     = 2
	ImmichIntervalMax     = 600
	ImmichShuffleDefault  = true
)

// HAEmbed configures the Home section's dashboard iframe. The token itself
// never appears in the board file: when TokenURL is set, the backend
// assembles it into the embed URL server-side (GET /api/ha/embed-url).
type HAEmbed struct {
	// URLPath selects the dashboard to embed. nil means Home Assistant's
	// default dashboard. Leading/trailing slashes are ignored.
	URLPath *string `json:"url_path"`
	// TokenURL appends ?auth_long_lived=<token> to the embed URL. Default
	// false: the iframe relies on the browser's HA session (one-time
	// in-iframe login) instead of a URL token.
	TokenURL bool `json:"token_url"`
}

// Views is the dashboard's tile layout: which board tiles are shown, in
// what order, how the Calendar tile renders, how big each tile is, where
// each tile sits on the grid, and which Home Assistant tiles exist.
type Views struct {
	// Order lists the tile IDs in board order: the reading order of the
	// tile grid (row by row, left to right). After normalization it is
	// always a permutation of the board tile IDs (the four view IDs plus
	// the Home Assistant tile IDs), even for hidden tiles (they stay in
	// place, so re-showing restores the position).
	Order []string `json:"order"`
	// Hidden is the set of tile IDs hidden from the board (a subset of the
	// board tile IDs). A hidden tile is not rendered and needs no data
	// polling.
	Hidden []string `json:"hidden"`
	// CalendarMode is how the Calendar view renders: "month" is the
	// month grid, "schedule" a chronological list of upcoming events.
	CalendarMode string `json:"calendar_mode"`
	// Sizes maps each tile ID to its tile size step ("s", "m", "l", "xl":
	// a fraction of the grid's width — a third, half, two thirds, or the
	// full width) — the width of a tile without explicit geometry. After
	// normalization it always holds every board tile ID with a valid step.
	Sizes map[string]string `json:"sizes"`
	// Geometry maps a tile ID to its explicit grid placement (where the
	// tile starts on the tile grid and how far it spans). Tiles without an
	// entry (or with a repaired entry) keep auto-placement: they flow in
	// board order at their size step's width. After normalization the
	// entries are always in bounds and overlap-free.
	Geometry GeometryMap `json:"geometry,omitempty"`
	// HATiles is the set of Home Assistant board tiles; each one's ID is a
	// board tile ID alongside the four view IDs. After normalization the
	// list holds only valid entries with distinct IDs.
	HATiles []HABoardTile `json:"ha_tiles,omitempty"`
}

// TileGeometry is a tile's explicit grid placement on the board's tile
// grid (cols x rows units): the 1-based column (X) and row (Y) where the
// tile starts, its column span (W) and row span (H). The cell must stay
// inside the grid: 1 <= X <= cols-W+1, 1 <= W <= cols, 1 <= Y <= rows-H+1,
// 1 <= H <= rows.
type TileGeometry struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// GeometryMap is the board file's per-tile geometry map. Values that do
// not decode as {x, y, w, h} objects (unknown units: a string, a bare
// number, a missing field of the wrong type) are dropped on load instead
// of failing the board file — the board file is a freehand-editable
// surface, and normalization repairs the rest. The tile then falls back
// to auto placement.
type GeometryMap map[string]*TileGeometry

// UnmarshalJSON decodes the geometry map, dropping entries whose value
// is not a valid {x, y, w, h} object.
func (m *GeometryMap) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	out := GeometryMap{}
	for id, v := range raw {
		if string(v) == "null" {
			continue // null is "no placement"; not persisted
		}
		var g TileGeometry
		if err := json.Unmarshal(v, &g); err != nil {
			continue // unknown unit: repair by dropping the entry
		}
		out[id] = &g
	}
	*m = out
	return nil
}

// BoardGrid is the board's tile grid dimensions: the number of columns
// (Cols) and rows (Rows) the grid is split into. Each unit is one of the
// Cols columns and one of the Rows rows, so the default 12x12 grid splits
// the board's width and height evenly into 12 units each.
type BoardGrid struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// UnmarshalJSON decodes the grid dimensions tolerantly, per axis: a value
// that is not a whole number of units within the valid range (a fractional
// number, an out-of-range number, a string, a missing field) falls back to
// the per-axis default, and a grid that is not a JSON object falls back to
// the default 12x12 — the board file is a freehand-editable surface, so a
// mistyped dimension repairs to a valid grid instead of failing the board
// file load (and with it the whole backend startup).
func (g *BoardGrid) UnmarshalJSON(data []byte) error {
	var raw struct {
		Cols json.RawMessage `json:"cols"`
		Rows json.RawMessage `json:"rows"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		*g = BoardGrid{Cols: BoardGridDefaultCols, Rows: BoardGridDefaultRows}
		return nil
	}
	*g = BoardGrid{
		Cols: gridAxis(raw.Cols, BoardGridDefaultCols),
		Rows: gridAxis(raw.Rows, BoardGridDefaultRows),
	}
	return nil
}

// gridAxis repairs one grid axis to a valid number of units: a whole
// number within [BoardGridMin, BoardGridMax] is kept, anything else (a
// fractional or out-of-range number, a string, a missing value) falls
// back to the per-axis default.
func gridAxis(raw json.RawMessage, def int) int {
	var n float64
	if err := json.Unmarshal(raw, &n); err != nil {
		return def
	}
	if n < BoardGridMin || n > BoardGridMax || n != math.Trunc(n) {
		return def
	}
	return int(n)
}

// effective returns the grid dimensions with stored values repaired to the
// valid range: an absent grid, or an out-of-range dimension, falls back to
// the per-axis default (the board file is a freehand-editable surface).
func (g *BoardGrid) effective() (int, int) {
	cols, rows := BoardGridDefaultCols, BoardGridDefaultRows
	if g != nil {
		if g.Cols >= BoardGridMin && g.Cols <= BoardGridMax {
			cols = g.Cols
		}
		if g.Rows >= BoardGridMin && g.Rows <= BoardGridMax {
			rows = g.Rows
		}
	}
	return cols, rows
}

// HABoardTile is a Home Assistant board tile: it binds one HA entity, has
// a display label, and a kind. A "button" tile performs a standard action
// on the entity when clicked; a "visual" tile shows the entity's current
// state, refreshed with the board's polling.
type HABoardTile struct {
	// ID is the tile's board ID: "ha-" plus a lowercase alphanumeric
	// suffix (e.g. "ha-1"). The prefix keeps it clear of the four view
	// IDs.
	ID string `json:"id"`
	// Entity is the Home Assistant entity ID the tile binds to.
	Entity string `json:"entity"`
	// Label is the tile's display label; empty falls back to the entity's
	// configured label / friendly name.
	Label string `json:"label"`
	// Kind is "button" or "visual".
	Kind string `json:"kind"`
}

// The four board views, in the default board order (the tile grid's
// reading order: row by row, left to right).
const (
	ViewCalendar = "calendar"
	ViewChat     = "chat"
	ViewHome     = "home"
	ViewPush     = "push"

	CalendarModeMonth    = "month"
	CalendarModeSchedule = "schedule"
)

// The tile size steps, from smallest to widest. The step is a fraction of
// the grid's width: "m" (half the board's width) is the default, so four
// medium tiles form the board's default 2x2.
const (
	ViewSizeSmall  = "s"  // a third of the grid's width
	ViewSizeMedium = "m"  // half the grid's width (the default)
	ViewSizeLarge  = "l"  // two thirds of the grid's width
	ViewSizeXLarge = "xl" // the full grid width
)

var viewIDs = []string{ViewCalendar, ViewChat, ViewHome, ViewPush}

var viewSizes = []string{ViewSizeSmall, ViewSizeMedium, ViewSizeLarge, ViewSizeXLarge}

// The board's tile grid is cols x rows units, each unit split evenly (one
// of `cols` columns, one of `rows` rows). The dimensions are user-editable
// from the settings screen (persisted as board.grid) and default to 12x12;
// the bounds keep the units usable on screen.
const (
	BoardGridDefaultCols = 12
	BoardGridDefaultRows = 12
	BoardGridMin         = 1
	BoardGridMax         = 24
)

// The Home Assistant tile kinds.
const (
	HATileButton = "button"
	HATileVisual = "visual"
)

// HATileIDPrefix is the required prefix of Home Assistant tile IDs, so a
// tile ID never collides with the four view IDs.
const HATileIDPrefix = "ha-"

// haTileIDSuffixBound caps the suffix length of an HA tile ID ("ha-" plus
// up to 16 lowercase alphanumeric characters).
const haTileIDSuffixBound = 16

// GoogleConfig carries the Google Calendar credential settings. It is a
// type alias for calendar.GoogleSettings so the loaded config and the
// calendar client share one type instead of a field-for-field copy.
type GoogleConfig = calendar.GoogleSettings

// Config is the full runtime configuration. The service fields (HAURL,
// HAToken, Hermes*, PushToken, Google) hold the environment values — the
// fallback layer of the UI > env > default precedence; the effective
// service settings on use come from the *Effective accessors (HASettings,
// HermesChatSettings, PushTokenEffective, GoogleSettings), which also read
// the board's per-module settings sections (board.home_assistant,
// board.google, board.hermes), so a value changed in a module's settings
// takes effect without a restart.
type Config struct {
	// Port is the HTTP listen port. Default 3000.
	Port string

	// Home Assistant (environment fallback values).
	HAURL   string
	HAToken string

	// Hermes chat (environment fallback values).
	HermesBaseURL    string
	HermesChatPath   string
	HermesAuthHeader string // request header name to send ("" = none)
	HermesAuthValue  string // full header value, e.g. "Bearer sk-..."

	// Hermes push auth (environment fallback value): shared token Hermes
	// must present when pushing.
	PushToken string

	// Google (environment fallback values).
	Google GoogleConfig

	// DataDir holds durable local state (push records, token cache...).
	DataDir string
	// BoardFile is the dashboard config file path. Optional.
	BoardFile string
	// WeatherLat and WeatherLon are the board's weather location as an
	// environment fallback (WEATHER_LAT / WEATHER_LON); the board file's
	// board.weather value wins when set. Both must be valid decimal
	// coordinates for either to apply.
	WeatherLat string
	WeatherLon string
	// Board is the parsed dashboard configuration. Guarded by boardMu;
	// readers that may race with SetRefreshSeconds must use BoardSnapshot.
	Board Board
	// boardMu guards Board against concurrent access.
	boardMu sync.RWMutex
}

// Refresh interval bounds: sane polling cadence for the Hermes push panel
// (no faster than hammering the upstream services, no slower than "live").
const (
	RefreshSecondsMin = 5
	RefreshSecondsMax = 3600
)

// ErrNoBoardFile is returned when the board file path is not configured.
var ErrNoBoardFile = errors.New("no board file configured (set CONFIG_FILE)")

// ErrBoardFileNotWritable is returned when the board could not be persisted
// to the board file (the path is a directory — Docker's auto-created source
// for an absent bind-mounted file — or the file/mount is not writable).
var ErrBoardFileNotWritable = errors.New("board file not writable")

// HAConfigured reports whether Home Assistant is configured using the
// effective settings (UI value, then environment).
func (c *Config) HAConfigured() bool {
	url, token := c.HASettings()
	return url != "" && token != ""
}

// HermesConfigured reports whether the Hermes chat integration is
// configured using the effective settings (UI value, then environment).
func (c *Config) HermesConfigured() bool {
	baseURL, _, _, _ := c.HermesChatSettings()
	return baseURL != ""
}

// PushConfigured reports whether authenticated Hermes pushes are enabled
// using the effective settings (UI value, then environment).
func (c *Config) PushConfigured() bool { return c.PushTokenEffective() != "" }

// ImmichConfigured reports whether the Immich module is configured using
// the effective settings (the stored address, or the home-lab default
// when none is stored; there is no environment layer).
func (c *Config) ImmichConfigured() bool {
	return c.ImmichSettings().URL != ""
}

// firstNonEmpty returns the first non-empty of vals (or "").
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// HASettings returns the effective Home Assistant settings: the UI value
// (board.home_assistant), then the environment value, then the documented
// default (empty for both fields). Resolved on use, so a value changed in
// the module's settings takes effect without a restart.
func (c *Config) HASettings() (baseURL, token string) {
	c.boardMu.RLock()
	var ui HomeAssistantSettings
	if c.Board.HomeAssistant != nil {
		ui = *c.Board.HomeAssistant
	}
	c.boardMu.RUnlock()
	tok := ""
	if ui.Token != nil {
		tok = *ui.Token
	}
	return firstNonEmpty(ui.URL, c.HAURL), firstNonEmpty(tok, c.HAToken)
}

// HermesChatSettings returns the effective Hermes chat settings: the UI
// value (board.hermes), then the environment value, then the documented
// defaults (chat path /chat/completions, auth header Authorization —
// applied by Load to the environment values). Resolved on use, so a value
// changed in the module's settings takes effect without a restart.
func (c *Config) HermesChatSettings() (baseURL, chatPath, authHeader, authValue string) {
	c.boardMu.RLock()
	var ui HermesSettings
	if c.Board.Hermes != nil {
		ui = *c.Board.Hermes
	}
	c.boardMu.RUnlock()
	auth := ""
	if ui.AuthValue != nil {
		auth = *ui.AuthValue
	}
	return firstNonEmpty(ui.BaseURL, c.HermesBaseURL),
		firstNonEmpty(ui.ChatPath, c.HermesChatPath),
		firstNonEmpty(ui.AuthHeader, c.HermesAuthHeader),
		firstNonEmpty(auth, c.HermesAuthValue)
}

// PushTokenEffective returns the effective Hermes push token: the UI value
// (board.hermes.push_token), then the environment value, then the
// documented default (empty = push ingestion disabled). Resolved on use,
// so a value changed in the module's settings takes effect without a
// restart.
func (c *Config) PushTokenEffective() string {
	c.boardMu.RLock()
	var ui HermesSettings
	if c.Board.Hermes != nil {
		ui = *c.Board.Hermes
	}
	c.boardMu.RUnlock()
	tok := ""
	if ui.PushToken != nil {
		tok = *ui.PushToken
	}
	return firstNonEmpty(tok, c.PushToken)
}

// GoogleSettings returns the effective Google Calendar settings: each
// field the UI value (board.google), then the environment value, then the
// documented default (empty, except the token cache, which defaults under
// DATA_DIR and is applied by Load to the environment value). Resolved on
// use, so a value changed in the module's settings takes effect without a
// restart.
func (c *Config) GoogleSettings() GoogleConfig {
	c.boardMu.RLock()
	var ui GoogleSettingsBoard
	if c.Board.Google != nil {
		ui = *c.Board.Google
	}
	c.boardMu.RUnlock()
	g := c.Google
	g.ServiceAccountFile = firstNonEmpty(ui.ServiceAccountFile, g.ServiceAccountFile)
	g.Domain = firstNonEmpty(ui.Domain, g.Domain)
	g.ClientID = firstNonEmpty(ui.ClientID, g.ClientID)
	if ui.ClientSecret != nil {
		g.ClientSecret = firstNonEmpty(*ui.ClientSecret, g.ClientSecret)
	}
	g.RedirectURI = firstNonEmpty(ui.RedirectURI, g.RedirectURI)
	g.TokenCache = firstNonEmpty(ui.TokenCache, g.TokenCache)
	if ui.AccessToken != nil {
		g.AccessToken = firstNonEmpty(*ui.AccessToken, g.AccessToken)
	}
	g.Endpoint = firstNonEmpty(ui.Endpoint, g.Endpoint)
	return g
}

// BoardSnapshot returns a copy of the board that is safe to read while
// SetRefreshSeconds may be updating it from another goroutine.
func (c *Config) BoardSnapshot() Board {
	c.boardMu.RLock()
	defer c.boardMu.RUnlock()
	return c.Board
}

// RefreshSeconds returns the UI polling hint with a sane default.
func (c *Config) RefreshSeconds() int {
	c.boardMu.RLock()
	defer c.boardMu.RUnlock()
	if c.Board.RefreshSeconds <= 0 {
		return 30
	}
	return c.Board.RefreshSeconds
}

// WeatherLocation returns the effective weather location (latitude,
// longitude, ok): the board file's board.weather section (both
// coordinates valid), then the WEATHER_LAT / WEATHER_LON environment
// values (both parse and in range), then not set (ok false - the weather
// route reports "no_location" and the dynamic weather theme stays off).
// Safe to read while the board mutates.
func (c *Config) WeatherLocation() (lat, lon float64, ok bool) {
	c.boardMu.RLock()
	w := c.Board.Weather
	c.boardMu.RUnlock()
	if w != nil && validWeatherCoords(w.Lat, w.Lon) {
		return *w.Lat, *w.Lon, true
	}
	lat, errLat := strconv.ParseFloat(strings.TrimSpace(c.WeatherLat), 64)
	lon, errLon := strconv.ParseFloat(strings.TrimSpace(c.WeatherLon), 64)
	if errLat == nil && errLon == nil && validWeatherCoords(&lat, &lon) {
		return lat, lon, true
	}
	return 0, 0, false
}

// validWeatherCoords reports whether both coordinates are present, finite,
// and in the geographic range (latitude -90..90, longitude -180..180).
func validWeatherCoords(lat, lon *float64) bool {
	if lat == nil || lon == nil {
		return false
	}
	if math.IsNaN(*lat) || math.IsInf(*lat, 0) || math.IsNaN(*lon) || math.IsInf(*lon, 0) {
		return false
	}
	return *lat >= -90 && *lat <= 90 && *lon >= -180 && *lon <= 180
}

// SetWeather persists the board's weather location (board.weather) to the
// board file: both coordinates provided (a save) or both absent (a clear,
// back to the WEATHER_LAT / WEATHER_LON environment fallback). A lone
// coordinate or an out-of-range one is refused (a bad request, distinct
// from a persistence failure). Mirrors SetRefreshSeconds: the in-memory
// board is updated only after the write succeeds, and a persistence
// failure is wrapped in ErrBoardFileNotWritable (an absent board file
// path is ErrNoBoardFile).
func (c *Config) SetWeather(lat, lon *float64) error {
	if c.BoardFile == "" {
		return ErrNoBoardFile
	}
	if (lat == nil) != (lon == nil) {
		return errors.New("weather: lat and lon must be provided together (or both omitted to clear)")
	}
	if lat != nil && !validWeatherCoords(lat, lon) {
		return errors.New("weather: latitude must be between -90 and 90 and longitude between -180 and 180")
	}
	c.boardMu.Lock()
	updated := c.Board
	if lat == nil {
		updated.Weather = nil
	} else {
		updated.Weather = &WeatherSettings{Lat: lat, Lon: lon}
	}
	err := WriteBoardFile(c.BoardFile, updated)
	if err == nil {
		c.Board = updated
	}
	c.boardMu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBoardFileNotWritable, err)
	}
	return nil
}

// GridDims returns the effective tile grid dimensions (columns, rows):
// the stored board.grid repaired to the valid range, the default 12x12
// when absent (per axis). Safe to read while the board mutates.
func (c *Config) GridDims() (int, int) {
	c.boardMu.RLock()
	defer c.boardMu.RUnlock()
	return c.Board.Grid.effective()
}

// Load reads configuration from the environment. A missing, empty,
// unreadable, or directory board file is tolerated as an empty board (the
// file is optional); a malformed board file is an error.
func Load() (*Config, error) {
	port := env("PORT", "3000")
	if _, err := strconv.Atoi(port); err != nil {
		return nil, fmt.Errorf("PORT %q is not a valid port", port)
	}

	cfg := &Config{
		Port:    port,
		HAURL:   env("HOMEASSISTANT_URL", ""),
		HAToken: env("HOMEASSISTANT_TOKEN", ""),

		HermesBaseURL:    env("HERMES_BASE_URL", ""),
		HermesChatPath:   env("HERMES_CHAT_PATH", "/chat/completions"),
		HermesAuthHeader: env("HERMES_AUTH_HEADER", "Authorization"),
		HermesAuthValue:  env("HERMES_AUTH_VALUE", ""),

		PushToken: env("HERMES_PUSH_TOKEN", ""),

		Google: GoogleConfig{
			Endpoint:           env("GOOGLE_API_ENDPOINT", ""),
			AccessToken:        env("GOOGLE_ACCESS_TOKEN", ""),
			ServiceAccountFile: env("GOOGLE_APPLICATION_CREDENTIALS", ""),
			Domain:             env("GOOGLE_DOMAIN", ""),
			ClientID:           env("GOOGLE_CLIENT_ID", ""),
			ClientSecret:       env("GOOGLE_CLIENT_SECRET", ""),
			RedirectURI:        env("GOOGLE_REDIRECT_URI", ""),
			TokenCache:         env("GOOGLE_TOKEN_CACHE", ""),
		},

		DataDir:   env("DATA_DIR", "./data"),
		BoardFile: env("CONFIG_FILE", "./dashhome.json"),

		WeatherLat: env("WEATHER_LAT", ""),
		WeatherLon: env("WEATHER_LON", ""),
	}

	if cfg.Google.TokenCache == "" {
		cfg.Google.TokenCache = cfg.DataDir + "/google-token.json"
	}

	if err := cfg.loadBoard(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// legacyBoardServices mirrors the retired board file's `services` section
// (the settings screen's service configuration, predating the per-module
// settings sections): one optional group per integrated service. It exists
// only to migrate stored values into their module's settings section on
// load (migrateLegacyServices) — a config written in the old shape loads
// and behaves identically, with no configured value lost.
type legacyBoardServices struct {
	HomeAssistant *legacyHomeAssistant `json:"homeassistant"`
	Google        *legacyGoogle        `json:"google"`
	HermesChat    *legacyHermesChat    `json:"hermes_chat"`
	HermesPush    *legacyHermesPush    `json:"hermes_push"`
}

type legacyHomeAssistant struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

type legacyGoogle struct {
	ServiceAccountFile string `json:"service_account_file"`
	Domain             string `json:"domain"`
	ClientID           string `json:"client_id"`
	ClientSecret       string `json:"client_secret"`
	RedirectURI        string `json:"redirect_uri"`
	TokenCache         string `json:"token_cache"`
	AccessToken        string `json:"access_token"`
	Endpoint           string `json:"endpoint"`
}

type legacyHermesChat struct {
	BaseURL    string `json:"base_url"`
	ChatPath   string `json:"chat_path"`
	AuthHeader string `json:"auth_header"`
	AuthValue  string `json:"auth_value"`
}

type legacyHermesPush struct {
	Token string `json:"token"`
}

// migrateLegacyServices merges the retired `services` section's stored
// values into the per-module settings sections, field by field: a value
// already stored in the new section wins (it was written more recently,
// by the module's settings), and an empty new field adopts the legacy
// value (a UI setting the user saved before the migration). Every
// configured value is preserved in its module's section, where it keeps
// its meaning (the same UI > env > default precedence); the legacy
// section itself is then inert — nothing reads it anymore, and it drops
// from the board file on the next write.
func migrateLegacyServices(b *Board, ls *legacyBoardServices) {
	if ls == nil {
		return
	}
	// created tracks the sections the migration opened (an entirely empty
	// one is pruned again, so a legacy section of blank values leaves no
	// trace on the board surface).
	var createdHA, createdGoogle, createdHermes bool
	if g := ls.HomeAssistant; g != nil {
		createdHA = b.HomeAssistant == nil
		if b.HomeAssistant == nil {
			b.HomeAssistant = &HomeAssistantSettings{}
		}
		if b.HomeAssistant.URL == "" && g.URL != "" {
			b.HomeAssistant.URL = g.URL
		}
		if (b.HomeAssistant.Token == nil || *b.HomeAssistant.Token == "") && g.Token != "" {
			b.HomeAssistant.Token = &g.Token
		}
	}
	if g := ls.Google; g != nil {
		createdGoogle = b.Google == nil
		if b.Google == nil {
			b.Google = &GoogleSettingsBoard{}
		}
		if b.Google.ServiceAccountFile == "" && g.ServiceAccountFile != "" {
			b.Google.ServiceAccountFile = g.ServiceAccountFile
		}
		if b.Google.Domain == "" && g.Domain != "" {
			b.Google.Domain = g.Domain
		}
		if b.Google.ClientID == "" && g.ClientID != "" {
			b.Google.ClientID = g.ClientID
		}
		if (b.Google.ClientSecret == nil || *b.Google.ClientSecret == "") && g.ClientSecret != "" {
			b.Google.ClientSecret = &g.ClientSecret
		}
		if b.Google.RedirectURI == "" && g.RedirectURI != "" {
			b.Google.RedirectURI = g.RedirectURI
		}
		if b.Google.TokenCache == "" && g.TokenCache != "" {
			b.Google.TokenCache = g.TokenCache
		}
		if (b.Google.AccessToken == nil || *b.Google.AccessToken == "") && g.AccessToken != "" {
			b.Google.AccessToken = &g.AccessToken
		}
		if b.Google.Endpoint == "" && g.Endpoint != "" {
			b.Google.Endpoint = g.Endpoint
		}
	}
	if hc := ls.HermesChat; hc != nil {
		createdHermes = b.Hermes == nil
		if b.Hermes == nil {
			b.Hermes = &HermesSettings{}
		}
		if b.Hermes.BaseURL == "" && hc.BaseURL != "" {
			b.Hermes.BaseURL = hc.BaseURL
		}
		if b.Hermes.ChatPath == "" && hc.ChatPath != "" {
			b.Hermes.ChatPath = hc.ChatPath
		}
		if b.Hermes.AuthHeader == "" && hc.AuthHeader != "" {
			b.Hermes.AuthHeader = hc.AuthHeader
		}
		if (b.Hermes.AuthValue == nil || *b.Hermes.AuthValue == "") && hc.AuthValue != "" {
			b.Hermes.AuthValue = &hc.AuthValue
		}
	}
	if hp := ls.HermesPush; hp != nil && hp.Token != "" {
		if b.Hermes == nil {
			createdHermes = true
			b.Hermes = &HermesSettings{}
		}
		if b.Hermes.PushToken == nil || *b.Hermes.PushToken == "" {
			b.Hermes.PushToken = &hp.Token
		}
	}
	if createdHA && b.HomeAssistant != nil && b.HomeAssistant.URL == "" && b.HomeAssistant.Token == nil {
		b.HomeAssistant = nil
	}
	if createdGoogle && b.Google != nil &&
		b.Google.ServiceAccountFile == "" && b.Google.Domain == "" && b.Google.ClientID == "" &&
		b.Google.ClientSecret == nil && b.Google.RedirectURI == "" && b.Google.TokenCache == "" &&
		b.Google.AccessToken == nil && b.Google.Endpoint == "" {
		b.Google = nil
	}
	if createdHermes && b.Hermes != nil &&
		b.Hermes.BaseURL == "" && b.Hermes.ChatPath == "" && b.Hermes.AuthHeader == "" &&
		b.Hermes.AuthValue == nil && b.Hermes.PushToken == nil {
		b.Hermes = nil
	}
}

func (c *Config) loadBoard() error {
	// A directory where the board file should be is treated as "no board
	// file": Docker auto-creates a missing bind-mount source as a directory
	// at the host path, so a configured-but-absent ./dashhome.json reaches
	// the container as a directory at the CONFIG_FILE path.
	if st, err := os.Stat(c.BoardFile); err == nil && st.IsDir() {
		log.Printf("board file %s is a directory; treating it as absent (no board config)", c.BoardFile)
		return nil
	}
	data, err := os.ReadFile(c.BoardFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // optional file: empty board
		}
		// Unreadable (permissions, I/O failure): tolerate like an absent
		// file so the stack stays up; the dashboard simply runs unconfigured.
		log.Printf("board file %s is unreadable (%v); treating it as absent (no board config)", c.BoardFile, err)
		return nil
	}
	if len(data) == 0 {
		return nil
	}
	var b Board
	if err := json.Unmarshal(data, &b); err != nil {
		return fmt.Errorf("parse board file %s: %w", c.BoardFile, err)
	}
	// Migrate the retired services section's stored values into their
	// module's settings section (a board file written before the per-
	// module sections keeps working, with every configured value intact).
	var legacy struct {
		Services *legacyBoardServices `json:"services"`
	}
	if err := json.Unmarshal(data, &legacy); err == nil {
		migrateLegacyServices(&b, legacy.Services)
	}
	c.Board = b
	return nil
}

// CalendarLabel returns the configured label for a calendar ID, or summary
// when no label is configured.
func (c *Config) CalendarLabel(id, summary string) string {
	c.boardMu.RLock()
	defer c.boardMu.RUnlock()
	for _, ref := range c.Board.Calendars {
		if ref.ID == id && ref.Label != "" {
			return ref.Label
		}
	}
	if summary != "" {
		return summary
	}
	return id
}

// HAEmbed returns a copy of the configured embed settings (nil when the
// board does not set ha_embed). Safe to read while the board mutates.
func (c *Config) HAEmbed() *HAEmbed {
	c.boardMu.RLock()
	defer c.boardMu.RUnlock()
	if c.Board.HAEmbed == nil {
		return nil
	}
	e := *c.Board.HAEmbed
	return &e
}

// HAEntityLabel returns the configured label for an entity ID, or the
// friendly name as fallback.
func (c *Config) HAEntityLabel(id, friendlyName string) string {
	c.boardMu.RLock()
	defer c.boardMu.RUnlock()
	if label, ok := c.Board.HALabels[id]; ok && label != "" {
		return label
	}
	if friendlyName != "" {
		return friendlyName
	}
	return id
}

// ImmichSettings returns the effective Immich module settings: the stored
// board.immich repaired to a valid setting (an absent section, or an
// empty address, repairs to the defaults: the home-lab server's address,
// all photos and videos, transcoded media, eight seconds, shuffle on,
// videos on). The address and the API key are resolved on use, so a value
// changed in the settings UI takes effect without a restart. Safe to read
// while the board mutates.
func (c *Config) ImmichSettings() ImmichSettings {
	c.boardMu.RLock()
	defer c.boardMu.RUnlock()
	return normalizeImmich(c.Board.Immich)
}

// normalizeImmich repairs a stored (or provided) settings section to a
// valid one: the address trimmed (an empty address repairs to the
// home-lab default), the API key trimmed (an empty key repairs to
// unset), the source one of the two known values (anything else repairs
// to "all", and the album source repairs to "all" without its album id),
// the album ID kept only for the album source, the media source one of
// the two known values (anything else repairs to the default: transcoded),
// the interval inside the bounds (an out-of-range value repairs to the
// default), the stored shuffle as-is, and the stored videos flag as-is
// (a nil flag repairs to the default on use — ImmichSettings.VideosEnabled).
func normalizeImmich(s *ImmichSettings) ImmichSettings {
	out := ImmichSettings{
		URL:             ImmichDefaultURL,
		Source:          ImmichSourceAll,
		MediaSource:     ImmichMediaSourceTranscoded,
		IntervalSeconds: ImmichIntervalDefault,
		Shuffle:         ImmichShuffleDefault,
	}
	if s == nil {
		return out
	}
	if u := strings.TrimSpace(s.URL); u != "" {
		out.URL = u
	}
	if s.APIKey != nil {
		if k := strings.TrimSpace(*s.APIKey); k != "" {
			out.APIKey = &k
		}
	}
	if s.Source == ImmichSourceAlbum {
		if id := strings.TrimSpace(s.AlbumID); id != "" {
			out.Source = ImmichSourceAlbum
			out.AlbumID = id
		}
	}
	if s.MediaSource == ImmichMediaSourceOriginal || s.MediaSource == ImmichMediaSourceTranscoded {
		out.MediaSource = s.MediaSource
	}
	if n := s.IntervalSeconds; n >= ImmichIntervalMin && n <= ImmichIntervalMax {
		out.IntervalSeconds = n
	}
	out.Shuffle = s.Shuffle
	out.Videos = s.Videos
	return out
}

// ImmichVideosDefault is the slideshow's videos default: on (the deck
// mixes the source's photos and videos).
const ImmichVideosDefault = true

// VideosEnabled reports the effective videos setting: the stored flag as
// given, the default (on) when none is stored.
func (s ImmichSettings) VideosEnabled() bool {
	if s.Videos == nil {
		return ImmichVideosDefault
	}
	return *s.Videos
}

// ValidateRefreshSeconds reports whether n is a sane UI polling interval.
func ValidateRefreshSeconds(n int) error {
	if n < RefreshSecondsMin || n > RefreshSecondsMax {
		return fmt.Errorf("refresh_seconds must be between %d and %d", RefreshSecondsMin, RefreshSecondsMax)
	}
	return nil
}

// SetRefreshSeconds validates n, persists the whole board to the board file,
// and updates the in-memory board only after the write succeeds, so a failed
// write leaves the running config (and the file) unchanged. A persistence
// failure is wrapped in ErrBoardFileNotWritable (a storage error, distinct
// from a bad n).
func (c *Config) SetRefreshSeconds(n int) error {
	if err := ValidateRefreshSeconds(n); err != nil {
		return err
	}
	if c.BoardFile == "" {
		return ErrNoBoardFile
	}
	c.boardMu.Lock()
	updated := c.Board
	updated.RefreshSeconds = n
	err := WriteBoardFile(c.BoardFile, updated)
	if err == nil {
		c.Board = updated
	}
	c.boardMu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBoardFileNotWritable, err)
	}
	return nil
}

// SetHomeAssistant persists the Home Assistant module's connection
// settings (board.home_assistant): the server base URL (an empty value
// clears the UI value, back to the environment fallback) and the access
// token (a set/clear field like the Immich API key: nil or omitted keeps
// the stored token, "" clears it, a non-empty value sets it). A save is a
// complete statement of the section, the token excepted. Mirrors
// SetImmich: the in-memory board is updated only after the write
// succeeds, and a persistence failure is wrapped in ErrBoardFileNotWritable
// (an absent board file path is ErrNoBoardFile).
func (c *Config) SetHomeAssistant(s HomeAssistantSettings) error {
	if c.BoardFile == "" {
		return ErrNoBoardFile
	}
	c.boardMu.Lock()
	updated := c.Board
	stored := HomeAssistantSettings{URL: strings.TrimSpace(s.URL)}
	// A token omitted from the save keeps the stored one.
	if s.Token == nil {
		if cur := updated.HomeAssistant; cur != nil {
			stored.Token = cur.Token
		}
	} else if tok := secretString(s.Token); tok != nil {
		stored.Token = tok
	}
	updated.HomeAssistant = &stored
	err := WriteBoardFile(c.BoardFile, updated)
	if err == nil {
		c.Board = updated
	}
	c.boardMu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBoardFileNotWritable, err)
	}
	return nil
}

// SetGoogle persists the Calendar module's Google credential settings
// (board.google): every field as stored (an empty value clears the UI
// value, back to the environment fallback), the client secret and the
// static access token as set/clear fields (nil or omitted keeps the stored
// value, "" clears it, a non-empty value sets it). A save is a complete
// statement of the section, the secrets excepted. Mirrors SetImmich: the
// in-memory board is updated only after the write succeeds, and a
// persistence failure is wrapped in ErrBoardFileNotWritable (an absent
// board file path is ErrNoBoardFile).
func (c *Config) SetGoogle(s GoogleSettingsBoard) error {
	if c.BoardFile == "" {
		return ErrNoBoardFile
	}
	c.boardMu.Lock()
	updated := c.Board
	stored := GoogleSettingsBoard{
		ServiceAccountFile: strings.TrimSpace(s.ServiceAccountFile),
		Domain:             strings.TrimSpace(s.Domain),
		ClientID:           strings.TrimSpace(s.ClientID),
		RedirectURI:        strings.TrimSpace(s.RedirectURI),
		TokenCache:         strings.TrimSpace(s.TokenCache),
		Endpoint:           strings.TrimSpace(s.Endpoint),
	}
	// The secrets omitted from the save keep the stored ones.
	if s.ClientSecret == nil {
		if cur := updated.Google; cur != nil {
			stored.ClientSecret = cur.ClientSecret
		}
	} else if cs := secretString(s.ClientSecret); cs != nil {
		stored.ClientSecret = cs
	}
	if s.AccessToken == nil {
		if cur := updated.Google; cur != nil {
			stored.AccessToken = cur.AccessToken
		}
	} else if at := secretString(s.AccessToken); at != nil {
		stored.AccessToken = at
	}
	updated.Google = &stored
	err := WriteBoardFile(c.BoardFile, updated)
	if err == nil {
		c.Board = updated
	}
	c.boardMu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBoardFileNotWritable, err)
	}
	return nil
}

// SetHermes persists the Hermes module's connection settings
// (board.hermes): the chat connection fields (an empty value clears the UI
// value, back to the environment fallback) and the auth value and push
// token as set/clear fields (nil or omitted keeps the stored value, ""
// clears it, a non-empty value sets it). A save is a complete statement of
// the section, the secrets excepted. Mirrors SetImmich: the in-memory
// board is updated only after the write succeeds, and a persistence
// failure is wrapped in ErrBoardFileNotWritable (an absent board file
// path is ErrNoBoardFile).
func (c *Config) SetHermes(s HermesSettings) error {
	if c.BoardFile == "" {
		return ErrNoBoardFile
	}
	c.boardMu.Lock()
	updated := c.Board
	stored := HermesSettings{
		BaseURL:    strings.TrimSpace(s.BaseURL),
		ChatPath:   strings.TrimSpace(s.ChatPath),
		AuthHeader: strings.TrimSpace(s.AuthHeader),
	}
	// The secrets omitted from the save keep the stored values.
	if s.AuthValue == nil {
		if cur := updated.Hermes; cur != nil {
			stored.AuthValue = cur.AuthValue
		}
	} else if av := secretString(s.AuthValue); av != nil {
		stored.AuthValue = av
	}
	if s.PushToken == nil {
		if cur := updated.Hermes; cur != nil {
			stored.PushToken = cur.PushToken
		}
	} else if pt := secretString(s.PushToken); pt != nil {
		stored.PushToken = pt
	}
	updated.Hermes = &stored
	err := WriteBoardFile(c.BoardFile, updated)
	if err == nil {
		c.Board = updated
	}
	c.boardMu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBoardFileNotWritable, err)
	}
	return nil
}

// secretString normalizes one set/clear secret field for a complete-section
// save: nil keeps the stored value (returns nil), an empty or
// whitespace-only value clears it (returns nil), and a non-empty value is
// stored trimmed.
func secretString(v *string) *string {
	if v == nil {
		return nil
	}
	if t := strings.TrimSpace(*v); t != "" {
		return &t
	}
	return nil
}


// defaultViewSizes returns the default per-tile sizes: every view at the
// default step ("m").
func defaultViewSizes() map[string]string {
	sizes := make(map[string]string, len(viewIDs))
	for _, id := range viewIDs {
		sizes[id] = ViewSizeMedium
	}
	return sizes
}

// DefaultViews returns the default tile layout: all four views in the
// original board order, none hidden, month-grid calendar, every tile at
// the default size, no HA tiles, no explicit geometry (auto placement).
// Absent configuration behaves exactly like this.
func DefaultViews() Views {
	order := make([]string, len(viewIDs))
	copy(order, viewIDs)
	return Views{
		Order:        order,
		Hidden:       []string{},
		CalendarMode: CalendarModeMonth,
		Sizes:        defaultViewSizes(),
		Geometry:     map[string]*TileGeometry{},
		HATiles:      []HABoardTile{},
	}
}

// isHATileID reports whether id is a well-formed Home Assistant tile ID:
// "ha-" plus 1-16 lowercase alphanumeric characters.
func isHATileID(id string) bool {
	if !strings.HasPrefix(id, HATileIDPrefix) {
		return false
	}
	suffix := id[len(HATileIDPrefix):]
	if suffix == "" || len(suffix) > haTileIDSuffixBound {
		return false
	}
	for _, r := range suffix {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

func isHATileKind(kind string) bool {
	return kind == HATileButton || kind == HATileVisual
}

// nextHATileID returns the next free Home Assistant tile ID (ha-1, ha-2,
// ...): the smallest "ha-" + n not already in the list. The same
// first-free rule the clients use when adding a tile (pinned by the
// shared board-layout vectors in frontend/test-fixtures/board-layout/ha-tiles.json).
func nextHATileID(tiles []HABoardTile) string {
	used := make(map[string]bool, len(tiles))
	for _, t := range tiles {
		used[t.ID] = true
	}
	for n := 1; ; n++ {
		id := HATileIDPrefix + strconv.Itoa(n)
		if !used[id] {
			return id
		}
	}
}

func isValidHATile(t HABoardTile) bool {
	return isHATileID(t.ID) && t.Entity != "" && isHATileKind(t.Kind)
}

// tileIDs returns the board's tile IDs: the four view IDs first, then the
// Home Assistant tile IDs in list order.
func tileIDs(haTiles []HABoardTile) []string {
	ids := make([]string, 0, len(viewIDs)+len(haTiles))
	ids = append(ids, viewIDs...)
	for _, t := range haTiles {
		ids = append(ids, t.ID)
	}
	return ids
}

func tileIDSet(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

// normalizeHATiles repairs a stored HA tile list: invalid entries (bad ID
// shape, empty entity, unknown kind) are dropped, and duplicates keep the
// first occurrence. The result is always a valid (possibly empty) list.
func normalizeHATiles(raw []HABoardTile) []HABoardTile {
	out := []HABoardTile{}
	seen := make(map[string]bool, len(raw))
	for _, t := range raw {
		if !isValidHATile(t) || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		out = append(out, t)
	}
	return out
}

// validGeometry reports whether g is an in-bounds grid placement on the
// cols x rows grid (the board's effective grid dimensions).
func validGeometry(g *TileGeometry, cols, rows int) bool {
	if g == nil {
		return false
	}
	if g.W <= 0 || g.H <= 0 || g.X < 1 || g.Y < 1 {
		return false
	}
	if g.W > cols || g.H > rows {
		return false
	}
	if g.X > cols-g.W+1 {
		return false
	}
	if g.Y > rows-g.H+1 {
		return false
	}
	return true
}

func geometryOverlaps(a, b *TileGeometry) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// normalizeGeometry repairs the stored placements: an entry is kept only
// for a known tile ID, in bounds on the cols x rows grid, and
// non-overlapping with the entries kept before it (processed in board
// order). A dropped entry leaves the tile auto-placed — exactly the tile's
// no-geometry behavior. The result is always a valid, non-overlapping
// layout.
func normalizeGeometry(geo map[string]*TileGeometry, order []string, known map[string]bool, cols, rows int) map[string]*TileGeometry {
	out := map[string]*TileGeometry{}
	kept := make([]*TileGeometry, 0, len(order))
	for _, id := range order {
		if !known[id] {
			continue
		}
		g, ok := geo[id]
		if !ok || !validGeometry(g, cols, rows) {
			continue
		}
		p := *g
		clash := false
		for _, k := range kept {
			if geometryOverlaps(&p, k) {
				clash = true
				break
			}
		}
		if clash {
			continue
		}
		out[id] = &p
		kept = append(kept, &p)
	}
	return out
}

// ViewConfig returns the effective tile layout: defaults filled in and
// stored values repaired (the board file is a freehand-editable config
// surface), so the result is always usable — order is a permutation of the
// board tile IDs (the four view IDs plus the HA tile IDs), hidden holds
// only known IDs, calendar_mode is "month" or "schedule", sizes holds a
// valid step for every tile ID, geometry holds only in-bounds
// non-overlapping placements on the effective grid (a repaired entry falls
// back to auto placement), and ha_tiles holds only valid entries with
// distinct IDs. Safe to read while the board mutates.
func (c *Config) ViewConfig() Views {
	c.boardMu.RLock()
	defer c.boardMu.RUnlock()
	cols, rows := c.Board.Grid.effective()
	return normalizeViews(c.Board.Views, cols, rows)
}

// SetViews applies the provided tile-layout fields (nil = keep the
// current effective value), validates them, persists the whole board to
// the board file, and updates the in-memory board only after the write
// succeeds, so a failed write leaves the running config (and the file)
// unchanged. The sizes argument is a per-tile map of the entries to
// change (tile ID to size step); entries it omits keep their current size.
// The geometry argument is a per-tile map of the placements to change
// (a nil entry clears the tile's geometry, back to auto placement); tiles
// it omits keep their current placement. The haTiles argument replaces
// the Home Assistant tile list. Overlapping placements are not a write
// error: normalization repairs them to a valid board (the offending tile
// falls back to auto placement). Mirrors SetRefreshSeconds: a validation
// error is returned as-is, and a persistence failure is wrapped in
// ErrBoardFileNotWritable (an absent board file path is ErrNoBoardFile).
func (c *Config) SetViews(order, hidden *[]string, mode *string, sizes *map[string]string, geometry *map[string]*TileGeometry, haTiles *[]HABoardTile) error {
	cols, rows := c.BoardSnapshot().Grid.effective()
	// Validation runs against the prospective tile ID set: the incoming
	// HA tiles when provided, the currently effective ones otherwise.
	var effHA []HABoardTile
	if haTiles != nil {
		effHA = normalizeHATiles(*haTiles)
		if err := checkHATiles(*haTiles); err != nil {
			return err
		}
	} else {
		effHA = normalizeViews(c.BoardSnapshot().Views, cols, rows).HATiles
	}
	ids := tileIDSet(tileIDs(effHA))
	if order != nil {
		if err := checkViewOrder(*order, ids); err != nil {
			return err
		}
	}
	if hidden != nil {
		if err := checkViewHidden(*hidden, ids); err != nil {
			return err
		}
	}
	if mode != nil {
		if err := checkViewMode(*mode); err != nil {
			return err
		}
	}
	if sizes != nil {
		if err := checkViewSizes(*sizes, ids); err != nil {
			return err
		}
	}
	if geometry != nil {
		if err := checkGeometry(*geometry, ids, cols, rows); err != nil {
			return err
		}
	}
	if c.BoardFile == "" {
		return ErrNoBoardFile
	}
	c.boardMu.Lock()
	views := normalizeViews(c.Board.Views, cols, rows)
	if haTiles != nil {
		views.HATiles = append([]HABoardTile{}, (*haTiles)...) // definitions replaced
	}
	if order != nil {
		views.Order = append([]string{}, *order...)
	}
	if hidden != nil {
		views.Hidden = append([]string{}, *hidden...)
	}
	if mode != nil {
		views.CalendarMode = *mode
	}
	if sizes != nil {
		for id, size := range *sizes {
			views.Sizes[id] = size
		}
	}
	if geometry != nil {
		if views.Geometry == nil {
			views.Geometry = map[string]*TileGeometry{}
		}
		for id, g := range *geometry {
			if g == nil {
				delete(views.Geometry, id) // nil clears the tile's geometry
				continue
			}
			views.Geometry[id] = g
		}
	}
	updated := c.Board
	// Final normalization over the finished layout: repairs order/hidden/
	// sizes to the final tile set and drops out-of-bounds or overlapping
	// placements (their tiles fall back to auto placement).
	final := normalizeViews(&views, cols, rows)
	updated.Views = &final
	err := WriteBoardFile(c.BoardFile, updated)
	if err == nil {
		c.Board = updated
	}
	c.boardMu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBoardFileNotWritable, err)
	}
	return nil
}

// checkViewOrder reports whether order is a permutation of the board's
// tile IDs (the four view IDs plus the HA tile IDs; every tile exactly
// once, no others).
func checkViewOrder(order []string, ids map[string]bool) error {
	if len(order) != len(ids) {
		return fmt.Errorf("views.order must list each board tile ID (the four view IDs plus every views.ha_tiles id) exactly once")
	}
	seen := make(map[string]bool, len(order))
	for _, id := range order {
		if !ids[id] || seen[id] {
			return fmt.Errorf("views.order must be a permutation of the board tile IDs (the four view IDs plus every views.ha_tiles id)")
		}
		seen[id] = true
	}
	return nil
}

// checkViewHidden reports whether hidden is a set of distinct known board
// tile IDs (empty is valid: everything visible).
func checkViewHidden(hidden []string, ids map[string]bool) error {
	seen := make(map[string]bool, len(hidden))
	for _, id := range hidden {
		if !ids[id] || seen[id] {
			return fmt.Errorf("views.hidden may only contain distinct board tile IDs (the four view IDs and the views.ha_tiles ids)")
		}
		seen[id] = true
	}
	return nil
}

// checkViewMode reports whether mode is a supported Calendar render mode.
func checkViewMode(mode string) error {
	if mode != CalendarModeMonth && mode != CalendarModeSchedule {
		return fmt.Errorf("views.calendar_mode must be %q or %q", CalendarModeMonth, CalendarModeSchedule)
	}
	return nil
}

func isViewSize(size string) bool {
	for _, s := range viewSizes {
		if size == s {
			return true
		}
	}
	return false
}

// checkViewSizes reports whether sizes is a per-tile map of known board
// tile IDs to valid size steps (an empty map is valid: it changes
// nothing).
func checkViewSizes(sizes map[string]string, ids map[string]bool) error {
	for id, size := range sizes {
		if !ids[id] {
			return fmt.Errorf("views.sizes keys may only be board tile IDs (the four view IDs or a views.ha_tiles id)")
		}
		if !isViewSize(size) {
			return fmt.Errorf("views.sizes.%s must be one of s, m, l, xl", id)
		}
	}
	return nil
}

// checkHATiles reports whether tiles is a valid Home Assistant tile list:
// each entry needs a well-formed "ha-"-prefixed ID, a non-empty entity, a
// supported kind, and IDs must be distinct.
func checkHATiles(tiles []HABoardTile) error {
	seen := make(map[string]bool, len(tiles))
	for _, t := range tiles {
		if !isHATileID(t.ID) {
			return fmt.Errorf("views.ha_tiles ids must be %q followed by 1-16 lowercase alphanumeric characters (e.g. ha-1)", HATileIDPrefix)
		}
		if t.Entity == "" {
			return fmt.Errorf("views.ha_tiles entry %s: entity is required", t.ID)
		}
		if !isHATileKind(t.Kind) {
			return fmt.Errorf("views.ha_tiles entry %s: kind must be %q or %q", t.ID, HATileButton, HATileVisual)
		}
		if seen[t.ID] {
			return fmt.Errorf("views.ha_tiles ids must be distinct (duplicate %s)", t.ID)
		}
		seen[t.ID] = true
	}
	return nil
}

// checkGeometry reports whether geometry is a per-tile map of known board
// tile IDs to in-bounds placements on the cols x rows grid (a nil value is
// valid: it clears the tile's geometry; an empty map is valid: it changes
// nothing). Overlaps are not a write error — normalization repairs them.
func checkGeometry(geometry map[string]*TileGeometry, ids map[string]bool, cols, rows int) error {
	for id, g := range geometry {
		if !ids[id] {
			return fmt.Errorf("views.geometry keys may only be board tile IDs (the four view IDs or a views.ha_tiles id)")
		}
		if g == nil {
			continue
		}
		if !validGeometry(g, cols, rows) {
			return fmt.Errorf("views.geometry.%s must be {x, y, w, h} within the board's %dx%d grid (1 <= w <= %d, 1 <= x <= %d-w+1, 1 <= h <= %d, 1 <= y <= %d-h+1)", id, cols, rows, cols, cols, rows, rows)
		}
	}
	return nil
}

// normalizeViews fills in defaults and repairs stored values on the
// cols x rows grid: ha_tiles keeps only valid entries with distinct IDs,
// order becomes a permutation of the board tile IDs (the four view IDs
// plus the HA tile IDs; known IDs in stored order first, missing IDs
// appended in default order), hidden keeps only known distinct IDs,
// calendar_mode falls back to "month", sizes becomes a complete map of
// every board tile ID to a valid step (unknown keys dropped, absent or
// invalid values fall back to the default step "m"), and geometry keeps
// only in-bounds, non-overlapping placements for known tiles (processed in
// board order; a dropped entry leaves the tile auto-placed).
func normalizeViews(v *Views, cols, rows int) Views {
	out := DefaultViews()
	if v == nil {
		return out
	}
	haTiles := normalizeHATiles(v.HATiles)
	ids := tileIDs(haTiles)
	known := tileIDSet(ids)

	order := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range v.Order {
		if known[id] && !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	for _, id := range ids {
		if !seen[id] {
			order = append(order, id)
		}
	}
	out.Order = order
	out.Hidden = []string{}
	seenH := make(map[string]bool, len(v.Hidden))
	for _, id := range v.Hidden {
		if known[id] && !seenH[id] {
			out.Hidden = append(out.Hidden, id)
			seenH[id] = true
		}
	}
	if v.CalendarMode == CalendarModeSchedule {
		out.CalendarMode = CalendarModeSchedule
	}
	out.Sizes = defaultViewSizes()
	for _, t := range haTiles {
		out.Sizes[t.ID] = ViewSizeMedium
	}
	for id, size := range v.Sizes {
		if known[id] && isViewSize(size) {
			out.Sizes[id] = size
		}
	}
	out.Geometry = normalizeGeometry(v.Geometry, order, known, cols, rows)
	out.HATiles = haTiles
	return out
}

// WriteBoardFile writes b to path as indented JSON. The write is atomic
// (unique temp file in the same directory + rename); a missing parent
// directory is created. The existing file's permissions are preserved; a
// new file is created with 0644. A target that is a file bind mount
// (Docker mounting ./dashhome.json into the container) cannot be replaced
// by rename (EBUSY/EXDEV), so the file is then written in place, which
// propagates to the host through the read-write mount.
func WriteBoardFile(path string, b Board) error {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return fmt.Errorf("encode board: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create board directory %s: %w", dir, err)
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat board file %s: %w", path, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp.*")
	if err != nil {
		return fmt.Errorf("create temp board file: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	if err := tmp.Chmod(mode); err != nil {
		return fmt.Errorf("set board file mode %s: %w", path, err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write board file %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp board file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		if errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.EXDEV) {
			return writeBoardFileInPlace(path, data)
		}
		return fmt.Errorf("replace board file %s: %w", path, err)
	}
	return nil
}

// writeBoardFileInPlace rewrites an existing board file in place
// (truncate, write, sync) preserving its mode: a file bind mount cannot be
// replaced by rename, but truncating the mounted file itself propagates to
// the host through the read-write mount.
func writeBoardFileInPlace(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return fmt.Errorf("write board file %s: %w", path, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write board file %s: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("write board file %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close board file %s: %w", path, err)
	}
	return nil
}

// HAFilter returns the configured entity set. A nil slice means "all".
func (c *Config) HAFilter() []string {
	c.boardMu.RLock()
	defer c.boardMu.RUnlock()
	if len(c.Board.HAEntityIDs) == 0 {
		return nil
	}
	out := make([]string, len(c.Board.HAEntityIDs))
	copy(out, c.Board.HAEntityIDs)
	return out
}

// CalendarFilter returns the configured calendar IDs, deduplicated (first
// occurrence wins), in configured order. A nil slice means "all visible
// calendars".
func (c *Config) CalendarFilter() []string {
	c.boardMu.RLock()
	defer c.boardMu.RUnlock()
	if len(c.Board.Calendars) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(c.Board.Calendars))
	out := make([]string, 0, len(c.Board.Calendars))
	for _, ref := range c.Board.Calendars {
		if ref.ID != "" && !seen[ref.ID] {
			seen[ref.ID] = true
			out = append(out, ref.ID)
		}
	}
	return out
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
