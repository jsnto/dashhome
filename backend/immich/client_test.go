package immich

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The client's upstream contract is pinned to the official Immich openapi
// spec (immich-app/immich v3.4.2, the current release — the modern
// orderBy/size/filter search fields, GET /albums, and
// GET /assets/{id}/original verified across v1.119.1 through v3.4.2),
// mounted under /api by the server (the pinned spec's servers entry says
// /api — not /api/v1, which the home-lab server 404s):
//
//	GET  /albums               -> AlbumResponseDto[] (id, albumName,
//	                               assetCount)
//	POST /search/metadata      -> SearchResponseDto (the MetadataSearchDto
//	                               body — the modern structured fields
//	                               only: the orderBy object, the size cap,
//	                               and the filter.albumIds object in album
//	                               mode. The spec's flat order/page/albumIds
//	                               fields are deprecated and mutually
//	                               exclusive with the modern ones — the
//	                               server 400s any combination — so they
//	                               are never sent. The assets are paged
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
// misspelled body or response field, a deprecated flat search field, or
// an album filter the fixture would ignore fails here even though the
// fixture is a transport stand-in. The fixture selects the album's assets
// from the filter field the pinned current server honors — a client that
// drops it gets the library's items instead, and the assertions catch it.

// searchBody is the MetadataSearchDto fields the client sends (the spec's
// modern field names: the orderBy object, the size cap, and the
// filter.albumIds object). The deprecated flat fields (order, page,
// albumIds) are asserted absent at the wire level from the recorded raw
// body (see the mock's searchRawBody), not from this struct.
type searchBody struct {
	OrderBy struct {
		Field     string `json:"field"`
		Direction string `json:"direction"`
	} `json:"orderBy"`
	Size   int `json:"size"`
	Filter struct {
		AlbumIds struct {
			All []string `json:"all"`
		} `json:"albumIds"`
	} `json:"filter"`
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
	// searchRawBody is the last search body decoded to a plain map — the
	// wire-level record the deprecated-field absence assertions key on
	// (a struct decode would silently drop unknown fields).
	searchRawBody map[string]any
	searchAPIKey  string
	imageCalls    int
	imagePath     string
	imageMethod   string
	imageAPIKey   string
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
		var raw map[string]any
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			t.Errorf("decode fixture request body: %v", err)
			return
		}
		m.searchRawBody = raw
		b := &searchBody{}
		if err := json.Unmarshal(mustMarshal(raw), b); err != nil {
			t.Errorf("decode fixture request body (typed): %v", err)
			return
		}
		m.searchBody = b
		// The pinned current server selects the album's items from the
		// filter field; the flat albumIds field is never sent (it is
		// deprecated and refused when the filter object is present).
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

