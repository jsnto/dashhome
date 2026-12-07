// Package api wires the dashhome HTTP API: calendar, Home Assistant,
// Hermes chat and Hermes markdown pushes.
package api

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/jsnto/dashhome/backend/calendar"
	"github.com/jsnto/dashhome/backend/config"
	"github.com/jsnto/dashhome/backend/ha"
	"github.com/jsnto/dashhome/backend/hermes"
	"github.com/jsnto/dashhome/backend/immich"
	"github.com/jsnto/dashhome/backend/store"
)

// GoogleAPI is the surface of the Google client the API needs. The
// production implementation is *calendar.Provider (settings resolve on
// use); a built *calendar.GoogleClient satisfies it too.
type GoogleAPI interface {
	calendar.Client
	// Configured reports whether the effective settings select a
	// credential mode (a nil *Provider or unconfigured settings: false).
	Configured() bool
	// BuildErr reports the last build failure of the effective settings
	// (an unreadable service-account key, a missing OAuth redirect URI).
	BuildErr() error
	Mode() calendar.Mode
	HasToken() bool
	LoginURL() string
	Callback(ctx context.Context, code string) error
}

// ImmichClient is the surface of the Immich client the API needs: the
// album list (the module settings' album picker), the slideshow's slide
// list (the module's page and dashboard-home widget), one image's bytes
// (the backend image route's upstream call in the original media
// source), one asset's pre-generated preview JPEG (the image route's
// upstream call in the transcoded media source), one asset's original
// file streamed to a temp file (the backend video route's upstream call
// in the original media source — streamed, so a large video original
// never sits in memory), and one asset's pre-generated playback MP4
// opened for streaming with the browser's Range header (the video
// route's upstream call in the transcoded media source — the file never
// touches the board).
// The production implementation is *immich.Client (the server settings
// resolve on use, so a settings change takes effect without a restart).
type ImmichClient interface {
	Albums(ctx context.Context) ([]immich.Album, error)
	Slides(ctx context.Context, albumID string, limit int, includeVideos bool) ([]immich.Slide, immich.Dropped, error)
	Image(ctx context.Context, id string) (string, []byte, error)
	ImagePreview(ctx context.Context, id string) (string, []byte, error)
	DownloadOriginal(ctx context.Context, id string) (string, *os.File, error)
	OpenPlayback(ctx context.Context, id, rangeHeader string) (int, string, int64, string, io.ReadCloser, error)
}

// Server holds the dependencies of every handler.
type Server struct {
	cfg    *config.Config
	google GoogleAPI           // nil = not configured
	ha     ha.StatesClient     // nil = not configured
	haSvc  ha.ServiceCaller    // nil = not configured (button-tile action path)
	haDash ha.DashboardsClient // nil = not configured
	hermes hermes.Chatter      // nil = not configured
	immich ImmichClient        // nil = not configured
	pushes store.PushStore

	// The video route's background preparations (the preload worker: a
	// per-asset single-flight download + transcode that produces the
	// per-asset cache file while the slide's response streams the
	// growing output — see immichVideo). The map is guarded by
	// videoPrepMu; videoWork bounds the concurrent preparations (the
	// transcode saturates the CPU; queued work gives up after a
	// deadline rather than starving the active slide).
	videoPrepMu sync.Mutex
	videoPreps  map[string]*videoPrep
	videoWork   chan struct{}

	// The per-asset as-is memo: an asset probed as the browser-decodable
	// native subset (H.264 in an MP4 container) is never cached (the
	// route's passthrough contract — the original streams, no permanent
	// copy). The memo (guarded by asIsMu) remembers the probe so a
	// second view of the asset goes straight to the on-demand stream
	// instead of paying the preparation's download again.
	asIsMu   sync.Mutex
	asIsMemo map[string]bool
}

// NewServer builds a Server. All dependencies may be nil (unconfigured).
func NewServer(cfg *config.Config, google GoogleAPI, haClient ha.StatesClient, haSvc ha.ServiceCaller, haDash ha.DashboardsClient, hermesClient hermes.Chatter, pushes store.PushStore, immichClient ImmichClient) *Server {
	return &Server{
		cfg:        cfg,
		google:     google,
		ha:         haClient,
		haSvc:      haSvc,
		haDash:     haDash,
		hermes:     hermesClient,
		pushes:     pushes,
		immich:     immichClient,
		videoPreps: map[string]*videoPrep{},
		videoWork:  make(chan struct{}, videoWorkSlots),
		asIsMemo:   map[string]bool{},
	}
}

// Engine builds the gin engine with all routes.
func (s *Server) Engine() *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())

	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })

	api := r.Group("/api")
	api.GET("/config", s.getConfig)
	api.PUT("/config/refresh", s.putConfigRefresh)
	api.PUT("/config/grid", s.putConfigGrid)
	api.PUT("/config/views", s.putConfigViews)
	api.PUT("/config/modules", s.putConfigModules)
	api.PUT("/config/calendars", s.putConfigCalendars)
	api.PUT("/config/ha-embed", s.putConfigHAAEmbed)
	api.PUT("/config/home-assistant", s.putConfigHomeAssistant)
	api.PUT("/config/google", s.putConfigGoogle)
	api.PUT("/config/hermes", s.putConfigHermes)
	api.PUT("/config/immich", s.putConfigImmich)
	api.GET("/calendars", s.listCalendars)
	api.GET("/events", s.listEvents)
	api.GET("/ha/entities", s.haEntities)
	api.POST("/ha/service", s.haServiceCall)
	api.GET("/ha/embed-url", s.haEmbedURL)
	api.GET("/ha/dashboards", s.haDashboards)
	// Exact-match route for the default dashboard without a trailing slash
	// (gin does not 301 the no-slash variant to the wildcard route).
	api.GET("/ha/dashboard", s.haDashboardConfig)
	api.GET("/ha/dashboard/*path", s.haDashboardConfig)
	api.POST("/hermes/chat", s.hermesChat)
	api.POST("/hermes/push", s.hermesPush)
	api.GET("/hermes/pushes", s.listPushes)
	api.GET("/hermes/pushes/latest", s.latestPush)
	api.GET("/hermes/pushes/:id", s.getPush)
	api.GET("/immich/albums", s.immichAlbums)
	api.GET("/immich/slideshow", s.immichSlideshow)
	api.GET("/immich/image/:id", s.immichImage)
	api.GET("/immich/video/:id", s.immichVideo)
	if s.google != nil {
		api.GET("/auth/google/login", s.googleLogin)
		api.GET("/auth/google/callback", s.googleCallback)
	}
	// The startup crash-recovery sweep, before the first route serves.
	s.cleanOrphanedTranscodeTemps()
	return r
}

// cleanOrphanedTranscodeTemps is the startup crash-recovery sweep of
// the transcode cache dir: it removes the temp files a dead process
// left behind — the background preparation's .videoprep-*.part
// growing file (removed only by the prep's own completion paths, so a
// process death mid-prep orphans it) and the on-demand .transcode-*.tmp
// temps (image and video). Anything matching is orphaned by
// definition — the just-started process owns no in-flight temps — and
// the published cache entries (.mp4/.jpg) never match the temp
// patterns. It runs once at startup (the end of Engine, before any
// route serves); an unreadable dir or a failed remove is logged and
// ignored — the cleanup must never fail startup.
func (s *Server) cleanOrphanedTranscodeTemps() {
	dir := filepath.Join(s.cfg.DataDir, "immich-transcode")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("immich: orphaned temp cleanup: read %s: %v (ignored)", dir, err)
		}
		return
	}
	var n int
	var freed int64
	for _, e := range entries {
		name := e.Name()
		temp := (strings.HasPrefix(name, ".transcode-") && strings.HasSuffix(name, ".tmp")) ||
			(strings.HasPrefix(name, ".videoprep-") && strings.HasSuffix(name, ".part"))
		if !temp || e.IsDir() {
			continue
		}
		if st, err := e.Info(); err == nil {
			freed += st.Size()
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			log.Printf("immich: orphaned temp cleanup: remove %s: %v (ignored)", name, err)
			continue
		}
		n++
	}
	if n > 0 {
		log.Printf("immich: removed %d orphaned transcode temp file(s) at startup, freeing %d bytes", n, freed)
	}
}

// --- helpers -----------------------------------------------------------

func fail(c *gin.Context, status int, code, detail string) {
	body := gin.H{"error": code}
	if detail != "" {
		body["detail"] = detail
	}
	c.JSON(status, body)
}

// requireGoogle fails the request (and reports false) when Google Calendar
// is not configured, its credentials fail to build, or it is not
// authorized yet.
func (s *Server) requireGoogle(c *gin.Context) bool {
	if s.google == nil || !s.google.Configured() {
		fail(c, http.StatusServiceUnavailable, "google_not_configured",
			"set Google Calendar credentials (service account key, OAuth client credentials, or a static access token) in the settings UI or .env")
		return false
	}
	if !s.google.HasToken() {
		if err := s.google.BuildErr(); err != nil {
			fail(c, http.StatusServiceUnavailable, "google_unavailable", err.Error())
			return false
		}
		fail(c, http.StatusServiceUnavailable, "google_login_required",
			"visit "+s.google.LoginURL()+" to authorize dashhome")
		return false
	}
	return true
}

// --- /api/config -------------------------------------------------------

// boardJSON is the board as the config endpoints expose it: the stored
// board with its views normalized (defaults filled in), so clients can rely
// on board.views being a complete, valid layout even when the board file
// sets no views at all. The modules' connection settings are masked the
// same way the Immich API key is: each section's secret fields are blanked
// (reporting only the <field>_set booleans), so a secret value never rides
// the board surface.
func (s *Server) boardJSON() config.Board {
	board := s.cfg.BoardSnapshot()
	views := s.cfg.ViewConfig()
	board.Views = &views
	if board.HomeAssistant != nil {
		ha := *board.HomeAssistant
		tok := ""
		if ha.Token != nil {
			tok = strings.TrimSpace(*ha.Token)
		}
		ha.TokenSet = tok != ""
		ha.Token = nil
		board.HomeAssistant = &ha
	}
	if board.Google != nil {
		g := *board.Google
		cs := ""
		if g.ClientSecret != nil {
			cs = strings.TrimSpace(*g.ClientSecret)
		}
		g.ClientSecretSet = cs != ""
		g.ClientSecret = nil
		at := ""
		if g.AccessToken != nil {
			at = strings.TrimSpace(*g.AccessToken)
		}
		g.AccessTokenSet = at != ""
		g.AccessToken = nil
		board.Google = &g
	}
	if board.Hermes != nil {
		h := *board.Hermes
		av := ""
		if h.AuthValue != nil {
			av = strings.TrimSpace(*h.AuthValue)
		}
		h.AuthValueSet = av != ""
		h.AuthValue = nil
		pt := ""
		if h.PushToken != nil {
			pt = strings.TrimSpace(*h.PushToken)
		}
		h.PushTokenSet = pt != ""
		h.PushToken = nil
		board.Hermes = &h
	}
	if board.Immich != nil {
		imm := *board.Immich
		key := ""
		if imm.APIKey != nil {
			key = strings.TrimSpace(*imm.APIKey)
		}
		imm.APIKeySet = key != ""
		imm.APIKey = nil
		board.Immich = &imm
	}
	return board
}

