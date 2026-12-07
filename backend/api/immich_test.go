package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jsnto/dashhome/backend/config"
	"github.com/jsnto/dashhome/backend/immich"
)

// fakeImmich implements ImmichClient: the album list, the slideshow's
// slide list (photos and videos, as configured), one image's bytes, one
// asset's pre-generated preview JPEG (the transcoded media source's
// image call), one asset's original file streamed to a temp file (the
// video route's upstream call in the original media source), and one
// asset's pre-generated playback MP4 (the transcoded media source's
// video call), failing as configured (the API layer maps a client error
// to 502, exactly like the other module endpoints).
type fakeImmich struct {
	// The fake's state is mutated from concurrent preparation workers
	// (the route's single-flight preps) and read from the test's main
	// goroutine: the mutations are guarded by mu (the call log and the
	// seen flags — the configured inputs are set once, before any
	// request, and never mutated).
	mu sync.Mutex

	albums        []immich.Album
	slides        []immich.Slide
	dropped       immich.Dropped
	imgBytes      []byte
	imgType       string
	err           error
	albumID       string
	limit         int
	includeVideos bool
	imageID       string
	imageSeen     bool
	// The transcoded media source's image call (ImagePreview): the
	// pre-generated preview's bytes and content type (an unset body is
	// an upstream error — the route's degrade path).
	previewBytes []byte
	previewType  string
	previewID    string
	previewSeen  bool
	// The video route's upstream call (DownloadOriginal): the
	// original's bytes and content type, written to a temp file as the
	// real client does.
	origBytes []byte
	origType  string
	origID    string
	origSeen  bool
	// The transcoded media source's video call (OpenPlayback): the
	// playback MP4's bytes and content type, streamed (an unset body is
	// an upstream error — the route's degrade path), with a "bytes=A-B"
	// Range header honored as a 206 slice (a fake server).
	playbackBody  []byte
	playbackType  string
	playbackID    string
	playbackSeen  bool
	playbackRange string
	calls         []string
}

func (f *fakeImmich) Albums(ctx context.Context) ([]immich.Album, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "albums")
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.albums, nil
}

func (f *fakeImmich) Slides(ctx context.Context, albumID string, limit int, includeVideos bool) ([]immich.Slide, immich.Dropped, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "slides")
	f.albumID, f.limit, f.includeVideos = albumID, limit, includeVideos
	f.mu.Unlock()
	if f.err != nil {
		return nil, immich.Dropped{}, f.err
	}
	return f.slides, f.dropped, nil
}

func (f *fakeImmich) Image(ctx context.Context, id string) (string, []byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "image")
	f.imageID, f.imageSeen = id, true
	f.mu.Unlock()
	if f.err != nil {
		return "", nil, f.err
	}
	return f.imgType, f.imgBytes, nil
}

// ImagePreview is the fake's transcoded media source image call: the
// configured preview's bytes and content type, or an upstream error when
// nothing is configured (the route's degrade path).
func (f *fakeImmich) ImagePreview(ctx context.Context, id string) (string, []byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "preview")
	f.previewID, f.previewSeen = id, true
	b, ct := f.previewBytes, f.previewType
	f.mu.Unlock()
	if b == nil {
		return "", nil, errUpstream
	}
	if ct == "" {
		ct = "image/jpeg"
	}
	return ct, b, nil
}

