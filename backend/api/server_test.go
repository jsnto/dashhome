package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"

	"github.com/jsnto/dashhome/backend/calendar"
	"github.com/jsnto/dashhome/backend/config"
	"github.com/jsnto/dashhome/backend/ha"
	"github.com/jsnto/dashhome/backend/hermes"
	"github.com/jsnto/dashhome/backend/store"
)

func init() { gin.SetMode(gin.TestMode) }

// --- fakes ---------------------------------------------------------------

type fakeGoogle struct {
	cals      []calendar.Calendar
	events    map[string][]calendar.Event
	err       error
	hasToken  bool
	loginURL  string
	lastStart time.Time
	lastEnd   time.Time
}

func (f *fakeGoogle) ListCalendars(ctx context.Context) ([]calendar.Calendar, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.cals, nil
}

func (f *fakeGoogle) ListEvents(ctx context.Context, id string, start, end time.Time) ([]calendar.Event, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.lastStart, f.lastEnd = start, end
	return f.events[id], nil
}

func (f *fakeGoogle) Mode() calendar.Mode                             { return calendar.ModeOAuth }
func (f *fakeGoogle) Configured() bool                                { return true }
func (f *fakeGoogle) BuildErr() error                                 { return nil }
func (f *fakeGoogle) HasToken() bool                                  { return f.hasToken }
func (f *fakeGoogle) LoginURL() string                                { return f.loginURL }
func (f *fakeGoogle) Callback(ctx context.Context, code string) error { return nil }

// newTestGoogleOAuth builds a real OAuth-mode Google client for handler tests.
func newTestGoogleOAuth(cache string) (*calendar.GoogleClient, error) {
	return calendar.NewGoogle(context.Background(), calendar.GoogleSettings{
		ClientID:     "id",
		ClientSecret: "secret",
		RedirectURI:  "https://example.com/cb",
		TokenCache:   cache,
	})
}

type fakeHA struct {
	states []ha.EntityState
	// svc records service calls and fails them as configured.
	svcCalls []string
	svcErr   error
}

func (f *fakeHA) GetStates(ctx context.Context) ([]ha.EntityState, error) { return f.states, nil }

func (f *fakeHA) CallService(ctx context.Context, service string, data map[string]any) (map[string]any, error) {
	f.svcCalls = append(f.svcCalls, fmt.Sprintf("%s:%v", service, data))
	if f.svcErr != nil {
		return nil, f.svcErr
	}
	return map[string]any{"success": true}, nil
}

// fakeDash implements ha.DashboardsClient and records every call so tests
// can assert force/reload handling without a real WS server.
type fakeDash struct {
	mu        sync.Mutex
	list      []ha.Dashboard
	listErr   error
	configRaw json.RawMessage
	configErr error
	calls     []string
}

func (f *fakeDash) ListDashboards(ctx context.Context, force bool) ([]ha.Dashboard, error) {
	f.record(fmt.Sprintf("list:force=%v", force))
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.list, nil
}

func (f *fakeDash) GetDashboardConfig(ctx context.Context, urlPath string, force bool) (json.RawMessage, error) {
	f.record(fmt.Sprintf("config:%q:force=%v", urlPath, force))
	if f.configErr != nil {
		return nil, f.configErr
	}
	if f.configRaw == nil {
		return json.RawMessage(`{"views":[{"title":"Overview"}]}`), nil
	}
	return f.configRaw, nil
}

func (f *fakeDash) record(call string) {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()
}

type fakeHermes struct {
	reply   string
	err     error
	lastReq hermes.ChatRequest
}

func (f *fakeHermes) Chat(ctx context.Context, req hermes.ChatRequest) (string, error) {
	f.lastReq = req
	return f.reply, f.err
}

// --- helpers ---------------------------------------------------------------

func newServer(t *testing.T, cfg *config.Config, google GoogleAPI, haC ha.StatesClient, haSvc ha.ServiceCaller, herm hermes.Chatter, haDash ha.DashboardsClient, imm ImmichClient) *gin.Engine {
	t.Helper()
	pushes, err := store.NewFileStore(filepath.Join(t.TempDir(), "pushes"))
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(cfg, google, haC, haSvc, haDash, herm, pushes, imm).Engine()
}

func do(r *gin.Engine, method, path string, body any, hdr map[string]string) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = strings.NewReader(string(b))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	if hdr == nil {
		hdr = map[string]string{"Content-Type": "application/json"}
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func cfgFor(t *testing.T) *config.Config {
	return &config.Config{
		Port:      "3000",
		PushToken: "push-tok",
		Board: config.Board{
			HALabels: map[string]string{"climate.thermo": "Living heat"},
			Calendars: []config.CalendarRef{
				{ID: "personal@example.com", Label: "Personal"},
			},
		},
	}
}

// strPtr returns a pointer to s (the Immich API key's field is a pointer:
// nil = the stored key is kept on save).
func strPtr(s string) *string { return &s }

// haCfgFor returns cfgFor with Home Assistant configured in the
// environment (for handlers that require a configured HA client).
func haCfgFor(t *testing.T) *config.Config {
	cfg := cfgFor(t)
	cfg.HAURL, cfg.HAToken = "https://ha.local", "tok"
	return cfg
}

func testTime(s string) time.Time {
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return ts
}

// --- config / health ---------------------------------------------------------

func TestHealthz(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/healthz", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d", w.Code)
	}
}