// integrationsJSON is the per-integration status of GET /api/config (and
// the module-settings save answers): booleans and the Google login state
// only — no secret values.
func (s *Server) integrationsJSON() gin.H {
	google := gin.H{"configured": false}
	if s.google != nil && s.google.Configured() {
		loginURL := s.google.LoginURL()
		google = gin.H{
			"configured":     true,
			"mode":           string(s.google.Mode()),
			"login_required": loginURL != "",
			"login_url":      loginURL,
		}
	}
	return gin.H{
		"homeassistant": s.cfg.HAConfigured(),
		"google":        google,
		"hermes_chat":   s.cfg.HermesConfigured(),
		"hermes_push":   s.cfg.PushConfigured(),
		"immich":        s.cfg.ImmichConfigured(),
	}
}

func (s *Server) getConfig(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"board":        s.boardJSON(),
		"integrations": s.integrationsJSON(),
	})
}

// putConfigRefresh persists the UI polling interval (board.refresh_seconds)
// to the board file. Same exposure as GET /api/config: the dashboard itself
// has no login; the board file is deliberately a non-secret config surface.
func (s *Server) putConfigRefresh(c *gin.Context) {
	var req struct {
		RefreshSeconds *int `json:"refresh_seconds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request", "body must be JSON {\"refresh_seconds\": n}")
		return
	}
	if req.RefreshSeconds == nil {
		fail(c, http.StatusBadRequest, "bad_request", "refresh_seconds is required")
		return
	}
	if err := s.cfg.SetRefreshSeconds(*req.RefreshSeconds); err != nil {
		status := http.StatusBadRequest
		code := "bad_refresh_seconds"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"board": s.boardJSON()})
}

// putConfigGrid persists the board's tile grid dimensions (board.grid:
// cols x rows units, each unit split evenly) to the board file. Same
// exposure as GET /api/config: the dashboard itself has no login; the
// board file is deliberately a non-secret config surface.
func (s *Server) putConfigGrid(c *gin.Context) {
	var req struct {
		Cols *int `json:"cols"`
		Rows *int `json:"rows"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request", `body must be JSON {"cols": n, "rows": n}`)
		return
	}
	if req.Cols == nil || req.Rows == nil {
		fail(c, http.StatusBadRequest, "bad_request", "cols and rows are required")
		return
	}
	if err := s.cfg.SetGrid(*req.Cols, *req.Rows); err != nil {
		status := http.StatusBadRequest
		code := "bad_grid"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"board": s.boardJSON()})
}

// putConfigViews persists part of the tile layout (board.views) to the
// board file: the board order of the tiles, which are hidden, how the
// Calendar tile renders, per-tile size steps, per-tile grid geometry
// (explicit positions; a null entry clears a tile's geometry), and the
// Home Assistant tile list. Fields omitted from the request keep their
// current effective value; each provided field is validated. The sizes
// and geometry arguments are per-tile maps of the entries to change;
// entries they omit keep the tile's current size step / placement.
// Same exposure as GET /api/config: the dashboard itself has no login; the
// board file is deliberately a non-secret config surface.
func (s *Server) putConfigViews(c *gin.Context) {
	var req struct {
		Order        *[]string                        `json:"order"`
		Hidden       *[]string                        `json:"hidden"`
		CalendarMode *string                          `json:"calendar_mode"`
		Sizes        *map[string]string               `json:"sizes"`
		Geometry     *map[string]*config.TileGeometry `json:"geometry"`
		HATiles      *[]config.HABoardTile            `json:"ha_tiles"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request",
			`body must be JSON {"order": [...], "hidden": [...], "calendar_mode": "month"|"schedule", "sizes": {tile: "s"|"m"|"l"|"xl"}, "geometry": {tile: {"x":1,"y":1,"w":2,"h":1}|null}, "ha_tiles": [{"id":"ha-1","entity":"light.kitchen","label":"Kitchen","kind":"button"|"visual"}]}`)
		return
	}
	if err := s.cfg.SetViews(req.Order, req.Hidden, req.CalendarMode, req.Sizes, req.Geometry, req.HATiles); err != nil {
		status := http.StatusBadRequest
		code := "bad_views"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"board": s.boardJSON()})
}

// putConfigModules persists the dashboard's module state (board.modules)
// to the board file. The section is owned and interpreted by the web
// frontend (which of the app's modules are enabled and which of their
// widgets are on); the backend treats it as an opaque JSON value — it
// must be a JSON object (the section shape), is stored verbatim, and is
// preserved across every other board-file write. The size bound keeps a
// hostile caller from growing the board file without bound.
// Same exposure as the other config endpoints: the dashboard itself has no
// login; the board file is deliberately a non-secret config surface.
const modulesSectionMaxBytes = 64 * 1024

func (s *Server) putConfigModules(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, modulesSectionMaxBytes+4096)
	var raw json.RawMessage
	if err := c.ShouldBindJSON(&raw); err != nil {
		fail(c, http.StatusBadRequest, "bad_request",
			"body must be a JSON object of module state (the dashboard's modules section)")
		return
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		fail(c, http.StatusBadRequest, "bad_modules", "modules must be a JSON object")
		return
	}
	if len(trimmed) > modulesSectionMaxBytes {
		fail(c, http.StatusBadRequest, "bad_modules", "modules is too large")
		return
	}
	if err := s.cfg.SetModules(trimmed); err != nil {
		status := http.StatusBadRequest
		code := "bad_modules"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"board": s.boardJSON()})
}

// putConfigCalendars replaces the configured calendar list (board.calendars)
// with the provided entries ({id, label} pairs; an empty list restores
// "show every calendar visible to the credentials"), persists the whole
// board to the board file, and answers with the saved board. Duplicate IDs
// are dropped (first occurrence wins); a blank ID is refused with
// 400 bad_calendars. Same exposure as the other config endpoints.
func (s *Server) putConfigCalendars(c *gin.Context) {
	var req struct {
		Calendars []config.CalendarRef `json:"calendars"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Calendars == nil {
		fail(c, http.StatusBadRequest, "bad_request",
			`body must be JSON {"calendars": [{"id": "family@example.com", "label": "Family"}, ...]}`)
		return
	}
	for _, r := range req.Calendars {
		if strings.TrimSpace(r.ID) == "" {
			fail(c, http.StatusBadRequest, "bad_calendars", "every calendar entry needs a non-empty id")
			return
		}
	}
	if err := s.cfg.SetCalendars(req.Calendars); err != nil {
		status := http.StatusBadRequest
		code := "bad_calendars"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"board": s.boardJSON()})
}

// putConfigHAAEmbed persists the full-dashboard embed settings
// (board.ha_embed) to the board file: url_path (a dashboard url_path, null
// or empty = Home Assistant's default dashboard) and token_url (put the
// long-lived token in the embed URL, assembled server-side). Both fields
// are required so a save is always a complete statement of the section.
// Same exposure as the other config endpoints.
func (s *Server) putConfigHAAEmbed(c *gin.Context) {
	// Decoded as raw messages: an explicit null url_path (the default
	// dashboard) must be distinguishable from a missing field.
	var m map[string]json.RawMessage
	if err := c.ShouldBindJSON(&m); err != nil || m == nil {
		fail(c, http.StatusBadRequest, "bad_request",
			`body must be JSON {"url_path": "path"|null, "token_url": true|false}`)
		return
	}
	urlRaw, okURL := m["url_path"]
	tokRaw, okTok := m["token_url"]
	if !okURL || !okTok {
		fail(c, http.StatusBadRequest, "bad_request", "url_path (string or null) and token_url (boolean) are required")
		return
	}
	var tokenURL bool
	if err := json.Unmarshal(tokRaw, &tokenURL); err != nil {
		fail(c, http.StatusBadRequest, "bad_request", "token_url must be a boolean")
		return
	}
	var urlPath *string
	if !bytes.Equal(bytes.TrimSpace(urlRaw), []byte("null")) {
		var s string
		if err := json.Unmarshal(urlRaw, &s); err != nil {
			fail(c, http.StatusBadRequest, "bad_request", "url_path must be a string or null")
			return
		}
		urlPath = &s
	}
	embed := config.HAEmbed{URLPath: urlPath, TokenURL: tokenURL}
	if err := s.cfg.SetHAEmbed(&embed); err != nil {
		status := http.StatusBadRequest
		code := "bad_ha_embed"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"board": s.boardJSON()})
}

// putConfigHomeAssistant persists the Home Assistant module's connection
// settings (board.home_assistant) to the board file: the server base URL
// ("" clears the UI value, back to the environment fallback) and the
// access token (omitted or null keeps the stored token; "" clears it — the
// stored token itself is masked on the board surface and never echoed
// back). A save is a complete statement of the section (like the immich
// save), the token excepted; the answer carries the saved board (masked)
// and the integration status (the effective configuration). Same exposure
// as the other config endpoints: the dashboard itself has no login.
func (s *Server) putConfigHomeAssistant(c *gin.Context) {
	var req config.HomeAssistantSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request",
			`body must be JSON {"url": "http://ha.example.com", "token": "\u2026" (omitted or null keeps the stored token; "" clears it)}`)
		return
	}
	if err := s.cfg.SetHomeAssistant(req); err != nil {
		status := http.StatusBadRequest
		code := "bad_home_assistant"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"board":        s.boardJSON(),
		"integrations": s.integrationsJSON(),
	})
}