// OpenPlayback is the fake's transcoded media source video call: the
// configured playback body streamed, with a "bytes=A-B" Range header
// honored as a 206 slice (or a 416 when the range starts past the
// body's end) — a fake server — or an upstream error when nothing is
// configured (the route's degrade path).
func (f *fakeImmich) OpenPlayback(ctx context.Context, id, rangeHeader string) (int, string, int64, string, io.ReadCloser, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "playback")
	f.playbackID, f.playbackSeen = id, true
	f.playbackRange = rangeHeader
	b, ct := f.playbackBody, f.playbackType
	f.mu.Unlock()
	if b == nil {
		return 0, "", 0, "", nil, errUpstream
	}
	if ct == "" {
		ct = "video/mp4"
	}
	total := int64(len(b))
	spec := strings.TrimSpace(strings.TrimPrefix(rangeHeader, "bytes="))
	if spec != "" {
		if i := strings.IndexByte(spec, '-'); i > 0 {
			lo, err1 := strconv.ParseInt(spec[:i], 10, 64)
			if err1 == nil && lo >= 0 {
				var end int64
				switch hi := spec[i+1:]; {
				case hi == "":
					end = total
				default:
					if h, err2 := strconv.ParseInt(hi, 10, 64); err2 == nil && h >= lo {
						end = h + 1
					}
				}
				if end > total {
					end = total
				}
				if lo >= total {
					return http.StatusRequestedRangeNotSatisfiable, ct, total, fmt.Sprintf("bytes */%d", total), nil, nil
				}
				slice := b[lo:end]
				return http.StatusPartialContent, ct, int64(len(slice)), fmt.Sprintf("bytes %d-%d/%d", lo, end-1, total),
					io.NopCloser(bytes.NewReader(slice)), nil
			}
		}
	}
	return http.StatusOK, ct, total, "", io.NopCloser(bytes.NewReader(b)), nil
}

// DownloadOriginal writes the fake original's bytes to a temp file (the
// real client streams the upstream's bytes to a temp file; the fake does
// the same so the route sees a real file, rewound to the start).
func (f *fakeImmich) DownloadOriginal(ctx context.Context, id string) (string, *os.File, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "original")
	f.origID, f.origSeen = id, true
	f.mu.Unlock()
	if f.err != nil {
		return "", nil, f.err
	}
	out, err := os.CreateTemp("", "fake-immich-*.orig")
	if err != nil {
		return "", nil, err
	}
	if _, err := out.Write(f.origBytes); err != nil {
		out.Close()
		os.Remove(out.Name())
		return "", nil, err
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		out.Close()
		os.Remove(out.Name())
		return "", nil, err
	}
	if err := out.Close(); err != nil {
		os.Remove(out.Name())
		return "", nil, err
	}
	ct := f.origType
	if ct == "" {
		ct = "application/octet-stream"
	}
	f2, err := os.Open(out.Name())
	if err != nil {
		os.Remove(out.Name())
		return "", nil, err
	}
	return ct, f2, nil
}

// immichCfgFor returns cfgFor with the Immich module configured in the
// board file (the address is a settings value; the API key is optional).
func immichCfgFor(t *testing.T, s config.ImmichSettings) *config.Config {
	t.Helper()
	cfg := cfgFor(t)
	cfg.Board.Immich = &s
	return cfg
}