func TestGetConfig(t *testing.T) {
	cfg := cfgFor(t)
	cfg.HAURL, cfg.HAToken = "https://ha.local", "tok"
	cfg.HermesBaseURL = "https://hermes.local"
	g := &fakeGoogle{hasToken: true, cals: []calendar.Calendar{{ID: "personal@example.com", Summary: "Personal"}}}
	r := newServer(t, cfg, g, &fakeHA{}, &fakeHA{}, &fakeHermes{}, nil, nil)
	w := do(r, "GET", "/api/config", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Integrations struct {
			Homeassistant bool `json:"homeassistant"`
			Google        struct {
				Configured    bool   `json:"configured"`
				Mode          string `json:"mode"`
				LoginRequired bool   `json:"login_required"`
			} `json:"google"`
			HermesChat bool `json:"hermes_chat"`
			HermesPush bool `json:"hermes_push"`
		} `json:"integrations"`
		Board struct {
			HAEntityIDs []string `json:"ha_entities"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Integrations.Homeassistant || !resp.Integrations.HermesChat || !resp.Integrations.HermesPush {
		t.Errorf("integrations = %+v", resp.Integrations)
	}
	if !resp.Integrations.Google.Configured || resp.Integrations.Google.LoginRequired {
		t.Errorf("google = %+v", resp.Integrations.Google)
	}
}

func TestGetConfigUnconfiguredGoogle(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/config", nil, nil)
	var resp struct {
		Integrations struct {
			Google struct {
				Configured bool `json:"configured"`
			} `json:"google"`
		} `json:"integrations"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Integrations.Google.Configured {
		t.Error("google should be unconfigured")
	}
}

// The board file is deliberately non-secret, but GET /api/config must never
// leak the environment-derived secrets either. Every value configured here
// must be absent from the response body.
func TestGetConfigSecretFree(t *testing.T) {
	cfg := cfgFor(t)
	cfg.HAURL, cfg.HAToken = "https://ha.local", "super-secret-ha-token"
	cfg.HermesBaseURL = "https://hermes.local"
	cfg.HermesAuthValue = "Bearer super-secret-hermes-key"
	cfg.PushToken = "super-secret-push-token"
	cfg.Google.ClientID = "12345.apps.googleusercontent.com"
	cfg.Google.ClientSecret = "super-secret-google-client"
	cfg.Google.AccessToken = "ya29.super-secret-google-access"
	cfg.Board.Immich = &config.ImmichSettings{
		URL: "http://immich.local:2283", APIKey: strPtr("super-secret-immich-key"),
	}
	g := &fakeGoogle{hasToken: true, cals: []calendar.Calendar{{ID: "personal@example.com", Summary: "Personal"}}}
	r := newServer(t, cfg, g, &fakeHA{}, &fakeHA{}, &fakeHermes{}, nil, nil)
	w := do(r, "GET", "/api/config", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, secret := range []string{
		"super-secret-ha-token",
		"super-secret-hermes-key",
		"super-secret-push-token",
		"super-secret-google-client",
		"super-secret-google-access",
		"super-secret-immich-key",
	} {
		if strings.Contains(body, secret) {
			t.Errorf("GET /api/config leaked secret %q in: %s", secret, body)
		}
	}
}

func TestPutConfigRefresh(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"ha_entities":["climate.thermo"],"refresh_seconds":30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	// Valid update: accepted, in-memory and on-disk, and visible via GET.
	w := do(r, "PUT", "/api/config/refresh", map[string]any{"refresh_seconds": 45}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Board struct {
			RefreshSeconds int `json:"refresh_seconds"`
		} `json:"board"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Board.RefreshSeconds != 45 {
		t.Errorf("response refresh_seconds = %d, want 45", resp.Board.RefreshSeconds)
	}
	if cfg.RefreshSeconds() != 45 {
		t.Errorf("in-memory RefreshSeconds = %d, want 45", cfg.RefreshSeconds())
	}
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), `"refresh_seconds": 45`) {
		t.Errorf("file not updated: %s", data)
	}
	if !strings.Contains(string(data), `"climate.thermo"`) {
		t.Errorf("other board fields not preserved: %s", data)
	}
	wg := do(r, "GET", "/api/config", nil, nil)
	var getResp struct {
		Board struct {
			RefreshSeconds int `json:"refresh_seconds"`
		} `json:"board"`
	}
	json.NewDecoder(wg.Body).Decode(&getResp)
	if getResp.Board.RefreshSeconds != 45 {
		t.Errorf("GET refresh_seconds = %d, want 45", getResp.Board.RefreshSeconds)
	}
}

func TestPutConfigRefreshInvalid(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"refresh_seconds":30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	cases := []struct {
		name string
		body any
	}{
		{"zero", map[string]any{"refresh_seconds": 0}},
		{"below-min", map[string]any{"refresh_seconds": 4}},
		{"above-max", map[string]any{"refresh_seconds": 3601}},
		{"negative", map[string]any{"refresh_seconds": -5}},
		{"string", map[string]any{"refresh_seconds": "45"}},
		{"missing", map[string]any{}},
		{"wrong-type-body", "not-json"},
	}
	for _, tc := range cases {
		w := do(r, "PUT", "/api/config/refresh", tc.body, map[string]string{"Content-Type": "application/json"})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: code = %d, want 400: %s", tc.name, w.Code, w.Body.String())
		}
	}
	if cfg.RefreshSeconds() != 30 {
		t.Errorf("in-memory RefreshSeconds = %d, want unchanged 30", cfg.RefreshSeconds())
	}
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), `"refresh_seconds":30`) && !strings.Contains(string(data), `"refresh_seconds": 30`) {
		t.Errorf("file changed after invalid PUTs: %s", data)
	}
}

func TestPutConfigRefreshNoBoardFile(t *testing.T) {
	cfg := cfgFor(t)
	cfg.BoardFile = ""
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)
	w := do(r, "PUT", "/api/config/refresh", map[string]any{"refresh_seconds": 45}, nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d, want 503: %s", w.Code, w.Body.String())
	}
}

// Docker auto-creates a missing bind-mount source as a directory at the
// host path, so the container can see a directory at the board path: the
// write cannot succeed, and the handler must report an honest 5xx storage
// error with a not-writable detail — not 400 bad_refresh_seconds, which
// would imply the user's input was invalid.
func TestPutConfigRefreshBoardFileNotWritable(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.Mkdir(file, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	cfg.Board.RefreshSeconds = 15
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "PUT", "/api/config/refresh", map[string]any{"refresh_seconds": 45}, nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d, want 503: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Error  string `json:"error"`
		Detail string `json:"detail"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Error != "board_file_not_writable" {
		t.Errorf("error = %q, want board_file_not_writable", resp.Error)
	}
	if !strings.Contains(resp.Detail, "not writable") {
		t.Errorf("detail = %q, want a not-writable explanation", resp.Detail)
	}
	if cfg.RefreshSeconds() != 15 {
		t.Errorf("in-memory RefreshSeconds = %d, want unchanged 15", cfg.RefreshSeconds())
	}
}

// GET /api/config always exposes the effective view layout: when the board
// file sets no views, clients still get the complete default layout.
func TestGetConfigViewsDefault(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"refresh_seconds": 30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "GET", "/api/config", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Board struct {
			Views struct {
				Order        []string          `json:"order"`
				Hidden       []string          `json:"hidden"`
				CalendarMode string            `json:"calendar_mode"`
				Sizes        map[string]string `json:"sizes"`
			} `json:"views"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	got := resp.Board.Views
	if len(got.Order) != 4 || got.Order[0] != "calendar" || got.Order[1] != "chat" ||
		got.Order[2] != "home" || got.Order[3] != "push" {
		t.Errorf("default views.order = %v", got.Order)
	}
	if len(got.Hidden) != 0 {
		t.Errorf("default views.hidden = %v, want empty", got.Hidden)
	}
	if got.CalendarMode != "month" {
		t.Errorf("default views.calendar_mode = %q, want month", got.CalendarMode)
	}
	if len(got.Sizes) != 4 || got.Sizes["calendar"] != "m" || got.Sizes["chat"] != "m" ||
		got.Sizes["home"] != "m" || got.Sizes["push"] != "m" {
		t.Errorf("default views.sizes = %v, want every view at the default step", got.Sizes)
	}
}

func TestPutConfigViews(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"refresh_seconds": 45}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	cfg.Board.RefreshSeconds = 45
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	// Full update: order, hidden, calendar mode, and per-tile sizes in one
	// request.
	body := map[string]any{
		"order":         []string{"chat", "home", "push", "calendar"},
		"hidden":        []string{"home"},
		"calendar_mode": "schedule",
		"sizes":         map[string]string{"calendar": "l", "push": "xl"},
	}
	w := do(r, "PUT", "/api/config/views", body, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Board struct {
			RefreshSeconds int `json:"refresh_seconds"`
			Views          struct {
				Order        []string          `json:"order"`
				Hidden       []string          `json:"hidden"`
				CalendarMode string            `json:"calendar_mode"`
				Sizes        map[string]string `json:"sizes"`
			} `json:"views"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Board.RefreshSeconds != 45 {
		t.Errorf("response refresh_seconds = %d, want preserved 45", resp.Board.RefreshSeconds)
	}
	if len(resp.Board.Views.Order) != 4 || resp.Board.Views.Order[0] != "chat" || resp.Board.Views.CalendarMode != "schedule" {
		t.Errorf("response views = %+v", resp.Board.Views)
	}
	// The provided size entries change, the rest keep the default step.
	if resp.Board.Views.Sizes["calendar"] != "l" || resp.Board.Views.Sizes["push"] != "xl" ||
		resp.Board.Views.Sizes["chat"] != "m" || resp.Board.Views.Sizes["home"] != "m" {
		t.Errorf("response views.sizes = %v", resp.Board.Views.Sizes)
	}

	// Persisted to the board file, other fields preserved.
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), `"views"`) || !strings.Contains(string(data), `"calendar_mode": "schedule"`) ||
		!strings.Contains(string(data), `"calendar": "l"`) || !strings.Contains(string(data), `"push": "xl"`) {
		t.Errorf("views not written to the board file: %s", data)
	}
	if !strings.Contains(string(data), `"refresh_seconds": 45`) {
		t.Errorf("other board fields not preserved: %s", data)
	}
	// Partial update: only the order changes; hidden and mode keep their
	// stored values.
	w = do(r, "PUT", "/api/config/views", map[string]any{
		"order": []string{"push", "calendar", "chat", "home"},
	}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Board.Views.Order) != 4 || resp.Board.Views.Order[0] != "push" {
		t.Errorf("partial update order = %+v", resp.Board.Views.Order)
	}
	if len(resp.Board.Views.Hidden) != 1 || resp.Board.Views.Hidden[0] != "home" || resp.Board.Views.CalendarMode != "schedule" {
		t.Errorf("partial update lost hidden/mode: %+v", resp.Board.Views)
	}
	if resp.Board.Views.Sizes["calendar"] != "l" || resp.Board.Views.Sizes["push"] != "xl" {
		t.Errorf("partial update lost sizes: %+v", resp.Board.Views.Sizes)
	}

	// Visible via GET /api/config.
	wg := do(r, "GET", "/api/config", nil, nil)
	var getResp struct {
		Board struct {
			Views struct {
				Order        []string          `json:"order"`
				Hidden       []string          `json:"hidden"`
				CalendarMode string            `json:"calendar_mode"`
				Sizes        map[string]string `json:"sizes"`
			} `json:"views"`
		} `json:"board"`
	}
	json.NewDecoder(wg.Body).Decode(&getResp)
	if len(getResp.Board.Views.Order) != 4 || getResp.Board.Views.Order[0] != "push" ||
		len(getResp.Board.Views.Hidden) != 1 || getResp.Board.Views.CalendarMode != "schedule" {
		t.Errorf("GET views = %+v", getResp.Board.Views)
	}
	if getResp.Board.Views.Sizes["calendar"] != "l" || getResp.Board.Views.Sizes["push"] != "xl" {
		t.Errorf("GET views.sizes = %v", getResp.Board.Views.Sizes)
	}

	// Partial update: only one tile's size changes; the other tiles keep
	// their stored sizes.
	w = do(r, "PUT", "/api/config/views", map[string]any{
		"sizes": map[string]string{"chat": "s"},
	}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Board.Views.Sizes["chat"] != "s" || resp.Board.Views.Sizes["calendar"] != "l" ||
		resp.Board.Views.Sizes["push"] != "xl" || resp.Board.Views.Sizes["home"] != "m" {
		t.Errorf("sizes-only update = %+v", resp.Board.Views.Sizes)
	}

	// Clearing the hidden set: an empty array is valid.
	w = do(r, "PUT", "/api/config/views", map[string]any{"hidden": []string{}}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Board.Views.Hidden) != 0 {
		t.Errorf("hidden not cleared: %+v", resp.Board.Views.Hidden)
	}
}

func TestPutConfigViewsInvalid(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"refresh_seconds": 30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	cases := []struct {
		name string
		body any
	}{
		{"order-missing-view", map[string]any{"order": []string{"calendar", "chat", "home"}}},
		{"order-duplicate", map[string]any{"order": []string{"calendar", "calendar", "home", "push"}}},
		{"order-unknown-id", map[string]any{"order": []string{"calendar", "chat", "home", "nope"}}},
		{"hidden-unknown-id", map[string]any{"hidden": []string{"nope"}}},
		{"hidden-duplicate", map[string]any{"hidden": []string{"push", "push"}}},
		{"mode-invalid", map[string]any{"calendar_mode": "grid"}},
		{"sizes-unknown-key", map[string]any{"sizes": map[string]string{"nope": "m"}}},
		{"sizes-invalid-value", map[string]any{"sizes": map[string]string{"calendar": "giant"}}},
		{"sizes-mixed-invalid", map[string]any{"sizes": map[string]string{"home": "l", "push": "huge"}}},
		{"wrong-type-body", "not-json"},
	}
	for _, tc := range cases {
		w := do(r, "PUT", "/api/config/views", tc.body, map[string]string{"Content-Type": "application/json"})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: code = %d, want 400: %s", tc.name, w.Code, w.Body.String())
		}
		var resp struct {
			Error string `json:"error"`
		}
		json.NewDecoder(w.Body).Decode(&resp)
		if resp.Error != "bad_views" && resp.Error != "bad_request" {
			t.Errorf("%s: error = %q, want bad_views/bad_request", tc.name, resp.Error)
		}
	}

	// Invalid updates leave the effective layout at the default.
	v := cfg.ViewConfig()
	if len(v.Order) != 4 || v.Order[0] != "calendar" || len(v.Hidden) != 0 || v.CalendarMode != "month" {
		t.Errorf("state changed by invalid updates: %+v", v)
	}
	if len(v.Sizes) != 4 || v.Sizes["calendar"] != "m" || v.Sizes["chat"] != "m" ||
		v.Sizes["home"] != "m" || v.Sizes["push"] != "m" {
		t.Errorf("sizes changed by invalid updates: %v", v.Sizes)
	}
	data, _ := os.ReadFile(file)
	if strings.Contains(string(data), `"views"`) {
		t.Errorf("invalid updates wrote to the board file: %s", data)
	}
}

func TestPutConfigViewsNoBoardFile(t *testing.T) {
	cfg := cfgFor(t)
	cfg.BoardFile = ""
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)
	w := do(r, "PUT", "/api/config/views", map[string]any{"hidden": []string{"push"}}, nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d, want 503: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Error string `json:"error"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Error != "no_board_file" {
		t.Errorf("error = %q, want no_board_file", resp.Error)
	}
}

func TestPutConfigViewsBoardFileNotWritable(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.Mkdir(file, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	cfg.Board.RefreshSeconds = 15
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "PUT", "/api/config/views", map[string]any{"hidden": []string{"push"}}, nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d, want 503: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Error  string `json:"error"`
		Detail string `json:"detail"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Error != "board_file_not_writable" {
		t.Errorf("error = %q, want board_file_not_writable", resp.Error)
	}
	if !strings.Contains(resp.Detail, "not writable") {
		t.Errorf("detail = %q, want a not-writable explanation", resp.Detail)
	}
	v := cfg.ViewConfig()
	if len(v.Hidden) != 0 {
		t.Errorf("in-memory hidden = %v, want unchanged", v.Hidden)
	}
}

func TestPutConfigGrid(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"refresh_seconds": 45}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	cfg.Board.RefreshSeconds = 45
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	// Persist the grid dimensions; the board file's other fields are kept.
	w := do(r, "PUT", "/api/config/grid", map[string]any{"cols": 8, "rows": 10}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Board struct {
			RefreshSeconds int            `json:"refresh_seconds"`
			Grid           map[string]int `json:"grid"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Board.RefreshSeconds != 45 {
		t.Errorf("response refresh_seconds = %d, want preserved 45", resp.Board.RefreshSeconds)
	}
	if resp.Board.Grid["cols"] != 8 || resp.Board.Grid["rows"] != 10 {
		t.Errorf("response grid = %+v, want 8x10", resp.Board.Grid)
	}

	// Persisted to the board file, other fields preserved.
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), `"grid"`) || !strings.Contains(string(data), `"cols": 8`) ||
		!strings.Contains(string(data), `"rows": 10`) {
		t.Errorf("grid not written to the board file: %s", data)
	}
	if !strings.Contains(string(data), `"refresh_seconds": 45`) {
		t.Errorf("other board fields not preserved: %s", data)
	}

	// Visible via GET /api/config.
	wg := do(r, "GET", "/api/config", nil, nil)
	var getResp struct {
		Board struct {
			Grid map[string]int `json:"grid"`
		} `json:"board"`
	}
	json.NewDecoder(wg.Body).Decode(&getResp)
	if getResp.Board.Grid["cols"] != 8 || getResp.Board.Grid["rows"] != 10 {
		t.Errorf("GET grid = %+v, want 8x10", getResp.Board.Grid)
	}
}

func TestPutConfigGridInvalid(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"refresh_seconds": 30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	cases := []struct {
		name string
		body any
	}{
		{"cols-below-min", map[string]any{"cols": 0, "rows": 12}},
		{"cols-above-max", map[string]any{"cols": 25, "rows": 12}},
		{"rows-below-min", map[string]any{"cols": 12, "rows": 0}},
		{"rows-above-max", map[string]any{"cols": 12, "rows": 25}},
		{"missing-cols", map[string]any{"rows": 12}},
		{"missing-both", map[string]any{}},
		{"wrong-type", "not-json"},
	}
	for _, tc := range cases {
		w := do(r, "PUT", "/api/config/grid", tc.body, map[string]string{"Content-Type": "application/json"})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: code = %d, want 400: %s", tc.name, w.Code, w.Body.String())
		}
		var resp struct {
			Error string `json:"error"`
		}
		json.NewDecoder(w.Body).Decode(&resp)
		if resp.Error != "bad_grid" && resp.Error != "bad_request" {
			t.Errorf("%s: error = %q, want bad_grid/bad_request", tc.name, resp.Error)
		}
	}

	// Invalid updates leave the effective grid at the default and the file
	// untouched.
	if cols, rows := cfg.GridDims(); cols != 12 || rows != 12 {
		t.Errorf("grid changed by invalid updates: %dx%d", cols, rows)
	}
	data, _ := os.ReadFile(file)
	if strings.Contains(string(data), `"grid"`) {
		t.Errorf("invalid updates wrote to the board file: %s", data)
	}
}

func TestPutConfigGridRepairsViews(t *testing.T) {
	// Shrinking the grid repairs stored placements that no longer fit: the
	// write succeeds (repair, not a write error), and the answer serves
	// the repaired layout.
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"views": {"geometry": {"chat": {"x": 7, "y": 1, "w": 6, "h": 1}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "PUT", "/api/config/grid", map[string]any{"cols": 6, "rows": 6}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Board struct {
			Views struct {
				Geometry map[string]map[string]int `json:"geometry"`
			} `json:"views"`
		} `json:"board"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Board.Views.Geometry) != 0 {
		t.Errorf("repaired geometry = %+v, want empty (chat falls back to auto placement)", resp.Board.Views.Geometry)
	}
}

func TestPutConfigViewsGeometryAndHATiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"refresh_seconds": 45}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	cfg.Board.RefreshSeconds = 45
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	type viewsJSON struct {
		Order        []string                  `json:"order"`
		Hidden       []string                  `json:"hidden"`
		CalendarMode string                    `json:"calendar_mode"`
		Sizes        map[string]string         `json:"sizes"`
		Geometry     map[string]map[string]int `json:"geometry"`
		HATiles      []map[string]string       `json:"ha_tiles"`
	}
	type boardResp struct {
		Board struct {
			RefreshSeconds int       `json:"refresh_seconds"`
			Views          viewsJSON `json:"views"`
		} `json:"board"`
	}

	// Full update: geometry + HA tiles in one request. The order is a
	// permutation of the board tile IDs (the four views plus both HA
	// tiles).
	w := do(r, "PUT", "/api/config/views", map[string]any{
		"order":         []string{"chat", "home", "ha-1", "push", "calendar", "ha-2"},
		"calendar_mode": "month",
		"sizes":         map[string]string{"ha-1": "s"},
		"geometry": map[string]any{
			"chat": map[string]int{"x": 1, "y": 1, "w": 3, "h": 2},
			"home": map[string]int{"x": 4, "y": 1, "w": 3, "h": 2},
			"ha-1": map[string]int{"x": 1, "y": 3, "w": 2, "h": 1},
		},
		"ha_tiles": []map[string]any{
			{"id": "ha-1", "entity": "light.kitchen", "label": "Kitchen", "kind": "button"},
			{"id": "ha-2", "entity": "sensor.temp", "label": "Temp", "kind": "visual"},
		},
	}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp1 boardResp
	json.NewDecoder(w.Body).Decode(&resp1)
	v := resp1.Board.Views
	if len(v.Order) != 6 || v.Order[2] != "ha-1" || v.Order[5] != "ha-2" {
		t.Errorf("response order = %v", v.Order)
	}
	if len(v.HATiles) != 2 || v.HATiles[0]["entity"] != "light.kitchen" || v.HATiles[1]["kind"] != "visual" {
		t.Errorf("response ha_tiles = %+v", v.HATiles)
	}
	if len(v.Geometry) != 3 {
		t.Errorf("response geometry = %+v", v.Geometry)
	}
	if v.Geometry["chat"]["w"] != 3 || v.Geometry["chat"]["h"] != 2 {
		t.Errorf("chat geometry = %+v", v.Geometry["chat"])
	}
	if v.Sizes["ha-1"] != "s" {
		t.Errorf("ha-1 size = %q", v.Sizes["ha-1"])
	}
	if resp1.Board.RefreshSeconds != 45 {
		t.Errorf("refresh_seconds = %d, want preserved 45", resp1.Board.RefreshSeconds)
	}

	// Persisted to the board file.
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), `"geometry"`) || !strings.Contains(string(data), `"ha_tiles"`) ||
		!strings.Contains(string(data), `"light.kitchen"`) {
		t.Errorf("geometry/ha_tiles not written to the board file: %s", data)
	}

	// Partial update: only one tile's placement changes; a null entry
	// clears a placement; the other fields keep their values.
	w = do(r, "PUT", "/api/config/views", map[string]any{
		"geometry": map[string]any{
			"home": map[string]int{"x": 4, "y": 1, "w": 3, "h": 3},
			"chat": nil,
		},
	}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	// Fresh struct: json.Decode merges maps into a reused struct.
	var resp2 boardResp
	json.NewDecoder(w.Body).Decode(&resp2)
	v = resp2.Board.Views
	if len(v.Geometry) != 2 {
		t.Fatalf("partial geometry = %+v, want ha-1 and the new home placement", v.Geometry)
	}
	if v.Geometry["home"]["h"] != 3 {
		t.Errorf("home geometry = %+v", v.Geometry["home"])
	}
	if _, ok := v.Geometry["chat"]; ok {
		t.Errorf("chat geometry not cleared: %+v", v.Geometry)
	}
	if len(v.HATiles) != 2 {
		t.Errorf("partial update lost ha_tiles: %+v", v.HATiles)
	}

	// Visible via GET /api/config.
	wg := do(r, "GET", "/api/config", nil, nil)
	var getResp boardResp
	json.NewDecoder(wg.Body).Decode(&getResp)
	if len(getResp.Board.Views.Geometry) != 2 || len(getResp.Board.Views.HATiles) != 2 {
		t.Errorf("GET views = %+v", getResp.Board.Views)
	}
}

func TestPutConfigViewsGeometryHATilesInvalid(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"refresh_seconds": 30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := cfgFor(t)
	cfg.BoardFile = file
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	cases := []struct {
		name string
		body any
	}{
		{"geometry-out-of-bounds", map[string]any{"geometry": map[string]any{"calendar": map[string]int{"x": 13, "y": 1, "w": 2, "h": 1}}}},
		{"geometry-too-wide", map[string]any{"geometry": map[string]any{"calendar": map[string]int{"x": 1, "y": 1, "w": 13, "h": 1}}}},
		{"geometry-crosses-edge", map[string]any{"geometry": map[string]any{"calendar": map[string]int{"x": 12, "y": 1, "w": 2, "h": 1}}}},
		{"geometry-below-bottom", map[string]any{"geometry": map[string]any{"calendar": map[string]int{"x": 1, "y": 13, "w": 2, "h": 1}}}},
		{"geometry-crosses-bottom", map[string]any{"geometry": map[string]any{"calendar": map[string]int{"x": 1, "y": 12, "w": 2, "h": 2}}}},
		{"geometry-zero-height", map[string]any{"geometry": map[string]any{"calendar": map[string]int{"x": 1, "y": 1, "w": 2, "h": 0}}}},
		{"geometry-unknown-tile", map[string]any{"geometry": map[string]any{"nope": map[string]int{"x": 1, "y": 1, "w": 2, "h": 1}}}},
		{"geometry-not-an-object", map[string]any{"geometry": map[string]any{"calendar": "wide"}}},
		{"ha-tiles-bad-id", map[string]any{"ha_tiles": []map[string]any{{"id": "nope", "entity": "light.x", "kind": "button"}}}},
		{"ha-tiles-empty-entity", map[string]any{"ha_tiles": []map[string]any{{"id": "ha-1", "entity": "", "kind": "button"}}}},
		{"ha-tiles-bad-kind", map[string]any{"ha_tiles": []map[string]any{{"id": "ha-1", "entity": "light.x", "kind": "grid"}}}},
		{"ha-tiles-duplicate", map[string]any{"ha_tiles": []map[string]any{{"id": "ha-1", "entity": "light.x", "kind": "button"}, {"id": "ha-1", "entity": "light.y", "kind": "visual"}}}},
		{"order-with-unknown-ha-id", map[string]any{"order": []string{"calendar", "chat", "home", "push", "ha-nope"}}},
		{"sizes-unknown-ha-key", map[string]any{"sizes": map[string]string{"ha-nope": "m"}}},
		{"hidden-unknown-ha-id", map[string]any{"hidden": []string{"ha-nope"}}},
	}
	for _, tc := range cases {
		w := do(r, "PUT", "/api/config/views", tc.body, map[string]string{"Content-Type": "application/json"})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: code = %d, want 400: %s", tc.name, w.Code, w.Body.String())
		}
		var resp struct {
			Error string `json:"error"`
		}
		json.NewDecoder(w.Body).Decode(&resp)
		if resp.Error != "bad_views" && resp.Error != "bad_request" {
			t.Errorf("%s: error = %q, want bad_views/bad_request", tc.name, resp.Error)
		}
	}

	// Invalid updates leave the effective layout at the default.
	v := cfg.ViewConfig()
	if len(v.Order) != 4 || len(v.Hidden) != 0 || len(v.Geometry) != 0 || len(v.HATiles) != 0 {
		t.Errorf("state changed by invalid updates: %+v", v)
	}
	data, _ := os.ReadFile(file)
	if strings.Contains(string(data), `"views"`) || strings.Contains(string(data), `"geometry"`) || strings.Contains(string(data), `"ha_tiles"`) {
		t.Errorf("invalid updates wrote to the board file: %s", data)
	}
}

// --- Home Assistant service calls (button tiles) ---------------------------

func TestHAServiceCall(t *testing.T) {
	f := &fakeHA{states: []ha.EntityState{{EntityID: "light.kitchen", State: "on"}}}
	r := newServer(t, haCfgFor(t), nil, f, f, nil, nil, nil)

	for _, tc := range []struct {
		action string
		want   string
	}{
		{"toggle", "toggle:map[entity_id:light.kitchen]"},
		{"turn_on", "turn_on:map[entity_id:light.kitchen]"},
		{"turn_off", "turn_off:map[entity_id:light.kitchen]"},
	} {
		w := do(r, "POST", "/api/ha/service", map[string]any{"entity_id": "light.kitchen", "action": tc.action}, nil)
		if w.Code != 200 {
			t.Fatalf("%s: code = %d: %s", tc.action, w.Code, w.Body.String())
		}
		var resp struct {
			OK       bool           `json:"ok"`
			EntityID string         `json:"entity_id"`
			Action   string         `json:"action"`
			Result   map[string]any `json:"result"`
		}
		json.NewDecoder(w.Body).Decode(&resp)
		if !resp.OK || resp.EntityID != "light.kitchen" || resp.Action != tc.action {
			t.Errorf("%s: resp = %+v", tc.action, resp)
		}
	}
	if len(f.svcCalls) != 3 || f.svcCalls[0] != "toggle:map[entity_id:light.kitchen]" {
		t.Errorf("service calls = %v", f.svcCalls)
	}
}