// mustMarshal re-marshals the recorded raw body (for the typed decode in
// the fixture; the tests never expect an encode failure).
func mustMarshal(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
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
	slides, dropped, err := m.client.Slides(context.Background(), "a1", 4, false)
	if err != nil {
		t.Fatalf("Slides (album): %v", err)
	}
	// The request hits the spec's search endpoint (POST /search/metadata
	// with a JSON MetadataSearchDto body — the only surface a current
	// server serves an album's assets through).
	if m.searchMethod != "POST" || m.searchPath != "/api/search/metadata" {
		t.Errorf("album request = %s %s, want POST /api/search/metadata", m.searchMethod, m.searchPath)
	}
	// The body carries the spec's modern fields only: the orderBy object
	// (field + direction) and the album filter as the modern
	// filter.albumIds object. The deprecated flat fields (order, page,
	// albumIds) are refused by the pinned server when combined with the
	// modern ones — their absence is asserted from the wire-level record
	// (TestSearchBodyNoDeprecatedFields).
	b := m.searchBody
	if b.OrderBy.Field != "fileCreatedAt" || b.OrderBy.Direction != "desc" {
		t.Errorf("search body orderBy = %+v, want fileCreatedAt/desc", b.OrderBy)
	}
	if b.Size != 4 {
		t.Errorf("search body size = %d, want 4", b.Size)
	}
	if len(b.Filter.AlbumIds.All) != 1 || b.Filter.AlbumIds.All[0] != "a1" {
		t.Errorf("search body filter.albumIds = %v, want [a1]", b.Filter.AlbumIds.All)
	}
	assertNoDeprecatedSearchFields(t, m)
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
	// No original mime types in the fixture: nothing the gates drop
	// (the VIDEO asset is not a candidate with videos off — its
	// unshownness is the setting, not a drop).
	if dropped != (Dropped{}) {
		t.Errorf("dropped = %+v, want none (no undecodable originals)", dropped)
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
	slides, dropped, err := m.client.Slides(context.Background(), "", 0, false)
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
	// body carries the spec's modern ordering (the orderBy object)…
	b := m.searchBody
	if b.OrderBy.Field != "fileCreatedAt" || b.OrderBy.Direction != "desc" {
		t.Errorf("search body orderBy = %+v, want fileCreatedAt/desc", b.OrderBy)
	}
	if b.Size != SlideshowLimit {
		t.Errorf("search body size = %d, want %d", b.Size, SlideshowLimit)
	}
	// …and no album filter (the library source searches the whole
	// library).
	if len(b.Filter.AlbumIds.All) != 0 {
		t.Errorf("search body filter.albumIds = %v, want absent", b.Filter.AlbumIds.All)
	}
	assertNoDeprecatedSearchFields(t, m)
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
	// No original mime types in the fixture: nothing the image gate
	// drops (the VIDEO asset is not a candidate with videos off — its
	// unshownness is the setting, not a drop).
	if dropped != (Dropped{}) {
		t.Errorf("dropped = %+v, want none (no undecodable originals)", dropped)
	}
}

// assertNoDeprecatedSearchFields checks the wire-level record of the last
// search request: the pinned spec (MetadataSearchDto, v3.4.2) marks the
// flat order/page/albumIds fields deprecated, and its validation refuses
// any of them combined with a modern field (filter/orderBy/cursor) — the
// running server 400s the old dual-send ("Deprecated field <field> cannot
// be combined with <modern fields>"). The client sends only the modern
// shape, so the flat fields must be absent from the marshaled body.
func assertNoDeprecatedSearchFields(t *testing.T, m *mockImmich) {
	t.Helper()
	if m.searchRawBody == nil {
		t.Fatalf("no search body recorded")
	}
	for _, field := range []string{"order", "page", "albumIds"} {
		if _, present := m.searchRawBody[field]; present {
			t.Errorf("search body carries the deprecated flat field %q: %v", field, m.searchRawBody)
		}
	}
}

// TestSearchBodyNoDeprecatedFields is the regression for the running
// server's 400 validation ("Deprecated field order cannot be combined
// with orderBy" / "…page…" / "…albumIds cannot be combined with
// filter"): both Slides sources send the spec's modern fields (the
// orderBy object, the size cap, and the filter.albumIds object in album
// mode) and none of the deprecated flat ones. The marshaled bodies are
// logged (go test -v) so the exact wire shape a run sends is on record.
func TestSearchBodyNoDeprecatedFields(t *testing.T) {
	m := newMockImmich(t, "", nil,
		[]map[string]any{{"id": "lib-1", "type": "IMAGE", "fileCreatedAt": "2024-07-01T10:00:00.000Z"}},
		[]map[string]any{{"id": "img-1", "type": "IMAGE"}},
	)

	// Whole library (the source=all slideshow): orderBy + size only.
	if _, _, err := m.client.Slides(context.Background(), "", 10, false); err != nil {
		t.Fatalf("Slides (library): %v", err)
	}
	libBody, _ := json.Marshal(m.searchRawBody)
	t.Logf("library search body: %s", libBody)
	assertNoDeprecatedSearchFields(t, m)
	if m.searchBody.OrderBy.Field != "fileCreatedAt" || m.searchBody.OrderBy.Direction != "desc" {
		t.Errorf("library search body orderBy = %+v, want fileCreatedAt/desc", m.searchBody.OrderBy)
	}
	if m.searchBody.Size != 10 {
		t.Errorf("library search body size = %d, want 10", m.searchBody.Size)
	}

	// One album (the source=album slideshow): the modern filter object,
	// no flat albumIds alongside it.
	if _, _, err := m.client.Slides(context.Background(), "a1", 10, false); err != nil {
		t.Fatalf("Slides (album): %v", err)
	}
	albumBody, _ := json.Marshal(m.searchRawBody)
	t.Logf("album search body: %s", albumBody)
	assertNoDeprecatedSearchFields(t, m)
	if len(m.searchBody.Filter.AlbumIds.All) != 1 || m.searchBody.Filter.AlbumIds.All[0] != "a1" {
		t.Errorf("album search body filter.albumIds = %v, want [a1]", m.searchBody.Filter.AlbumIds.All)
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
	if _, _, err := c.Slides(context.Background(), "a1", 5, false); err != nil {
		t.Fatalf("Slides (album, mounted base): %v", err)
	}
	if _, _, err := c.Slides(context.Background(), "", 5, false); err != nil {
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

// TestSlidesDropsUndecodableOriginals is the regression for the live
// library's broken slides: the album's deck carried the originals the
// viewer's browser cannot decode. The image route now transcodes a
// HEIC/HEIF original to JPEG before the browser sees it, so those stills
// are kept (the live album deck is the full pre-filter count again);
// what the route cannot present still drops: a genuinely undecodable
// mime (a TIFF, a camera RAW), and a live photo's video part (its
// original is a video). An asset the server reports without a type keeps
// the proven path (served as-is, as before the gate).
func TestSlidesDropsUndecodableOriginals(t *testing.T) {
	m := newMockImmich(t, "", nil,
		[]map[string]any{
			{"id": "jpeg-1", "type": "IMAGE", "originalMimeType": "image/jpeg", "fileCreatedAt": "2024-06-04T09:00:00.000Z"},
			{"id": "heic-1", "type": "IMAGE", "originalMimeType": "image/heic", "fileCreatedAt": "2024-06-03T09:00:00.000Z"},
			{"id": "heif-1", "type": "IMAGE", "originalMimeType": "image/heif", "fileCreatedAt": "2024-06-03T08:00:00.000Z"},
			{"id": "Heic-1", "type": "IMAGE", "originalMimeType": "IMAGE/HEIC", "fileCreatedAt": "2024-06-03T07:00:00.000Z"},
			{"id": "tiff-1", "type": "IMAGE", "originalMimeType": "image/tiff", "fileCreatedAt": "2024-06-02T09:00:00.000Z"},
			{"id": "raw-1", "type": "IMAGE", "originalMimeType": "image/x-panasonic-raw", "fileCreatedAt": "2024-06-02T08:00:00.000Z"},
			{"id": "live-vid", "type": "LIVE_PHOTO", "originalMimeType": "video/mp4", "fileCreatedAt": "2024-06-01T09:00:00.000Z"},
			{"id": "live-img", "type": "LIVE_PHOTO", "originalMimeType": "image/jpeg", "fileCreatedAt": "2024-06-01T08:00:00.000Z"},
			{"id": "png-1", "type": "IMAGE", "originalMimeType": "image/png", "fileCreatedAt": "2024-05-31T09:00:00.000Z"},
			{"id": "webp-1", "type": "IMAGE", "originalMimeType": "image/webp"},
			{"id": "nodate-1", "type": "IMAGE"}, // no type reported: the proven path stays
			{"id": "vid-1", "type": "VIDEO", "originalMimeType": "video/mp4", "fileCreatedAt": "2024-05-30T09:00:00.000Z"},
		},
		nil,
	)
	slides, dropped, err := m.client.Slides(context.Background(), "", 0, false)
	if err != nil {
		t.Fatalf("Slides (library): %v", err)
	}
	var got []string
	for _, s := range slides {
		got = append(got, s.ID)
	}
	// The HEIC/HEIF stills are kept (the image route transcodes them to
	// JPEG); the undecodable originals drop. Dated slides newest first,
	// the undated ones (the gate's proven path) after. The VIDEO asset
	// drops with videos off (the deck is photos only); every kept slide
	// is a photo.
	want := []string{"jpeg-1", "heic-1", "heif-1", "Heic-1", "live-img", "png-1", "webp-1", "nodate-1"}
	if len(got) != len(want) {
		t.Fatalf("slides = %v, want %v (the unpresentable originals dropped)", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("slide %d = %q, want %q (deck = %v)", i, got[i], want[i], got)
		}
	}
	// The gate's drops count (the honest empty-deck message's signal):
	// the TIFF, the camera RAW, and the live photo's video part. The
	// VIDEO asset is not counted with videos off (the deck is photos
	// only — the source's videos are not the deck's gap).
	if dropped != (Dropped{Photos: 3, Videos: 0}) {
		t.Errorf("dropped = %+v, want {photos:3 videos:0} (the undecodable originals)", dropped)
	}
	for _, s := range slides {
		if s.Kind != SlideKindPhoto {
			t.Errorf("slide %s kind = %q, want %q (videos off: the deck is photos only)", s.ID, s.Kind, SlideKindPhoto)
		}
	}
}

// TestSlidesEmptyDeckCarriesTheUndecodableCount pins the honest
// empty-deck message's signal at the client: a source whose assets are
// all undecodable in the browser yields an EMPTY deck with a non-zero
// dropped count (the source has photos — none the viewer can show — not
// no photos at all); a genuinely empty source stays empty in both.
func TestSlidesEmptyDeckCarriesTheUndecodableCount(t *testing.T) {
	m := newMockImmich(t, "", nil,
		[]map[string]any{
			{"id": "tiff-1", "type": "IMAGE", "originalMimeType": "image/tiff", "fileCreatedAt": "2024-06-02T09:00:00.000Z"},
			{"id": "raw-1", "type": "IMAGE", "originalMimeType": "image/x-panasonic-raw", "fileCreatedAt": "2024-06-01T09:00:00.000Z"},
			{"id": "live-vid", "type": "LIVE_PHOTO", "originalMimeType": "video/mp4", "fileCreatedAt": "2024-05-31T09:00:00.000Z"},
		},
		nil,
	)
	slides, dropped, err := m.client.Slides(context.Background(), "", 0, false)
	if err != nil {
		t.Fatalf("Slides (library): %v", err)
	}
	if len(slides) != 0 {
		t.Errorf("slides = %+v, want none (every original is undecodable)", slides)
	}
	if dropped != (Dropped{Photos: 3, Videos: 0}) {
		t.Errorf("dropped = %+v, want {photos:3 videos:0} (the source has photos, none the viewer can show)", dropped)
	}

	// Videos on: an unplayable VIDEO original rides its own count.
	m2 := newMockImmich(t, "", nil,
		[]map[string]any{
			{"id": "tiff-1", "type": "IMAGE", "originalMimeType": "image/tiff", "fileCreatedAt": "2024-06-02T09:00:00.000Z"},
			{"id": "vid-anomaly", "type": "VIDEO", "originalMimeType": "image/jpeg", "fileCreatedAt": "2024-06-01T09:00:00.000Z"},
		},
		nil,
	)
	slides, dropped, err = m2.client.Slides(context.Background(), "", 0, true)
	if err != nil {
		t.Fatalf("Slides (videos on): %v", err)
	}
	if len(slides) != 0 {
		t.Errorf("slides = %+v, want none", slides)
	}
	if dropped != (Dropped{Photos: 1, Videos: 1}) {
		t.Errorf("dropped = %+v, want {photos:1 videos:1}", dropped)
	}

	// A genuinely empty source: no slides and no drops (the generic
	// "No images yet" case the message must not shadow).
	m3 := newMockImmich(t, "", nil, []map[string]any{}, nil)
	slides, dropped, err = m3.client.Slides(context.Background(), "", 0, true)
	if err != nil {
		t.Fatalf("Slides (empty source): %v", err)
	}
	if len(slides) != 0 || dropped != (Dropped{}) {
		t.Errorf("empty source: slides = %+v, dropped = %+v, want none in both", slides, dropped)
	}
}

// TestSlidesMixesVideosWhenEnabled pins the videos deck: with the videos
// setting on, the source's VIDEO assets ride the deck alongside the
// photos (mixed by file-creation date — the same source, newest first),
// every video slide's kind is video, and the video gate drops the VIDEO
// assets whose original is not a video (no dead cards) while keeping the
// untyped ones (the route probes them on the way through). The image
// gate is untouched (the live photo's video part still drops there).
func TestSlidesMixesVideosWhenEnabled(t *testing.T) {
	m := newMockImmich(t, "", nil,
		[]map[string]any{
			{"id": "jpg-1", "type": "IMAGE", "originalMimeType": "image/jpeg", "fileCreatedAt": "2024-06-05T09:00:00.000Z"},
			{"id": "vid-4k", "type": "VIDEO", "originalMimeType": "video/quicktime", "fileCreatedAt": "2024-06-04T09:00:00.000Z"},
			{"id": "heic-1", "type": "IMAGE", "originalMimeType": "image/heic", "fileCreatedAt": "2024-06-03T09:00:00.000Z"},
			{"id": "vid-mp4", "type": "VIDEO", "originalMimeType": "video/mp4", "fileCreatedAt": "2024-06-02T09:00:00.000Z"},
			{"id": "vid-mkv", "type": "VIDEO", "originalMimeType": "video/x-matroska", "fileCreatedAt": "2024-06-01T09:00:00.000Z"},
			{"id": "vid-untyped", "type": "VIDEO", "fileCreatedAt": "2024-05-31T09:00:00.000Z"},
			{"id": "vid-anomaly", "type": "VIDEO", "originalMimeType": "image/jpeg", "fileCreatedAt": "2024-05-30T09:00:00.000Z"},
			{"id": "live-vid", "type": "LIVE_PHOTO", "originalMimeType": "video/mp4", "fileCreatedAt": "2024-05-29T09:00:00.000Z"},
		},
		nil,
	)
	slides, dropped, err := m.client.Slides(context.Background(), "", 0, true)
	if err != nil {
		t.Fatalf("Slides (videos on): %v", err)
	}
	var got []string
	for _, s := range slides {
		got = append(got, s.ID+":"+s.Kind)
	}
	// Photos and videos mixed newest first; the non-video VIDEO original
	// and the live photo's video part drop (the image gate), the untyped
	// video stays (the route probes it on the way through).
	want := []string{
		"jpg-1:photo", "vid-4k:video", "heic-1:photo", "vid-mp4:video",
		"vid-mkv:video", "vid-untyped:video",
	}
	if len(got) != len(want) {
		t.Fatalf("slides = %v, want %v (photos and videos mixed, no dead cards)", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("slide %d = %q, want %q (deck = %v)", i, got[i], want[i], got)
		}
	}
	// The gate's drops count: the live photo's video part (the image
	// gate) and the non-video VIDEO original (the video gate).
	if dropped != (Dropped{Photos: 1, Videos: 1}) {
		t.Errorf("dropped = %+v, want {photos:1 videos:1} (the undecodable originals)", dropped)
	}

	// With the limit, the deck caps at limit slides (photos and videos
	// together, newest first).
	m2 := newMockImmich(t, "", nil,
		[]map[string]any{
			{"id": "v2", "type": "VIDEO", "originalMimeType": "video/mp4", "fileCreatedAt": "2024-06-02T09:00:00.000Z"},
			{"id": "p2", "type": "IMAGE", "originalMimeType": "image/jpeg", "fileCreatedAt": "2024-06-01T09:00:00.000Z"},
			{"id": "v1", "type": "VIDEO", "originalMimeType": "video/mp4", "fileCreatedAt": "2024-05-31T09:00:00.000Z"},
		},
		nil,
	)
	capped, dropped, err := m2.client.Slides(context.Background(), "", 2, true)
	if err != nil {
		t.Fatalf("Slides (limit 2, videos on): %v", err)
	}
	var cgot []string
	for _, s := range capped {
		cgot = append(cgot, s.ID)
	}
	if len(cgot) != 2 || cgot[0] != "v2" || cgot[1] != "p2" {
		t.Errorf("capped deck = %v, want [v2 p2] (the cap counts photos and videos)", cgot)
	}
	// The cap does not blind the drop count (the loop scans every
	// asset; here every original is presentable, so the count is zero).
	if dropped != (Dropped{}) {
		t.Errorf("capped deck dropped = %+v, want none (every original is presentable)", dropped)
	}
}

func TestSlidesBaseValidation(t *testing.T) {
	if _, _, err := NewClient("not a url", "").Slides(context.Background(), "", 10, false); err == nil {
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
	if _, _, err := m.client.Slides(context.Background(), "", 10, false); err != nil {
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

// TestDownloadOriginalStreamsTheOriginalToAReadableFile covers the real
// download path the video (and image) routes run against a live server:
// the bytes stream to a temp file, and the file handed back is open and
// readable from the start (a closed handle was the regression: the
// original was written, flushed by the close, and then the seek ran on
// the closed file). The content type the server reports is passed
// through (it is the probe's first signal).
func TestDownloadOriginalStreamsTheOriginalToAReadableFile(t *testing.T) {
	body := "fake-hevc-bytes:" + strings.Repeat("video", 4096)
	var gotKey string
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-Api-Key")
		if r.URL.Path != "/api/assets/vid-1/original" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/quicktime")
		io.WriteString(w, body)
	}))
	defer original.Close()
	c := NewClient(original.URL, "k")

	ct, f, err := c.DownloadOriginal(context.Background(), "vid-1")
	if err != nil {
		t.Fatalf("DownloadOriginal: %v", err)
	}
	defer f.Close()
	if ct != "video/quicktime" {
		t.Errorf("content type = %q, want the server's", ct)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("read the returned file (it must be open and readable): %v", err)
	}
	if string(data) != body {
		t.Errorf("bytes = %d, want the full original", len(data))
	}
	if gotKey != "k" {
		t.Errorf("the request's api key header = %q, want the client's key", gotKey)
	}
}

// TestDownloadOriginalFailsHonestForMissingAssets pins the error surface
// a dead asset id takes (a non-2xx original is an error, not an empty
// file — the route answers the error, it does not serve nothing).
func TestDownloadOriginalFailsHonestForMissingAssets(t *testing.T) {
	original := httptest.NewServer(http.NotFoundHandler())
	defer original.Close()
	c := NewClient(original.URL, "k")

	if _, _, err := c.DownloadOriginal(context.Background(), "nope"); err == nil {
		t.Error("a missing original must be an error")
	}
}

// TestDownloadOriginalRefusesAnOriginalOverTheBound pins the
// honest-degradation contract for a too-large original: the download
// stops at the client's size bound and is refused (the route answers
// the error — a truncated original must not be served, or transcoded
// and cached, as if it were the complete file), while an original under
// the bound still streams in full.
func TestDownloadOriginalRefusesAnOriginalOverTheBound(t *testing.T) {
	big := strings.Repeat("v", 128)
	small := strings.Repeat("w", 63)
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/quicktime")
		switch r.URL.Path {
		case "/api/assets/big/original":
			io.WriteString(w, big)
		case "/api/assets/small/original":
			io.WriteString(w, small)
		default:
			http.NotFound(w, r)
		}
	}))
	defer original.Close()
	c := NewClient(original.URL, "k")
	c.maxOriginalBytes = 64

	if _, f, err := c.DownloadOriginal(context.Background(), "big"); err == nil {
		t.Fatalf("an original over the bound must be refused (a truncated original is not the complete file), got file %s", f.Name())
	}
	ct, f, err := c.DownloadOriginal(context.Background(), "small")
	if err != nil {
		t.Fatalf("an original under the bound must stream: %v", err)
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		t.Fatalf("read the returned file: %v", err)
	}
	if ct != "video/quicktime" || string(data) != small {
		t.Errorf("ct = %q, bytes = %d, want the full original (%d)", ct, len(data), len(small))
	}
}

// TestDownloadOriginalIsNotBoundedByTheClientTimeout pins that the
// original download streams without the client's global deadline: the
// request's context bounds cancellation (a large original at home-LAN
// speeds exceeds the JSON/image 15s deadline — the download must not
// fail every play). A client whose global deadline is shorter than the
// transfer (the constructors' 15s, scaled down) must not cut the
// download off mid-body, and the context still cancels it.
func TestDownloadOriginalIsNotBoundedByTheClientTimeout(t *testing.T) {
	body := strings.Repeat("v", 512)
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/quicktime")
		fl := w.(http.Flusher)
		for i := 0; i < 4; i++ {
			io.WriteString(w, body[128*i:128*(i+1)])
			fl.Flush()
			time.Sleep(80 * time.Millisecond)
		}
	}))
	defer original.Close()
	c := NewClient(original.URL, "k")
	c.HTTP = &http.Client{Timeout: 100 * time.Millisecond}

	// The transfer (~320ms) outlives the client's 100ms global deadline:
	// it must still stream in full.
	ct, f, err := c.DownloadOriginal(context.Background(), "vid-1")
	if err != nil {
		t.Fatalf("a download longer than the client's global deadline must still stream (the request's context, not the client timeout, bounds it): %v", err)
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		t.Fatalf("read the returned file: %v", err)
	}
	if ct != "video/quicktime" || string(data) != body {
		t.Errorf("ct = %q, bytes = %d, want the full original (%d)", ct, len(data), len(body))
	}

	// The request's context still bounds the download (cancellation
	// reaches the body read, not just the dial).
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := c.DownloadOriginal(ctx, "vid-1"); err == nil {
		t.Error("a deadline-exceeded context must abort the download")
	}
}