// TestPutConfigImmich pins the settings save: a full section (address,
// API key, source, album, interval, shuffle) is stored, the answer
// carries the masked board (the key never rides the board surface — only
// api_key_set), an omitted key keeps the stored one ("" clears it), the
// other board fields survive, an empty address stores the home-lab
// default, the validation errors map to 400 bad_immich, a malformed body
// to 400 bad_request, and a missing board file path to 503 no_board_file.
func TestPutConfigImmich(t *testing.T) {
	file := boardFileFor(t, `{"refresh_seconds": 30}`)
	cfg := cfgFor(t)
	cfg.BoardFile = file
	cfg.Board.RefreshSeconds = 30
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "PUT", "/api/config/immich", map[string]any{
		"url": "http://immich.local:2283", "api_key": "immich-secret-key", "source": "album", "album_id": "a1",
		"media_source": "original", "interval_seconds": 12, "shuffle": false, "videos": false,
	}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "immich-secret-key") {
		t.Errorf("the save response leaked the API key: %s", w.Body.String())
	}
	var resp struct {
		Board struct {
			RefreshSeconds int                    `json:"refresh_seconds"`
			Immich         *config.ImmichSettings `json:"immich"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Board.Immich == nil || resp.Board.Immich.URL != "http://immich.local:2283" ||
		resp.Board.Immich.APIKey != nil || !resp.Board.Immich.APIKeySet ||
		resp.Board.Immich.Source != "album" || resp.Board.Immich.AlbumID != "a1" ||
		resp.Board.Immich.MediaSource != "original" ||
		resp.Board.Immich.IntervalSeconds != 12 || resp.Board.Immich.Shuffle {
		t.Errorf("board.immich = %+v", resp.Board.Immich)
	}
	// The stored videos flag rides the board (a deliberate off is a
	// stored false, not an absent flag).
	if resp.Board.Immich.Videos == nil || *resp.Board.Immich.Videos {
		t.Errorf("board.immich.videos = %v, want the stored false (a deliberate off)", resp.Board.Immich.Videos)
	}
	if resp.Board.RefreshSeconds != 30 {
		t.Errorf("refresh_seconds = %d, want 30 (untouched)", resp.Board.RefreshSeconds)
	}

	// The saved section survives an unrelated save (the key stays
	// server-side: masked, still set).
	if w := do(r, "PUT", "/api/config/refresh", map[string]any{"refresh_seconds": 60}, nil); w.Code != 200 {
		t.Fatalf("refresh code = %d: %s", w.Code, w.Body.String())
	}
	w = do(r, "GET", "/api/config", nil, nil)
	var cfgResp struct {
		Board struct {
			Immich *config.ImmichSettings `json:"immich"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&cfgResp); err != nil {
		t.Fatal(err)
	}
	if cfgResp.Board.Immich == nil || cfgResp.Board.Immich.URL != "http://immich.local:2283" ||
		cfgResp.Board.Immich.APIKey != nil || !cfgResp.Board.Immich.APIKeySet {
		t.Errorf("board.immich lost after an unrelated save: %+v", cfgResp.Board.Immich)
	}
	if cfgResp.Board.Immich.Videos == nil || *cfgResp.Board.Immich.Videos {
		t.Errorf("board.immich.videos lost after an unrelated save: %v, want the stored false", cfgResp.Board.Immich.Videos)
	}
	if strings.Contains(w.Body.String(), "immich-secret-key") {
		t.Errorf("GET /api/config leaked the API key: %s", w.Body.String())
	}

	// An empty address stores the home-lab default (the module stays
	// configured; the default is the settings default, not a guess). An
	// omitted key keeps the stored one.
	w = do(r, "PUT", "/api/config/immich", map[string]any{
		"source": "all", "media_source": "transcoded", "interval_seconds": 8,
	}, nil)
	if w.Code != 200 {
		t.Fatalf("default-address save code = %d: %s", w.Code, w.Body.String())
	}
	var kept struct {
		Board struct {
			Immich *config.ImmichSettings `json:"immich"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&kept); err != nil {
		t.Fatal(err)
	}
	if kept.Board.Immich == nil || kept.Board.Immich.URL != config.ImmichDefaultURL ||
		kept.Board.Immich.APIKey != nil || !kept.Board.Immich.APIKeySet ||
		kept.Board.Immich.MediaSource != "transcoded" {
		t.Errorf("kept save = %+v, want the default address, the stored key kept, and the saved media source", kept.Board.Immich)
	}

	// A present empty key clears the stored one.
	w = do(r, "PUT", "/api/config/immich", map[string]any{
		"source": "all", "media_source": "transcoded", "interval_seconds": 8, "api_key": "",
	}, nil)
	if w.Code != 200 {
		t.Fatalf("clear save code = %d: %s", w.Code, w.Body.String())
	}
	var cleared struct {
		Board struct {
			Immich *config.ImmichSettings `json:"immich"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&cleared); err != nil {
		t.Fatal(err)
	}
	if cleared.Board.Immich == nil || cleared.Board.Immich.APIKey != nil || cleared.Board.Immich.APIKeySet {
		t.Errorf("cleared save = %+v, want the key cleared", cleared.Board.Immich)
	}

	// Validation errors: a bad source, a bad media source, an album
	// source without an album id, an out-of-bounds interval.
	bad := []map[string]any{
		{"url": "http://x", "source": "nope", "media_source": "transcoded", "interval_seconds": 8},
		{"url": "http://x", "source": "all", "media_source": "nope", "interval_seconds": 8},
		{"url": "http://x", "source": "album", "media_source": "transcoded", "interval_seconds": 8},
		{"url": "http://x", "source": "all", "media_source": "transcoded", "interval_seconds": 1},
		{"url": "http://x", "source": "all", "media_source": "transcoded", "interval_seconds": 601},
	}
	for i, b := range bad {
		w = do(r, "PUT", "/api/config/immich", b, nil)
		if w.Code != 400 || errorCode(t, w.Body.String()) != "bad_immich" {
			t.Errorf("case %d: code = %d, body = %s", i, w.Code, w.Body.String())
		}
	}

	// A malformed body is refused with 400 bad_request.
	w = rawDo(r, "PUT", "/api/config/immich", `{oops`)
	if w.Code != 400 || errorCode(t, w.Body.String()) != "bad_request" {
		t.Errorf("malformed body: code = %d, body = %s", w.Code, w.Body.String())
	}

	// No board file path: 503 no_board_file.
	cfg2 := cfgFor(t)
	cfg2.BoardFile = ""
	r2 := newServer(t, cfg2, nil, nil, nil, nil, nil, nil)
	w = rawDo(r2, "PUT", "/api/config/immich", `{"source": "all", "media_source": "transcoded", "interval_seconds": 8}`)
	if w.Code != 503 || errorCode(t, w.Body.String()) != "no_board_file" {
		t.Errorf("no board file: code = %d, body = %s", w.Code, w.Body.String())
	}
}

// TestImmichSlideshow pins the slideshow endpoint: the configured source's
// deck (the album id and the deck limit are forwarded to the client), each
// slide's URL is the backend's image route (the images stream through the
// dashboard, where the API key rides), the answer carries the deck's
// dropped counts (the honest empty-deck message's signal — an empty deck
// with a non-zero count is a source with undecodable content, not an
// empty source), an empty deck answers an empty (non-null) array, and the
// error surface (503 unconfigured, 502 upstream) matches the other module
// endpoints.
func TestImmichSlideshow(t *testing.T) {
	f := &fakeImmich{slides: []immich.Slide{
		{ID: "i1", CreatedAt: &[]time.Time{mustTime("2024-06-01T10:00:00Z")}[0]},
		{ID: "i2"},
	}, dropped: immich.Dropped{Photos: 3, Videos: 1}}
	r := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://immich.local:2283", Source: config.ImmichSourceAlbum, AlbumID: "a1",
		IntervalSeconds: 8,
	}), nil, nil, nil, nil, nil, f)

	w := do(r, "GET", "/api/immich/slideshow", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if f.albumID != "a1" || f.limit != immich.SlideshowLimit {
		t.Errorf("client saw album %q limit %d, want a1 / %d", f.albumID, f.limit, immich.SlideshowLimit)
	}
	var resp struct {
		Slides []struct {
			ID        string  `json:"id"`
			URL       string  `json:"url"`
			CreatedAt *string `json:"created_at"`
		} `json:"slides"`
		Dropped immich.Dropped `json:"dropped"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Slides) != 2 || resp.Slides[0].ID != "i1" || resp.Slides[1].ID != "i2" {
		t.Errorf("slides = %+v", resp.Slides)
	}
	// The slide URLs are the backend's image route (the browser never
	// loads cross-origin from the server; the key rides there).
	if resp.Slides[0].URL != "/api/immich/image/i1" || resp.Slides[1].URL != "/api/immich/image/i2" {
		t.Errorf("slide urls = %q, %q, want the backend image route", resp.Slides[0].URL, resp.Slides[1].URL)
	}
	if resp.Slides[0].CreatedAt == nil || *resp.Slides[0].CreatedAt != "2024-06-01T10:00:00Z" {
		t.Errorf("slides[0].created_at = %v", resp.Slides[0].CreatedAt)
	}
	if resp.Slides[1].CreatedAt != nil {
		t.Errorf("slides[1].created_at = %v, want absent", resp.Slides[1].CreatedAt)
	}
	// The deck's dropped counts ride the answer (the honest empty-deck
	// message's signal, whatever the deck holds).
	if resp.Dropped != (immich.Dropped{Photos: 3, Videos: 1}) {
		t.Errorf("dropped = %+v, want {photos:3 videos:1} (as served)", resp.Dropped)
	}

	// An empty deck is an empty array, not null (the dropped counts are
	// zero — an empty source, the generic "No images yet" case).
	f2 := &fakeImmich{}
	r2 := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://x", Source: config.ImmichSourceAll, IntervalSeconds: 8,
	}), nil, nil, nil, nil, nil, f2)
	w = do(r2, "GET", "/api/immich/slideshow", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"slides":[]`) ||
		!strings.Contains(w.Body.String(), `"dropped":{"photos":0,"videos":0}`) {
		t.Errorf("empty deck: code = %d, body = %s", w.Code, w.Body.String())
	}

	// An empty deck with a non-zero dropped count is the source's
	// undecodable content (the honest empty-deck message's case): the
	// counts ride the answer as served.
	f2b := &fakeImmich{dropped: immich.Dropped{Photos: 2}}
	r2b := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://x", Source: config.ImmichSourceAll, IntervalSeconds: 8,
	}), nil, nil, nil, nil, nil, f2b)
	w = do(r2b, "GET", "/api/immich/slideshow", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"slides":[]`) ||
		!strings.Contains(w.Body.String(), `"dropped":{"photos":2,"videos":0}`) {
		t.Errorf("undecodable deck: code = %d, body = %s", w.Code, w.Body.String())
	}

	// Not configured (no Immich client wired): 503.
	r3 := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w = do(r3, "GET", "/api/immich/slideshow", nil, nil)
	if w.Code != 503 || errorCode(t, w.Body.String()) != "immich_not_configured" {
		t.Errorf("unconfigured: code = %d, body = %s", w.Code, w.Body.String())
	}
	// A board without a stored section still resolves (the home-lab
	// default address applies): the endpoint serves the deck.
	r3b := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, &fakeImmich{slides: []immich.Slide{{ID: "i9"}}})
	w = do(r3b, "GET", "/api/immich/slideshow", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "\"id\":\"i9\"") {
		t.Errorf("default settings: code = %d, body = %s, want the deck (the default address is configured)", w.Code, w.Body.String())
	}

	// Upstream failure: 502.
	f3 := &fakeImmich{err: errUpstream}
	r4 := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://x", Source: config.ImmichSourceAll, IntervalSeconds: 8,
	}), nil, nil, nil, nil, nil, f3)
	w = do(r4, "GET", "/api/immich/slideshow", nil, nil)
	if w.Code != 502 || errorCode(t, w.Body.String()) != "immich_unavailable" {
		t.Errorf("upstream error: code = %d, body = %s", w.Code, w.Body.String())
	}
}

// TestImmichSlideshowVideos pins the videos deck: with the module's
// videos setting on (the default: an absent flag), the client is asked
// for the mixed deck (includeVideos) and each slide's URL is the
// dashboard's route for its kind (photos through the image route, videos
// through the video route); a stored false asks for photos only.
func TestImmichSlideshowVideos(t *testing.T) {
	slides := []immich.Slide{
		{ID: "p1", Kind: immich.SlideKindPhoto, CreatedAt: &[]time.Time{mustTime("2024-06-01T10:00:00Z")}[0]},
		{ID: "v1", Kind: immich.SlideKindVideo},
	}

	// Videos on (the default: no stored flag): the mixed deck is
	// requested and the slide kinds drive the route choice.
	f := &fakeImmich{slides: slides}
	r := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://immich.local:2283", Source: config.ImmichSourceAlbum, AlbumID: "a1",
		IntervalSeconds: 8,
	}), nil, nil, nil, nil, nil, f)
	w := do(r, "GET", "/api/immich/slideshow", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if !f.includeVideos {
		t.Errorf("client includeVideos = false, want true (the videos default is on)")
	}
	var resp struct {
		Slides []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
			URL  string `json:"url"`
		} `json:"slides"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Slides) != 2 || resp.Slides[0].ID != "p1" || resp.Slides[0].Kind != "photo" ||
		resp.Slides[1].ID != "v1" || resp.Slides[1].Kind != "video" {
		t.Errorf("slides = %+v, want the photo and the video (kinds as served)", resp.Slides)
	}
	if resp.Slides[0].URL != "/api/immich/image/p1" || resp.Slides[1].URL != "/api/immich/video/v1" {
		t.Errorf("slide urls = %q, %q, want the routes by kind", resp.Slides[0].URL, resp.Slides[1].URL)
	}

	// A stored false is a deliberate off: the client asks for photos
	// only.
	off := false
	f2 := &fakeImmich{slides: slides}
	r2 := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://immich.local:2283", Source: config.ImmichSourceAlbum, AlbumID: "a1",
		IntervalSeconds: 8, Videos: &off,
	}), nil, nil, nil, nil, nil, f2)
	w = do(r2, "GET", "/api/immich/slideshow", nil, nil)
	if w.Code != 200 || f2.includeVideos {
		t.Errorf("videos off: code = %d, client includeVideos = %v, want a photos-only deck",
			w.Code, f2.includeVideos)
	}

	// A stored true is explicit (the same deck).
	on := true
	f3 := &fakeImmich{slides: slides}
	r3 := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://immich.local:2283", Source: config.ImmichSourceAlbum, AlbumID: "a1",
		IntervalSeconds: 8, Videos: &on,
	}), nil, nil, nil, nil, nil, f3)
	w = do(r3, "GET", "/api/immich/slideshow", nil, nil)
	if w.Code != 200 || !f3.includeVideos {
		t.Errorf("videos on: code = %d, client includeVideos = %v, want the mixed deck",
			w.Code, f3.includeVideos)
	}
}

