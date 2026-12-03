package immich

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The client's upstream contract is pinned to the official Immich openapi
// spec (immich-app/immich v2.2.1, open-api/immich-openapi-specs.json; the
// same shapes hold in v1.119.1, v1.131.0, and v3.4.2), mounted under
// /api/v1 by the server:
//
//	GET  /albums               -> AlbumResponseDto[] (id, albumName,
//	                               assetCount)
//	GET  /albums/{id}          -> AlbumResponseDto (the assets inline)
//	POST /search/metadata      -> SearchResponseDto (a MetadataSearchDto
//	                               order/size/page body; the assets are
//	                               paged under assets.items)
//	GET  /assets/{id}/original -> the image's bytes
//
// The fixture server below implements that contract (method, path, body
// fields, and response field names) and records the requests, so the
// tests assert the wire shape against the spec — not against the client's
// own implementation: a request to a removed endpoint (the legacy
// /search/images, /album/{id}/assets, /assets/image/{id} shapes), a
// legacy query param, or a misspelled response field fails here even
// though the fixture is a transport stand-in.

type mockImmich struct {
	base         string
	client       *Client
	albumsCalls  int
	albumsPath   string
	albumsAPIKey string
	albumPath    string
	albumMethod  string
	albumQuery   string
	searchCalls  int
	searchPath   string
	searchMethod string
	searchCT     string
	searchBody   map[string]any
	searchAPIKey string
	imageCalls   int
	imagePath    string
	imageMethod  string
	imageAPIKey  string
}

// newMockImmich builds the fixture server and a client pointed at it
// (albums is the album list, albumAssets the fixture album's inline
// assets, searchAssets the search response's items; the API key is
// presented to the fixture, so the tests can assert the X-Api-Key
// header).
func newMockImmich(t *testing.T, apiKey string, albums, albumAssets, searchAssets []map[string]any) *mockImmich {
	t.Helper()
	m := &mockImmich{}
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(v); err != nil {
			t.Errorf("encode fixture response: %v", err)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/albums", func(w http.ResponseWriter, r *http.Request) {
		m.albumsCalls++
		m.albumsPath = r.URL.Path
		m.albumsAPIKey = r.Header.Get("X-Api-Key")
		write(w, albums)
	})
	mux.HandleFunc("GET /api/v1/albums/", func(w http.ResponseWriter, r *http.Request) {
		m.albumPath = r.URL.Path
		m.albumMethod = r.Method
		m.albumQuery = r.URL.RawQuery
		write(w, map[string]any{"id": "a1", "albumName": "Vacation", "assetCount": len(albumAssets), "assets": albumAssets})
	})
	mux.HandleFunc("POST /api/v1/search/metadata", func(w http.ResponseWriter, r *http.Request) {
		m.searchCalls++
		m.searchPath = r.URL.Path
		m.searchMethod = r.Method
		m.searchCT = r.Header.Get("Content-Type")
		m.searchAPIKey = r.Header.Get("X-Api-Key")
		if err := json.NewDecoder(r.Body).Decode(&m.searchBody); err != nil {
			t.Errorf("decode fixture request body: %v", err)
		}
		write(w, map[string]any{"albums": []any{}, "assets": map[string]any{"count": len(searchAssets), "items": searchAssets, "total": len(searchAssets)}})
	})
	mux.HandleFunc("GET /api/v1/assets/", func(w http.ResponseWriter, r *http.Request) {
		m.imageCalls++
		m.imagePath = r.URL.Path
		m.imageMethod = r.Method
		m.imageAPIKey = r.Header.Get("X-Api-Key")
		w.Header().Set("Content-Type", "image/png")
		// The path is /api/v1/assets/<id>/original — the id is the segment
		// before the trailing "original".
		p := strings.TrimSuffix(r.URL.Path, "/original")
		w.Write([]byte("png-bytes:" + p[strings.LastIndex(p, "/")+1:]))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	m.base = srv.URL
	m.client = NewClient(srv.URL, apiKey)
	return m
}

func TestAlbums(t *testing.T) {
	m := newMockImmich(t, "",
		[]map[string]any{
			{"id": "a1", "albumName": "Vacation", "assetCount": 3},
			{"id": "a2", "albumName": "Travel", "assetCount": 1},
			{"id": "", "albumName": "Broken"}, // a malformed entry cannot be selected
			{"albumName": "No id"},
		},
		nil, nil,
	)
	albums, err := m.client.Albums(context.Background())
	if err != nil {
		t.Fatalf("Albums: %v", err)
	}
	if m.albumsCalls != 1 || m.albumsPath != "/api/v1/albums" {
		t.Fatalf("albums request = %d call(s), path %q, want one GET /api/v1/albums", m.albumsCalls, m.albumsPath)
	}
	// The spec's AlbumResponseDto spells the name field "albumName" (a
	// client reading a "name" field would decode empty names).
	if len(albums) != 2 {
		t.Fatalf("albums = %+v, want 2 entries (the malformed ones dropped)", albums)
	}
	if albums[0] != (Album{ID: "a1", Name: "Vacation", AssetCount: 3}) ||
		albums[1] != (Album{ID: "a2", Name: "Travel", AssetCount: 1}) {
		t.Errorf("albums = %+v, want the spec field names decoded", albums)
	}
}

func TestAlbumsUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	if _, err := NewClient(srv.URL, "").Albums(context.Background()); err == nil {
		t.Error("Albums: want an error, got nil")
	}
}