func TestHAServiceCallInvalidAction(t *testing.T) {
	f := &fakeHA{}
	r := newServer(t, haCfgFor(t), nil, f, f, nil, nil, nil)

	// A free-form service or data payload is refused: only the fixed
	// allowlist of standard actions is offered.
	for _, body := range []any{
		map[string]any{"entity_id": "light.kitchen", "action": "open"},
		map[string]any{"entity_id": "light.kitchen", "action": "homeassistant/toggle"},
		map[string]any{"entity_id": ""},
		map[string]any{},
	} {
		w := do(r, "POST", "/api/ha/service", body, nil)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("body %v: code = %d, want 400: %s", body, w.Code, w.Body.String())
		}
	}
	if len(f.svcCalls) != 0 {
		t.Errorf("refused actions reached HA: %v", f.svcCalls)
	}
}

func TestHAServiceCallNotConfigured(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "POST", "/api/ha/service", map[string]any{"entity_id": "light.kitchen", "action": "toggle"}, nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d, want 503: %s", w.Code, w.Body.String())
	}
	var resp map[string]string
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["error"] != "homeassistant_not_configured" {
		t.Errorf("error = %q", resp["error"])
	}
}

func TestHAServiceCallUnknownEntity(t *testing.T) {
	f := &fakeHA{svcErr: fmt.Errorf("%w: no such entity", ha.ErrEntityNotFound)}
	r := newServer(t, haCfgFor(t), nil, f, f, nil, nil, nil)

	w := do(r, "POST", "/api/ha/service", map[string]any{"entity_id": "light.nope", "action": "toggle"}, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Error  string `json:"error"`
		Detail string `json:"detail"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Error != "ha_entity_not_found" {
		t.Errorf("error = %q, want ha_entity_not_found", resp.Error)
	}
	if !strings.Contains(resp.Detail, "light.nope") {
		t.Errorf("detail = %q, want the entity named", resp.Detail)
	}
}

func TestHAServiceCallUpstreamError(t *testing.T) {
	f := &fakeHA{svcErr: errors.New("home assistant returned status 500: boom")}
	r := newServer(t, haCfgFor(t), nil, f, f, nil, nil, nil)

	w := do(r, "POST", "/api/ha/service", map[string]any{"entity_id": "light.kitchen", "action": "toggle"}, nil)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("code = %d, want 502: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Error  string `json:"error"`
		Detail string `json:"detail"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Error != "homeassistant_unavailable" {
		t.Errorf("error = %q, want homeassistant_unavailable", resp.Error)
	}
	// No HA secret leaks into the error detail.
	if strings.Contains(w.Body.String(), "super-secret") {
		t.Errorf("secret leaked in response: %s", w.Body.String())
	}
}

// --- calendars / events ------------------------------------------------------

func eventCal(id, calID, summary string, start, end string, allDay bool) calendar.Event {
	return calendar.Event{
		ID: id, CalendarID: calID, Summary: summary,
		Start: testTime(start), End: testTime(end), AllDay: allDay,
	}
}

func TestListCalendarsNotConfigured(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/calendars", nil, nil)
	if w.Code != 503 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]string
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["error"] != "google_not_configured" {
		t.Errorf("error = %q", resp["error"])
	}
}

func TestListCalendarsLoginRequired(t *testing.T) {
	g := &fakeGoogle{hasToken: false, loginURL: "https://accounts.google.example/login"}
	r := newServer(t, cfgFor(t), g, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/calendars", nil, nil)
	if w.Code != 503 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "accounts.google.example") {
		t.Errorf("body missing login URL: %s", w.Body.String())
	}
}

func TestListCalendarsFilterAndLabels(t *testing.T) {
	g := &fakeGoogle{
		hasToken: true,
		cals: []calendar.Calendar{
			{ID: "personal@example.com", Summary: "Personal"},
			{ID: "work@example.com", Summary: "Work"},
			{ID: "hidden@example.com", Summary: "Hidden"},
		},
	}
	cfg := cfgFor(t)
	r := newServer(t, cfg, g, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/calendars", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Calendars []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"calendars"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Calendars) != 1 {
		t.Fatalf("calendars = %+v, want only the configured one", resp.Calendars)
	}
	if resp.Calendars[0].ID != "personal@example.com" || resp.Calendars[0].Label != "Personal" {
		t.Errorf("calendar = %+v", resp.Calendars[0])
	}
}

// listResp decodes a GET /api/calendars body.
type listResp struct {
	Calendars []struct {
		ID      string `json:"id"`
		Summary string `json:"summary"`
		Label   string `json:"label"`
		Primary bool   `json:"primary"`
	} `json:"calendars"`
}

// The service-account case: the configured IDs are absent from Google's
// calendarList (empty list). They must still appear as tabs, in configured
// order, with their configured label, no summary, and primary=false.
func TestListCalendarsConfiguredIDsNotInGoogleList(t *testing.T) {
	g := &fakeGoogle{hasToken: true, cals: nil}
	cfg := cfgFor(t) // filter: personal@example.com (label "Personal")
	cfg.Board.Calendars = append(cfg.Board.Calendars,
		config.CalendarRef{ID: "captain@example.com", Label: "Captain's"})
	r := newServer(t, cfg, g, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/calendars", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp listResp
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		id, label, summary string
		primary            bool
	}{
		{"personal@example.com", "Personal", "", false},
		{"captain@example.com", "Captain's", "", false},
	}
	if len(resp.Calendars) != len(want) {
		t.Fatalf("calendars = %+v, want %d entries", resp.Calendars, len(want))
	}
	for i, w := range want {
		got := resp.Calendars[i]
		if got.ID != w.id || got.Label != w.label || got.Summary != w.summary || got.Primary != w.primary {
			t.Errorf("calendars[%d] = %+v, want %+v", i, got, w)
		}
	}
}

// Configured + visible merge: the calendarList entry enriches a configured
// ID with its summary and primary, the configured label wins, a visible
// but unconfigured calendar is still excluded, and a label-less configured
// ID not in the list falls back to the ID itself as label.
func TestListCalendarsConfiguredMergeWithGoogleList(t *testing.T) {
	g := &fakeGoogle{
		hasToken: true,
		cals: []calendar.Calendar{
			{ID: "personal@example.com", Summary: "Personal (Google)", Primary: true},
			{ID: "extra@example.com", Summary: "Extra"},
		},
	}
	cfg := cfgFor(t)
	cfg.Board.Calendars = []config.CalendarRef{
		{ID: "personal@example.com", Label: "Personal"},
		{ID: "ghost@example.com"}, // no label, not in the list either
	}
	r := newServer(t, cfg, g, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/calendars", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp listResp
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		id, label, summary string
		primary            bool
	}{
		{"personal@example.com", "Personal", "Personal (Google)", true},
		{"ghost@example.com", "ghost@example.com", "", false},
	}
	if len(resp.Calendars) != len(want) {
		t.Fatalf("calendars = %+v, want %d entries (extra@example.com not configured)", resp.Calendars, len(want))
	}
	for i, w := range want {
		got := resp.Calendars[i]
		if got.ID != w.id || got.Label != w.label || got.Summary != w.summary || got.Primary != w.primary {
			t.Errorf("calendars[%d] = %+v, want %+v", i, got, w)
		}
	}
}

// No configured array: exactly today's behavior — every visible calendar,
// in list order, label falling back to summary, then the ID.
func TestListCalendarsNoConfiguredArrayShowsAllVisible(t *testing.T) {
	g := &fakeGoogle{
		hasToken: true,
		cals: []calendar.Calendar{
			{ID: "a@example.com", Summary: "A", Primary: true},
			{ID: "b@example.com", Summary: "B"},
			{ID: "c@example.com"}, // no summary: label falls back to the ID
		},
	}
	cfg := cfgFor(t)
	cfg.Board.Calendars = nil // no filter
	r := newServer(t, cfg, g, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/calendars", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp listResp
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		id, label, summary string
		primary            bool
	}{
		{"a@example.com", "A", "A", true},
		{"b@example.com", "B", "B", false},
		{"c@example.com", "c@example.com", "", false},
	}
	if len(resp.Calendars) != len(want) {
		t.Fatalf("calendars = %+v, want all %d visible", resp.Calendars, len(want))
	}
	for i, w := range want {
		got := resp.Calendars[i]
		if got.ID != w.id || got.Label != w.label || got.Summary != w.summary || got.Primary != w.primary {
			t.Errorf("calendars[%d] = %+v, want %+v", i, got, w)
		}
	}
}

// A duplicated calendar ID in the board file must yield one tab and one
// event fetch, in first-occurrence order (deduped at CalendarFilter, the
// shared boundary of both consumers).
func TestDuplicateConfiguredCalendarIDDeduped(t *testing.T) {
	g := &fakeGoogle{
		hasToken: true,
		events: map[string][]calendar.Event{
			"dup@example.com": {
				eventCal("e1", "dup@example.com", "Once", "2026-03-10T00:00:00Z", "2026-03-10T01:00:00Z", false),
			},
		},
	}
	cfg := cfgFor(t)
	cfg.Board.Calendars = []config.CalendarRef{
		{ID: "a@example.com", Label: "A"},
		{ID: "dup@example.com", Label: "Dup"},
		{ID: "a@example.com"},
		{ID: "dup@example.com"},
	}
	r := newServer(t, cfg, g, nil, nil, nil, nil, nil)

	w := do(r, "GET", "/api/calendars", nil, nil)
	if w.Code != 200 {
		t.Fatalf("calendars code = %d: %s", w.Code, w.Body.String())
	}
	var calResp listResp
	if err := json.NewDecoder(w.Body).Decode(&calResp); err != nil {
		t.Fatal(err)
	}
	if len(calResp.Calendars) != 2 {
		t.Fatalf("calendars = %+v, want 2 (deduped)", calResp.Calendars)
	}
	if calResp.Calendars[0].ID != "a@example.com" || calResp.Calendars[1].ID != "dup@example.com" {
		t.Errorf("order = %+v, want first-occurrence order", calResp.Calendars)
	}
	if calResp.Calendars[0].Label != "A" || calResp.Calendars[1].Label != "Dup" {
		t.Errorf("labels = %+v", calResp.Calendars)
	}

	w = do(r, "GET", "/api/events?start=2026-03-01T00:00:00Z&end=2026-03-31T23:59:59Z", nil, nil)
	if w.Code != 200 {
		t.Fatalf("events code = %d: %s", w.Code, w.Body.String())
	}
	var evResp struct {
		Events []struct {
			ID string `json:"id"`
		} `json:"events"`
	}
	if err := json.NewDecoder(w.Body).Decode(&evResp); err != nil {
		t.Fatal(err)
	}
	if len(evResp.Events) != 1 || evResp.Events[0].ID != "e1" {
		t.Fatalf("events = %+v, want e1 exactly once (fetch deduped)", evResp.Events)
	}
}

func TestListEventsSummaryCombined(t *testing.T) {
	g := &fakeGoogle{
		hasToken: true,
		cals: []calendar.Calendar{
			{ID: "personal@example.com", Summary: "Personal"},
			{ID: "work@example.com", Summary: "Work"},
		},
		events: map[string][]calendar.Event{
			"personal@example.com": {
				eventCal("p1", "personal@example.com", "Birthday", "2026-03-10T00:00:00Z", "2026-03-11T00:00:00Z", true),
				eventCal("p2", "personal@example.com", "Gym", "2026-03-05T06:00:00Z", "2026-03-05T07:00:00Z", false),
			},
			"work@example.com": {
				eventCal("w1", "work@example.com", "Standup", "2026-03-02T09:00:00Z", "2026-03-02T09:15:00Z", false),
			},
		},
	}
	cfg := cfgFor(t)
	cfg.Board.Calendars = []config.CalendarRef{} // no filter: all calendars
	r := newServer(t, cfg, g, nil, nil, nil, nil, nil)

	w := do(r, "GET", "/api/events?start=2026-03-01T00:00:00Z&end=2026-03-31T23:59:59Z", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Events []struct {
			ID          string `json:"id"`
			CalendarID  string `json:"calendar_id"`
			CalendarLbl string `json:"calendar_label"`
			Start       string `json:"start"`
		} `json:"events"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Events) != 3 {
		t.Fatalf("events = %+v, want 3", resp.Events)
	}
	// Sorted by start time.
	wantOrder := []string{"w1", "p2", "p1"}
	for i, id := range wantOrder {
		if resp.Events[i].ID != id {
			t.Errorf("order[%d] = %s, want %s", i, resp.Events[i].ID, id)
		}
	}
	if resp.Events[0].CalendarLbl != "Work" || resp.Events[1].CalendarLbl != "Personal" {
		t.Errorf("labels = %q, %q", resp.Events[0].CalendarLbl, resp.Events[1].CalendarLbl)
	}
	// Date-only inputs must be accepted and mapped onto a sane range.
	g2 := &fakeGoogle{hasToken: true, cals: g.cals, events: g.events}
	r2 := newServer(t, cfg, g2, nil, nil, nil, nil, nil)
	w2 := do(r2, "GET", "/api/events?start=2026-03-01&end=2026-03-31", nil, nil)
	if w2.Code != 200 {
		t.Fatalf("date-only range: code = %d: %s", w2.Code, w2.Body.String())
	}
	if g2.lastStart.Year() != 2026 || g2.lastStart.Month() != 3 || g2.lastStart.Day() != 1 {
		t.Errorf("start = %v", g2.lastStart)
	}
	if !g2.lastEnd.After(g2.lastStart) {
		t.Errorf("end = %v not after start", g2.lastEnd)
	}
}

func TestListEventsSingleCalendar(t *testing.T) {
	g := &fakeGoogle{
		hasToken: true,
		events: map[string][]calendar.Event{
			"work@example.com": {
				eventCal("w1", "work@example.com", "Standup", "2026-03-02T09:00:00Z", "2026-03-02T09:15:00Z", false),
			},
		},
	}
	r := newServer(t, cfgFor(t), g, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/events?calendar=work%40example.com&start=2026-03-01T00:00:00Z&end=2026-03-31T23:59:59Z", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Events []struct {
			ID    string `json:"id"`
			CalID string `json:"calendar_id"`
		} `json:"events"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Events) != 1 || resp.Events[0].ID != "w1" || resp.Events[0].CalID != "work@example.com" {
		t.Errorf("events = %+v", resp.Events)
	}
}

func TestListEventsNotConfigured(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/events", nil, nil)
	if w.Code != 503 {
		t.Fatalf("code = %d", w.Code)
	}
}