// TestImmichAlbums pins the album picker endpoint: the server's albums
// (an empty list answers an empty array), and the same error surface.
func TestImmichAlbums(t *testing.T) {
	f := &fakeImmich{albums: []immich.Album{
		{ID: "a1", Name: "Vacation", AssetCount: 3},
	}}
	r := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://immich.local:2283", Source: config.ImmichSourceAll, IntervalSeconds: 8,
	}), nil, nil, nil, nil, nil, f)

	w := do(r, "GET", "/api/immich/albums", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Albums []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			AssetCount int    `json:"asset_count"`
		} `json:"albums"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Albums) != 1 || resp.Albums[0].ID != "a1" || resp.Albums[0].Name != "Vacation" || resp.Albums[0].AssetCount != 3 {
		t.Errorf("albums = %+v", resp.Albums)
	}

	// Not configured (no Immich client wired): 503; upstream failure: 502.
	r2 := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w = do(r2, "GET", "/api/immich/albums", nil, nil)
	if w.Code != 503 || errorCode(t, w.Body.String()) != "immich_not_configured" {
		t.Errorf("unconfigured: code = %d, body = %s", w.Code, w.Body.String())
	}
	f3 := &fakeImmich{err: errUpstream}
	r3 := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://x", Source: config.ImmichSourceAll, IntervalSeconds: 8,
	}), nil, nil, nil, nil, nil, f3)
	w = do(r3, "GET", "/api/immich/albums", nil, nil)
	if w.Code != 502 || errorCode(t, w.Body.String()) != "immich_unavailable" {
		t.Errorf("upstream error: code = %d, body = %s", w.Code, w.Body.String())
	}
}

// TestGetConfigImmichIntegration pins the integration status: the immich
// entry is set from the effective settings (the stored address, or the
// home-lab default when none is stored; there is no environment layer).
func TestGetConfigImmichIntegration(t *testing.T) {
	cfg := cfgFor(t)
	cfg.Board.Immich = &config.ImmichSettings{URL: "http://immich.local:2283", Source: config.ImmichSourceAll, IntervalSeconds: 8}
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)
	w := do(r, "GET", "/api/config", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Integrations struct {
			Immich bool `json:"immich"`
		} `json:"integrations"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Integrations.Immich {
		t.Errorf("integrations.immich = false, want true (the address is set)")
	}

	// A board without a stored section is configured too (the home-lab
	// default address applies).
	r2 := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w = do(r2, "GET", "/api/config", nil, nil)
	var uncfg struct {
		Integrations struct {
			Immich bool `json:"immich"`
		} `json:"integrations"`
	}
	if err := json.NewDecoder(w.Body).Decode(&uncfg); err != nil {
		t.Fatal(err)
	}
	if !uncfg.Integrations.Immich {
		t.Errorf("integrations.immich = false, want true (the default address applies)")
	}
}