// putConfigGoogle persists the Calendar module's Google credential settings
// (board.google) to the board file: every field as stored ("" clears the UI
// value, back to the environment fallback), the client secret and the
// static access token as set/clear fields (omitted or null keeps the
// stored value; "" clears it — the stored secrets are masked on the board
// surface and never echoed back). A save is a complete statement of the
// section, the secrets excepted; the answer carries the saved board
// (masked) and the integration status (the effective configuration, incl.
// the Google credential mode and login state). Same exposure as the other
// config endpoints: the dashboard itself has no login.
func (s *Server) putConfigGoogle(c *gin.Context) {
	var req config.GoogleSettingsBoard
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request",
			`body must be JSON {"service_account_file": "\u2026", "domain": "\u2026", "client_id": "\u2026", "client_secret": "\u2026" (omitted or null keeps the stored secret; "" clears it), "redirect_uri": "\u2026", "token_cache": "\u2026", "access_token": "\u2026" (omitted or null keeps the stored token; "" clears it), "endpoint": "\u2026"}`)
		return
	}
	if err := s.cfg.SetGoogle(req); err != nil {
		status := http.StatusBadRequest
		code := "bad_google"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"board":        s.boardJSON(),
		"integrations": s.integrationsJSON(),
	})
}

// putConfigHermes persists the Hermes module's connection settings
// (board.hermes) to the board file: the chat connection fields ("" clears
// the UI value, back to the environment fallback) and the auth value and
// push token as set/clear fields (omitted or null keeps the stored value;
// "" clears it — the stored secrets are masked on the board surface and
// never echoed back). A save is a complete statement of the section, the
// secrets excepted; the answer carries the saved board (masked) and the
// integration status (the effective configuration). Same exposure as the
// other config endpoints: the dashboard itself has no login.
func (s *Server) putConfigHermes(c *gin.Context) {
	var req config.HermesSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request",
			`body must be JSON {"base_url": "http://hermes.example.com", "chat_path": "/chat/completions", "auth_header": "Authorization", "auth_value": "\u2026" (omitted or null keeps the stored value; "" clears it), "push_token": "\u2026" (omitted or null keeps the stored token; "" clears it)}`)
		return
	}
	if err := s.cfg.SetHermes(req); err != nil {
		status := http.StatusBadRequest
		code := "bad_hermes"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"board":        s.boardJSON(),
		"integrations": s.integrationsJSON(),
	})
}

// putConfigImmich persists the Immich module's settings (board.immich) to
// the board file: the server address (an empty address resolves to the
// home-lab default), the API key (omitted or null keeps the stored key;
// "" clears it — the stored key itself is masked on the board surface and
// never echoed back), the source, the album, the media source
// ("original" or "transcoded"), the interval, the shuffle, and the videos
// mix. A save is a complete statement of the section (like the ha-embed
// save), the key excepted; the answer carries the saved board (masked)
// and the integration status (the effective configuration).
// Same exposure as the other config endpoints: the dashboard itself has
// no login.
func (s *Server) putConfigImmich(c *gin.Context) {
	var req config.ImmichSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request",
			`body must be JSON {"url": "http://10.10.20.210:2283", "api_key": "\u2026" (omitted or null keeps the stored key; "" clears it), "source": "all"|"album", "album_id": "\u2026", "media_source": "original"|"transcoded", "interval_seconds": n, "shuffle": true|false, "videos": true|false}`)
		return
	}
	if err := s.cfg.SetImmich(req); err != nil {
		status := http.StatusBadRequest
		code := "bad_immich"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"board":        s.boardJSON(),
		"integrations": s.integrationsJSON(),
	})
}

// --- calendars ----------------------------------------------------------

type apiCalendar struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
	Label   string `json:"label"`
	Primary bool   `json:"primary,omitempty"`
}

func (s *Server) listCalendars(c *gin.Context) {
	if !s.requireGoogle(c) {
		return
	}
	cals, err := s.google.ListCalendars(c.Request.Context())
	if err != nil {
		fail(c, http.StatusBadGateway, "google_unavailable", err.Error())
		return
	}

	filter := s.cfg.CalendarFilter()
	var shown []apiCalendar
	if filter == nil {
		// No configured array: every visible calendar, unchanged.
		for _, cal := range cals {
			shown = append(shown, apiCalendar{
				ID:      cal.ID,
				Summary: cal.Summary,
				Label:   s.cfg.CalendarLabel(cal.ID, cal.Summary),
				Primary: cal.Primary,
			})
		}
	} else {
		// The configured array is the source of truth: every configured ID
		// appears as a calendar even when Google's calendarList does not
		// return it (a calendar shared to a service account may never show
		// up there); the list only enriches the entries it does know with
		// summary and primary.
		byID := make(map[string]calendar.Calendar, len(cals))
		for _, cal := range cals {
			byID[cal.ID] = cal
		}
		for _, id := range filter {
			summary, primary := "", false
			if cal, ok := byID[id]; ok {
				summary, primary = cal.Summary, cal.Primary
			}
			shown = append(shown, apiCalendar{
				ID:      id,
				Summary: summary,
				Label:   s.cfg.CalendarLabel(id, summary),
				Primary: primary,
			})
		}
	}
	if shown == nil {
		shown = []apiCalendar{}
	}
	c.JSON(http.StatusOK, gin.H{"calendars": shown})
}

// --- events -------------------------------------------------------------

type apiEvent struct {
	CalendarID  string `json:"calendar_id"`
	CalendarLbl string `json:"calendar_label"`
	ID          string `json:"id"`
	Summary     string `json:"summary"`
	Description string `json:"description,omitempty"`
	Location    string `json:"location,omitempty"`
	Start       string `json:"start"`
	End         string `json:"end"`
	AllDay      bool   `json:"all_day"`
}

func (s *Server) listEvents(c *gin.Context) {
	if !s.requireGoogle(c) {
		return
	}

	start, end, ok := parseRange(c)
	if !ok {
		fail(c, http.StatusBadRequest, "bad_range", "start/end must be RFC3339 or YYYY-MM-DD")
		return
	}

	single := c.Query("calendar")

	// Which calendars to fetch.
	var ids []string
	labels := map[string]string{}
	if single != "" {
		ids = []string{single}
	} else if filter := s.cfg.CalendarFilter(); filter != nil {
		ids = filter
	} else {
		cals, err := s.google.ListCalendars(c.Request.Context())
		if err != nil {
			fail(c, http.StatusBadGateway, "google_unavailable", err.Error())
			return
		}
		for _, cal := range cals {
			ids = append(ids, cal.ID)
			labels[cal.ID] = s.cfg.CalendarLabel(cal.ID, cal.Summary)
		}
	}

	var events []apiEvent
	var firstErr error
	success := 0
	for _, id := range ids {
		evs, err := s.google.ListEvents(c.Request.Context(), id, start, end)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		success++
		for _, ev := range evs {
			lbl := labels[id]
			if lbl == "" {
				lbl = s.cfg.CalendarLabel(id, "")
			}
			events = append(events, apiEvent{
				CalendarID:  id,
				CalendarLbl: lbl,
				ID:          ev.ID,
				Summary:     ev.Summary,
				Description: ev.Description,
				Location:    ev.Location,
				Start:       ev.Start.Format(time.RFC3339),
				End:         ev.End.Format(time.RFC3339),
				AllDay:      ev.AllDay,
			})
		}
	}
	if success == 0 && firstErr != nil {
		fail(c, http.StatusBadGateway, "google_unavailable", firstErr.Error())
		return
	}
	sortEvents(events)
	if events == nil {
		events = []apiEvent{}
	}
	c.JSON(http.StatusOK, gin.H{"events": events, "start": start.Format(time.RFC3339), "end": end.Format(time.RFC3339)})
}

// --- Home Assistant ------------------------------------------------------

type apiEntity struct {
	EntityID    string         `json:"entity_id"`
	Label       string         `json:"label"`
	Friendly    string         `json:"friendly_name,omitempty"`
	State       string         `json:"state"`
	Attributes  map[string]any `json:"attributes,omitempty"`
	LastUpdated *time.Time     `json:"last_updated,omitempty"`
	LastChanged *time.Time     `json:"last_changed,omitempty"`
}

func (s *Server) haEntities(c *gin.Context) {
	if s.ha == nil || !s.cfg.HAConfigured() {
		fail(c, http.StatusServiceUnavailable, "homeassistant_not_configured",
			"set HOMEASSISTANT_URL and HOMEASSISTANT_TOKEN in the settings UI or .env")
		return
	}
	states, err := s.ha.GetStates(c.Request.Context())
	if err != nil {
		fail(c, http.StatusBadGateway, "homeassistant_unavailable", err.Error())
		return
	}

	filter := s.cfg.HAFilter()
	var out []apiEntity
	if filter == nil {
		for _, st := range states {
			out = append(out, s.entityJSON(st))
		}
	} else {
		byID := make(map[string]ha.EntityState, len(states))
		for _, st := range states {
			byID[st.EntityID] = st
		}
		for _, id := range filter {
			st, ok := byID[id]
			if !ok {
				out = append(out, apiEntity{EntityID: id, Label: s.cfg.HAEntityLabel(id, ""), State: "unavailable"})
				continue
			}
			out = append(out, s.entityJSON(st))
		}
	}
	if out == nil {
		out = []apiEntity{}
	}
	c.JSON(http.StatusOK, gin.H{"entities": out, "total": len(out)})
}

func (s *Server) entityJSON(st ha.EntityState) apiEntity {
	e := apiEntity{
		EntityID:   st.EntityID,
		Label:      s.cfg.HAEntityLabel(st.EntityID, st.FriendlyName()),
		Friendly:   st.FriendlyName(),
		State:      st.State,
		Attributes: st.Attributes,
	}
	if !st.LastUpdated.IsZero() {
		t := st.LastUpdated
		e.LastUpdated = &t
	}
	if !st.LastChanged.IsZero() {
		t := st.LastChanged
		e.LastChanged = &t
	}
	return e
}

// haServiceAllowlist is the fixed set of standard actions a button tile
// may perform on its entity (all in the homeassistant domain). The API
// accepts the action names only — never a free-form service or data
// payload — so a caller can at most run these three actions on the
// entity it names (the entity_id is caller-supplied, not restricted to
// the entities the board shows).
var haServiceAllowlist = map[string]string{
	"toggle":   "toggle",
	"turn_on":  "turn_on",
	"turn_off": "turn_off",
}