// TestDownloadOriginalFailsFastOnAStalledUpstream pins that one download
// is bounded by the client's own deadline: a stalled upstream (the body
// never arrives) must fail the download — not block the body read, the
// route, and the slide's hold indefinitely (the browser's slow video
// load never aborts the request, so nothing else would).
func TestDownloadOriginalFailsFastOnAStalledUpstream(t *testing.T) {
	stall := make(chan struct{})
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/quicktime")
		w.(http.Flusher).Flush()
		<-stall
	}))
	defer original.Close()
	defer close(stall)
	c := NewClient(original.URL, "k")
	c.downloadDeadline = 150 * time.Millisecond

	done := make(chan error, 1)
	go func() {
		_, _, err := c.DownloadOriginal(context.Background(), "stall")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a stalled upstream must fail the download (the client's deadline bounds the body read)")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the download did not fail within its deadline (a stalled upstream must not block it indefinitely)")
	}
}

// TestImagePreview pins the transcoded media source's image call: the
// pre-generated preview (GET /assets/{id}/thumbnail?size=preview) is
// fetched with the API key, its bytes and content type come back, and an
// empty preview is an error (the route degrades to the original path).
func TestImagePreview(t *testing.T) {
	var gotKey, gotQuery string
	preview := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-Api-Key")
		gotQuery = r.URL.RawQuery
		if r.URL.Path != "/api/assets/img-7/thumbnail" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		io.WriteString(w, "preview-jpeg:img-7")
	}))
	defer preview.Close()
	c := NewClient(preview.URL, "k")

	ct, data, err := c.ImagePreview(context.Background(), "img-7")
	if err != nil {
		t.Fatalf("ImagePreview: %v", err)
	}
	if ct != "image/jpeg" {
		t.Errorf("content type = %q, want image/jpeg", ct)
	}
	if string(data) != "preview-jpeg:img-7" {
		t.Errorf("bytes = %q, want the preview body", data)
	}
	if gotKey != "k" {
		t.Errorf("the request's api key header = %q, want the client's key", gotKey)
	}
	if gotQuery != "size=preview" {
		t.Errorf("the preview's size query = %q, want size=preview", gotQuery)
	}

	// An empty preview is an honest error (the generation pending): the
	// route degrades to the original path rather than serving nothing.
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
	}))
	defer empty.Close()
	if _, _, err := NewClient(empty.URL, "").ImagePreview(context.Background(), "img-8"); err == nil {
		t.Error("an empty preview must be an error")
	}
}