// TestImmichImage pins the backend image route in the original media
// source (the documented unchanged behavior): the slide's bytes stream
// through the dashboard (the browser's image path; the API key rides on
// the upstream call, never in the response), with the upstream's content
// type, and the same error surface (503 unconfigured, 502 upstream). In
// this media source the route never touches the server's pre-generated
// preview (the transcoded media source's call).
func TestImmichImage(t *testing.T) {
	f := &fakeImmich{imgBytes: []byte("png-bytes"), imgType: "image/png"}
	r := newServer(t, immichCfgFor(t, config.ImmichSettings{
		URL: "http://immich.local:2283", Source: config.ImmichSourceAll, MediaSource: config.ImmichMediaSourceOriginal, IntervalSeconds: 8, APIKey: strPtr("secret"),
	}), nil, nil, nil, nil, nil, f)

	w := do(r, "GET", "/api/immich/image/i1", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("content-type = %q, want the upstream's (image/png)", w.Header().Get("Content-Type"))
	}
	if !bytes.Equal(w.Body.Bytes(), f.imgBytes) {
		t.Errorf("body = %q, want the slide's bytes", w.Body.String())
	}
	if !f.imageSeen || f.imageID != "i1" {
		t.Errorf("client saw image %q (seen %v), want i1", f.imageID, f.imageSeen)
	}
	if f.previewSeen {
		t.Errorf("the original media source must not touch the pre-generated preview")
	}

	// Upstream failure: 502. The unconfigured guard (no client wired):
	// 503.
	fe := &fakeImmich{err: errUpstream}
	r2 := newServer(t, immichCfgFor(t, config.ImmichSettings{URL: "http://x", Source: config.ImmichSourceAll, MediaSource: config.ImmichMediaSourceOriginal, IntervalSeconds: 8}), nil, nil, nil, nil, nil, fe)
	w = do(r2, "GET", "/api/immich/image/i1", nil, nil)
	if w.Code != 502 || errorCode(t, w.Body.String()) != "immich_unavailable" {
		t.Errorf("upstream error: code = %d, body = %s", w.Code, w.Body.String())
	}
	r3 := newServer(t, cfgFor(t), nil, nil, nil, nil, nil, nil)
	w = do(r3, "GET", "/api/immich/image/i1", nil, nil)
	if w.Code != 503 || errorCode(t, w.Body.String()) != "immich_not_configured" {
		t.Errorf("unconfigured: code = %d, body = %s", w.Code, w.Body.String())
	}
}