// haServiceCall performs one standard action on one entity: the button
// tiles' action path. Guarded exactly like the other HA endpoints: 503
// when HA is not configured, 502 when HA is unreachable (or fails the
// call), a clean 404 when HA has no such entity. The only data sent to
// HA is {"entity_id": ...} for an allowlisted action; no HA secret
// appears in the request or the response.
func (s *Server) haServiceCall(c *gin.Context) {
	if s.haSvc == nil || !s.cfg.HAConfigured() {
		fail(c, http.StatusServiceUnavailable, "homeassistant_not_configured",
			"set HOMEASSISTANT_URL and HOMEASSISTANT_TOKEN in the settings UI or .env")
		return
	}
	var req struct {
		EntityID string `json:"entity_id"`
		Action   string `json:"action"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request",
			`body must be JSON {"entity_id": "light.kitchen", "action": "toggle"|"turn_on"|"turn_off"}`)
		return
	}
	if strings.TrimSpace(req.EntityID) == "" {
		fail(c, http.StatusBadRequest, "bad_request", "entity_id is required")
		return
	}
	service, ok := haServiceAllowlist[req.Action]
	if !ok {
		fail(c, http.StatusBadRequest, "bad_action", "action must be one of toggle, turn_on, turn_off")
		return
	}
	result, err := s.haSvc.CallService(c.Request.Context(), service, map[string]any{"entity_id": req.EntityID})
	if err != nil {
		if errors.Is(err, ha.ErrEntityNotFound) {
			fail(c, http.StatusNotFound, "ha_entity_not_found",
				"no such entity in Home Assistant: "+req.EntityID)
			return
		}
		fail(c, http.StatusBadGateway, "homeassistant_unavailable", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "entity_id": req.EntityID, "action": req.Action, "result": result})
}

// haEmbedURL returns the fully-formed URL for the Home card's iframe, so
// the frontend never has to assemble it (and never sees the token except in
// this deliberately narrow response, when token_url is enabled).
func (s *Server) haEmbedURL(c *gin.Context) {
	if s.ha == nil || !s.cfg.HAConfigured() {
		fail(c, http.StatusServiceUnavailable, "homeassistant_not_configured",
			"set HOMEASSISTANT_URL and HOMEASSISTANT_TOKEN in the settings UI or .env")
		return
	}
	baseURL, token := s.cfg.HASettings()
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		fail(c, http.StatusServiceUnavailable, "homeassistant_not_configured",
			"HOMEASSISTANT_URL is not a valid URL")
		return
	}
	embed := s.cfg.HAEmbed()
	p := "/"
	if embed != nil && embed.URLPath != nil {
		if n := ha.NormalizeURLPath(*embed.URLPath); n != "" {
			p = "/" + n
		}
	}
	u.Path = p
	u.RawQuery = ""
	if embed != nil && embed.TokenURL {
		q := u.Query()
		q.Set("auth_long_lived", token)
		u.RawQuery = q.Encode()
	}
	c.JSON(http.StatusOK, gin.H{"url": u.String()})
}

// --- Home Assistant dashboards (read-only config proxy) -------------------

// haDashboards lists the instance's dashboards (metadata only). ?reload=1
// bypasses the server-side TTL cache.
func (s *Server) haDashboards(c *gin.Context) {
	if s.haDash == nil || !s.cfg.HAConfigured() {
		fail(c, http.StatusServiceUnavailable, "homeassistant_not_configured",
			"set HOMEASSISTANT_URL and HOMEASSISTANT_TOKEN in the settings UI or .env")
		return
	}
	list, err := s.haDash.ListDashboards(c.Request.Context(), reloadRequested(c))
	if err != nil {
		fail(c, http.StatusBadGateway, "homeassistant_unavailable", err.Error())
		return
	}
	if list == nil {
		list = []ha.Dashboard{}
	}
	c.JSON(http.StatusOK, gin.H{"dashboards": list})
}

// haDashboardConfig passes through one dashboard's full config JSON.
// The wildcard path segment is the dashboard url_path; empty (i.e.
// /api/ha/dashboard or /api/ha/dashboard/) is the default dashboard.
// ?reload=1 bypasses the server-side TTL cache. Read-only: nothing here
// writes to Home Assistant.
func (s *Server) haDashboardConfig(c *gin.Context) {
	if s.haDash == nil || !s.cfg.HAConfigured() {
		fail(c, http.StatusServiceUnavailable, "homeassistant_not_configured",
			"set HOMEASSISTANT_URL and HOMEASSISTANT_TOKEN in the settings UI or .env")
		return
	}
	path := ha.NormalizeURLPath(c.Param("path"))
	raw, err := s.haDash.GetDashboardConfig(c.Request.Context(), path, reloadRequested(c))
	if err != nil {
		fail(c, http.StatusBadGateway, "homeassistant_unavailable", err.Error())
		return
	}
	c.Data(http.StatusOK, "application/json", raw)
}

// reloadRequested reports whether the explicit ?reload query param is set.
func reloadRequested(c *gin.Context) bool {
	return c.Query("reload") != ""
}

// --- Immich ---------------------------------------------------------------

type apiImmichSlide struct {
	ID string `json:"id"`
	// Kind is the slide's media kind ("photo" or "video"): the URL is
	// the matching dashboard route (the image route or the video route).
	Kind string `json:"kind"`
	// URL is the dashboard's own image or video route (the browser
	// loads the slide through the backend, where the API key rides if
	// set — the key never reaches the browser).
	URL       string     `json:"url"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// immichSlideshow returns the configured slideshow's slide list (the
// deck the module's page and dashboard-home widget cycle, under the same
// settings): the configured source's most recent photos and, when the
// module's videos setting is on (the default), its videos, mixed in
// file-creation order and capped by the deck limit. Each slide's URL is
// the backend's image or video route for the slide's kind (the slides
// stream through the dashboard, not cross-origin from the server). The
// answer also carries the source's assets the deck dropped because the
// browser cannot present them (dropped: the per-kind counts — the
// honest empty-deck message's signal: an empty deck with a non-zero
// count is a source with photos or videos, none the viewer can show,
// not an empty source). Same guards as the other module endpoints: 503
// when the module is not configured, 502 when the Immich server is
// unreachable or fails the request.
func (s *Server) immichSlideshow(c *gin.Context) {
	if s.immich == nil || !s.cfg.ImmichConfigured() {
		fail(c, http.StatusServiceUnavailable, "immich_not_configured",
			"set the Immich server address in Settings \u2192 Modules \u2192 Immich")
		return
	}
	set := s.cfg.ImmichSettings()
	// The deck mixes the source's photos and videos when the module's
	// videos setting is on (the default: on — a stored false is a
	// deliberate off).
	videos := set.VideosEnabled()
	slides, dropped, err := s.immich.Slides(c.Request.Context(), set.AlbumID, immich.SlideshowLimit, videos)
	if err != nil {
		fail(c, http.StatusBadGateway, "immich_unavailable", err.Error())
		return
	}
	out := make([]apiImmichSlide, 0, len(slides))
	for _, sl := range slides {
		route := "image"
		if sl.Kind == immich.SlideKindVideo {
			route = "video"
		}
		out = append(out, apiImmichSlide{
			ID:        sl.ID,
			Kind:      sl.Kind,
			URL:       "/api/immich/" + route + "/" + url.PathEscape(sl.ID),
			CreatedAt: sl.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"slides":  out,
		"dropped": dropped,
	})
}

// immichImage streams one photo slide's image from the Immich server:
// the browser loads the slideshow's photo slides through this path
// (never cross-origin from the server), and the backend is where the
// optional API key rides — held in the settings, sent only here, never
// exposed to the browser. The module's media source decides what the
// route presents: in the transcoded media source (the default) the
// asset's pre-generated preview JPEG streams through directly (no
// board-side HEIC transcode — the server already made the JPEG, so the
// first view is near-instant); in the original media source the
// original bytes stream through — except a HEIC/HEIF original, which
// the route transcodes to JPEG before it reaches the browser (the
// viewer cannot decode HEIC — the live library's broken slides), and
// the transcoded JPEG is cached per asset in the data dir so the photo
// converts once, not per slide; every other original streams through
// byte-identical. In the transcoded media source a preview that is
// missing or unservable (the generation still pending) degrades to the
// original path (with the HEIC transcode where needed) rather than a
// dead slide: the deck never loses a slide to the media source. Same
// guards as the slideshow endpoint: 503 when the module is not
// configured, 502 when the Immich server is unreachable or fails the
// request.
func (s *Server) immichImage(c *gin.Context) {
	if s.immich == nil || !s.cfg.ImmichConfigured() {
		fail(c, http.StatusServiceUnavailable, "immich_not_configured",
			"set the Immich server address in Settings \u2192 Modules \u2192 Immich")
		return
	}
	id := c.Param("id")
	// The transcoded media source (the default): the server's
	// pre-generated preview JPEG, streamed directly. A preview that is
	// missing or unservable degrades to the original path below (the
	// slide is never lost to the media source).
	if s.cfg.ImmichSettings().MediaSource == config.ImmichMediaSourceTranscoded {
		contentType, data, err := s.immich.ImagePreview(c.Request.Context(), id)
		if err == nil {
			c.Header("Content-Length", strconv.Itoa(len(data)))
			c.Data(http.StatusOK, contentType, data)
			return
		}
		log.Printf("immich: preview %s unservable (%v); degrading to the original", id, err)
	}
	contentType, data, err := s.immich.Image(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusBadGateway, "immich_unavailable", err.Error())
		return
	}
	contentType, data = s.presentImage(c, id, contentType, data)
	c.Header("Content-Length", strconv.Itoa(len(data)))
	c.Data(http.StatusOK, contentType, data)
}

// presentImage is the image route's presentation step: a HEIC/HEIF
// original is transcoded to JPEG (the viewer cannot decode it) and
// served from the per-asset cache; every other original passes through
// byte-identical (the route's pre-transcode behavior). A transcode
// failure (the magick CLI is absent, or the original is corrupt) degrades
// to the original bytes: the route still answers, and the slide shows
// what the viewer can (the original's broken-image state, as before the
// transcode — the 502 is the upstream's failure, not the transcode's).
func (s *Server) presentImage(c *gin.Context, id, contentType string, data []byte) (string, []byte) {
	if !isHeicOriginal(contentType, data) {
		return contentType, data
	}
	if cached := s.transcodeCacheFile(id); cached != "" {
		// A non-empty cache entry is a valid JPEG (the rename publishes
		// it atomically); an empty one is a miss (re-transcode).
		if b, err := os.ReadFile(cached); err == nil && len(b) > 0 {
			return "image/jpeg", b
		}
	}
	jpeg, err := s.transcodeHeic(c, id, data)
	if err != nil {
		return contentType, data
	}
	return "image/jpeg", jpeg
}

// heicBrands are the ISO-BMFF major brands of the HEIC/HEIF originals
// the route transcodes: the heic and heif stills, mif1 (generic HEIF),
// and heix (the HEIC still-picture brand).
var heicBrands = map[string]bool{
	"heic": true,
	"heif": true,
	"mif1": true,
	"heix": true,
}

// isHeicOriginal reports whether the upstream image is a HEIC/HEIF
// original (the viewer cannot decode it; the route transcodes it to
// JPEG): the server's content type says so, or the bytes carry the
// ISO-BMFF ftyp box with a HEIC/HEIF brand — a server that answers the
// original with a generic content type still delivers the photo, and the
// magic decides.
func isHeicOriginal(contentType string, data []byte) bool {
	if ct := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0])); ct == "image/heic" || ct == "image/heif" {
		return true
	}
	// ISO-BMFF file layout: a 4-byte box size, the "ftyp" box type, then
	// the 4-byte major brand.
	return len(data) >= 12 && string(data[4:8]) == "ftyp" && heicBrands[string(data[8:12])]
}

