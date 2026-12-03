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
// spec (immich-app/immich v3.4.2, the current release — the flat
// order/size/page search fields, GET /albums, and GET /assets/{id}/original
// verified across v1.119.1 through v3.4.2), mounted under /api by the
// server (the pinned spec's servers entry says /api — not /api/v1, which
// the home-lab server 404s):
//
//	GET  /albums               -> AlbumResponseDto[] (id, albumName,
//	                               assetCount)
//	POST /search/metadata      -> SearchResponseDto (the MetadataSearchDto
//	                               body — the modern orderBy/filter fields
//	                               alongside the flat order/size/page/
//	                               albumIds fields; the assets are paged
//	                               under assets.items)
//	GET  /assets/{id}/original -> the image's bytes
//
// Both Slides sources (the library and one album) are the search
// endpoint with and without the album filter — the spec's only surface
// for an album's assets (a current server's AlbumResponseDto carries no
// assets, and /albums/{id}/assets is write-only).
//
// The fixture server below implements that contract (method, path, body
// fields, and response field names) and records the requests, so the
// tests assert the wire shape against the spec — not against the client's
// own implementation: a request to a removed endpoint (the legacy
// /search/images, /album/{id}/assets, /assets/image/{id} shapes), a
// misspelled body or response field, or an album filter the fixture would
// ignore fails here even though the fixture is a transport stand-in. The
// fixture selects the album's assets from the filter field the pinned
// current server honors — a client that drops it gets the library's
// items instead, and the assertions catch it.

// searchBody is the MetadataSearchDto fields the client sends (the spec's
// names: the modern orderBy/filter objects and the flat order/size/page/
// albumIds fields).
type searchBody struct {
	OrderBy struct {
		Field     string `json:"field"`
		Direction string `json:"direction"`
	} `json:"orderBy"`
	Order  string `json:"order"`
	Size   int    `json:"size"`
	Page   int    `json:"page"`
	Filter struct {
		AlbumIds struct {
			All []string `json:"all"`
		} `json:"albumIds"`
	} `json:"filter"`
	AlbumIds []string `json:"albumIds"`
}

type mockImmich struct {
	base         string
	client       *Client
	albumsCalls  int
	albumsPath   string
	albumsAPIKey string
	searchCalls  int
	searchPath   string
	searchMethod string
	searchCT     string
	searchBody   *searchBody
	searchAPIKey string
	imageCalls   int
	imagePath    string
	imageMethod  string
	imageAPIKey  string
}