// TestImmichImageTranscoded pins the image route in the transcoded media
// source (the default: no stored media source repairs to it): the
// server's pre-generated preview JPEG streams through directly — no
// board-side HEIC transcode (a HEIC original's preview is already the
// server's JPEG, so the magick CLI never runs), no original fetch, no
// cache file — and the deck's first photo view is the preview itself.
func TestImmichImageTranscoded(t *testing.T) {
	count := filepath.Join(t.TempDir(), "calls")
	installFakeMagick(t, count)
	cfg := cfgFor(t)
	cfg.DataDir = t.TempDir()
	preview := []byte("preview-jpeg-bytes")
	// A HEIC original (the live library's broken slides): in the
	// transcoded media source the route serves the pre-generated preview
	// instead of transcoding the original.
	f := &fakeImmich{
		previewBytes: preview,
		previewType:  "image/jpeg",
		imgType:      "image/heic",
		imgBytes:     heicFixtureBytes("heic"),
	}
	r := newServer(t, cfg, nil, nil, nil, nil, nil, f)

	// No stored media source: the default (transcoded) applies.
	w := do(r, "GET", "/api/immich/image/p1", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("content type = %q, want image/jpeg (the preview's)", ct)
	}
	if !bytes.Equal(w.Body.Bytes(), preview) {
		t.Errorf("body = %q, want the pre-generated preview bytes", w.Body.String())
	}
	if !f.previewSeen || f.previewID != "p1" {
		t.Errorf("client saw preview %q (seen %v), want p1", f.previewID, f.previewSeen)
	}
	if f.imageSeen {
		t.Errorf("the transcoded media source must not fetch the original")
	}
	if n := magickCallCount(t, count); n != 0 {
		t.Errorf("transcode invocations = %d, want 0 (no board-side HEIC transcode)", n)
	}
	if st, err := os.Stat(filepath.Join(cfg.DataDir, "immich-transcode")); err == nil && st != nil {
		t.Errorf("no cache dir may be created for the preview path: %v exists", st.Name())
	}

	// An explicit stored original media source takes the original path
	// (the HEIC transcode runs, as before).
	f2 := &fakeImmich{
		previewBytes: preview,
		previewType:  "image/jpeg",
		imgType:      "image/heic",
		imgBytes:     heicFixtureBytes("heic"),
	}
	cfg2 := cfgFor(t)
	cfg2.DataDir = t.TempDir()
	cfg2.Board.Immich = &config.ImmichSettings{MediaSource: config.ImmichMediaSourceOriginal}
	r2 := newServer(t, cfg2, nil, nil, nil, nil, nil, f2)
	w = do(r2, "GET", "/api/immich/image/p1", nil, nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("original mode: code = %d ct = %q, want the transcoded original", w.Code, w.Header().Get("Content-Type"))
	}
	if f2.previewSeen {
		t.Errorf("the original media source must not touch the pre-generated preview")
	}
	if !f2.imageSeen {
		t.Errorf("the original media source must fetch the original")
	}
	if n := magickCallCount(t, count); n != 1 {
		t.Errorf("transcode invocations = %d, want 1 (the original path's HEIC transcode)", n)
	}
}