// transcodeCacheFile is the per-asset cache file of the transcoded JPEG
// (under the data dir — the deployment's data volume): empty when the
// asset id has no file-name-safe name (the cache is skipped, the
// original streams through).
func (s *Server) transcodeCacheFile(id string) string {
	name := cacheName(id)
	if name == "" {
		return ""
	}
	return filepath.Join(s.cfg.DataDir, "immich-transcode", name+".jpg")
}

// cacheName derives the per-asset cache file name from the asset id:
// only file-name-safe characters survive (a hand-crafted id cannot
// address a file outside the cache dir).
func cacheName(id string) string {
	var b strings.Builder
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// transcodeHeic converts the HEIC original to a JPEG (the magick CLI with
// its libheif delegate — the runtime image ships imagemagick for exactly
// this) and publishes it to the per-asset cache file: the JPEG is written
// to a temp file and renamed into place, so a concurrent re-request never
// reads a half-written entry. The transient HEIC input lives outside the
// cache dir (the cache holds only published JPEGs) and is removed after
// the call.
func (s *Server) transcodeHeic(c *gin.Context, id string, data []byte) ([]byte, error) {
	final := s.transcodeCacheFile(id)
	if final == "" {
		return nil, fmt.Errorf("asset id %q has no cache-safe name", id)
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return nil, fmt.Errorf("create the transcode cache dir: %w", err)
	}
	in, err := os.CreateTemp("", "dashhome-heic-*.heic")
	if err != nil {
		return nil, err
	}
	defer os.Remove(in.Name())
	if _, err := in.Write(data); err != nil {
		in.Close()
		return nil, err
	}
	if err := in.Close(); err != nil {
		return nil, err
	}
	out, err := os.CreateTemp(filepath.Dir(final), ".transcode-*.tmp")
	if err != nil {
		return nil, err
	}
	tmp := out.Name()
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	if cmdOut, err := exec.CommandContext(c.Request.Context(), "magick", in.Name(), "JPEG:"+tmp).CombinedOutput(); err != nil {
		os.Remove(tmp)
		return nil, fmt.Errorf("transcode the heic original: %v: %s", err, strings.TrimSpace(string(cmdOut)))
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	b, err := os.ReadFile(final)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// --- Immich video slides --------------------------------------------------

// videoWorkSlots bounds the concurrent background video preparations
// (the download + transcode workers): the transcode saturates the
// host's CPU, so a few in-flight preparations are the most the board's
// active slide can share it with — a preparation WITHOUT a waiting
// viewer (the preload's head fetch) that cannot take a slot in time
// gives up (the route degrades to the on-demand fetch); one WITH a
// waiting viewer (the active slide's activation) blocks until a slot
// frees instead (the slide holds on the indeterminate bar — the
// existing slow-video behavior).
const videoWorkSlots = 2

// videoPrepQueueWait bounds how long a background preparation WITHOUT
// a waiting viewer waits for a worker slot before giving up (its route
// request degrades to the synchronous on-demand fetch — queued preload
// work is best-effort and has a deadline). A preparation with a waiting
// viewer (an open activation response — the element's own fetch) does
// NOT fail on this wait: it blocks until a slot frees, bounded by the
// preparation's own deadline, the slide holding on the indeterminate
// bar meanwhile (the existing slow-video behavior) — a failure would
// send the active slide down the synchronous on-demand transcode, the
// stall this route removes.
var videoPrepQueueWait = 2 * time.Minute

// videoPrepDeadline bounds one whole background preparation (download +
// probe + transcode): a hung stage must fail the preparation and free
// the worker and its slot, not hold them indefinitely.
const videoPrepDeadline = 30 * time.Minute

// videoTailTick is the poll interval of the growing-file tail (a new
// fragment is appended per keyframe; sub-second is responsive, the
// tick keeps the tail from hot-spinning a slow transcode).
const videoTailTick = 200 * time.Millisecond

// fragMP4Movflags makes the ffmpeg output a fragmented MP4 (an initial
// moov lands at the front of the file and each keyframe starts a new
// fragment): the browser plays the growing file from the front while
// the rest is still being written — a classic MP4 hides its moov at
// the end, where the whole file is unplayable until it is complete
// (the pre-transcode stall the board's dead video slides were).
const fragMP4Movflags = "frag_keyframe+empty_moov+default_base_moof"

// videoPrep is one asset's in-flight background preparation: the
// single-flight download + probe + transcode that produces the
// per-asset cache file. growing names the file the worker writes
// (created before the worker starts, so the route's progressive
// serving tails this exact file — a stale file from a dead process can
// never be mistaken for the in-flight one), and done closes when the
// preparation completes: the cache file published (the growing file
// renamed to it) or the worker failed (nothing published, or a
// partial growing file — the files on disk are the contract; the
// route checks them, not a flag here).
type videoPrep struct {
	done    chan struct{}
	growing string
	// viewerMu guards viewerCtx alone (the preparation's worker reads
	// it in the slot wait without holding videoPrepMu, and a joining
	// viewer upgrades it under videoPrepMu — done and growing are
	// untouched by it).
	viewerMu sync.Mutex
	// viewerCtx is the request context of the preparation's waiting
	// viewer — nil when no activation response is waiting (a bounded
	// Range request: the preload's head fetch, best-effort). A
	// viewer-backed preparation blocks for a worker slot instead of
	// failing on the best-effort queue wait (see videoPrepQueueWait)
	// and is released when its viewer's request goes away (a departed
	// viewer is not held for). A viewer that JOINS a prep already in
	// flight upgrades it (the frontend's preload-first ordering: the
	// head fetch creates the prep, the element's fetch is the viewer)
	// — one-way, never demoted.
	viewerCtx context.Context
}

// finish closes the preparation exactly once (the caller's last step).
func (p *videoPrep) finish() {
	close(p.done)
}

// upgradeViewer adopts the joining viewer's request context (called
// under videoPrepMu, for a prep a viewer found already in flight):
// the upgrade is one-way (nil → non-nil, never demoted), the first
// live viewer's context governs, and a viewer whose context has
// already ended does not hold the preparation — a later viewer can
// upgrade again.
func (p *videoPrep) upgradeViewer(ctx context.Context) {
	p.viewerMu.Lock()
	defer p.viewerMu.Unlock()
	if p.viewerCtx == nil {
		p.viewerCtx = ctx
		return
	}
	select {
	case <-p.viewerCtx.Done():
		p.viewerCtx = ctx
	default:
	}
}

// viewCtx returns the preparation's waiting viewer's context (nil
// when none) under viewerMu (the slot wait reads it without holding
// videoPrepMu).
func (p *videoPrep) viewCtx() context.Context {
	p.viewerMu.Lock()
	defer p.viewerMu.Unlock()
	return p.viewerCtx
}

// ensureVideoPrep returns the asset's background preparation, starting
// one when none is in flight (single-flight: concurrent requests — the
// slide's activation and its preload, a fast double-tap — share the
// preparation, so a large original is downloaded and transcoded once,
// not per request). viewerCtx is the requesting viewer's context when
// the request is the element's own fetch (an unbounded range — a
// bounded Range is the preload's head fetch, best-effort): a
// viewer-backed preparation never fails on the queue wait (see
// videoPrepQueueWait), and a viewer that finds the preparation
// already in flight (the preload's head fetch started it first — the
// frontend's ordering) upgrades it to viewer-backed. The growing file
// is created in the cache dir
// itself (the rename that publishes it must stay on one filesystem),
// under a unique per-preparation name (the route's progressive serving
// tails this exact file — a stale file from a dead process can never
// be mistaken for the in-flight one). A preparation that cannot be
// named (the cache dir) comes back pre-failed: the route degrades to
// the on-demand fetch (today's behavior).
func (s *Server) ensureVideoPrep(id string, viewerCtx context.Context) *videoPrep {
	s.videoPrepMu.Lock()
	defer s.videoPrepMu.Unlock()
	if p, ok := s.videoPreps[id]; ok {
		if viewerCtx != nil {
			// A viewer joining a prep the preload's head fetch already
			// started upgrades it: a waiting viewer is never failed on
			// the best-effort queue wait.
			p.upgradeViewer(viewerCtx)
		}
		return p
	}
	p := &videoPrep{done: make(chan struct{}), viewerCtx: viewerCtx}
	final := s.transcodeVideoCacheFile(id)
	if final != "" {
		dir := filepath.Dir(final)
		if err := os.MkdirAll(dir, 0o755); err == nil {
			if g, err := os.CreateTemp(dir, ".videoprep-*.part"); err == nil {
				g.Close()
				p.growing = g.Name()
			}
		}
	}
	if p.growing != "" {
		s.videoPreps[id] = p
		go s.prepareVideo(id, p)
	} else {
		close(p.done)
	}
	return p
}

// prepareVideo is the background preparation worker (see videoPrep):
// it downloads the asset's original, probes it, and produces the
// per-asset cache file at its growing path — an H.264 original in
// another container remuxed (a stream copy), and every other original
// transcoded to H.264/MP4 (the rest of the common encodings; both
// ffmpeg paths emit the fragmented MP4 above, so the browser plays the
// growing file from the front). The browser-decodable native subset —
// an H.264 original in an MP4 container — publishes no cache at all
// (the route's passthrough contract: the original streams, no
// permanent copy; the preparation records the memo and fails cleanly
// so the route degrades to the on-demand stream). The growing file is
// renamed to the cache file on completion — the same atomic publish as
// the on-demand path (a concurrent request never reads a half-written
// entry). The worker runs on its own context, not a request's: a
// client leaving or a preload timing out must not kill the preparation
// — the slide's activation is what the file is for. A failure
// (upstream, probe, transcode, the as-is passthrough, or no worker
// slot in time) publishes nothing and fails the preparation: the route
// degrades to the on-demand fetch. A failed preparation is released
// from the in-flight map (only if it is still the asset's), so a later
// view starts a fresh one — the as-is outcome and a published cache
// are not released: the memo and the cache serve the later views.
// A preparation with a waiting viewer
// never fails on the queue wait: it blocks for a slot until one frees
// (bounded by its own deadline, released when the viewer leaves) — the
// active slide's first view is what the slot is for.
func (s *Server) prepareVideo(id string, p *videoPrep) {
	final := s.transcodeVideoCacheFile(id)
	fail := func(err error) {
		// The route degrades to the on-demand fetch on failure — but a
		// silent death is how the board's dead video slides hid; the
		// asset id and the reason go to the log.
		if err != nil {
			log.Printf("immich: video prepare %s failed: %v (degrading to on-demand)", id, err)
		}
		os.Remove(p.growing)
		p.finish()
		// A failed preparation publishes nothing: release the asset's
		// in-flight slot (only when the map still points at THIS prep —
		// a newer one may have replaced it) so a LATER view starts a
		// fresh preparation — a transient queue-timeout failure must
		// not degrade the asset to the on-demand fetch for the
		// process's life.
		s.videoPrepMu.Lock()
		if s.videoPreps[id] == p {
			delete(s.videoPreps, id)
		}
		s.videoPrepMu.Unlock()
	}
	if final == "" {
		// No cache-safe name for the id: the on-demand fetch serves the
		// original (the pre-cache behavior for such an id).
		fail(fmt.Errorf("no cache-safe name for the asset id"))
		return
	}
	// The deadline bounds the whole preparation (download + probe +
	// transcode) and, for a viewer-backed preparation, the slot wait.
	ctx, cancel := context.WithTimeout(context.Background(), videoPrepDeadline)
	defer cancel()
	if err := s.acquireVideoSlot(ctx, p); err != nil {
		fail(err)
		return
	}
	defer func() { <-s.videoWork }()
	if err := s.produceVideoCache(ctx, id, p.growing, final); err != nil {
		if errors.Is(err, errVideoAsIs) {
			// The native subset streams through (no cache by contract):
			// the memo is already recorded, the on-demand fetch serves
			// the original. A by-design degradation, not a failure.
			os.Remove(p.growing)
			p.finish()
			return
		}
		fail(err)
		return
	}
	p.finish()
}

// errVideoAsIs marks the preparation's as-is outcome: the original is
// the browser-decodable native subset (H.264/MP4) and streams through
// untouched (no cache copy — the route's passthrough contract).
var errVideoAsIs = errors.New("as-is original")

// acquireVideoSlot takes a videoWork slot for the preparation: the
// best-effort queue wait for a preparation without a waiting viewer
// (the preload's head fetch — it degrades to the on-demand fetch on
// timeout), and a blocking wait — bounded by the preparation's own
// deadline, released when the viewer's request goes away — for one
// with a waiting viewer (the active slide's activation: the slide
// holds on the indeterminate bar while the slot is waited for, the
// existing slow-video behavior; the failure would send the active
// slide down the synchronous on-demand transcode, the pre-fix stall).
func (s *Server) acquireVideoSlot(ctx context.Context, p *videoPrep) error {
	select {
	case s.videoWork <- struct{}{}:
		return nil
	case <-time.After(videoPrepQueueWait):
	case <-ctx.Done():
		return fmt.Errorf("no worker slot within %s", videoPrepDeadline)
	}
	vc := p.viewCtx()
	if vc == nil {
		return fmt.Errorf("no worker slot within %s", videoPrepQueueWait)
	}
	select {
	case s.videoWork <- struct{}{}:
		return nil
	case <-vc.Done():
		return fmt.Errorf("the viewer left before a worker slot freed")
	case <-ctx.Done():
		return fmt.Errorf("no worker slot within %s", videoPrepDeadline)
	}
}

// produceVideoCache downloads the asset's original and produces the
// cache file at out (the preparation's growing file), renaming it to
// final on completion (the atomic publish): remuxed for an H.264
// original in another container (stream copy — no re-encoding), and
// transcoded for every other original (H.264/MP4 at the original's
// resolution — the one-time transcode, cached per asset). The
// browser-decodable native subset (an H.264 original in an MP4
// container) publishes NO cache — the route's passthrough contract
// (the original streams, no permanent copy; the pre-change behavior):
// the probe's result is recorded in the as-is memo (a later view goes
// straight to the on-demand stream) and errVideoAsIs is returned.
// An error returns before the rename (the caller removes the growing
// file): the preparation publishes nothing.
func (s *Server) produceVideoCache(ctx context.Context, id, out, final string) error {
	contentType, tmp, err := s.immich.DownloadOriginal(ctx, id)
	if err != nil {
		return err
	}
	defer removeFile(tmp)
	originalCT := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))

	// Probe the original's first video stream: the codec decides the
	// presentation. A probe failure (the ffprobe CLI is absent, or the
	// original is corrupt) publishes nothing — the on-demand fetch
	// serves the original bytes (the route's degradation contract).
	codec, err := probeVideoCodec(tmp)
	if err != nil || codec == "" {
		if err == nil {
			err = fmt.Errorf("the original has no video stream")
		}
		return fmt.Errorf("probe the video original: %w", err)
	}
	if codec == "h264" && originalCT == "video/mp4" {
		// The browser-decodable native subset: no cache by contract
		// (the route streams the original — a permanent copy of every
		// deck video would be multi-GB of new disk with nothing the
		// round asks for; the transcode paths keep the per-asset
		// cache). Record the memo so a later view of the asset skips
		// the preparation's download and streams on demand directly.
		s.asIsMu.Lock()
		s.asIsMemo[id] = true
		s.asIsMu.Unlock()
		return errVideoAsIs
	} else {
		var args []string
		if codec == "h264" {
			// H.264 in a container the browser does not play (MOV, MKV, …):
			// remux to MP4 without re-encoding (fast, lossless).
			args = []string{"-map", "0:v:0", "-map", "0:a:0?", "-c:v", "copy", "-c:a", "copy", "-f", "mp4", "-movflags", fragMP4Movflags}
		} else {
			// Every other video original (HEVC and the rest): transcode to
			// H.264/MP4 at the original's resolution.
			args = []string{"-map", "0:v:0", "-map", "0:a:0?", "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac", "-f", "mp4", "-movflags", fragMP4Movflags}
		}
		if err := runFFmpeg(ctx, tmp.Name(), out, args); err != nil {
			return err
		}
	}
	return os.Rename(out, final)
}

// immichVideo streams one video slide from the Immich server through the
// dashboard's own video route (the browser never loads cross-origin from
// the server; the optional API key rides here and never reaches the
// browser). The module's media source decides what the route presents.
// In the transcoded media source (the default) the asset's pre-generated
// playback MP4 streams straight through with the browser's Range header
// honored (206 head fetches, 200 whole-file fetches, 416 mirrored) —
// no board-side download, transcode, or cache, so a video's first view
// is near-instant; a playback file that is missing or unservable
// (the generation still pending) degrades to the original path below.
// In the original media source the route presents the original like the
// image route presents images: the browser-decodable H.264/MP4 subset
// streams through untouched (byte-identical — no cache copy, the
// route's passthrough contract; an H.264 original in another
// container is remuxed to MP4 without re-encoding, and every other
// video original is transcoded once to H.264/MP4 — both cached per
// asset so a repeated view serves at once). The conversion is a
// background preparation (per asset, single-flight): it starts when
// the route is first hit — the slide's activation or its preload — and
// the response streams the growing output file, so a video's first
// view starts from the first fragments (the fragmented MP4's moov
// sits at the front) instead of waiting on the full-file synchronous
// encode — the pre-transcode behavior that stalled the board's large
// video slides past the browser's patience. The element's own fetch
// (an unbounded range) drives a viewer-backed preparation: it never
// fails on the queue wait (a waiting viewer holds the slide on the
// indeterminate bar — the existing slow-video behavior — rather than
// the route degrading to the synchronous transcode), while a bounded
// Range (the preload's head fetch) stays best-effort. A probe or
// transcode failure degrades to the original bytes (the route still
// answers — same contract as the image route's transcode failure; the
// deck's gate already dropped the originals it knows cannot play).
func (s *Server) immichVideo(c *gin.Context) {
	if s.immich == nil || !s.cfg.ImmichConfigured() {
		fail(c, http.StatusServiceUnavailable, "immich_not_configured",
			"set the Immich server address in Settings \u2192 Modules \u2192 Immich")
		return
	}
	id := c.Param("id")

	// The transcoded media source (the default): the server's
	// pre-generated playback MP4, streamed straight through with the
	// browser's Range honored. A playback file that is missing or
	// unservable (the generation still pending) degrades to the
	// original path below (the slide is never lost to the media source).
	if s.cfg.ImmichSettings().MediaSource == config.ImmichMediaSourceTranscoded {
		if s.serveVideoPlayback(c, id) {
			return
		}
	}

	// The per-asset cache: a published entry is a valid MP4 (the rename
	// publishes it atomically) and is served straight — the video was
	// fetched and converted once, not per slide.
	final := s.transcodeVideoCacheFile(id)
	if final != "" {
		if st, err := os.Stat(final); err == nil && st.Size() > 0 {
			s.serveLocalVideo(c, final)
			return
		}
	}

	// The as-is memo: an asset already probed as the browser-decodable
	// native subset never pays the preparation's download again — the
	// on-demand stream serves the original (the passthrough contract).
	s.asIsMu.Lock()
	asIs := s.asIsMemo[id]
	s.asIsMu.Unlock()
	if asIs {
		s.serveVideoOnDemand(c, id)
		return
	}

	// The background preparation (single-flight per asset, above): the
	// response streams the growing file while it is produced. The
	// element's own fetch — an unbounded range (no Range header, or a
	// suffix range) — is the waiting viewer; a bounded Range is the
	// preload's head fetch (best-effort). A preparation that publishes
	// nothing (upstream failure, a non-video original, the as-is
	// passthrough, no worker slot in time, or no cache-safe name)
	// degrades to the on-demand fetch — the route still answers, as
	// before.
	_, end, _ := parseVideoByteRange(c.Request)
	var viewerCtx context.Context
	if end < 0 {
		viewerCtx = c.Request.Context()
	}
	p := s.ensureVideoPrep(id, viewerCtx)
	if !s.awaitVideoPrepBytes(c, p, final) {
		s.serveVideoOnDemand(c, id)
		return
	}
	if fileHasBytes(final) {
		// The preparation published the cache file while we waited (or
		// a concurrent on-demand fetch did): the regular range-capable
		// serve.
		s.serveLocalVideo(c, final)
		return
	}
	s.serveGrowingVideo(c, p, final)
}

// serveVideoPlayback streams the asset's pre-generated playback MP4
// (the transcoded media source's video path) straight through from the
// server to the browser: the browser's Range header rides on the
// upstream request (the server answers 206 with the requested slice,
// so the deck's preload head fetch and the video element's seek fetches
// pull only the bytes they need), and the response mirrors the
// upstream's status (200 whole file, 206 partial, 416 unsatisfiable),
// content type, declared length, and Content-Range. It reports whether
// it answered (true) or the playback file is missing or unservable
// (false — the caller degrades to the original path; the route still
// answers, the deck never loses a slide to the media source). The
// body is streamed as it arrives (per-chunk — the response is
// progressive like the original path's growing stream, never buffered
// or cached board-side: the file never sits on the board).
func (s *Server) serveVideoPlayback(c *gin.Context, id string) bool {
	status, contentType, length, contentRange, body, err := s.immich.OpenPlayback(
		c.Request.Context(), id, c.Request.Header.Get("Range"))
	if err != nil {
		log.Printf("immich: playback %s unservable (%v); degrading to the original", id, err)
		return false
	}
	if body != nil {
		defer body.Close()
	}
	w := c.Writer
	if ct := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0])); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Accept-Ranges", "bytes")
	switch status {
	case http.StatusRequestedRangeNotSatisfiable:
		// The browser's range is past the file's end: mirror the
		// protocol answer (the element re-requests within the bounds).
		if contentRange != "" {
			w.Header().Set("Content-Range", contentRange)
		}
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return true
	case http.StatusPartialContent:
		if contentRange != "" {
			w.Header().Set("Content-Range", contentRange)
		}
		if length >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
		}
		w.WriteHeader(http.StatusPartialContent)
	default:
		if length >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
		}
		w.WriteHeader(http.StatusOK)
	}
	// The stream runs to the body's end (or the browser's leaving):
	// the copy's error is not actionable (see copyPlaybackBody) —
	// nothing is left to answer.
	copyPlaybackBody(w, body)
	return true
}