// newMockImmich builds the fixture server and a client pointed at it
// (albums is the album list, libraryItems the library's items, albumItems
// the fixture album a1's items; the API key is presented to the fixture,
// so the tests can assert the X-Api-Key header).
func newMockImmich(t *testing.T, apiKey string, albums, libraryItems, albumItems []map[string]any) *mockImmich {
	t.Helper()
	m := &mockImmich{}
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(v); err != nil {
			t.Errorf("encode fixture response: %v", err)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/albums", func(w http.ResponseWriter, r *http.Request) {
		m.albumsCalls++
		m.albumsPath = r.URL.Path
		m.albumsAPIKey = r.Header.Get("X-Api-Key")
		write(w, albums)
	})
	mux.HandleFunc("POST /api/search/metadata", func(w http.ResponseWriter, r *http.Request) {
		m.searchCalls++
		m.searchPath = r.URL.Path
		m.searchMethod = r.Method
		m.searchCT = r.Header.Get("Content-Type")
		m.searchAPIKey = r.Header.Get("X-Api-Key")
		b := &searchBody{}
		if err := json.NewDecoder(r.Body).Decode(b); err != nil {
			t.Errorf("decode fixture request body: %v", err)
		}
		m.searchBody = b
		// The pinned current server selects the album's items from the
		// filter field; the flat albumIds field is recorded for the
		// assertions, not honored.
		items := libraryItems
		if len(b.Filter.AlbumIds.All) == 1 && b.Filter.AlbumIds.All[0] == "a1" {
			items = albumItems
		}
		write(w, map[string]any{"albums": []any{}, "assets": map[string]any{"count": len(items), "items": items, "total": len(items)}})
	})
	mux.HandleFunc("GET /api/assets/", func(w http.ResponseWriter, r *http.Request) {
		m.imageCalls++
		m.imagePath = r.URL.Path
		m.imageMethod = r.Method
		m.imageAPIKey = r.Header.Get("X-Api-Key")
		w.Header().Set("Content-Type", "image/png")
		// The path is /api/assets/<id>/original — the id is the segment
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
	if m.albumsCalls != 1 || m.albumsPath != "/api/albums" {
		t.Fatalf("albums request = %d call(s), path %q, want one GET /api/albums", m.albumsCalls, m.albumsPath)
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
			{"id": "lib-1", "type": "IMAGE", "fileCreatedAt": "2024-07-01T10:00:00.000Z"},
		},
		[]map[string]any{
			{"id": "img-1", "type": "IMAGE", "fileCreatedAt": "2024-06-01T10:00:00.000Z"},
			{"id": "live-1", "type": "LIVE_PHOTO", "fileCreatedAt": "2024-06-02T11:00:00.000Z"},
			{"id": "vid-1", "type": "VIDEO", "fileCreatedAt": "2024-06-03T12:00:00.000Z"},
			{"id": "img-2", "type": "IMAGE"}, // no date
			{"id": "img-3", "type": "IMAGE", "fileCreatedAt": "2024-06-04T09:00:00.000Z"},
		},
	)
	slides, err := m.client.Slides(context.Background(), "a1", 4)
	if err != nil {
		t.Fatalf("Slides (album): %v", err)
	}
	// The request hits the spec's search endpoint (POST /search/metadata
	// with a JSON MetadataSearchDto body — the only surface a current
	// server serves an album's assets through).
	if m.searchMethod != "POST" || m.searchPath != "/api/search/metadata" {
		t.Errorf("album request = %s %s, want POST /api/search/metadata", m.searchMethod, m.searchPath)
	}
	// The body carries the spec's ordering (the modern orderBy object and
	// the flat order field) and the album filter (the modern
	// filter.albumIds object and the flat albumIds field, for servers that
	// predate the filter object).
	b := m.searchBody
	if b.OrderBy.Field != "fileCreatedAt" || b.OrderBy.Direction != "desc" || b.Order != "desc" {
		t.Errorf("search body ordering = %+v (order %q), want fileCreatedAt/desc on both fields", b.OrderBy, b.Order)
	}
	if b.Size != 4 || b.Page != 1 {
		t.Errorf("search body size/page = %d/%d, want 4/1", b.Size, b.Page)
	}
	if len(b.Filter.AlbumIds.All) != 1 || b.Filter.AlbumIds.All[0] != "a1" {
		t.Errorf("search body filter.albumIds = %v, want [a1]", b.Filter.AlbumIds.All)
	}
	if len(b.AlbumIds) != 1 || b.AlbumIds[0] != "a1" {
		t.Errorf("search body albumIds = %v, want [a1] (the flat field for older servers)", b.AlbumIds)
	}
	// The fixture honors the filter: the slides are the ALBUM's items —
	// a client that dropped the filter would get the library's lib-1.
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
	m := newMockImmich(t, "", nil,
		[]map[string]any{
			{"id": "img-9", "type": "IMAGE", "fileCreatedAt": "2024-06-01T10:00:00.000Z"},
			{"id": "img-10", "type": "IMAGE"}, // no date
			{"id": "vid-1", "type": "VIDEO", "fileCreatedAt": "2024-06-02T10:00:00.000Z"},
		},
		[]map[string]any{
			{"id": "alb-1", "type": "IMAGE", "fileCreatedAt": "2024-06-05T10:00:00.000Z"},
		},
	)
	slides, err := m.client.Slides(context.Background(), "", 0)
	if err != nil {
		t.Fatalf("Slides (library): %v", err)
	}
	// The request hits the spec's search endpoint (POST /search/metadata
	// with a JSON MetadataSearchDto body — the legacy GET /search/images
	// endpoint is gone from the API).
	if m.searchMethod != "POST" || m.searchPath != "/api/search/metadata" {
		t.Errorf("search request = %s %s, want POST /api/search/metadata", m.searchMethod, m.searchPath)
	}
	if m.searchCT != "application/json" {
		t.Errorf("search Content-Type = %q, want application/json", m.searchCT)
	}
	// A non-positive limit uses the deck cap as the search page size; the
	// body carries the spec's ordering (the modern orderBy object and the
	// flat order field)...
	b := m.searchBody
	if b.OrderBy.Field != "fileCreatedAt" || b.OrderBy.Direction != "desc" || b.Order != "desc" {
		t.Errorf("search body ordering = %+v (order %q), want fileCreatedAt/desc on both fields", b.OrderBy, b.Order)
	}
	if b.Size != SlideshowLimit || b.Page != 1 {
		t.Errorf("search body size/page = %d/%d, want %d/1", b.Size, b.Page, SlideshowLimit)
	}
	// ...and no album filter (the library source searches the whole
	// library).
	if len(b.Filter.AlbumIds.All) != 0 || len(b.AlbumIds) != 0 {
		t.Errorf("search body album filter = %v / %v, want absent", b.Filter.AlbumIds.All, b.AlbumIds)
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

func TestBasePathMount(t *testing.T) {
	// A base URL with a mount path (a reverse-proxied deployment) keeps
	// it: the /api prefix joins onto the base's existing path at every
	// request site (the origin-only case — /api/... exactly — is what
	// every other test pins).
	mux := http.NewServeMux()
	var got []string
	albums := func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]any{})
	}
	mux.HandleFunc("GET /immich/api/albums", albums)
	mux.HandleFunc("GET /immich/api/assets/", func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("png"))
	})
	mux.HandleFunc("POST /immich/api/search/metadata", func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"albums": []any{}, "assets": map[string]any{"items": []any{}}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := NewClient(srv.URL+"/immich", "")
	if _, err := c.Albums(context.Background()); err != nil {
		t.Fatalf("Albums (mounted base): %v", err)
	}
	if _, err := c.Slides(context.Background(), "a1", 5); err != nil {
		t.Fatalf("Slides (album, mounted base): %v", err)
	}
	if _, err := c.Slides(context.Background(), "", 5); err != nil {
		t.Fatalf("Slides (library, mounted base): %v", err)
	}
	if _, _, err := c.Image(context.Background(), "i1"); err != nil {
		t.Fatalf("Image (mounted base): %v", err)
	}
	want := []string{
		"GET /immich/api/albums",
		"POST /immich/api/search/metadata",
		"POST /immich/api/search/metadata",
		"GET /immich/api/assets/i1/original",
	}
	if len(got) != len(want) {
		t.Fatalf("request paths = %v, want %v (the mount path kept, /api joined onto it)", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d = %q, want %q", i, got[i], want[i])
		}
	}

	// A trailing-slash base joins the same way (no doubled slash).
	if _, err := NewClient(srv.URL+"/immich/", "").Albums(context.Background()); err != nil {
		t.Fatalf("Albums (trailing-slash base): %v", err)
	}
	if got[len(got)-1] != "GET /immich/api/albums" {
		t.Errorf("trailing-slash base albums path = %q, want /immich/api/albums", got[len(got)-1])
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
		[]map[string]any{{"id": "img-1", "type": "IMAGE"}},
		nil,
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
	if m.imageMethod != "GET" || m.imagePath != "/api/assets/img-42/original" {
		t.Errorf("image request = %s %s, want GET /api/assets/img-42/original", m.imageMethod, m.imagePath)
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