// TestImmichImageTranscodedDegradesToOriginal pins the graceful
// degradation: in the transcoded media source a preview that is missing
// or unservable (the generation still pending) takes the original path
// (the HEIC transcode where needed) rather than a dead slide — the deck
// never loses a slide to the media source.
func TestImmichImageTranscodedDegradesToOriginal(t *testing.T) {
	count := filepath.Join(t.TempDir(), "calls")
	installFakeMagick(t, count)
	cfg := cfgFor(t)
	cfg.DataDir = t.TempDir()
	// The preview call fails (unset preview = the fake's upstream error);
	// the original is a HEIC (the transcode must still run on the
	// degraded path).
	f := &fakeImmich{
		imgType:  "image/heic",
		imgBytes: heicFixtureBytes("heic"),
	}
	r := newServer(t, cfg, nil, nil, nil, nil, nil, f)

	w := do(r, "GET", "/api/immich/image/p1", nil, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("content type = %q, want image/jpeg (the degraded path's transcoded original)", ct)
	}
	if f.previewSeen != true || f.imageSeen != true {
		t.Errorf("the degraded path must try the preview (seen %v) and fall back to the original (seen %v)", f.previewSeen, f.imageSeen)
	}
	if n := magickCallCount(t, count); n != 1 {
		t.Errorf("transcode invocations = %d, want 1 (the HEIC transcode on the degraded path)", n)
	}
}

// errUpstream is a canned client error (the API layer maps it to 502).
var errUpstream = errText("immich returned status 500")

type errText string

func (e errText) Error() string { return string(e) }

// mustTime parses an RFC3339 timestamp (panics on a bad fixture).
func mustTime(s string) time.Time {
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return ts
}