// TestOpenPlayback pins the transcoded media source's video call: the
// pre-generated playback MP4 (GET /assets/{id}/video/playback) streams
// through with the API key and the caller's Range header — a whole-file
// fetch is 200 with the declared length, a satisfiable range is 206 with
// the slice and the server's Content-Range, an unsatisfiable range is
// the protocol's 416 (not an error), and a missing file is an error
// (the route degrades to the original path).
func TestOpenPlayback(t *testing.T) {
	body := "playback-mp4:" + strings.Repeat("v", 64)
	var gotKey, gotRange string
	playback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-Api-Key")
		gotRange = r.Header.Get("Range")
		if r.URL.Path != "/api/assets/vid-9/video/playback" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		if rng := r.Header.Get("Range"); rng != "" {
			spec := strings.TrimPrefix(rng, "bytes=")
			if i := strings.IndexByte(spec, '-'); i > 0 {
				lo, _ := strconv.Atoi(spec[:i])
				hi := spec[i+1:]
				var end int
				if hi == "" {
					end = len(body)
				} else {
					end, _ = strconv.Atoi(hi)
					end++
				}
				if lo >= len(body) {
					w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(body)))
					w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
					return
				}
				if end > len(body) {
					end = len(body)
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", lo, end-1, len(body)))
				w.Header().Set("Content-Length", strconv.Itoa(end-lo))
				w.WriteHeader(http.StatusPartialContent)
				io.WriteString(w, body[lo:end])
				return
			}
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		io.WriteString(w, body)
	}))
	defer playback.Close()
	c := NewClient(playback.URL, "k")

	// Whole-file fetch: 200, the declared length, the full body.
	status, ct, length, _, bd, err := c.OpenPlayback(context.Background(), "vid-9", "")
	if err != nil {
		t.Fatalf("OpenPlayback (whole): %v", err)
	}
	bd.Close()
	if status != http.StatusOK || ct != "video/mp4" || length != int64(len(body)) {
		t.Errorf("whole = status %d ct %q length %d, want 200 video/mp4 %d", status, ct, length, len(body))
	}
	if gotKey != "k" {
		t.Errorf("the request's api key header = %q, want the client's key", gotKey)
	}

	// A satisfiable range: 206 with the slice and the server's
	// Content-Range (the Range header rides upstream).
	status, ct, length, cr, bd, err := c.OpenPlayback(context.Background(), "vid-9", "bytes=0-9")
	if err != nil {
		t.Fatalf("OpenPlayback (range): %v", err)
	}
	data, _ := io.ReadAll(bd)
	bd.Close()
	if status != http.StatusPartialContent || ct != "video/mp4" {
		t.Errorf("range = status %d ct %q, want 206 video/mp4", status, ct)
	}
	if length != 10 || string(data) != body[:10] {
		t.Errorf("range = length %d bytes %q, want the 10-byte slice", length, data)
	}
	if cr != fmt.Sprintf("bytes 0-9/%d", len(body)) {
		t.Errorf("content-range = %q, want the server's", cr)
	}
	if gotRange != "bytes=0-9" {
		t.Errorf("the upstream's Range header = %q, want the caller's forwarded", gotRange)
	}

	// An unsatisfiable range: the protocol's 416, not an error.
	status416, _, _, cr416, bd416, err := c.OpenPlayback(context.Background(), "vid-9", "bytes=99999-")
	if err != nil {
		t.Fatalf("OpenPlayback (416): %v (a 416 is a protocol answer, not a failure)", err)
	}
	if bd416 != nil {
		bd416.Close()
	}
	if status416 != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("416 = status %d, want 416", status416)
	}
	if cr416 == "" {
		t.Errorf("416 without the server's Content-Range")
	}

	// A missing file: an error (the route degrades to the original path).
	if _, _, _, _, _, err := NewClient(httptest.NewServer(http.NotFoundHandler()).URL, "k").OpenPlayback(context.Background(), "nope", ""); err == nil {
		t.Error("a missing playback file must be an error")
	}
}