// copyPlaybackBody streams the playback body to the browser (the
// response is already in flight). The copy's error is intentionally
// discarded: it means the browser left mid-body (or the upstream
// stalled), the response ends with the reader, and there is nothing
// left to answer (the slide's next range re-fetch picks up where it
// stopped — the same recovery as the original path's growing stream).
func copyPlaybackBody(w http.ResponseWriter, body io.Reader) {
	_, _ = io.Copy(w, body)
}

// awaitVideoPrepBytes waits until the preparation's growing file (or
// the published cache file) has bytes — the point at which the response
// can stream something — or the preparation completes, and reports
// whether bytes exist at that point (a failed preparation that wrote
// some still reports true: the partial head of a growing fragmented
// file is a better answer than an error, and the browser plays it from
// the front).
func (s *Server) awaitVideoPrepBytes(c *gin.Context, p *videoPrep, final string) bool {
	has := func() bool {
		return fileHasBytes(p.growing) || fileHasBytes(final)
	}
	for {
		if has() {
			return true
		}
		select {
		case <-p.done:
			return has()
		case <-c.Request.Context().Done():
			return has()
		case <-time.After(videoTailTick):
		}
	}
}

// serveGrowingVideo streams the preparation's growing file to the
// browser as the file grows (video/mp4 — the response ends when the
// file is complete and fully sent, or the browser leaves): a bounded
// Range request is honored up to its end offset (a preload's head
// fetch — 206, the bytes the slide's activation re-fetches from the
// completed cache), and everything else runs from the front to the
// file's end (a suffix range's start is honored, its "no end" so is —
// the response runs with the file; the video element plays the head
// while the rest is still being written). The headers go out before
// the first byte (a body write would flush a default 200), and each
// chunk is flushed as it lands (the response is progressive — without
// the per-chunk flush the "growing" stream would wait on the handler's
// exit, the pre-fix stall). When the preparation renames the growing
// file to the cache file, the tail reads on from the cache file, so a
// response that started on the growing file always ends with the
// complete file (when the preparation completes).
func (s *Server) serveGrowingVideo(c *gin.Context, p *videoPrep, final string) {
	start, end, _ := parseVideoByteRange(c.Request)
	if start < 0 {
		start = 0
	}
	w := c.Writer
	w.Header().Set("Content-Type", "video/mp4")
	if end > 0 {
		// A bounded range (the preload's head fetch): 206 with the size
		// as far as the file exists (an honest estimate while it is
		// still growing — the head fetch reads its end offset, not the
		// total).
		total := grownSize(p.growing, final)
		if total < end {
			total = end
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end-1, total))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		// The whole file from the front (no usable Range, or a suffix
		// range — honored from its start and run to the file's end):
		// 200, no content length.
		w.WriteHeader(http.StatusOK)
	}
	flusher, _ := w.(http.Flusher)
	var off = start
	for {
		if n, _ := writeGrown(w, p.growing, final, &off, end); n > 0 && flusher != nil {
			flusher.Flush()
		}
		// end <= 0 is "no end" (absent header, or a suffix range "A-")
		// — the response runs to the file's end; a bounded range
		// (end > 0) closes at its end offset.
		if (end > 0 && off >= end) || (prepDone(p) && off >= grownSize(p.growing, final)) {
			break
		}
		select {
		case <-p.done:
		case <-c.Request.Context().Done():
			return
		case <-time.After(videoTailTick):
		}
	}
}