func TestSlidesAlbum(t *testing.T) {
	m := newMockImmich(t, "", nil,
		[]map[string]any{
			{"id": "img-1", "type": "IMAGE", "fileCreatedAt": "2024-06-01T10:00:00.000Z"},
			{"id": "live-1", "type": "LIVE_PHOTO", "fileCreatedAt": "2024-06-02T11:00:00.000Z"},
			{"id": "vid-1", "type": "VIDEO", "fileCreatedAt": "2024-06-03T12:00:00.000Z"},
			{"id": "img-2", "type": "IMAGE"}, // no date
			{"id": "img-3", "type": "IMAGE", "fileCreatedAt": "2024-06-04T09:00:00.000Z"},
		},
		nil,
	)
	slides, err := m.client.Slides(context.Background(), "a1", 4)
	if err != nil {
		t.Fatalf("Slides (album): %v", err)
	}
	// The request hits the spec's album endpoint (GET /albums/{id} — the
	// endpoint carries the assets inline and takes no limit or ordering,
	// so the client orders and caps; the legacy /album/{id}/assets path
	// is gone from the API).
	if m.albumMethod != "GET" || m.albumPath != "/api/v1/albums/a1" || m.albumQuery != "" {
		t.Errorf("album request = %s %s?%s, want GET /api/v1/albums/a1 (no query)", m.albumMethod, m.albumPath, m.albumQuery)
	}
	// Newest first, the video dropped, capped at the limit (img-2
	// without a date sits after the dated assets, in server order).
	if len(slides) != 4 {
		t.Fatalf("slides = %+v, want 4 (capped, the video dropped)", slides)
	}
	wantAt := time.Date(2024, 6, 4, 9, 0, 0, 0, time.UTC)
	if slides[0].ID != "img-3" || slides[0].CreatedAt == nil || !slides[0].CreatedAt.Equal(wantAt) {
		t.Errorf("slides[0] = %+v, want img-3 (the newest)", slides[0])
	}
	if slides[1].ID != "live-1" || slides[2].ID != "img-1" {
		t.Errorf("slides[1..2] = %+v, want live-1, img-1", slides[1:3])
	}
	if slides[3].ID != "img-2" || slides[3].CreatedAt != nil {
		t.Errorf("slides[3] = %+v, want img-2 without a date", slides[3])
	}
}