// TestOpenPlaybackBodySurvivesTheCallReturning is the regression for a
// transfer whose deadline cancelled at the call's return: the body the
// caller streams AFTER OpenPlayback returns must stay alive until it is
// closed (the deadline bounds the whole stream, not the call) — a
// delayed server write after the headers proves the read survives the
// return.
func TestOpenPlaybackBodySurvivesTheCallReturning(t *testing.T) {
	body := strings.Repeat("v", 1<<20) // 1 MiB: bigger than the transport's header buffer
	start := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Write([]byte(body[:1024]))
		w.(http.Flusher).Flush()
		<-start                            // the caller's OpenPlayback has returned (and would have cancelled)
		time.Sleep(200 * time.Millisecond) // the remainder arrives after the return
		w.Write([]byte(body[1024:]))
	}))
	defer server.Close()
	c := NewClient(server.URL, "k")

	status, _, length, _, bd, err := c.OpenPlayback(context.Background(), "slow", "")
	if err != nil {
		t.Fatalf("OpenPlayback: %v", err)
	}
	close(start) // now the caller streams the body (after the return)
	data, err := io.ReadAll(bd)
	bd.Close()
	if err != nil {
		t.Fatalf("read the body after the call returned: %v (the transfer's deadline must not cancel at the return)", err)
	}
	if status != http.StatusOK || length != int64(len(body)) || len(data) != len(body) {
		t.Errorf("body = status %d length %d read %d, want the full 1 MiB", status, length, len(data))
	}
}