// writeGrown writes the growing file's new bytes at off to w (or the
// published cache file's, after the preparation renamed it), advancing
// off up to limit (a bounded range's end offset; limit <= 0 is no limit):
// the file is re-stat'd on every call, so a rename mid-stream is picked
// up (the tail continues from the cache file). It returns the bytes
// written (0 when the file has not grown past off yet).
func writeGrown(w http.ResponseWriter, growing, final string, off *int64, limit int64) (int64, error) {
	for _, path := range []string{growing, final} {
		st, err := os.Stat(path)
		if err != nil || st.Size() <= *off {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		if _, err := f.Seek(*off, io.SeekStart); err != nil {
			return 0, err
		}
		toCopy := st.Size() - *off
		if limit > 0 && toCopy > limit-*off {
			toCopy = limit - *off
		}
		n, err := io.Copy(w, io.LimitReader(f, toCopy))
		if err != nil {
			return n, err
		}
		*off += n
		return n, nil
	}
	return 0, nil
}

// fileHasBytes reports whether the file exists and is non-empty (an
// empty string path reports false).
func fileHasBytes(path string) bool {
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}

// grownSize is the size of the preparation's output as far as it exists
// (the published cache file when the preparation renamed it, the
// growing file while it is still being written).
func grownSize(growing, final string) int64 {
	if st, err := os.Stat(final); err == nil {
		return st.Size()
	}
	if st, err := os.Stat(growing); err == nil {
		return st.Size()
	}
	return 0
}

// prepDone reports whether the preparation has completed (successfully
// or failed — its done channel is closed).
func prepDone(p *videoPrep) bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// parseVideoByteRange parses the request's single "bytes=A-B" Range
// header (the browser's media fetches and a preload's head fetch) into
// a start offset and an exclusive end offset: (0, -1, false) is "no
// usable Range" (absent or malformed header — the whole file from the
// front, the response the element can always play). A suffix range
// "A-" has no end (-1).
func parseVideoByteRange(r *http.Request) (start, end int64, isRange bool) {
	spec := r.Header.Get("Range")
	if spec == "" {
		return 0, -1, false
	}
	spec = strings.TrimPrefix(spec, "bytes=")
	if i := strings.IndexByte(spec, '-'); i >= 0 {
		lo, err := strconv.ParseInt(spec[:i], 10, 64)
		if err != nil || lo < 0 {
			return 0, -1, false
		}
		hi := spec[i+1:]
		if hi == "" {
			return lo, -1, true
		}
		if hiEnd, err := strconv.ParseInt(hi, 10, 64); err == nil && hiEnd >= lo {
			return lo, hiEnd + 1, true
		}
	}
	return 0, -1, false
}

// serveVideoOnDemand is the video route's on-demand behavior — the
// background preparation's degradation (and its fallback when the
// preparation publishes nothing): the original is downloaded in the
// request, and the browser-decodable H.264/MP4 original streams
// through untouched; an H.264 original in another container is remuxed
// and the rest transcoded (the one-time transcode publishes to the
// per-asset cache), and a probe or transcode failure degrades to the
// original bytes (the route still answers — the same contract as the
// image route's transcode failure).
func (s *Server) serveVideoOnDemand(c *gin.Context, id string) {
	contentType, tmp, err := s.immich.DownloadOriginal(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusBadGateway, "immich_unavailable", err.Error())
		return
	}
	defer removeFile(tmp)
	originalCT := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))

	// Probe the original's first video stream: the codec decides the
	// presentation. A probe failure (the ffprobe CLI is absent, or the
	// original is corrupt) degrades to the original bytes — the route
	// still answers (the 502 is the upstream's failure, not the
	// probe's).
	codec, err := probeVideoCodec(tmp)
	if err != nil || codec == "" {
		s.serveLocalFileAs(c, tmp, contentType)
		return
	}
	// The browser-decodable subset: H.264 in an MP4 container streams
	// through untouched (byte-identical, no cache — the route's
	// pre-transcode behavior, as with non-HEIC images).
	if codec == "h264" && originalCT == "video/mp4" {
		s.serveLocalFileAs(c, tmp, "video/mp4")
		return
	}
	final := s.transcodeVideoCacheFile(id)
	if final == "" {
		// No cache-safe name for the id: the original streams through.
		s.serveLocalFileAs(c, tmp, contentType)
		return
	}
	var args []string
	if codec == "h264" {
		// H.264 in a container the browser does not play (MOV, MKV, …):
		// remux to MP4 without re-encoding (fast, lossless).
		args = []string{"-map", "0:v:0", "-map", "0:a:0?", "-c:v", "copy", "-c:a", "copy", "-f", "mp4", "-movflags", fragMP4Movflags}
	} else {
		// Every other video original (HEVC and the rest): transcode to
		// H.264/MP4 at the original's resolution (the one-time transcode
		// is cached per asset below).
		args = []string{"-map", "0:v:0", "-map", "0:a:0?", "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac", "-f", "mp4", "-movflags", fragMP4Movflags}
	}
	if err := s.runFFmpegToCache(c, id, tmp.Name(), final, args); err != nil {
		// A transcode failure degrades to the original bytes (the route
		// still answers; a video the browser cannot play shows as such,
		// as before the transcode).
		s.serveLocalFileAs(c, tmp, contentType)
		return
	}
	s.serveLocalVideo(c, final)
}

