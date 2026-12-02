package immich

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"
)

// The client is verified against a fixture Immich server (a real server
// is not assumed in this lane): the fixture implements the documented
// v1 endpoints the client uses (the album list, an album's assets, the
// global image search) and records the requests, so the tests can assert
// the request shape as well as the decoded response.

type mockImmich struct {
	base        string
	client      *Client
	albumsCalls int
	albumPath   string
	albumQuery  url.Values
	searchQuery url.Values
}

// newMockImmich builds the fixture server and a client pointed at it.
func newMockImmich(t *testing.T, albums, assets, search []map[string]any) *mockImmich {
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
		write(w, albums)
	})
	mux.HandleFunc("GET /api/v1/album/", func(w http.ResponseWriter, r *http.Request) {
		m.albumPath = r.URL.Path
		m.albumQuery = r.URL.Query()
		write(w, assets)
	})
	mux.HandleFunc("GET /api/v1/search/images", func(w http.ResponseWriter, r *http.Request) {
		m.searchQuery = r.URL.Query()
		write(w, search)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	m.base = srv.URL
	m.client = NewClient(srv.URL)
	return m
}

func TestAlbums(t *testing.T) {
	m := newMockImmich(t,
		[]map[string]any{
			{"id": "a1", "name": "Vacation", "assetCount": 3},
			{"id": "a2", "name": "Travel", "assetCount": 1},
			{"id": "", "name": "Broken"}, // a malformed entry cannot be selected
			{"name": "No id"},
		},
		nil, nil,
	)
	albums, err := m.client.Albums(context.Background())
	if err != nil {
		t.Fatalf("Albums: %v", err)
	}
	if m.albumsCalls != 1 {
		t.Fatalf("albums endpoint called %d times, want 1", m.albumsCalls)
	}
	if len(albums) != 2 {
		t.Fatalf("albums = %+v, want 2 entries (the malformed ones dropped)", albums)
	}
	if albums[0] != (Album{ID: "a1", Name: "Vacation", AssetCount: 3}) ||
		albums[1] != (Album{ID: "a2", Name: "Travel", AssetCount: 1}) {
		t.Errorf("albums = %+v", albums)
	}
}

func TestAlbumsUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL)
	if _, err := c.Albums(context.Background()); err == nil || err.Error()[:10] != "immich ret" {
		t.Fatalf("err = %v, want an upstream status error", err)
	}
}

func TestSlidesAlbum(t *testing.T) {
	m := newMockImmich(t, nil,
		[]map[string]any{
			{"id": "img-1", "type": "IMAGE", "fileCreatedAt": "2024-06-01T10:00:00.000Z"},
			{"id": "live-1", "type": "LIVE_PHOTO", "fileCreatedAt": "2024-06-02T11:00:00.000Z"},
			{"id": "vid-1", "type": "VIDEO", "fileCreatedAt": "2024-06-03T12:00:00.000Z"},
			{"id": "img-2", "type": "IMAGE"}, // no date
		},
		nil,
	)
	slides, err := m.client.Slides(context.Background(), "a1", 5)
	if err != nil {
		t.Fatalf("Slides (album): %v", err)
	}
	if len(slides) != 3 {
		t.Fatalf("slides = %+v, want 3 (the video dropped)", slides)
	}
	// The request hits the album's assets endpoint, newest first, with
	// the deck limit.
	if m.albumPath != "/api/v1/album/a1/assets" {
		t.Errorf("album path = %q", m.albumPath)
	}
	if m.albumQuery.Get("limit") != "5" || m.albumQuery.Get("orderBy") != "fileCreatedAt" || m.albumQuery.Get("order") != "desc" {
		t.Errorf("album query = %v", m.albumQuery)
	}
	// The slide's URL is the server's full-size image URL (assembled by
	// the client, so the browser loads it directly).
	want := m.base + "/api/v1/assets/image/img-1"
	if slides[0].URL != want {
		t.Errorf("slides[0].URL = %q, want %q", slides[0].URL, want)
	}
	wantAt := time.Date(2024, 6, 1, 10, 0, 0, 0, time.UTC)
	if slides[0].CreatedAt == nil || !slides[0].CreatedAt.Equal(wantAt) {
		t.Errorf("slides[0].CreatedAt = %v, want %v", slides[0].CreatedAt, wantAt)
	}
	if slides[1].ID != "live-1" {
		t.Errorf("slides[1].ID = %q, want live-1", slides[1].ID)
	}
	if slides[2].ID != "img-2" || slides[2].CreatedAt != nil {
		t.Errorf("slides[2] = %+v, want img-2 without a date", slides[2])
	}
}

func TestSlidesLibrary(t *testing.T) {
	m := newMockImmich(t, nil, nil,
		[]map[string]any{
			{"id": "img-9", "type": "IMAGE", "imageId": "img-9"},
			{"id": "img-10", "type": "IMAGE"}, // no imageId: the asset id stands in
			{"id": "vid-1", "type": "VIDEO", "imageId": "vid-1"},
		},
	)
	slides, err := m.client.Slides(context.Background(), "", 0)
	if err != nil {
		t.Fatalf("Slides (library): %v", err)
	}
	if len(slides) != 2 {
		t.Fatalf("slides = %+v, want 2 (the video dropped)", slides)
	}
	// A non-positive limit uses the deck cap.
	if m.searchQuery.Get("limit") != strconv.Itoa(SlideshowLimit) {
		t.Errorf("limit = %q, want %d (the deck cap)", m.searchQuery.Get("limit"), SlideshowLimit)
	}
	if m.searchQuery.Get("type") != "all" || m.searchQuery.Get("size") != "L" ||
		m.searchQuery.Get("sortField") != "fileCreatedAt" || m.searchQuery.Get("order") != "desc" {
		t.Errorf("search query = %v", m.searchQuery)
	}
	if slides[0].ID != "img-9" || slides[1].ID != "img-10" {
		t.Errorf("slide ids = %q, %q", slides[0].ID, slides[1].ID)
	}
	if slides[0].URL != m.base+"/api/v1/assets/image/img-9" {
		t.Errorf("slides[0].URL = %q", slides[0].URL)
	}
}

func TestSlidesBaseValidation(t *testing.T) {
	// An unconfigured client reports the missing address (the API layer
	// guards this with 503; the client errors for everything else).
	c := NewClientSettings(func() string { return "" })
	if _, err := c.Slides(context.Background(), "", 10); err == nil {
		t.Fatal("Slides (no address): err = nil, want an error")
	}
	// An address with no scheme/host is invalid.
	bad := NewClientSettings(func() string { return "not-a-url" })
	if _, err := bad.Slides(context.Background(), "", 10); err == nil {
		t.Fatal("Slides (invalid address): err = nil, want an error")
	}
	if _, err := bad.Albums(context.Background()); err == nil {
		t.Fatal("Albums (invalid address): err = nil, want an error")
	}
}