func TestListEventsBadRange(t *testing.T) {
	g := &fakeGoogle{hasToken: true}
	r := newServer(t, cfgFor(t), g, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/events?start=garbage", nil, nil)
	if w.Code != 400 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
}

func TestListEventsAllFail(t *testing.T) {
	g := &fakeGoogle{hasToken: true, err: context.DeadlineExceeded}
	r := newServer(t, cfgFor(t), g, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/events", nil, nil)
	if w.Code != 502 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
}

// --- Home Assistant ------------------------------------------------------------

func TestHAEntitiesAll(t *testing.T) {
	states := []ha.EntityState{
		{EntityID: "climate.thermo", State: "21.5", Attributes: map[string]any{"friendly_name": "Thermostat", "unit_of_measurement": "°C", "hvac_modes": []any{"heat", "cool"}}},
		{EntityID: "binary_sensor.door", State: "off", Attributes: map[string]any{"friendly_name": "Front door"}},
	}
	cfg := cfgFor(t)
	cfg.HAURL, cfg.HAToken = "https://ha.local", "tok"
	cfg.Board.HAEntityIDs = nil // no filter
	r := newServer(t, cfg, nil, &fakeHA{states: states}, nil, nil, nil, nil)
	w := do(r, "GET", "/api/ha/entities", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Entities []struct {
			EntityID   string         `json:"entity_id"`
			Label      string         `json:"label"`
			State      string         `json:"state"`
			Attributes map[string]any `json:"attributes"`
		} `json:"entities"`
		Total int `json:"total"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Total != 2 {
		t.Fatalf("total = %d", resp.Total)
	}
	if resp.Entities[0].Label != "Living heat" {
		t.Errorf("label = %q, want board label", resp.Entities[0].Label)
	}
	if resp.Entities[1].Label != "Front door" {
		t.Errorf("label = %q, want friendly name fallback", resp.Entities[1].Label)
	}
	if got := resp.Entities[0].Attributes["unit_of_measurement"]; got != "°C" {
		t.Errorf("unit_of_measurement = %v (%T)", got, got)
	}
	if got, ok := resp.Entities[0].Attributes["hvac_modes"].([]any); !ok || len(got) != 2 || got[0] != "heat" {
		t.Errorf("hvac_modes = %v (%T)", resp.Entities[0].Attributes["hvac_modes"], resp.Entities[0].Attributes["hvac_modes"])
	}
}

func TestHAEntitiesFiltered(t *testing.T) {
	states := []ha.EntityState{
		{EntityID: "climate.thermo", State: "21.5", Attributes: map[string]any{"friendly_name": "Thermostat"}},
		{EntityID: "binary_sensor.door", State: "off"},
		{EntityID: "sensor.ignored", State: "x"},
	}
	cfg := cfgFor(t)
	cfg.HAURL, cfg.HAToken = "https://ha.local", "tok"
	cfg.Board.HAEntityIDs = []string{"binary_sensor.door", "climate.thermo", "sensor.missing"}
	r := newServer(t, cfg, nil, &fakeHA{states: states}, nil, nil, nil, nil)
	w := do(r, "GET", "/api/ha/entities", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Entities []struct {
			EntityID string `json:"entity_id"`
			State    string `json:"state"`
		} `json:"entities"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Entities) != 3 {
		t.Fatalf("entities = %+v", resp.Entities)
	}
	if resp.Entities[0].EntityID != "binary_sensor.door" || resp.Entities[1].EntityID != "climate.thermo" {
		t.Errorf("order = %v, %v", resp.Entities[0].EntityID, resp.Entities[1].EntityID)
	}
	if resp.Entities[2].EntityID != "sensor.missing" || resp.Entities[2].State != "unavailable" {
		t.Errorf("missing entity = %+v", resp.Entities[2])
	}
}

func TestHANotConfigured(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/ha/entities", nil, nil)
	if w.Code != 503 {
		t.Fatalf("code = %d", w.Code)
	}
	// The new HA endpoints share the same not-configured contract.
	for _, path := range []string{"/api/ha/embed-url", "/api/ha/dashboards", "/api/ha/dashboard", "/api/ha/dashboard/"} {
		w := do(r, "GET", path, nil, nil)
		if w.Code != 503 {
			t.Fatalf("%s: code = %d, want 503: %s", path, w.Code, w.Body.String())
		}
		var resp map[string]string
		json.NewDecoder(w.Body).Decode(&resp)
		if resp["error"] != "homeassistant_not_configured" {
			t.Errorf("%s: error = %q", path, resp["error"])
		}
	}
	w = do(r, "POST", "/api/ha/service", map[string]any{"entity_id": "light.x", "action": "toggle"}, nil)
	if w.Code != 503 {
		t.Fatalf("POST /api/ha/service: code = %d, want 503", w.Code)
	}
}

// --- Home Assistant embed URL --------------------------------------------------

func haCfg(t *testing.T) *config.Config {
	cfg := cfgFor(t)
	cfg.HAURL, cfg.HAToken = "https://ha.local", "super-secret-ha-token"
	return cfg
}

func TestHAEmbedURLDefault(t *testing.T) {
	r := newServer(t, haCfg(t), nil, &fakeHA{}, nil, nil, nil, nil)
	w := do(r, "GET", "/api/ha/embed-url", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		URL string `json:"url"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.URL != "https://ha.local/" {
		t.Errorf("url = %q, want default dashboard", resp.URL)
	}
}

func TestHAEmbedURLPathAndToken(t *testing.T) {
	cfg := haCfg(t)
	cfg.Board.HAEmbed = &config.HAEmbed{URLPath: spStr("/energy/"), TokenURL: true}
	r := newServer(t, cfg, nil, &fakeHA{}, nil, nil, nil, nil)
	w := do(r, "GET", "/api/ha/embed-url", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		URL string `json:"url"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.URL != "https://ha.local/energy?auth_long_lived=super-secret-ha-token" {
		t.Errorf("url = %q", resp.URL)
	}
}

func TestHAEmbedURLNoTokenByDefault(t *testing.T) {
	cfg := haCfg(t)
	cfg.Board.HAEmbed = &config.HAEmbed{URLPath: spStr("energy")} // token_url unset = false
	r := newServer(t, cfg, nil, &fakeHA{}, nil, nil, nil, nil)
	w := do(r, "GET", "/api/ha/embed-url", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, "super-secret-ha-token") {
		t.Errorf("token leaked with token_url=false: %s", body)
	}
	if !strings.Contains(body, "https://ha.local/energy") {
		t.Errorf("url = %s", body)
	}
}

func TestHAEmbedURLNullPath(t *testing.T) {
	cfg := haCfg(t)
	cfg.Board.HAEmbed = &config.HAEmbed{URLPath: nil, TokenURL: true} // explicit null = default dashboard
	r := newServer(t, cfg, nil, &fakeHA{}, nil, nil, nil, nil)
	w := do(r, "GET", "/api/ha/embed-url", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		URL string `json:"url"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.URL != "https://ha.local/?auth_long_lived=super-secret-ha-token" {
		t.Errorf("url = %q", resp.URL)
	}
}

// --- Home Assistant dashboards --------------------------------------------------

func TestHADashboards(t *testing.T) {
	d := &fakeDash{list: []ha.Dashboard{
		{ID: "default", Title: "My Home", Mode: "storage"},
		{ID: "energy", URLPath: spStr("energy"), Title: "Energy", RequireAdmin: true, Mode: "yaml"},
	}}
	r := newServer(t, haCfg(t), nil, &fakeHA{}, &fakeHA{}, nil, d, nil)
	w := do(r, "GET", "/api/ha/dashboards", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Dashboards []ha.Dashboard `json:"dashboards"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Dashboards) != 2 || resp.Dashboards[1].ID != "energy" || !resp.Dashboards[1].RequireAdmin {
		t.Errorf("dashboards = %+v", resp.Dashboards)
	}
	if got := d.calls[len(d.calls)-1]; got != "list:force=false" {
		t.Errorf("upstream call = %q", got)
	}

	// ?reload=1 forces a re-fetch upstream.
	w = do(r, "GET", "/api/ha/dashboards?reload=1", nil, nil)
	if w.Code != 200 {
		t.Fatalf("reload code = %d: %s", w.Code, w.Body.String())
	}
	if got := d.calls[len(d.calls)-1]; got != "list:force=true" {
		t.Errorf("upstream call = %q", got)
	}
}

func TestHADashboardsUpstreamError(t *testing.T) {
	d := &fakeDash{listErr: context.DeadlineExceeded}
	r := newServer(t, haCfg(t), nil, &fakeHA{}, &fakeHA{}, nil, d, nil)
	w := do(r, "GET", "/api/ha/dashboards", nil, nil)
	if w.Code != 502 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]string
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["error"] != "homeassistant_unavailable" {
		t.Errorf("error = %q", resp["error"])
	}
}

func TestHADashboardConfigPassthrough(t *testing.T) {
	raw := json.RawMessage(`{"views":[{"title":"Overview","cards":[{"type":"entities"}]}]}`)
	d := &fakeDash{configRaw: raw}
	r := newServer(t, haCfg(t), nil, &fakeHA{}, &fakeHA{}, nil, d, nil)

	w := do(r, "GET", "/api/ha/dashboard/energy", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if got := w.Body.String(); got != string(raw) {
		t.Errorf("body = %s, want raw pass-through", got)
	}
	if got := d.calls[len(d.calls)-1]; got != `config:"energy":force=false` {
		t.Errorf("upstream call = %q", got)
	}

	// Default dashboard: exact-match route without a trailing slash.
	w = do(r, "GET", "/api/ha/dashboard", nil, nil)
	if w.Code != 200 {
		t.Fatalf("no-slash default: code = %d: %s", w.Code, w.Body.String())
	}
	if got := d.calls[len(d.calls)-1]; got != `config:"":force=false` {
		t.Errorf("upstream call = %q", got)
	}

	// Default dashboard: empty wildcard path segment.
	w = do(r, "GET", "/api/ha/dashboard/", nil, nil)
	if w.Code != 200 {
		t.Fatalf("default code = %d: %s", w.Code, w.Body.String())
	}
	if got := d.calls[len(d.calls)-1]; got != `config:"":force=false` {
		t.Errorf("upstream call = %q", got)
	}

	// url_path is normalized on the way up.
	w = do(r, "GET", "/api/ha/dashboard//energy/", nil, nil)
	if w.Code != 200 {
		t.Fatalf("normalized code = %d: %s", w.Code, w.Body.String())
	}
	if got := d.calls[len(d.calls)-1]; got != `config:"energy":force=false` {
		t.Errorf("upstream call = %q", got)
	}

	// ?reload=1 forces a re-fetch upstream.
	w = do(r, "GET", "/api/ha/dashboard/energy?reload=1", nil, nil)
	if w.Code != 200 {
		t.Fatalf("reload code = %d: %s", w.Code, w.Body.String())
	}
	if got := d.calls[len(d.calls)-1]; got != `config:"energy":force=true` {
		t.Errorf("upstream call = %q", got)
	}
}

func TestHADashboardConfigUpstreamError(t *testing.T) {
	d := &fakeDash{configErr: errors.New("home assistant lovelace/config failed: No dashboard found")}
	r := newServer(t, haCfg(t), nil, &fakeHA{}, &fakeHA{}, nil, d, nil)
	w := do(r, "GET", "/api/ha/dashboard/nope", nil, nil)
	if w.Code != 502 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "No dashboard found") {
		t.Errorf("detail = %s", w.Body.String())
	}
}

func spStr(s string) *string { return &s }

// --- Hermes chat ------------------------------------------------------------------

func TestHermesChat(t *testing.T) {
	h := &fakeHermes{reply: "hi from hermes"}
	cfg := cfgFor(t)
	cfg.HermesBaseURL = "https://hermes.local"
	r := newServer(t, cfg, nil, nil, nil, h, nil, nil)
	w := do(r, "POST", "/api/hermes/chat", map[string]any{
		"message":      "hello",
		"conversation": []map[string]string{{"role": "user", "content": "earlier"}},
	}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Reply string `json:"reply"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Reply != "hi from hermes" {
		t.Errorf("reply = %q", resp.Reply)
	}
	if h.lastReq.Message != "hello" || len(h.lastReq.Conversation) != 1 {
		t.Errorf("forwarded = %+v", h.lastReq)
	}
}

func TestHermesChatNotConfigured(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "POST", "/api/hermes/chat", map[string]string{"message": "hi"}, nil)
	if w.Code != 503 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
}

func TestHermesChatEmptyMessage(t *testing.T) {
	h := &fakeHermes{reply: "x"}
	cfg := cfgFor(t)
	cfg.HermesBaseURL = "https://hermes.local"
	r := newServer(t, cfg, nil, nil, nil, h, nil, nil)
	w := do(r, "POST", "/api/hermes/chat", map[string]string{"message": "  "}, nil)
	if w.Code != 400 {
		t.Fatalf("code = %d", w.Code)
	}
}

func TestHermesChatUpstreamError(t *testing.T) {
	h := &fakeHermes{err: context.DeadlineExceeded}
	cfg := cfgFor(t)
	cfg.HermesBaseURL = "https://hermes.local"
	r := newServer(t, cfg, nil, nil, nil, h, nil, nil)
	w := do(r, "POST", "/api/hermes/chat", map[string]string{"message": "hi"}, nil)
	if w.Code != 502 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
}

// --- Hermes pushes -------------------------------------------------------------------

func pushJSON(markdown, source string) map[string]string {
	m := map[string]string{"markdown": markdown}
	if source != "" {
		m["source"] = source
	}
	return m
}

func TestPushNotConfigured(t *testing.T) {
	cfg := cfgFor(t)
	cfg.PushToken = ""
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)
	w := do(r, "POST", "/api/hermes/push", pushJSON("# hi", ""), map[string]string{"Authorization": "Bearer whatever"})
	if w.Code != 503 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
}

func TestPushUnauthorized(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "POST", "/api/hermes/push", pushJSON("# hi", ""), map[string]string{"Authorization": "Bearer wrong"})
	if w.Code != 401 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
}

func TestPushAuthStyles(t *testing.T) {
	modes := []map[string]string{
		{"Authorization": "Bearer push-tok"},
		{"X-Hermes-Token": "push-tok"},
		{"X-Token-Query": ""}, // use ?token=
	}
	for i, hdr := range modes {
		r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
		var w *httptest.ResponseRecorder
		if i == 2 {
			w = do(r, "POST", "/api/hermes/push?token=push-tok", pushJSON("# via query", ""), map[string]string{"Content-Type": "application/json"})
		} else {
			w = do(r, "POST", "/api/hermes/push", pushJSON("# via header", ""), hdr)
		}
		if w.Code != 201 {
			t.Fatalf("mode %d: code = %d: %s", i, w.Code, w.Body.String())
		}
	}
}

func TestPushEmptyMarkdown(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "POST", "/api/hermes/push", pushJSON("", ""), map[string]string{"Authorization": "Bearer push-tok"})
	if w.Code != 400 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
}

func TestPushLifecycle(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	hdr := map[string]string{"Authorization": "Bearer push-tok"}

	w1 := do(r, "POST", "/api/hermes/push", pushJSON("# one", "hermes"), hdr)
	if w1.Code != 201 {
		t.Fatalf("push1 code = %d: %s", w1.Code, w1.Body.String())
	}
	var p1 struct {
		Push struct {
			ID         string `json:"id"`
			ReceivedAt string `json:"received_at"`
			Markdown   string `json:"markdown"`
			Source     string `json:"source"`
		} `json:"push"`
	}
	json.NewDecoder(w1.Body).Decode(&p1)
	if p1.Push.ID == "" || p1.Push.Markdown != "# one" || p1.Push.Source != "hermes" {
		t.Errorf("push1 = %+v", p1.Push)
	}

	time.Sleep(2 * time.Millisecond)
	w2 := do(r, "POST", "/api/hermes/push", pushJSON("# two", ""), hdr)
	if w2.Code != 201 {
		t.Fatalf("push2 code = %d", w2.Code)
	}
	var p2 struct {
		Push struct {
			ID string `json:"id"`
		} `json:"push"`
	}
	json.NewDecoder(w2.Body).Decode(&p2)

	// Latest.
	wl := do(r, "GET", "/api/hermes/pushes/latest", nil, nil)
	if wl.Code != 200 {
		t.Fatalf("latest code = %d", wl.Code)
	}
	var latest struct {
		Push struct {
			ID string `json:"id"`
		} `json:"push"`
	}
	json.NewDecoder(wl.Body).Decode(&latest)
	if latest.Push.ID != p2.Push.ID {
		t.Errorf("latest = %s, want %s", latest.Push.ID, p2.Push.ID)
	}

	// List newest first.
	ws := do(r, "GET", "/api/hermes/pushes?limit=10", nil, nil)
	if ws.Code != 200 {
		t.Fatalf("list code = %d", ws.Code)
	}
	var list struct {
		Pushes []struct {
			ID string `json:"id"`
		} `json:"pushes"`
	}
	json.NewDecoder(ws.Body).Decode(&list)
	if len(list.Pushes) != 2 || list.Pushes[0].ID != p2.Push.ID || list.Pushes[1].ID != p1.Push.ID {
		t.Errorf("list = %+v", list.Pushes)
	}

	// Get by ID.
	wh := do(r, "GET", "/api/hermes/pushes/"+p1.Push.ID, nil, nil)
	if wh.Code != 200 {
		t.Fatalf("get code = %d", wh.Code)
	}
	var got struct {
		Push struct {
			Markdown string `json:"markdown"`
		} `json:"push"`
	}
	json.NewDecoder(wh.Body).Decode(&got)
	if got.Push.Markdown != "# one" {
		t.Errorf("markdown = %q", got.Push.Markdown)
	}

	// Unknown ID.
	wn := do(r, "GET", "/api/hermes/pushes/nope-123", nil, nil)
	if wn.Code != 404 {
		t.Fatalf("unknown code = %d", wn.Code)
	}
}

func TestPushLatestEmpty(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/hermes/pushes/latest", nil, nil)
	if w.Code != 404 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
}

func TestPushListEmpty(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/hermes/pushes", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"pushes":[]`) {
		t.Errorf("body = %s", w.Body.String())
	}
}

// --- Google OAuth endpoints ---------------------------------------------------------

func TestGoogleCallbackFlow(t *testing.T) {
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"access_token":"fresh","refresh_token":"rr","token_type":"Bearer","expires_in":3599}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer tokenSrv.Close()

	restore := calendar.SetOAuthEndpointForTest(oauth2.Endpoint{
		AuthURL:  tokenSrv.URL + "/auth",
		TokenURL: tokenSrv.URL + "/token",
	})
	t.Cleanup(restore)

	dir := t.TempDir()
	cache := filepath.Join(dir, "tok.json")
	g, err := newTestGoogleOAuth(cache)
	if err != nil {
		t.Fatalf("newTestGoogleOAuth: %v", err)
	}
	r := newServer(t, cfgFor(t), g, nil, nil, nil, nil, nil)

	// Missing code.
	w := do(r, "GET", "/api/auth/google/callback", nil, nil)
	if w.Code != 400 {
		t.Fatalf("missing code: %d: %s", w.Code, w.Body.String())
	}

	// Successful exchange redirects home and stores the token.
	w = do(r, "GET", "/api/auth/google/callback?code=abc123", nil, nil)
	if w.Code != 302 {
		t.Fatalf("callback: %d: %s", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/?google_auth=ok" {
		t.Errorf("Location = %q", loc)
	}
	if _, err := os.Stat(cache); err != nil {
		t.Errorf("token cache not written: %v", err)
	}
}

func TestGoogleLoginEndpointUnconfigured(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/auth/google/login", nil, nil)
	if w.Code != 404 {
		t.Fatalf("code = %d (route should not exist without google): %s", w.Code, w.Body.String())
	}
}

func TestGoogleLoginAlreadyAuthorized(t *testing.T) {
	g := &fakeGoogle{hasToken: true}
	r := newServer(t, cfgFor(t), g, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/auth/google/login", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "already_authorized") {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
}

// --- static frontend serving ----------------------------------------------------------

func TestStaticServing(t *testing.T) {
	base := t.TempDir()
	dist := filepath.Join(base, "dist")
	if err := os.MkdirAll(filepath.Join(dist, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html>idx</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "assets", "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "secret.json"), []byte("top-secret-token"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := cfgFor(t)
	r := NewServer(cfg, nil, nil, nil, nil, nil, mustStore(t), nil).Engine()
	ServeStatic(r, dist)

	// API still works.
	w := do(r, "GET", "/healthz", nil, nil)
	if w.Code != 200 {
		t.Fatalf("healthz: %d", w.Code)
	}
	// Asset served.
	w = do(r, "GET", "/assets/app.js", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "console.log(1)") {
		t.Fatalf("asset: %d %s", w.Code, w.Body.String())
	}
	// SPA fallback.
	w = do(r, "GET", "/some/spa/route", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "idx") {
		t.Fatalf("spa fallback: %d %s", w.Code, w.Body.String())
	}
	// Unknown API path.
	w = do(r, "GET", "/api/nope", nil, nil)
	if w.Code != 404 {
		t.Fatalf("api 404: %d", w.Code)
	}
	// Escaping paths must not serve files outside dist.
	for _, p := range []string{"/../secret.json", "/../../secret.json", "/assets/../../secret.json", "/.."} {
		w = do(r, "GET", p, nil, nil)
		if strings.Contains(w.Body.String(), "top-secret-token") {
			t.Errorf("%s: served file outside dist: %s", p, w.Body.String())
		}
		if w.Code == http.StatusOK && !strings.Contains(w.Body.String(), "idx") {
			t.Errorf("%s: served %d for escaping path: %s", p, w.Code, w.Body.String())
		}
	}
}

func TestStaticMissing(t *testing.T) {
	r := NewServer(cfgFor(t), nil, nil, nil, nil, nil, mustStore(t), nil).Engine()
	ServeStatic(r, filepath.Join(t.TempDir(), "nope"))
	w := do(r, "GET", "/", nil, nil)
	if w.Code != 404 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "make web") {
		t.Errorf("hint missing: %s", w.Body.String())
	}
}

func mustStore(t *testing.T) *store.FileStore {
	t.Helper()
	s, err := store.NewFileStore(filepath.Join(t.TempDir(), "pushes"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// --- module connection settings (PUT /api/config/home-assistant |
// --- /api/config/google | /api/config/hermes) ---------------------------
//
// The modules' settings pages persist the connection settings to the
// board file, one section per module. The board surface masks each
// section's secret fields (reporting only the <field>_set booleans), a
// save is a complete statement of the section (the secrets excepted:
// omitted/null keeps the stored value, "" clears it, a value sets it),
// and the answer carries the saved board (masked) and the integration
// status.

func TestBoardJSONMasksModuleConnectionSettings(t *testing.T) {
	t.Setenv("HOMEASSISTANT_URL", "https://env.local")
	t.Setenv("HOMEASSISTANT_TOKEN", "env-ha-secret")
	t.Setenv("HERMES_BASE_URL", "https://env.hermes")
	t.Setenv("HERMES_AUTH_VALUE", "env-hermes-secret")
	t.Setenv("HERMES_PUSH_TOKEN", "env-push-secret")
	t.Setenv("GOOGLE_CLIENT_ID", "env-client")
	t.Setenv("GOOGLE_CLIENT_SECRET", "env-google-secret")
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	board := `{"home_assistant":{"url":"https://ui.local","token":"ui-ha-secret"},
		"hermes":{"base_url":"https://ui.hermes","auth_value":"ui-hermes-secret","push_token":"ui-push-secret"},
		"google":{"client_id":"ui-client","client_secret":"ui-gsecret","access_token":"ui-gtoken"}}`
	if err := os.WriteFile(file, []byte(board), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "GET", "/api/config", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	var resp struct {
		Board struct {
			HomeAssistant struct {
				URL      string `json:"url"`
				Token    string `json:"token"`
				TokenSet bool   `json:"token_set"`
			} `json:"home_assistant"`
			Hermes struct {
				BaseURL      string `json:"base_url"`
				AuthValue    string `json:"auth_value"`
				AuthValueSet bool   `json:"auth_value_set"`
				PushToken    string `json:"push_token"`
				PushTokenSet bool   `json:"push_token_set"`
			} `json:"hermes"`
			Google struct {
				ClientID       string `json:"client_id"`
				ClientSecret   string `json:"client_secret"`
				ClientSecretSet bool  `json:"client_secret_set"`
				AccessToken    string `json:"access_token"`
				AccessTokenSet  bool  `json:"access_token_set"`
			} `json:"google"`
		} `json:"board"`
		Integrations map[string]any `json:"integrations"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	// Non-secret fields ride the board surface with their values.
	if resp.Board.HomeAssistant.URL != "https://ui.local" {
		t.Errorf("board.home_assistant.url = %q, want the stored value", resp.Board.HomeAssistant.URL)
	}
	if resp.Board.Hermes.BaseURL != "https://ui.hermes" {
		t.Errorf("board.hermes.base_url = %q, want the stored value", resp.Board.Hermes.BaseURL)
	}
	if resp.Board.Google.ClientID != "ui-client" {
		t.Errorf("board.google.client_id = %q, want the stored value", resp.Board.Google.ClientID)
	}

	// Secret fields ride as set booleans only.
	if resp.Board.HomeAssistant.Token != "" || !resp.Board.HomeAssistant.TokenSet {
		t.Errorf("board.home_assistant.token = %+v, want masked and set", resp.Board.HomeAssistant)
	}
	if resp.Board.Hermes.AuthValue != "" || !resp.Board.Hermes.AuthValueSet {
		t.Errorf("board.hermes.auth_value = %+v, want masked and set", resp.Board.Hermes)
	}
	if resp.Board.Hermes.PushToken != "" || !resp.Board.Hermes.PushTokenSet {
		t.Errorf("board.hermes.push_token = %+v, want masked and set", resp.Board.Hermes)
	}
	if resp.Board.Google.ClientSecret != "" || !resp.Board.Google.ClientSecretSet {
		t.Errorf("board.google.client_secret = %+v, want masked and set", resp.Board.Google)
	}
	if resp.Board.Google.AccessToken != "" || !resp.Board.Google.AccessTokenSet {
		t.Errorf("board.google.access_token = %+v, want masked and set", resp.Board.Google)
	}

	// The environment secrets are not board values either: they are not
	// reported as stored.
	for _, s := range []string{"env-ha-secret", "ui-ha-secret", "env-hermes-secret", "ui-hermes-secret", "env-push-secret", "ui-push-secret", "env-google-secret", "ui-gsecret", "ui-gtoken"} {
		if strings.Contains(body, s) {
			t.Errorf("body leaked secret %q", s)
		}
	}
	// The integration status is still there (the board's presence view).
	if len(resp.Integrations) != 5 {
		t.Errorf("integrations = %v, want 5 rows", resp.Integrations)
	}
}

func TestPutConfigHomeAssistant(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"refresh_seconds": 30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("HOMEASSISTANT_URL", "https://env.local")
	t.Setenv("HOMEASSISTANT_TOKEN", "")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "PUT", "/api/config/home-assistant", map[string]any{
		"url": "https://ui.local", "token": "ui-ha-tok",
	}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	var resp struct {
		Board        *config.Board  `json:"board"`
		Integrations map[string]any `json:"integrations"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Board == nil || resp.Board.RefreshSeconds != 30 {
		t.Errorf("board not echoed: %+v", resp.Board)
	}
	if len(resp.Integrations) != 5 {
		t.Errorf("integrations = %v, want 5 rows", resp.Integrations)
	}
	// The board surface masks the token (set, no value).
	if resp.Board.HomeAssistant == nil || resp.Board.HomeAssistant.URL != "https://ui.local" ||
		!resp.Board.HomeAssistant.TokenSet {
		t.Errorf("board after PUT = %+v, want the masked section", resp.Board.HomeAssistant)
	}
	if strings.Contains(body, "ui-ha-tok") {
		t.Errorf("PUT answer leaked the stored token")
	}

	// The value landed in the board file, alongside the other fields.
	data, _ := os.ReadFile(file)
	var b config.Board
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	if b.RefreshSeconds != 30 {
		t.Errorf("board file: other fields not preserved: %+v", b)
	}
	if b.HomeAssistant == nil || b.HomeAssistant.URL != "https://ui.local" ||
		b.HomeAssistant.Token == nil || *b.HomeAssistant.Token != "ui-ha-tok" {
		t.Errorf("board file home_assistant = %+v (%s)", b.HomeAssistant, data)
	}

	// The effective settings resolve the UI value: a reload-free,
	// restart-free change is observable in the running server.
	if url, tok := cfg.HASettings(); url != "https://ui.local" || tok != "ui-ha-tok" {
		t.Errorf("effective HA = (%q, %q), want the UI values", url, tok)
	}
}

func TestPutConfigHomeAssistantClearsToEnvFallback(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"home_assistant":{"url":"https://ui.local"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("HOMEASSISTANT_URL", "https://env.local")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if url, _ := cfg.HASettings(); url != "https://ui.local" {
		t.Fatalf("setup: effective url = %q, want the UI value", url)
	}

	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)
	w := do(r, "PUT", "/api/config/home-assistant", map[string]any{"url": ""}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if url, _ := cfg.HASettings(); url != "https://env.local" {
		t.Errorf("effective url = %q, want the env fallback after clearing", url)
	}
	var resp struct {
		Board struct {
			HomeAssistant *config.HomeAssistantSettings `json:"home_assistant"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Board.HomeAssistant != nil && resp.Board.HomeAssistant.URL != "" {
		t.Errorf("cleared field = %+v, want empty (env fallback active)", resp.Board.HomeAssistant)
	}
}

func TestPutConfigGoogle(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	t.Setenv("DATA_DIR", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "PUT", "/api/config/google", map[string]any{
		"service_account_file": "./ui-sa.json",
		"client_id":            "ui-client",
		"client_secret":        "ui-gsecret",
	}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, "ui-gsecret") {
		t.Errorf("PUT answer leaked the stored client secret")
	}
	var resp struct {
		Board config.Board `json:"board"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// The board surface masks the secret (reported set, no value).
	if resp.Board.Google == nil || resp.Board.Google.ClientSecret != nil ||
		!resp.Board.Google.ClientSecretSet {
		t.Errorf("board.google after save = %+v, want the masked section with the secret set", resp.Board.Google)
	}
	g := cfg.GoogleSettings()
	if g.ServiceAccountFile != "./ui-sa.json" || g.ClientID != "ui-client" || g.ClientSecret != "ui-gsecret" {
		t.Errorf("effective GoogleSettings = %+v, want the saved values", g)
	}
	// The credential mode follows the effective settings.
	data, _ := os.ReadFile(file)
	var b config.Board
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	if b.Google == nil || b.Google.ClientSecret == nil || *b.Google.ClientSecret != "ui-gsecret" {
		t.Errorf("board file google = %+v (%s)", b.Google, data)
	}
}

func TestPutConfigHermes(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("HERMES_BASE_URL", "")
	t.Setenv("HERMES_AUTH_VALUE", "")
	t.Setenv("HERMES_PUSH_TOKEN", "")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "PUT", "/api/config/hermes", map[string]any{
		"base_url":   "https://ui.hermes",
		"auth_value": "ui-hkey",
		"push_token": "ui-push",
	}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, s := range []string{"ui-hkey", "ui-push"} {
		if strings.Contains(body, s) {
			t.Errorf("PUT answer leaked the stored secret %q", s)
		}
	}
	if base, _, _, value := cfg.HermesChatSettings(); base != "https://ui.hermes" || value != "ui-hkey" {
		t.Errorf("effective chat = (%q, %q), want the saved values", base, value)
	}
	if tok := cfg.PushTokenEffective(); tok != "ui-push" {
		t.Errorf("effective push token = %q, want ui-push", tok)
	}
}

func TestPutConfigModuleSettingsNoBoardFile(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	for _, put := range []struct {
		path string
		body map[string]any
	}{
		{"/api/config/home-assistant", map[string]any{"url": "x"}},
		{"/api/config/google", map[string]any{"client_id": "x"}},
		{"/api/config/hermes", map[string]any{"base_url": "x"}},
	} {
		w := do(r, "PUT", put.path, put.body, nil)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s: code = %d, want 503: %s", put.path, w.Code, w.Body.String())
		}
		var resp map[string]string
		json.NewDecoder(w.Body).Decode(&resp)
		if resp["error"] != "no_board_file" {
			t.Errorf("%s: error = %q, want no_board_file", put.path, resp["error"])
		}
	}
}

func TestPutConfigModuleSettingsBadBody(t *testing.T) {
	r := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	// A non-string field value is refused (the board file is strictly
	// parsed).
	w := do(r, "PUT", "/api/config/home-assistant", map[string]any{"url": 42}, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400: %s", w.Code, w.Body.String())
	}
	w = do(r, "PUT", "/api/config/google", map[string]any{"client_id": 42}, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400: %s", w.Code, w.Body.String())
	}
	w = do(r, "PUT", "/api/config/hermes", map[string]any{"base_url": 42}, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400: %s", w.Code, w.Body.String())
	}
}

// A restart-free setting change takes effect on the next request: the
// push token exists only in the module settings, the environment is empty.
func TestPushAuthorizedByModuleSettingsOnly(t *testing.T) {
	t.Setenv("HERMES_PUSH_TOKEN", "")
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"hermes":{"push_token":"ui-push"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	t.Setenv("DATA_DIR", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if tok := cfg.PushTokenEffective(); tok != "ui-push" {
		t.Fatalf("effective push token = %q, want ui-push", tok)
	}
	if cfg.PushToken != "" {
		t.Fatal("setup: env push token must be empty (the module setting is the only source)")
	}
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)
	w := do(r, "POST", "/api/hermes/push", pushJSON("hello", "watchdog"), map[string]string{"Authorization": "Bearer ui-push"})
	if w.Code != http.StatusCreated {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	// The wrong token is still refused.
	w = do(r, "POST", "/api/hermes/push", pushJSON("hello", "watchdog"), map[string]string{"Authorization": "Bearer wrong"})
	if w.Code != 401 {
		t.Fatalf("code = %d, want 401", w.Code)
	}
}

// Home Assistant configured purely through the module settings (empty env)
// serves data without a restart.
func TestHAEntitiesWithModuleSettingsOnly(t *testing.T) {
	t.Setenv("HOMEASSISTANT_URL", "")
	t.Setenv("HOMEASSISTANT_TOKEN", "")
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	board := `{"home_assistant":{"url":"https://ui.local","token":"ui-tok"}}`
	if err := os.WriteFile(file, []byte(board), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	t.Setenv("DATA_DIR", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeHA{states: []ha.EntityState{{EntityID: "climate.thermo", State: "21"}}}
	r := newServer(t, cfg, nil, f, f, nil, nil, nil)

	w := do(r, "GET", "/api/ha/entities", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Entities []map[string]any `json:"entities"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil || len(resp.Entities) != 1 {
		t.Fatalf("resp = %+v (%v)", resp, err)
	}

	// Clearing the module values switches the same running server back to
	// 503 without a restart.
	if w := do(r, "PUT", "/api/config/home-assistant", map[string]any{"url": "", "token": ""}, nil); w.Code != 200 {
		t.Fatalf("PUT: %d: %s", w.Code, w.Body.String())
	}
	w = do(r, "GET", "/api/ha/entities", nil, nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("after clear: code = %d, want 503", w.Code)
	}
}

// Home Assistant configured in the RETIRED board file shape (board.services)
// serves data: the migration on load keeps an old-shape config working
// without a rewrite.
func TestHAEntitiesWithLegacyServicesBoardShape(t *testing.T) {
	t.Setenv("HOMEASSISTANT_URL", "")
	t.Setenv("HOMEASSISTANT_TOKEN", "")
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	board := `{"services":{"homeassistant":{"url":"https://ui.local","token":"ui-tok"}}}`
	if err := os.WriteFile(file, []byte(board), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	t.Setenv("DATA_DIR", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeHA{states: []ha.EntityState{{EntityID: "climate.thermo", State: "21"}}}
	r := newServer(t, cfg, nil, f, f, nil, nil, nil)

	w := do(r, "GET", "/api/ha/entities", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}

	// The legacy section is masked out of the board surface (the migrated
	// section reports the token set instead), and the value was migrated
	// into the module's section in memory.
	w = do(r, "GET", "/api/config", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Board config.Board `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Board.HomeAssistant == nil || resp.Board.HomeAssistant.URL != "https://ui.local" ||
		!resp.Board.HomeAssistant.TokenSet {
		t.Errorf("board.home_assistant = %+v, want the migrated masked section", resp.Board.HomeAssistant)
	}
	if strings.Contains(w.Body.String(), "ui-tok") {
		t.Errorf("board surface leaked the migrated token")
	}
}

// Hermes chat configured purely through the module settings (empty env).
func TestHermesChatWithModuleSettingsOnly(t *testing.T) {
	t.Setenv("HERMES_BASE_URL", "")
	t.Setenv("HERMES_AUTH_VALUE", "")
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	board := `{"hermes":{"base_url":"https://ui.hermes","auth_value":"ui-key"}}`
	if err := os.WriteFile(file, []byte(board), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	t.Setenv("DATA_DIR", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	h := &fakeHermes{reply: "hi"}
	r := newServer(t, cfg, nil, nil, nil, h, nil, nil)

	w := do(r, "POST", "/api/hermes/chat", map[string]string{"message": "hello"}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Reply string `json:"reply"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Reply != "hi" {
		t.Errorf("reply = %q", resp.Reply)
	}
}

// Google Calendar served through the live provider: the credential mode
// comes from the effective settings (module value, empty env), and an
// unconfigured provider answers 503 instead of 404.
func TestGoogleCalendarViaProviderModuleSettingsOnly(t *testing.T) {
	for _, k := range []string{"GOOGLE_ACCESS_TOKEN", "GOOGLE_API_ENDPOINT", "GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "GOOGLE_REDIRECT_URI"} {
		t.Setenv(k, "")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/users/me/calendarList":
			json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"id": "a@x.com", "summary": "A"}}})
		case r.URL.Path == "/calendars/a@x.com/events":
			json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Unconfigured provider: 503 (not 404) and no login URL.
	empty := &config.Config{}
	r := newServer(t, empty, calendar.NewProvider(func() config.GoogleConfig { return config.GoogleConfig{} }), nil, nil, nil, nil, nil)
	if w := do(r, "GET", "/api/calendars", nil, nil); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured: code = %d, want 503: %s", w.Code, w.Body.String())
	}
	if w := do(r, "GET", "/api/auth/google/login", nil, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("login unconfigured: code = %d, want 400: %s", w.Code, w.Body.String())
	}

	// Configured through the module settings only: static token mode
	// against the fake endpoint, no restart.
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	board := fmt.Sprintf(`{"google":{"access_token":"ui-ya29","endpoint":%q}}`, srv.URL)
	if err := os.WriteFile(file, []byte(board), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	r = newServer(t, cfg, calendar.NewProvider(cfg.GoogleSettings), nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/calendars", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Calendars []map[string]any `json:"calendars"`
	}
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Calendars) != 1 {
		t.Fatalf("calendars = %v", resp.Calendars)
	}
}

// --- Immich image route (the HEIC/HEIF transcode) --------------------------

// heicFixtureBytes is a minimal ISO-BMFF file carrying the ftyp box: a
// 4-byte box size (0x18), the "ftyp" box type, the major brand, a
// compatible brand, then payload bytes.
func heicFixtureBytes(brand string) []byte {
	b := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p'}
	b = append(b, []byte(brand)...)
	b = append(b, []byte("heic")...)
	return append(b, []byte("payload-heic-bytes")...)
}

// installFakeMagick puts a fake `magick` at the front of PATH: it honors
// the format-prefixed output spec (JPEG:<file> — ImageMagick takes the
// output format from that prefix; a bare path would fall back to the
// input's format, so the fake refuses it, which is the contract the
// route must meet), marks the output (so a test can tell the transcoded
// bytes from the original), and appends a line to countFile per
// successful invocation (the cache test asserts the transcode runs once,
// not per request).
func installFakeMagick(t *testing.T, countFile string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"case $2 in\n" +
		"  JPEG:*) ;;\n" +
		"  *) echo \"fake magick: output format not forced (want JPEG:<file>)\" >&2; exit 1 ;;\n" +
		"esac\n" +
		"out=${2#JPEG:}\n" +
		"echo TRANS >> \"$out\"\n" +
		"cat \"$1\" >> \"$out\"\n" +
		"echo called >> " + countFile + "\n"
	if err := os.WriteFile(filepath.Join(dir, "magick"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// magickCallCount reads the fake magick's invocation record (the line
// count; the file is absent when the transcode never ran).
func magickCallCount(t *testing.T, countFile string) int {
	t.Helper()
	b, err := os.ReadFile(countFile)
	if err != nil {
		return 0
	}
	return len(strings.Split(strings.TrimSpace(string(b)), "\n"))
}

// originalMediaCfgFor returns cfgFor with the Immich module pinned to the
// original media source — the unchanged behavior the route tests below
// pin: without the pin the default (transcoded) media source would take
// the request to the server's pre-generated versions first (the fake's
// unset preview/playback degrades back to the original path, but the
// tests must exercise the original path by name, not by degradation).
func originalMediaCfgFor(t *testing.T) *config.Config {
	t.Helper()
	cfg := cfgFor(t)
	cfg.Board.Immich = &config.ImmichSettings{MediaSource: config.ImmichMediaSourceOriginal}
	return cfg
}

// TestImmichImageHEICTranscodesAndCaches is the route-level regression
// for the live library's broken slides: a HEIC original is transcoded to
// JPEG (the browser cannot decode HEIC) and the transcoded JPEG is cached
// per asset in the data dir — the second request is served from the
// cache (the transcode runs once, not per slide).
func TestImmichImageHEICTranscodesAndCaches(t *testing.T) {
	count := filepath.Join(t.TempDir(), "calls")
	installFakeMagick(t, count)
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	original := heicFixtureBytes("heic")
	r := newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{imgType: "image/heic", imgBytes: original})

	w := do(r, "GET", "/api/immich/image/asset-1", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("content type = %q, want image/jpeg", ct)
	}
	// The transcoded bytes (the fake magick marks its output) — not the
	// original HEIC — and the correct Content-Length.
	if want := "TRANS\n" + string(original); w.Body.String() != want {
		t.Errorf("body = %q, want the transcoded bytes %q", w.Body.String(), want)
	}
	if l := w.Header().Get("Content-Length"); l != fmt.Sprint(len("TRANS\n")+len(original)) {
		t.Errorf("content length = %q, want %d", l, len("TRANS\n")+len(original))
	}
	// The cache file landed in the data dir (the deployment's data
	// volume), per asset.
	cached := filepath.Join(cfg.DataDir, "immich-transcode", "asset-1.jpg")
	if _, err := os.Stat(cached); err != nil {
		t.Fatalf("cache file: %v", err)
	}
	// The second request is served from the cache: the body is the
	// transcoded bytes and the transcode ran exactly once.
	w = do(r, "GET", "/api/immich/image/asset-1", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/jpeg" ||
		w.Body.String() != "TRANS\n"+string(original) {
		t.Errorf("second request = %d %q, want the cached transcoded bytes",
			w.Code, w.Body.String())
	}
	if n := magickCallCount(t, count); n != 1 {
		t.Errorf("transcode invocations = %d, want exactly one", n)
	}
	// The transient HEIC input left nothing behind: the cache dir holds
	// only the published JPEG.
	entries, err := os.ReadDir(filepath.Dir(cached))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "asset-1.jpg" {
		t.Errorf("cache dir = %v, want only the published JPEG", entries)
	}
}

// TestImmichImageNonHEICStreamsUnchanged: every non-HEIC original streams
// through byte-identical (the route's pre-transcode behavior) — no
// transcode, no cache file.
func TestImmichImageNonHEICStreamsUnchanged(t *testing.T) {
	count := filepath.Join(t.TempDir(), "calls")
	installFakeMagick(t, count)
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	original := []byte("original-jpeg-bytes")
	r := newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{imgType: "image/jpeg", imgBytes: original})

	w := do(r, "GET", "/api/immich/image/asset-9", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("content type = %q, want image/jpeg", ct)
	}
	if w.Body.String() != string(original) {
		t.Errorf("body = %q, want the original bytes", w.Body.String())
	}
	// No transcode ran and no cache dir was created.
	if n := magickCallCount(t, count); n != 0 {
		t.Errorf("transcode invocations = %d for a non-HEIC original, want 0", n)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "immich-transcode")); !os.IsNotExist(err) {
		t.Errorf("cache dir for a non-HEIC original: %v", err)
	}
}

// TestImmichImageHEICDetectionAndFallback: the HEIC detection is the
// content type OR the ISO-BMFF ftyp magic (a server that answers a
// generic content type still delivers the photo, and the magic decides),
// a non-HEIC ftyp brand is not transcoded, and a transcode failure (the
// magick CLI is absent, or the original is corrupt) degrades to the
// original bytes — the route still answers (the 502 is the upstream's
// failure, not the transcode's).
func TestImmichImageHEICDetectionAndFallback(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	count := filepath.Join(t.TempDir(), "calls")
	installFakeMagick(t, count)

	// The ftyp magic decides when the content type is generic.
	mif1 := heicFixtureBytes("mif1")
	r := newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{imgType: "application/octet-stream", imgBytes: mif1})
	w := do(r, "GET", "/api/immich/image/asset-magic", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/jpeg" ||
		w.Body.String() != "TRANS\n"+string(mif1) {
		t.Errorf("ftyp-magic HEIC: code = %d, ct = %q, body = %q, want the transcoded JPEG",
			w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if n := magickCallCount(t, count); n != 1 {
		t.Errorf("transcode invocations = %d, want 1", n)
	}

	// A non-HEIC ftyp brand is not transcoded (an ISO-BMFF file that is
	// not a HEIC original streams through).
	iso := heicFixtureBytes("isom")
	r = newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{imgType: "application/octet-stream", imgBytes: iso})
	w = do(r, "GET", "/api/immich/image/asset-iso", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/octet-stream" ||
		w.Body.String() != string(iso) {
		t.Errorf("non-HEIC brand: code = %d, ct = %q, body = %q, want the original bytes",
			w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if n := magickCallCount(t, count); n != 1 {
		t.Errorf("transcode invocations = %d after the non-HEIC brand, want 1 (unchanged)", n)
	}

	// The content type alone marks the transcode (a short body carries
	// no ftyp box).
	short := []byte("heic-bytes")
	r = newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{imgType: "Image/HEIC", imgBytes: short})
	w = do(r, "GET", "/api/immich/image/asset-ct", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/jpeg" ||
		w.Body.String() != "TRANS\n"+string(short) {
		t.Errorf("content-type HEIC: code = %d, ct = %q, body = %q, want the transcoded JPEG",
			w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if n := magickCallCount(t, count); n != 2 {
		t.Errorf("transcode invocations = %d, want 2", n)
	}

	// A transcode failure (the magick CLI is absent) degrades to the
	// original bytes: the route still answers with them.
	t.Setenv("PATH", t.TempDir())
	heic := heicFixtureBytes("heix")
	r = newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{imgType: "image/heic", imgBytes: heic})
	w = do(r, "GET", "/api/immich/image/asset-broken", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/heic" ||
		w.Body.String() != string(heic) {
		t.Errorf("transcode failure: code = %d, ct = %q, body = %q, want the original bytes",
			w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	// Nothing was cached for the failed transcode.
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "immich-transcode", "asset-broken.jpg")); !os.IsNotExist(err) {
		t.Errorf("cache file for a failed transcode: %v", err)
	}
}

// installFakeFFmpeg installs fake ffprobe/ffmpeg CLIs on PATH (the fake
// dir prepended to the existing PATH, so the scripts' own external
// commands — cat, echo — resolve): ffprobe answers the codec recorded in
// codecFile (an absent file is a probe failure), and ffmpeg marks its
// output (the TRANS marker, as the fake magick), records its full
// argument vector in argsFile (the tests assert the format-forcing and
// codec arguments — the oracle the real CLI honors), and counts its
// calls in countFile. It returns the fake dir so a caller can compose
// PATH against it.
func installFakeFFmpeg(t *testing.T, codecFile, countFile, argsFile string) string {
	t.Helper()
	dir := t.TempDir()
	ffprobe := "#!/bin/sh\n" +
		"if [ -f " + codecFile + " ]; then cat " + codecFile + "; else exit 1; fi\n"
	ffmpeg := "#!/bin/sh\n" +
		"for a; do out=$a; done\n" +
		"{ echo args:; for a; do echo \"  $a\"; done; } >> " + argsFile + "\n" +
		"echo TRANS > \"$out\"\n" +
		"echo called >> " + countFile + "\n"
	if err := os.WriteFile(filepath.Join(dir, "ffprobe"), []byte(ffprobe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(ffmpeg), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func ffmpegCallCount(t *testing.T, countFile string) int {
	t.Helper()
	b, err := os.ReadFile(countFile)
	if err != nil {
		return 0
	}
	return len(strings.Split(strings.TrimSpace(string(b)), "\n"))
}

// ffmpegArgsOf reads the fake ffmpeg's recorded argument vector.
func ffmpegArgsOf(t *testing.T, argsFile string) string {
	t.Helper()
	b, err := os.ReadFile(argsFile)
	if err != nil {
		return ""
	}
	return string(b)
}

// installFakeFFmpegStaged installs a fake ffprobe (the codec recorded in
// codecFile, as installFakeFFmpeg) and a fake ffmpeg that writes the
// chunks in order to its output file, sleeping sleep between the writes
// — the progressive output a real transcode produces (a fragmented MP4
// grows a fragment per keyframe, long after the first one). The test's
// chunks are the script's own literals (shell-safe).
func installFakeFFmpegStaged(t *testing.T, codecFile, countFile, argsFile string, chunks []string, sleep time.Duration) string {
	t.Helper()
	dir := t.TempDir()
	ffprobe := "#!/bin/sh\n" +
		"if [ -f " + codecFile + " ]; then cat " + codecFile + "; else exit 1; fi\n"
	var ffmpeg string
	ffmpeg = "#!/bin/sh\n" +
		"for a; do out=$a; done\n" +
		"{ echo args:; for a; do echo \"  $a\"; done; } >> " + argsFile + "\n"
	for i, c := range chunks {
		if i > 0 {
			ffmpeg += "sleep " + strconv.FormatFloat(sleep.Seconds(), 'f', 2, 64) + "\n"
		}
		mode := ">>"
		if i == 0 {
			mode = ">"
		}
		// printf (not echo): the chunk is a shell-safe token, the
		// newline is the format's — the script line stays on one line.
		ffmpeg += "printf '%s\\n' " + c + " " + mode + " \"$out\"\n"
	}
	ffmpeg += "echo called >> " + countFile + "\n"
	if err := os.WriteFile(filepath.Join(dir, "ffprobe"), []byte(ffprobe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(ffmpeg), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// TestImmichVideoHEVCTranscodesAndCaches pins the video route's transcode
// path: an HEVC original (a non-MP4 container) is transcoded once to
// H.264/MP4 at the original's resolution (the ffmpeg call is
// format-forcing: -f mp4, the H.264 encoder, the remux/transcode stream
// map — no resolution scaling), cached per asset in the data dir (the
// second request serves the cache without re-running ffmpeg), and the
// cache file holds the served bytes.
func TestImmichVideoHEVCTranscodesAndCaches(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	codec := filepath.Join(t.TempDir(), "codec")
	os.WriteFile(codec, []byte("hevc\n"), 0o644)
	count := filepath.Join(t.TempDir(), "calls")
	args := filepath.Join(t.TempDir(), "args")
	installFakeFFmpeg(t, codec, count, args)
	orig := []byte("hevc-original-bytes")

	r := newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{origType: "video/quicktime", origBytes: orig})
	w := do(r, "GET", "/api/immich/video/v1", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "video/mp4" ||
		w.Body.String() != "TRANS\n" {
		t.Fatalf("transcode: code = %d, ct = %q, body = %q, want 200 video/mp4 (the transcoded MP4)",
			w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if n := ffmpegCallCount(t, count); n != 1 {
		t.Errorf("transcode invocations = %d, want 1", n)
	}
	// The ffmpeg call is format-forcing and on the transcode path
	// (H.264 encode, the stream map — at the original's resolution, no
	// scaling filter).
	a := ffmpegArgsOf(t, args)
	for _, want := range []string{"-f", "mp4", "-c:v", "libx264"} {
		if !strings.Contains(a, want) {
			t.Errorf("ffmpeg args %s missing %q (the format/codec contract)", a, want)
		}
	}
	// The output is a fragmented MP4 (the initial moov at the front,
	// a new fragment per keyframe): the browser plays the growing file
	// from the front while the rest is still being written. (The fake
	// records each argument on its own line — check the flag and its
	// value separately.)
	if !strings.Contains(a, "-movflags") || !strings.Contains(a, fragMP4Movflags) {
		t.Errorf("ffmpeg args %s missing the fragmented-MP4 movflags (the progressive contract)", a)
	}
	if strings.Contains(a, "-vf") {
		t.Errorf("ffmpeg args %s scale the transcode (the original's resolution is kept)", a)
	}
	// The per-asset cache file holds the served bytes.
	cache := filepath.Join(cfg.DataDir, "immich-transcode", "v1.mp4")
	b, err := os.ReadFile(cache)
	if err != nil || string(b) != "TRANS\n" {
		t.Errorf("cache file = %q (err %v), want the served MP4", b, err)
	}

	// The second request serves the cache: no second transcode.
	w = do(r, "GET", "/api/immich/video/v1", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "video/mp4" ||
		w.Body.String() != "TRANS\n" {
		t.Errorf("cache hit: code = %d, ct = %q, body = %q",
			w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if n := ffmpegCallCount(t, count); n != 1 {
		t.Errorf("transcode invocations after the cache hit = %d, want 1 (no re-transcode)", n)
	}
}

// TestImmichVideoH264MP4StreamsThroughNoCache pins the route's native
// subset (its passthrough contract): an H.264 original in an MP4
// container streams through byte-identical (no ffmpeg — the
// original's bytes are what the browser gets), with no per-asset cache
// copy (the slide's original is fetched once per view, as before the
// cache — the route never accumulates a permanent copy of the native
// originals). The preparation's probe records the as-is memo, so a
// second view of the asset streams on demand directly (one upstream
// fetch) instead of paying the preparation's download again.
func TestImmichVideoH264MP4StreamsThroughNoCache(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	codec := filepath.Join(t.TempDir(), "codec")
	os.WriteFile(codec, []byte("h264\n"), 0o644)
	count := filepath.Join(t.TempDir(), "calls")
	installFakeFFmpeg(t, codec, count, filepath.Join(t.TempDir(), "args"))
	orig := []byte("h264-mp4-original")

	f := &fakeImmich{origType: "video/mp4", origBytes: orig}
	r := newServer(t, cfg, nil, nil, nil, nil, nil, f)
	w := do(r, "GET", "/api/immich/video/v2", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "video/mp4" ||
		w.Body.String() != string(orig) {
		t.Errorf("passthrough: code = %d, ct = %q, body = %q, want the original bytes untouched",
			w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if n := ffmpegCallCount(t, count); n != 0 {
		t.Errorf("ffmpeg invocations = %d, want 0 (the native subset is untouched)", n)
	}
	// No cache file: the native original streams through, never copied
	// into the per-asset cache (the route's passthrough contract — the
	// pre-change behavior, restored).
	cache := filepath.Join(cfg.DataDir, "immich-transcode", "v2.mp4")
	if b, err := os.ReadFile(cache); err == nil {
		t.Errorf("cache file = %q, want none (the native original is streamed, not cached)", b)
	}
	// The first view's upstream fetches: the preparation's download +
	// probe (its as-is outcome records the memo) and the on-demand
	// stream — the second view goes straight to the on-demand stream
	// (one fetch).
	if n := upstreamCallCount(f, "original"); n != 2 {
		t.Errorf("first view: upstream original fetches = %d, want 2 (the preparation's probe + the on-demand stream)", n)
	}

	w = do(r, "GET", "/api/immich/video/v2", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "video/mp4" ||
		w.Body.String() != string(orig) {
		t.Errorf("memo hit: code = %d, ct = %q, body = %q, want the original bytes streamed on demand",
			w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if n := upstreamCallCount(f, "original"); n != 3 {
		t.Errorf("second view: upstream original fetches = %d, want 3 (the memo skips the preparation's download — one fetch)", n)
	}
	if b, err := os.ReadFile(cache); err == nil {
		t.Errorf("cache file after the second view = %q, want none (no permanent copy of the native original)", b)
	}
}

// upstreamCallCount counts the fake client's calls of a kind (the
// original's re-fetch is the as-is video's per-view cost the cache
// removes).
func upstreamCallCount(f *fakeImmich, kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == kind {
			n++
		}
	}
	return n
}

// installFakeFFmpegBlocking installs a fake ffprobe (the codec recorded
// in codecFile, as installFakeFFmpeg) and a fake ffmpeg that writes
// TRANS to its output and appends a line to countFile. The first block
// invocations wait for the release file to appear (the controllable
// in-flight preparations — their workers hold the worker slots and
// produce no growing bytes until the release), and the rest complete
// at once. The slot-holding is the test's deterministic stand-in for a
// transcode in flight.
func installFakeFFmpegBlocking(t *testing.T, codecFile, countFile, argsFile, releaseFile string, block int) string {
	t.Helper()
	dir := t.TempDir()
	ffprobe := "#!/bin/sh\n" +
		"if [ -f " + codecFile + " ]; then cat " + codecFile + "; else exit 1; fi\n"
	ffmpeg := "#!/bin/sh\n" +
		"for a; do out=$a; done\n" +
		"while ! mkdir " + filepath.Join(dir, "lock") + " 2>/dev/null; do sleep 0.01; done\n" +
		"n=$(cat " + filepath.Join(dir, "num") + " 2>/dev/null || echo 0); n=$((n+1)); echo $n > " + filepath.Join(dir, "num") + "; rmdir " + filepath.Join(dir, "lock") + "\n" +
		"echo called >> " + countFile + "\n" +
		"if [ \"$n\" -le " + strconv.Itoa(block) + " ] && [ ! -f " + releaseFile + " ]; then\n" +
		"while [ ! -f " + releaseFile + " ]; do sleep 0.05; done\n" +
		"fi\n" +
		"{ echo args:; for a; do echo \"  $a\"; done; } >> " + argsFile + "\n" +
		"echo TRANS > \"$out\"\n"
	if err := os.WriteFile(filepath.Join(dir, "ffprobe"), []byte(ffprobe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(ffmpeg), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// TestImmichVideoViewerPrepBlocksForSlot pins the active slide's
// priority: a preparation WITH a waiting viewer (the element's own
// fetch — an unbounded range) does NOT fail when the best-effort queue
// wait expires while every worker slot is held — a failure would send
// the active slide down the synchronous on-demand transcode (the
// pre-fix stall). It blocks until a slot frees instead (the slide
// holds on the indeterminate progress bar — the existing slow-video
// behavior) and its response streams the preparation's output once the
// slot frees.
func TestImmichVideoViewerPrepBlocksForSlot(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	codec := filepath.Join(t.TempDir(), "codec")
	os.WriteFile(codec, []byte("h264\n"), 0o644)
	count := filepath.Join(t.TempDir(), "calls")
	release := filepath.Join(t.TempDir(), "release")
	installFakeFFmpegBlocking(t, codec, count, filepath.Join(t.TempDir(), "args"),
		release, 2)

	r := newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{origType: "video/quicktime", origBytes: []byte("original")})
	oldWait := videoPrepQueueWait
	videoPrepQueueWait = 100 * time.Millisecond
	defer func() { videoPrepQueueWait = oldWait }()

	// Hold both worker slots: two in-flight preparations whose fake
	// transcode blocks until the release (their workers hold the slots
	// and produce no growing bytes).
	v1c := make(chan *httptest.ResponseRecorder, 1)
	v2c := make(chan *httptest.ResponseRecorder, 1)
	go func() { v1c <- do(r, "GET", "/api/immich/video/v1", nil, nil) }()
	go func() { v2c <- do(r, "GET", "/api/immich/video/v2", nil, nil) }()
	for i := 0; ffmpegCallCount(t, count) < 2 && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if n := ffmpegCallCount(t, count); n != 2 {
		t.Fatalf("in-flight preparations = %d, want 2 (the held slots)", n)
	}

	// The active slide's activation (no Range header — the element's
	// own fetch: a waiting viewer) arrives while both slots are held.
	v3c := make(chan *httptest.ResponseRecorder, 1)
	go func() { v3c <- do(r, "GET", "/api/immich/video/v3", nil, nil) }()

	// The best-effort queue wait expires: a preparation WITHOUT a
	// waiting viewer would have degraded to the on-demand fetch by now
	// (its response complete — the third transcode is not blocked). The
	// viewer-backed preparation must still be held (the slide waits on
	// the indeterminate bar) rather than degraded.
	select {
	case w := <-v3c:
		t.Fatalf("the viewer-backed preparation degraded after the queue wait (code %d): it must block for a slot instead of sending the active slide to the on-demand transcode", w.Code)
	case <-time.After(400 * time.Millisecond):
	}

	// A slot frees: the viewer's preparation takes it, and the response
	// streams its output.
	os.WriteFile(release, nil, 0o644)
	for name, c := range map[string]chan *httptest.ResponseRecorder{"v1": v1c, "v2": v2c, "v3": v3c} {
		select {
		case w := <-c:
			if w.Code != http.StatusOK || w.Body.String() != "TRANS\n" {
				t.Errorf("%s: code = %d, body = %q, want 200 TRANS (the preparation's output)", name, w.Code, w.Body.String())
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s did not complete after the slot freed", name)
		}
	}
	if n := ffmpegCallCount(t, count); n != 3 {
		t.Errorf("transcode invocations = %d, want 3 (one per asset — v3's ran in the freed slot, not on demand)", n)
	}
}

// TestImmichVideoPreloadPrepViewerUpgrade pins the preload-FIRST
// ordering the frontend produces for every preloaded video: the
// bounded-Range head fetch CREATES the preparation (no waiting
// viewer — the best-effort queue wait), and the element's own fetch
// (an unbounded range — the waiting viewer) JOINS it afterwards. The
// prep's viewer-backed status must not be frozen at creation: the
// joining viewer upgrades it, so the preparation blocks for a worker
// slot (the slide holds on the indeterminate bar) instead of failing
// on the queue wait and sending the active slide to the on-demand
// transcode (the pre-fix stall).
func TestImmichVideoPreloadPrepViewerUpgrade(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	codec := filepath.Join(t.TempDir(), "codec")
	os.WriteFile(codec, []byte("h264\n"), 0o644)
	count := filepath.Join(t.TempDir(), "calls")
	release := filepath.Join(t.TempDir(), "release")
	installFakeFFmpegBlocking(t, codec, count, filepath.Join(t.TempDir(), "args"),
		release, 2)

	r := newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{origType: "video/quicktime", origBytes: []byte("original")})
	oldWait := videoPrepQueueWait
	videoPrepQueueWait = 300 * time.Millisecond
	defer func() { videoPrepQueueWait = oldWait }()

	// Hold both worker slots: two in-flight preparations whose fake
	// transcode blocks until the release (their workers hold the slots
	// and produce no growing bytes).
	v1c := make(chan *httptest.ResponseRecorder, 1)
	v2c := make(chan *httptest.ResponseRecorder, 1)
	go func() { v1c <- do(r, "GET", "/api/immich/video/v1", nil, nil) }()
	go func() { v2c <- do(r, "GET", "/api/immich/video/v2", nil, nil) }()
	for i := 0; ffmpegCallCount(t, count) < 2 && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if n := ffmpegCallCount(t, count); n != 2 {
		t.Fatalf("in-flight preparations = %d, want 2 (the held slots)", n)
	}

	// The PRELOAD head fetch for v3 (a bounded Range — the frontend
	// always fetches the head first): it creates v3's preparation
	// WITHOUT a waiting viewer (the best-effort queue wait).
	hdr := map[string]string{"Content-Type": "application/json", "Range": "bytes=0-1023"}
	preload := make(chan *httptest.ResponseRecorder, 1)
	go func() { preload <- do(r, "GET", "/api/immich/video/v3", nil, hdr) }()

	// The slide activates: the element's own fetch (no Range header —
	// the waiting viewer) joins the prep already in the queue and must
	// upgrade its viewer-backed status.
	time.Sleep(50 * time.Millisecond)
	viewer := make(chan *httptest.ResponseRecorder, 1)
	go func() { viewer <- do(r, "GET", "/api/immich/video/v3", nil, nil) }()

	// The best-effort queue wait has long expired: a prep NOT upgraded
	// by the joining viewer would have failed by now (its viewer's
	// response would be complete — degraded to the on-demand
	// transcode). The upgraded preparation is still held (the slide
	// waits on the indeterminate bar) rather than degraded.
	select {
	case w := <-viewer:
		t.Fatalf("the preparation failed the queue wait after a viewer joined (code %d): it must block for a slot instead of sending the active slide to the on-demand transcode", w.Code)
	case <-time.After(400 * time.Millisecond):
	}

	// A slot frees: the upgraded preparation takes it, and the
	// viewer's response streams its output.
	os.WriteFile(release, nil, 0o644)
	for name, c := range map[string]chan *httptest.ResponseRecorder{"v1": v1c, "v2": v2c, "viewer": viewer} {
		select {
		case w := <-c:
			if w.Code != http.StatusOK || w.Body.String() != "TRANS\n" {
				t.Errorf("%s: code = %d, body = %q, want 200 TRANS (the preparation's output)", name, w.Code, w.Body.String())
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s did not complete after the slot freed", name)
		}
	}
	// The head may come from the growing tail or from the completed
	// cache (serveLocalVideo): http.ServeContent answers a bounded
	// Range that covers the whole (small) file with 206 and the head
	// bytes (verified on the repo's toolchain — golang:1.26-alpine:
	// bytes=0-1023 on the 6-byte cache answers 206; the browser's
	// element accepts 200 or 206, the pinned path answers 206).
	select {
	case w := <-preload:
		if w.Code != http.StatusPartialContent || w.Body.String() != "TRANS\n" {
			t.Errorf("preload head: code = %d, body = %q, want 206 TRANS (the head of the prepared file)", w.Code, w.Body.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("the preload head fetch did not complete after the slot freed")
	}
	if n := ffmpegCallCount(t, count); n != 3 {
		t.Errorf("transcode invocations = %d, want 3 (one per asset — v3's ran in the freed slot, not on demand)", n)
	}
}

// TestImmichVideoPreloadPrepDegradesOnQueueWait pins the other side of
// the priority rule: a preparation WITHOUT a waiting viewer (the
// preload's head fetch — a bounded Range) keeps the best-effort queue
// wait: when the slots are not free in time it degrades to the
// on-demand fetch (the preload has a deadline; it does not hold the
// active slide's slot either).
func TestImmichVideoPreloadPrepDegradesOnQueueWait(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	codec := filepath.Join(t.TempDir(), "codec")
	os.WriteFile(codec, []byte("h264\n"), 0o644)
	count := filepath.Join(t.TempDir(), "calls")
	release := filepath.Join(t.TempDir(), "release")
	installFakeFFmpegBlocking(t, codec, count, filepath.Join(t.TempDir(), "args"),
		release, 2)

	r := newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{origType: "video/quicktime", origBytes: []byte("original")})
	oldWait := videoPrepQueueWait
	videoPrepQueueWait = 100 * time.Millisecond
	defer func() { videoPrepQueueWait = oldWait }()

	v1c := make(chan *httptest.ResponseRecorder, 1)
	v2c := make(chan *httptest.ResponseRecorder, 1)
	go func() { v1c <- do(r, "GET", "/api/immich/video/v1", nil, nil) }()
	go func() { v2c <- do(r, "GET", "/api/immich/video/v2", nil, nil) }()
	for i := 0; ffmpegCallCount(t, count) < 2 && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if n := ffmpegCallCount(t, count); n != 2 {
		t.Fatalf("in-flight preparations = %d, want 2 (the held slots)", n)
	}

	// The preload's head fetch (a bounded Range — no waiting viewer)
	// arrives while both slots are held: its preparation degrades to
	// the on-demand fetch after the queue wait — the response is
	// complete while the slots are still held (the third transcode is
	// not blocked).
	hdr := map[string]string{"Content-Type": "application/json", "Range": "bytes=0-1023"}
	w := do(r, "GET", "/api/immich/video/v3", nil, hdr)
	// The degraded on-demand fetch publishes the 6-byte cache, and
	// serveLocalVideo (http.ServeContent) answers a bounded Range that
	// covers the whole (small) file with 206 and the head bytes
	// (verified on the repo's toolchain — golang:1.26-alpine).
	if w.Code != http.StatusPartialContent || w.Body.String() != "TRANS\n" {
		t.Errorf("preload head: code = %d, body = %q, want 206 TRANS (the on-demand fetch after the queue wait)",
			w.Code, w.Body.String())
	}
	if n := ffmpegCallCount(t, count); n != 3 {
		t.Errorf("transcode invocations = %d, want 3 (the on-demand fetch ran while the slots were held)", n)
	}

	// The held slots still block: release them and the two in-flight
	// preparations complete.
	os.WriteFile(release, nil, 0o644)
	for name, c := range map[string]chan *httptest.ResponseRecorder{"v1": v1c, "v2": v2c} {
		select {
		case w := <-c:
			if w.Code != http.StatusOK || w.Body.String() != "TRANS\n" {
				t.Errorf("%s: code = %d, body = %q, want 200 TRANS", name, w.Code, w.Body.String())
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s did not complete after the release", name)
		}
	}
}

// TestImmichVideoH264RemuxedToMP4 pins the remux path: an H.264 original
// in a container the browser does not play (MOV) is remuxed to MP4
// without re-encoding (stream copy — no H.264 encoder in the call) and
// cached per asset.
func TestImmichVideoH264RemuxedToMP4(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	codec := filepath.Join(t.TempDir(), "codec")
	os.WriteFile(codec, []byte("h264\n"), 0o644)
	count := filepath.Join(t.TempDir(), "calls")
	args := filepath.Join(t.TempDir(), "args")
	installFakeFFmpeg(t, codec, count, args)
	orig := []byte("h264-mov-original")

	r := newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{origType: "video/quicktime", origBytes: orig})
	w := do(r, "GET", "/api/immich/video/v3", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "video/mp4" ||
		w.Body.String() != "TRANS\n" {
		t.Fatalf("remux: code = %d, ct = %q, body = %q, want 200 video/mp4 (the remuxed MP4)",
			w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	// The remux is a stream copy (the format-forcing -f mp4 with the
	// stream copy — no re-encoding).
	a := ffmpegArgsOf(t, args)
	for _, want := range []string{"-f", "mp4", "-c:v", "copy", "-c:a", "copy"} {
		if !strings.Contains(a, want) {
			t.Errorf("ffmpeg args %s missing %q (the lossless remux contract)", a, want)
		}
	}
	// The remux is a fragmented MP4 too (the progressive contract — the
	// browser plays the growing file from the front). (The fake records
	// each argument on its own line — check the flag and its value
	// separately.)
	if !strings.Contains(a, "-movflags") || !strings.Contains(a, fragMP4Movflags) {
		t.Errorf("ffmpeg args %s missing the fragmented-MP4 movflags (the progressive contract)", a)
	}
	if strings.Contains(a, "libx264") {
		t.Errorf("ffmpeg args %s re-encode an H.264 original (the remux is a stream copy)", a)
	}
}

// TestImmichVideoFirstViewStreamsWhileTranscoding is the regression for
// the board's dead video slides: the first view of a video that needs a
// transcode must not wait on the full-file synchronous encode — the
// route streams the growing (fragmented) output, so the first fragment
// reaches the browser while ffmpeg is still running; the completed file
// is cached per asset, and the second view serves it (ffmpeg runs
// once).
func TestImmichVideoFirstViewStreamsWhileTranscoding(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	codec := filepath.Join(t.TempDir(), "codec")
	os.WriteFile(codec, []byte("hevc\n"), 0o644)
	count := filepath.Join(t.TempDir(), "calls")
	installFakeFFmpegStaged(t, codec, count, filepath.Join(t.TempDir(), "args"),
		[]string{"FRAG1", "FRAG2"}, time.Second)
	orig := []byte("hevc-original-bytes")

	r := newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{origType: "video/quicktime", origBytes: orig})
	ts := httptest.NewServer(r)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/immich/video/vp")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("code = %d, want 200 (the growing stream)", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "video/mp4" {
		t.Errorf("content-type = %q, want video/mp4", ct)
	}
	// The first fragment arrives while the transcode is still running:
	// the fake ffmpeg sleeps a second between the fragments, so a first
	// byte inside that window proves the route streams the growing file
	// (the pre-fix behavior held the response until the whole file
	// existed — the board's 30s+ stalls).
	start := time.Now()
	buf := make([]byte, 16)
	n, err := resp.Body.Read(buf)
	if err != nil || n == 0 {
		t.Fatalf("first read: %v (%d bytes)", err, n)
	}
	if elapsed := time.Since(start); elapsed > 800*time.Millisecond {
		t.Errorf("first bytes took %s, want < 800ms (before the transcode completes)", elapsed)
	}
	rest, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(append([]byte{}, append(buf[:n], rest...)...)); got != "FRAG1\nFRAG2\n" {
		t.Errorf("body = %q, want the growing file's full content", got)
	}
	// The transcode ran once and published the cache.
	if n := ffmpegCallCount(t, count); n != 1 {
		t.Errorf("transcode invocations = %d, want 1", n)
	}
	cache := filepath.Join(cfg.DataDir, "immich-transcode", "vp.mp4")
	b, err := os.ReadFile(cache)
	if err != nil || string(b) != "FRAG1\nFRAG2\n" {
		t.Errorf("cache file = %q (err %v), want the served MP4", b, err)
	}

	// The second view serves the cache: no second transcode.
	w := do(r, "GET", "/api/immich/video/vp", nil, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "video/mp4" ||
		w.Body.String() != "FRAG1\nFRAG2\n" {
		t.Errorf("cache hit: code = %d, ct = %q, body = %q",
			w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if n := ffmpegCallCount(t, count); n != 1 {
		t.Errorf("transcode invocations after the cache hit = %d, want 1", n)
	}
}

// TestImmichVideoPreloadHeadFetchHonorsRange pins the preload contract:
// a Range request on an asset whose cache is still growing is answered
// up to its end offset (the browser's head fetch — the slide's
// activation re-fetches the rest from the completed cache), and the
// transcode keeps running in the background after the head fetch ends
// (a client leaving must not kill the preparation — the slide's
// activation is what the file is for).
func TestImmichVideoPreloadHeadFetchHonorsRange(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	codec := filepath.Join(t.TempDir(), "codec")
	os.WriteFile(codec, []byte("hevc\n"), 0o644)
	count := filepath.Join(t.TempDir(), "calls")
	installFakeFFmpegStaged(t, codec, count, filepath.Join(t.TempDir(), "args"),
		[]string{"HEAD-BYTES", "FRAG2"}, time.Second)
	orig := []byte("hevc-original-bytes")

	r := newServer(t, cfg, nil, nil, nil, nil, nil,
		&fakeImmich{origType: "video/quicktime", origBytes: orig})
	ts := httptest.NewServer(r)
	defer ts.Close()

	// The preload's head fetch: the first 10 bytes ("HEAD-BYTES").
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/immich/video/vh", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-9")
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("code = %d, want 206 (the head of the growing file)", resp.StatusCode)
	}
	if cr := resp.Header.Get("Content-Range"); !strings.HasPrefix(cr, "bytes 0-9/") {
		t.Errorf("content-range = %q, want \"bytes 0-9/…\"", cr)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "HEAD-BYTES" {
		t.Errorf("head body = %q, want exactly the requested range", body)
	}
	// The head fetch ends while the transcode is still running (the
	// second fragment lands a second later) — and the transcode
	// continues to its published cache after the response ended.
	if elapsed := time.Since(start); elapsed > 800*time.Millisecond {
		t.Errorf("head fetch took %s, want < 800ms (it ends at its end offset)", elapsed)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(filepath.Join(cfg.DataDir, "immich-transcode", "vh.mp4")); err == nil && string(b) == "HEAD-BYTES\nFRAG2\n" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	b, err := os.ReadFile(filepath.Join(cfg.DataDir, "immich-transcode", "vh.mp4"))
	if err != nil || string(b) != "HEAD-BYTES\nFRAG2\n" {
		t.Errorf("cache file = %q (err %v), want the completed transcode (it ran on after the head fetch)", b, err)
	}
}

// TestImmichVideoRangeServedFromCache pins the browser's seek path:
// a Range request on a completed cache file is answered 206 with the
// requested slice (http.ServeContent — the cached or transcoded file
// seeks).
func TestImmichVideoRangeServedFromCache(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	cache := filepath.Join(cfg.DataDir, "immich-transcode", "vr.mp4")
	os.MkdirAll(filepath.Dir(cache), 0o755)
	os.WriteFile(cache, []byte("0123456789"), 0o644)

	r := newServer(t, cfg, nil, nil, nil, nil, nil, &fakeImmich{})
	w := do(r, "GET", "/api/immich/video/vr", nil, map[string]string{"Range": "bytes=2-5"})
	if w.Code != http.StatusPartialContent {
		t.Fatalf("code = %d, want 206", w.Code)
	}
	if cr := w.Header().Get("Content-Range"); cr != "bytes 2-5/10" {
		t.Errorf("content-range = %q, want bytes 2-5/10", cr)
	}
	if w.Body.String() != "2345" {
		t.Errorf("body = %q, want the requested slice", w.Body.String())
	}
	// A satisfied whole-range request answers the same slice as a 200
	// body (the element's full-fetch path on a small cache).
	w = do(r, "GET", "/api/immich/video/vr", nil, nil)
	if w.Code != http.StatusOK || w.Body.String() != "0123456789" {
		t.Errorf("full fetch: code = %d, body = %q", w.Code, w.Body.String())
	}
}

// TestImmichTranscodeTempsCleanedAtStartup pins the startup
// crash-recovery sweep: the transcode cache dir's temp files a dead
// process left behind (a .videoprep-*.part growing file — the prep's
// own paths remove it only when the prep runs to a finish — and a
// .transcode-*.tmp on-demand temp) are removed when the engine is
// built (the once-at-startup cleanup, before any route serves), while
// a PUBLISHED cache entry (it ends in .mp4, never a temp pattern)
// survives byte-identical.
func TestImmichTranscodeTempsCleanedAtStartup(t *testing.T) {
	cfg := cfgFor(t)
	cfg.DataDir = t.TempDir()
	dir := filepath.Join(cfg.DataDir, "immich-transcode")
	os.MkdirAll(dir, 0o755)
	orphanPart := filepath.Join(dir, ".videoprep-abc123.part")
	orphanTmp := filepath.Join(dir, ".transcode-def456.tmp")
	published := filepath.Join(dir, "vr.mp4")
	os.WriteFile(orphanPart, []byte("partial-transcode-bytes"), 0o644)
	os.WriteFile(orphanTmp, []byte("partial-on-demand-bytes"), 0o644)
	os.WriteFile(published, []byte("published-cache-bytes"), 0o644)

	// Building the engine runs the startup sweep (Engine is built once
	// at process start, before the first route serves).
	newServer(t, cfg, nil, nil, nil, nil, nil, &fakeImmich{})

	for _, orphan := range []string{orphanPart, orphanTmp} {
		if _, err := os.Stat(orphan); !os.IsNotExist(err) {
			t.Errorf("orphan %s still present after startup (err %v), want removed (a dead process's temp is orphaned by definition)",
				filepath.Base(orphan), err)
		}
	}
	b, err := os.ReadFile(published)
	if err != nil || string(b) != "published-cache-bytes" {
		t.Errorf("published cache = %q (err %v), want byte-identical (the sweep matches the two temp patterns only, never the .mp4/.jpg entries)",
			b, err)
	}

	// A second startup with no orphan temps leaves the published entry
	// untouched.
	newServer(t, cfg, nil, nil, nil, nil, nil, &fakeImmich{})
	b, err = os.ReadFile(published)
	if err != nil || string(b) != "published-cache-bytes" {
		t.Errorf("published cache after a clean startup = %q (err %v), want byte-identical", b, err)
	}
}

// TestImmichVideoProbeAndTranscodeFailuresDegrade pin the route's
// degradation paths (same contract as the image route's transcode
// failure): a probe failure (the ffprobe CLI is absent) and a transcode
// failure (the ffmpeg CLI fails) both serve the original bytes under the
// upstream's content type, and nothing is cached.
func TestImmichVideoProbeAndTranscodeFailuresDegrade(t *testing.T) {
	cfg := originalMediaCfgFor(t)
	cfg.DataDir = t.TempDir()
	orig := []byte("video-original-bytes")
	origPath := os.Getenv("PATH")

	// A probe failure (the ffprobe CLI is absent): the original streams
	// through.
	{
		count := filepath.Join(t.TempDir(), "calls")
		codec := filepath.Join(t.TempDir(), "codec") // absent: ffprobe exits 1
		installFakeFFmpeg(t, codec, count, filepath.Join(t.TempDir(), "args"))
		t.Setenv("PATH", t.TempDir()) // ffprobe (and ffmpeg) absent
		r := newServer(t, cfg, nil, nil, nil, nil, nil,
			&fakeImmich{origType: "video/quicktime", origBytes: orig})
		w := do(r, "GET", "/api/immich/video/v4", nil, nil)
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "video/quicktime" ||
			w.Body.String() != string(orig) {
			t.Errorf("probe failure: code = %d, ct = %q, body = %q, want the original bytes",
				w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
		if _, err := os.Stat(filepath.Join(cfg.DataDir, "immich-transcode", "v4.mp4")); !os.IsNotExist(err) {
			t.Errorf("cache file after a probe failure: %v, want none", err)
		}
	}

	// A transcode failure (ffmpeg fails): the original streams through.
	// PATH is composed against the pristine one (subcase 1's empty-PATH
	// replace is still in effect, restored only at test end): the probe
	// succeeds and the failing ffmpeg shadows the fake one, so the
	// transcode genuinely fails.
	{
		codec := filepath.Join(t.TempDir(), "codec")
		os.WriteFile(codec, []byte("hevc\n"), 0o644)
		count := filepath.Join(t.TempDir(), "calls")
		fakeDir := installFakeFFmpeg(t, codec, count, filepath.Join(t.TempDir(), "args"))
		// A failing ffmpeg (the real CLI fails on a corrupt original).
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+fakeDir+string(os.PathListSeparator)+origPath)
		r := newServer(t, cfg, nil, nil, nil, nil, nil,
			&fakeImmich{origType: "video/quicktime", origBytes: orig})
		w := do(r, "GET", "/api/immich/video/v5", nil, nil)
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "video/quicktime" ||
			w.Body.String() != string(orig) {
			t.Errorf("transcode failure: code = %d, ct = %q, body = %q, want the original bytes",
				w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
		if _, err := os.Stat(filepath.Join(cfg.DataDir, "immich-transcode", "v5.mp4")); !os.IsNotExist(err) {
			t.Errorf("cache file after a failed transcode: %v, want none", err)
		}
	}
}

// TestImmichVideoErrors pins the video route's error surface (503
// unconfigured, 502 upstream), matching the image route.
func TestImmichVideoErrors(t *testing.T) {
	cfg := cfgFor(t)
	cfg.DataDir = t.TempDir()
	fe := &fakeImmich{err: errUpstream}
	r := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://x", Source: config.ImmichSourceAll, MediaSource: config.ImmichMediaSourceOriginal, IntervalSeconds: 8,
	}), nil, nil, nil, nil, nil, fe)
	w := do(r, "GET", "/api/immich/video/v1", nil, nil)
	if w.Code != http.StatusBadGateway || errorCode(t, w.Body.String()) != "immich_unavailable" {
		t.Errorf("upstream error: code = %d, body = %s", w.Code, w.Body.String())
	}
	r3 := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w = do(r3, "GET", "/api/immich/video/v1", nil, nil)
	if w.Code != http.StatusServiceUnavailable || errorCode(t, w.Body.String()) != "immich_not_configured" {
		t.Errorf("unconfigured: code = %d, body = %s", w.Code, w.Body.String())
	}
}

// TestImmichVideoTranscoded pins the video route in the transcoded media
// source (the default: no stored media source repairs to it): the
// server's pre-generated playback MP4 streams straight through with the
// browser's Range honored — the whole-file fetch answers 200 with the
// playback's bytes (no board-side download-to-temp, transcode, or cache
// — the original path's upstream call never runs, and neither does a
// single ffmpeg), and the browser's Range fetches answer 206 with the
// requested slice. An explicit original media source takes the original
// path and never touches the playback.
func TestImmichVideoTranscoded(t *testing.T) {
	count := filepath.Join(t.TempDir(), "calls")
	installFakeFFmpeg(t, filepath.Join(t.TempDir(), "codec"), count, filepath.Join(t.TempDir(), "args"))

	playback := []byte("playback-mp4-bytes")

	// No stored media source: the default (transcoded) applies.
	f := &fakeImmich{playbackBody: playback, playbackType: "video/mp4"}
	cfg := cfgFor(t)
	cfg.DataDir = t.TempDir()
	r := newServer(t, cfg, nil, nil, nil, nil, nil, f)

	w := do(r, "GET", "/api/immich/video/t1", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "video/mp4" {
		t.Errorf("content type = %q, want video/mp4 (the playback's)", ct)
	}
	if !bytes.Equal(w.Body.Bytes(), playback) {
		t.Errorf("body = %q, want the pre-generated playback bytes", w.Body.String())
	}
	if l := w.Header().Get("Content-Length"); l != fmt.Sprint(len(playback)) {
		t.Errorf("content length = %q, want %d", l, len(playback))
	}
	if !f.playbackSeen || f.playbackID != "t1" {
		t.Errorf("client saw playback %q (seen %v), want t1", f.playbackID, f.playbackSeen)
	}
	if f.origSeen {
		t.Errorf("the transcoded media source must not fetch the original")
	}
	if n := ffmpegCallCount(t, count); n != 0 {
		t.Errorf("transcode invocations = %d, want 0 (the playback needs no board-side prep)", n)
	}
	if st, err := os.Stat(filepath.Join(cfg.DataDir, "immich-transcode")); err == nil && st != nil {
		t.Errorf("no cache dir may be created for the playback path: %v exists", st.Name())
	}

	// The browser's Range fetch: the slice streams back as a 206 with
	// the mirrored Content-Range (the preload's head fetch and the
	// element's seek fetches pull only the bytes they need).
	w = do(r, "GET", "/api/immich/video/t1", nil, map[string]string{"Range": "bytes=0-3"})
	if w.Code != http.StatusPartialContent {
		t.Fatalf("range fetch: code = %d, want 206", w.Code)
	}
	if cr := w.Header().Get("Content-Range"); cr != fmt.Sprintf("bytes 0-3/%d", len(playback)) {
		t.Errorf("content-range = %q, want bytes 0-3/%d", cr, len(playback))
	}
	if w.Body.String() != string(playback[:4]) {
		t.Errorf("range body = %q, want the requested slice", w.Body.String())
	}
	if f.playbackRange != "bytes=0-3" {
		t.Errorf("the browser's Range header was not forwarded upstream: %q", f.playbackRange)
	}

	// A range past the file's end is the protocol's 416 (mirrored, with
	// the file's total), not an upstream failure.
	w = do(r, "GET", "/api/immich/video/t1", nil, map[string]string{"Range": "bytes=999-"})
	if w.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("unsatisfiable range: code = %d, want 416", w.Code)
	}
	if cr := w.Header().Get("Content-Range"); cr != fmt.Sprintf("bytes */%d", len(playback)) {
		t.Errorf("content-range = %q, want bytes */%d", cr, len(playback))
	}

	// An explicit original media source takes the original path (no
	// playback call).
	codec := filepath.Join(t.TempDir(), "codec")
	os.WriteFile(codec, []byte("h264\n"), 0o644)
	orig := []byte("h264-mp4-original")
	f2 := &fakeImmich{playbackBody: playback, playbackType: "video/mp4", origType: "video/mp4", origBytes: orig}
	cfg2 := originalMediaCfgFor(t)
	cfg2.DataDir = t.TempDir()
	r2 := newServer(t, cfg2, nil, nil, nil, nil, nil, f2)
	w = do(r2, "GET", "/api/immich/video/t2", nil, nil)
	if w.Code != http.StatusOK || w.Body.String() != string(orig) {
		t.Fatalf("original mode: code = %d, body = %q, want the original bytes", w.Code, w.Body.String())
	}
	if f2.playbackSeen {
		t.Errorf("the original media source must not touch the pre-generated playback")
	}
	if !f2.origSeen {
		t.Errorf("the original media source must fetch the original")
	}
}

// TestImmichVideoTranscodedDegradesToOriginal pins the graceful
// degradation: in the transcoded media source a playback file that is
// missing or unservable (the generation still pending) takes the
// original path (the original streams through) rather than a dead slide
// — the deck never loses a slide to the media source.
func TestImmichVideoTranscodedDegradesToOriginal(t *testing.T) {
	codec := filepath.Join(t.TempDir(), "codec")
	os.WriteFile(codec, []byte("h264\n"), 0o644)
	installFakeFFmpeg(t, codec, filepath.Join(t.TempDir(), "calls"), filepath.Join(t.TempDir(), "args"))
	orig := []byte("h264-mp4-original")

	// The playback call fails (unset playback = the fake's upstream
	// error); the original is the browser-decodable subset (it streams
	// through untouched on the degraded path).
	f := &fakeImmich{origType: "video/mp4", origBytes: orig}
	cfg := cfgFor(t)
	cfg.DataDir = t.TempDir()
	r := newServer(t, cfg, nil, nil, nil, nil, nil, f)

	w := do(r, "GET", "/api/immich/video/d1", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if w.Body.String() != string(orig) {
		t.Errorf("body = %q, want the original bytes (the degraded path)", w.Body.String())
	}
	if f.playbackSeen != true || f.origSeen != true {
		t.Errorf("the degraded path must try the playback (seen %v) and fall back to the original (seen %v)", f.playbackSeen, f.origSeen)
	}
}