// probeVideoCodec reports the original's first video stream's codec name
// (the ffprobe CLI — the runtime image ships it): an empty string is "no
// video stream" (the original is not a playable video — the route
// degrades to the original).
func probeVideoCodec(f *os.File) (string, error) {
	out, err := exec.Command("ffprobe",
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=codec_name",
		"-of", "default=noprint_wrappers=1:nokey=1",
		f.Name()).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("probe the video original: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// runFFmpeg runs the ffmpeg CLI on the original (in) with args, writing
// the output to out — the background preparation's growing file (the
// route's progressive serving tails it while ffmpeg fills it; the
// caller renames it to the cache file on completion). The context
// bounds it (a hung encode must not hold the worker and its slot
// forever).
func runFFmpeg(ctx context.Context, in, out string, args []string) error {
	cmdArgs := append([]string{"-y", "-v", "error", "-i", in}, args...)
	cmdArgs = append(cmdArgs, out)
	if cmdOut, err := exec.CommandContext(ctx, "ffmpeg", cmdArgs...).CombinedOutput(); err != nil {
		return fmt.Errorf("transcode the video original: %v: %s", err, strings.TrimSpace(string(cmdOut)))
	}
	return nil
}

// runFFmpegToCache runs the ffmpeg CLI on the original (in, left for
// the caller to remove) with args, publishing the MP4 to the per-asset
// cache file: the output is written to a temp file and renamed into
// place, so a concurrent re-request never reads a half-written entry.
func (s *Server) runFFmpegToCache(c *gin.Context, id, in, final string, args []string) error {
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return fmt.Errorf("create the transcode cache dir: %w", err)
	}
	out, err := os.CreateTemp(filepath.Dir(final), ".transcode-*.tmp")
	if err != nil {
		return err
	}
	tmp := out.Name()
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := runFFmpeg(c.Request.Context(), in, tmp, args); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// transcodeVideoCacheFile is the per-asset cache file of the transcoded
// (or remuxed) MP4 (under the data dir — the deployment's data volume):
// empty when the asset id has no file-name-safe name (the cache is
// skipped, the original streams through).
func (s *Server) transcodeVideoCacheFile(id string) string {
	name := cacheName(id)
	if name == "" {
		return ""
	}
	return filepath.Join(s.cfg.DataDir, "immich-transcode", name+".mp4")
}

// serveLocalVideo streams a local MP4 file to the browser (video/mp4):
// http.ServeContent answers Range requests, so the video element can
// seek in the cached or transcoded file.
func (s *Server) serveLocalVideo(c *gin.Context, path string) {
	f, err := os.Open(path)
	if err != nil {
		fail(c, http.StatusInternalServerError, "video_unavailable", err.Error())
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		fail(c, http.StatusInternalServerError, "video_unavailable", err.Error())
		return
	}
	c.Header("Content-Type", "video/mp4")
	http.ServeContent(c.Writer, c.Request, filepath.Base(path), st.ModTime(), f)
}

// serveLocalFileAs streams a local file to the browser under
// contentType (the video route's passthrough and degradation paths: the
// original, untouched or when the probe or transcode fails). Range
// answers come free with http.ServeContent.
func (s *Server) serveLocalFileAs(c *gin.Context, f *os.File, contentType string) {
	st, err := f.Stat()
	if err != nil {
		fail(c, http.StatusInternalServerError, "video_unavailable", err.Error())
		return
	}
	c.Header("Content-Type", contentType)
	http.ServeContent(c.Writer, c.Request, "original", st.ModTime(), f)
}

// removeFile removes a temp file (a nil file is a no-op).
func removeFile(f *os.File) {
	if f != nil {
		os.Remove(f.Name())
	}
}

// immichAlbums lists the server's albums (the module settings' album
// picker). Same guards as the slideshow endpoint: 503 when the module is
// not configured, 502 when the Immich server is unreachable.
func (s *Server) immichAlbums(c *gin.Context) {
	if s.immich == nil || !s.cfg.ImmichConfigured() {
		fail(c, http.StatusServiceUnavailable, "immich_not_configured",
			"set the Immich server address in Settings \u2192 Modules \u2192 Immich")
		return
	}
	albums, err := s.immich.Albums(c.Request.Context())
	if err != nil {
		fail(c, http.StatusBadGateway, "immich_unavailable", err.Error())
		return
	}
	if albums == nil {
		albums = []immich.Album{}
	}
	c.JSON(http.StatusOK, gin.H{"albums": albums})
}

// --- Hermes chat ----------------------------------------------------------

func (s *Server) hermesChat(c *gin.Context) {
	if s.hermes == nil || !s.cfg.HermesConfigured() {
		fail(c, http.StatusServiceUnavailable, "hermes_not_configured", "set HERMES_BASE_URL in the settings UI or .env")
		return
	}
	var req hermes.ChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		fail(c, http.StatusBadRequest, "bad_request", "message is required")
		return
	}
	reply, err := s.hermes.Chat(c.Request.Context(), req)
	if err != nil {
		fail(c, http.StatusBadGateway, "hermes_unavailable", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"reply": reply})
}

// --- Hermes pushes ---------------------------------------------------------

type pushRequest struct {
	Markdown string `json:"markdown"`
	Source   string `json:"source,omitempty"`
}

func (s *Server) hermesPush(c *gin.Context) {
	if !s.cfg.PushConfigured() {
		fail(c, http.StatusServiceUnavailable, "push_not_configured", "set HERMES_PUSH_TOKEN in the settings UI or .env to enable pushes")
		return
	}
	if !s.pushAuthorized(c) {
		fail(c, http.StatusUnauthorized, "unauthorized",
			"present the push token as `Authorization: Bearer <token>`, `X-Hermes-Token: <token>`, or ?token=<token>")
		return
	}
	var pr pushRequest
	if err := c.ShouldBindJSON(&pr); err != nil {
		fail(c, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if strings.TrimSpace(pr.Markdown) == "" {
		fail(c, http.StatusBadRequest, "bad_request", "markdown is required")
		return
	}
	p, err := s.pushes.Save(&store.Push{Markdown: pr.Markdown, Source: pr.Source})
	if err != nil {
		fail(c, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	c.JSON(http.StatusCreated, gin.H{"push": p})
}

func (s *Server) pushAuthorized(c *gin.Context) bool {
	want := s.cfg.PushTokenEffective()
	var got string
	if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
		got = strings.TrimPrefix(h, "Bearer ")
	} else if h := c.GetHeader("X-Hermes-Token"); h != "" {
		got = h
	} else {
		got = c.Query("token")
	}
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (s *Server) listPushes(c *gin.Context) {
	limit := 100
	if v := c.Query("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			fail(c, http.StatusBadRequest, "bad_request", "limit must be a positive integer")
			return
		}
		limit = n
	}
	pushes, err := s.pushes.List(limit)
	if err != nil {
		fail(c, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if pushes == nil {
		pushes = []store.Push{}
	}
	c.JSON(http.StatusOK, gin.H{"pushes": pushes})
}

func (s *Server) latestPush(c *gin.Context) {
	p, err := s.pushes.Latest()
	if err != nil {
		if err == store.ErrNotFound {
			fail(c, http.StatusNotFound, "no_pushes", "no markdown has been pushed yet")
			return
		}
		fail(c, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"push": p})
}

func (s *Server) getPush(c *gin.Context) {
	p, err := s.pushes.Get(c.Param("id"))
	if err != nil {
		if err == store.ErrNotFound {
			fail(c, http.StatusNotFound, "push_not_found", "no push with id "+c.Param("id"))
			return
		}
		fail(c, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"push": p})
}

// --- Google OAuth endpoints -------------------------------------------------

func (s *Server) googleLogin(c *gin.Context) {
	if s.google == nil || s.google.Mode() != calendar.ModeOAuth {
		fail(c, http.StatusBadRequest, "oauth_not_configured", "Google OAuth client credentials are not set")
		return
	}
	if s.google.HasToken() {
		c.JSON(http.StatusOK, gin.H{"already_authorized": true})
		return
	}
	u := s.google.LoginURL()
	if u == "" {
		fail(c, http.StatusInternalServerError, "no_login_url", "could not build the OAuth login URL")
		return
	}
	c.JSON(http.StatusOK, gin.H{"login_url": u})
}

func (s *Server) googleCallback(c *gin.Context) {
	if s.google == nil || s.google.Mode() != calendar.ModeOAuth {
		fail(c, http.StatusBadRequest, "oauth_not_configured", "Google OAuth client credentials are not set")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	err := s.google.Callback(ctx, c.Query("code"))
	if err != nil {
		fail(c, http.StatusBadRequest, "auth_failed", err.Error())
		return
	}
	c.Redirect(http.StatusFound, "/?google_auth=ok")
}

// --- small utils ------------------------------------------------------------

func parseRange(c *gin.Context) (time.Time, time.Time, bool) {
	now := time.Now()
	var start, end time.Time
	if v := c.Query("start"); v != "" {
		t, ok := parseTimeParam(v)
		if !ok {
			return time.Time{}, time.Time{}, false
		}
		start = t
	} else {
		start = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	}
	if v := c.Query("end"); v != "" {
		t, ok := parseTimeParam(v)
		if !ok {
			return time.Time{}, time.Time{}, false
		}
		end = t
	} else {
		end = start.AddDate(0, 0, 60)
	}
	if end.Before(start) {
		end = start.AddDate(0, 0, 1)
	}
	return start, end, true
}

func parseTimeParam(v string) (time.Time, bool) {
	layouts := []struct {
		layout string
		eod    bool // date-only input means end of day
	}{
		{time.RFC3339, false},
		{"2006-01-02T15:04:05", false},
		{"2006-01-02", true},
	}
	for _, l := range layouts {
		t, err := time.ParseInLocation(l.layout, v, time.Local)
		if err != nil {
			continue
		}
		if l.eod {
			t = t.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
		}
		return t, true
	}
	return time.Time{}, false
}

// sortEvents orders events by start time. The RFC3339 start strings are
// parsed once up front: a comparator runs O(n log n) times, so parsing
// inside it would re-parse the same strings again and again.
func sortEvents(evs []apiEvent) {
	type decorated struct {
		ev    apiEvent
		start time.Time
		ok    bool
	}
	ds := make([]decorated, len(evs))
	for i := range evs {
		t, err := time.Parse(time.RFC3339, evs[i].Start)
		ds[i] = decorated{ev: evs[i], start: t, ok: err == nil}
	}
	sort.Slice(ds, func(i, j int) bool {
		if ds[i].ok && ds[j].ok {
			return ds[i].start.Before(ds[j].start)
		}
		return ds[i].ev.Start < ds[j].ev.Start
	})
	for i := range ds {
		evs[i] = ds[i].ev
	}
}