func TestSlidesLibrary(t *testing.T) {
	m := newMockImmich(t, "", nil, nil,
		[]map[string]any{
			{"id": "img-9", "type": "IMAGE", "fileCreatedAt": "2024-06-01T10:00:00.000Z"},
			{"id": "img-10", "type": "IMAGE"}, // no date
			{"id": "vid-1", "type": "VIDEO", "fileCreatedAt": "2024-06-02T10:00:00.000Z"},
		},
	)
	slides, err := m.client.Slides(context.Background(), "", 0)
	if err != nil {
		t.Fatalf("Slides (library): %v", err)
	}
	// The request hits the spec's search endpoint (POST /search/metadata
	// with a JSON MetadataSearchDto body — the legacy GET /search/images
	// endpoint is gone from the API).
	if m.searchMethod != "POST" || m.searchPath != "/api/v1/search/metadata" {
		t.Errorf("search request = %s %s, want POST /api/v1/search/metadata", m.searchMethod, m.searchPath)
	}
	if m.searchCT != "application/json" {
		t.Errorf("search Content-Type = %q, want application/json", m.searchCT)
	}
	// A non-positive limit uses the deck cap as the search page size.
	if m.searchBody["order"] != "desc" || m.searchBody["size"] != float64(SlideshowLimit) || m.searchBody["page"] != float64(1) {
		t.Errorf("search body = %v, want order=desc size=%d page=1", m.searchBody, SlideshowLimit)
	}
	// The response's assets are paged under assets.items (the spec's
	// SearchResponseDto) — a client reading a plain assets array decodes
	// nothing.
	if len(slides) != 2 {
		t.Fatalf("slides = %+v, want 2 (the video dropped)", slides)
	}
	wantAt := time.Date(2024, 6, 1, 10, 0, 0, 0, time.UTC)
	if slides[0].ID != "img-9" || slides[0].CreatedAt == nil || !slides[0].CreatedAt.Equal(wantAt) {
		t.Errorf("slides[0] = %+v, want img-9 (the newest, dated)", slides[0])
	}
	if slides[1].ID != "img-10" || slides[1].CreatedAt != nil {
		t.Errorf("slides[1] = %+v, want img-10 without a date", slides[1])
	}
}

func TestSlidesBaseValidation(t *testing.T) {
	if _, err := NewClient("not a url", "").Slides(context.Background(), "", 10); err == nil {
		t.Error("Slides: want an error for a bad base URL, got nil")
	}
}

func TestAPIKeyHeader(t *testing.T) {
	// A key set in the settings rides along as X-Api-Key on every API
	// request (the album list, the search, and the image route's upstream
	// call)...
	m := newMockImmich(t, "secret-key",
		[]map[string]any{{"id": "a1", "albumName": "A", "assetCount": 1}},
		nil,
		[]map[string]any{{"id": "img-1", "type": "IMAGE"}},
	)
	if _, err := m.client.Albums(context.Background()); err != nil {
		t.Fatalf("Albums: %v", err)
	}
	if m.albumsAPIKey != "secret-key" {
		t.Errorf("albums request X-Api-Key = %q, want the settings key", m.albumsAPIKey)
	}
	if _, err := m.client.Slides(context.Background(), "", 10); err != nil {
		t.Fatalf("Slides (library): %v", err)
	}
	if m.searchAPIKey != "secret-key" {
		t.Errorf("search request X-Api-Key = %q, want the settings key", m.searchAPIKey)
	}
	if _, _, err := m.client.Image(context.Background(), "img-1"); err != nil {
		t.Fatalf("Image: %v", err)
	}
	if m.imageAPIKey != "secret-key" {
		t.Errorf("image request X-Api-Key = %q, want the settings key", m.imageAPIKey)
	}

	// ...and an empty key sends no auth header (an open-access server).
	open := newMockImmich(t, "", nil, nil, nil)
	if _, err := open.client.Albums(context.Background()); err != nil {
		t.Fatalf("Albums (open): %v", err)
	}
	if open.albumsAPIKey != "" {
		t.Errorf("albums request X-Api-Key = %q, want absent", open.albumsAPIKey)
	}
}

func TestImage(t *testing.T) {
	m := newMockImmich(t, "", nil, nil, nil)
	ct, data, err := m.client.Image(context.Background(), "img-42")
	if err != nil {
		t.Fatalf("Image: %v", err)
	}
	// The spec's image endpoint (GET /assets/{id}/original — the legacy
	// /assets/image/{id} path is gone from the API).
	if m.imageMethod != "GET" || m.imagePath != "/api/v1/assets/img-42/original" {
		t.Errorf("image request = %s %s, want GET /api/v1/assets/img-42/original", m.imageMethod, m.imagePath)
	}
	if m.imageCalls != 1 {
		t.Errorf("image requests = %d, want 1", m.imageCalls)
	}
	if ct != "image/png" {
		t.Errorf("content type = %q, want image/png", ct)
	}
	if string(data) != "png-bytes:img-42" {
		t.Errorf("bytes = %q, want the fixture body", data)
	}
}
