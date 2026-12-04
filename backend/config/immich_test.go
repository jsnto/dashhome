package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Immich module's settings (board.immich): the server address (an
// empty address resolves to the home-lab default, ImmichDefaultURL), the
// optional API key, the source is "all" or "album", and the section
// repairs freehand edits the way the other board sections do.

// strPtr returns a pointer to s (the Immich API key's field is a pointer:
// nil = the stored key is kept on save).
func strPtr(s string) *string { return &s }

// TestSetImmich pins the settings save: a full section is stored (values
// trimmed, the other board fields survive), validation errors (bad
// source, an album source without an album id, an out-of-bounds
// interval), and a missing board file path (ErrNoBoardFile).
func TestSetImmich(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"refresh_seconds": 30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	key := "  key-1  "
	if err := cfg.SetImmich(ImmichSettings{
		URL: "  http://immich.local:2283  ", Source: ImmichSourceAll,
		MediaSource: ImmichMediaSourceOriginal, IntervalSeconds: 8, Shuffle: true, APIKey: &key,
	}); err != nil {
		t.Fatalf("SetImmich: %v", err)
	}
	s := cfg.ImmichSettings()
	if s.URL != "http://immich.local:2283" || s.Source != ImmichSourceAll ||
		s.MediaSource != ImmichMediaSourceOriginal ||
		s.IntervalSeconds != 8 || !s.Shuffle || s.APIKey == nil || *s.APIKey != "key-1" {
		t.Errorf("ImmichSettings = %+v", s)
	}
	if !cfg.ImmichConfigured() {
		t.Error("ImmichConfigured = false, want true")
	}
	if cfg.RefreshSeconds() != 30 {
		t.Errorf("refresh_seconds = %d, want 30 (untouched)", cfg.RefreshSeconds())
	}

	// The album source (and shuffle off) round-trips.
	if err := cfg.SetImmich(ImmichSettings{
		URL: "http://immich.local:2283", Source: ImmichSourceAlbum,
		AlbumID: "album-1", MediaSource: ImmichMediaSourceTranscoded, IntervalSeconds: 15, Shuffle: false,
	}); err != nil {
		t.Fatalf("SetImmich (album): %v", err)
	}
	s = cfg.ImmichSettings()
	if s.Source != ImmichSourceAlbum || s.AlbumID != "album-1" ||
		s.MediaSource != ImmichMediaSourceTranscoded ||
		s.IntervalSeconds != 15 || s.Shuffle {
		t.Errorf("ImmichSettings (album) = %+v", s)
	}

	// An empty address resolves back to the home-lab default (a save is a
	// complete statement of the section, the key excepted: an omitted key
	// keeps the stored one).
	if err := cfg.SetImmich(ImmichSettings{
		Source: ImmichSourceAll, MediaSource: ImmichMediaSourceOriginal, IntervalSeconds: 10, Shuffle: true,
	}); err != nil {
		t.Fatalf("SetImmich (clear address): %v", err)
	}
	if !cfg.ImmichConfigured() {
		t.Error("ImmichConfigured = false after clearing the address, want true (the default applies)")
	}
	s = cfg.ImmichSettings()
	if s.URL != ImmichDefaultURL || s.Source != ImmichSourceAll || s.IntervalSeconds != 10 || !s.Shuffle ||
		s.MediaSource != ImmichMediaSourceOriginal || s.APIKey == nil || *s.APIKey != "key-1" {
		t.Errorf("ImmichSettings (after clear) = %+v, want the saved section (default address, key kept)", s)
	}

	// A present empty key clears the stored one.
	if err := cfg.SetImmich(ImmichSettings{
		Source: ImmichSourceAll, MediaSource: ImmichMediaSourceTranscoded, IntervalSeconds: 10, Shuffle: true, APIKey: strPtr(""),
	}); err != nil {
		t.Fatalf("SetImmich (clear key): %v", err)
	}
	if got := cfg.ImmichSettings(); got.APIKey != nil {
		t.Errorf("api_key = %q after the clear, want unset", *got.APIKey)
	}
	if got := cfg.ImmichSettings(); got.MediaSource != ImmichMediaSourceTranscoded {
		t.Errorf("media_source = %q after the clear-key save, want the saved transcoded", got.MediaSource)
	}

	// The saved section persists across an unrelated save.
	if err := cfg.SetRefreshSeconds(60); err != nil {
		t.Fatalf("SetRefreshSeconds: %v", err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var stored Board
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("board file no longer parses: %v\n%s", err, data)
	}
	if stored.Immich == nil || stored.Immich.URL != ImmichDefaultURL || stored.Immich.Source != ImmichSourceAll ||
		stored.Immich.MediaSource != ImmichMediaSourceTranscoded {
		t.Errorf("board file immich after an unrelated save = %+v", stored.Immich)
	}

	// Validation: a bad source, a bad media source, an album source
	// without an album id, an out-of-bounds interval.
	if err := cfg.SetImmich(ImmichSettings{URL: "http://x", Source: "nope", MediaSource: ImmichMediaSourceTranscoded, IntervalSeconds: 8}); err == nil ||
		!strings.Contains(err.Error(), "immich.source") {
		t.Errorf("bad source: err = %v", err)
	}
	if err := cfg.SetImmich(ImmichSettings{URL: "http://x", Source: ImmichSourceAll, MediaSource: "nope", IntervalSeconds: 8}); err == nil ||
		!strings.Contains(err.Error(), "immich.media_source") {
		t.Errorf("bad media source: err = %v", err)
	}
	if err := cfg.SetImmich(ImmichSettings{URL: "http://x", Source: ImmichSourceAlbum, MediaSource: ImmichMediaSourceTranscoded, IntervalSeconds: 8}); err == nil ||
		!strings.Contains(err.Error(), "album_id") {
		t.Errorf("album without id: err = %v", err)
	}
	if err := cfg.SetImmich(ImmichSettings{URL: "http://x", Source: ImmichSourceAll, MediaSource: ImmichMediaSourceTranscoded, IntervalSeconds: ImmichIntervalMin - 1}); err == nil ||
		!strings.Contains(err.Error(), "interval_seconds") {
		t.Errorf("interval below the bound: err = %v", err)
	}
	if err := cfg.SetImmich(ImmichSettings{URL: "http://x", Source: ImmichSourceAll, MediaSource: ImmichMediaSourceTranscoded, IntervalSeconds: ImmichIntervalMax + 1}); err == nil ||
		!strings.Contains(err.Error(), "interval_seconds") {
		t.Errorf("interval above the bound: err = %v", err)
	}
}

func TestSetImmichNoBoardFile(t *testing.T) {
	cfg := &Config{Board: Board{}}
	if err := cfg.SetImmich(ImmichSettings{Source: ImmichSourceAll, MediaSource: ImmichMediaSourceTranscoded, IntervalSeconds: 8}); err != ErrNoBoardFile {
		t.Fatalf("err = %v, want ErrNoBoardFile", err)
	}
}

// TestImmichSettingsRepair pins the freehand-board-file repair: a stored
// section with junk values repairs to a valid setting (a bad source
// repairs to "all", a bad media source to the default transcoded, an
// out-of-range interval to the default, the album ID is kept only for
// the album source, the API key trimmed), an absent section repairs to
// the defaults (the home-lab default address, all photos and videos,
// transcoded media, eight seconds, shuffle on, videos on), and an empty
// stored address repairs to the default.
func TestImmichSettingsRepair(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	content := `{"immich": {"url": "  http://x  ", "api_key": "  k  ", "source": "bogus", "album_id": "a1", "media_source": "bogus", "interval_seconds": 99999, "shuffle": false}}`
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	s := cfg.ImmichSettings()
	if s.URL != "http://x" {
		t.Errorf("url = %q, want %q (trimmed)", s.URL, "http://x")
	}
	if s.Source != ImmichSourceAll {
		t.Errorf("source = %q, want %q (repaired)", s.Source, ImmichSourceAll)
	}
	if s.MediaSource != ImmichMediaSourceTranscoded {
		t.Errorf("media_source = %q, want %q (repaired to the default)", s.MediaSource, ImmichMediaSourceTranscoded)
	}
	if s.AlbumID != "" {
		t.Errorf("album_id = %q, want empty (the source repaired away from the album source)", s.AlbumID)
	}
	if s.IntervalSeconds != ImmichIntervalDefault {
		t.Errorf("interval_seconds = %d, want %d (repaired)", s.IntervalSeconds, ImmichIntervalDefault)
	}
	if s.Shuffle {
		t.Error("shuffle = true, want false (the stored value)")
	}
	if s.APIKey == nil || *s.APIKey != "k" {
		t.Errorf("api_key = %+v, want %q (trimmed)", s.APIKey, "k")
	}
	if cfg.ImmichConfigured() == false {
		t.Error("ImmichConfigured = false, want true (the address is set)")
	}

	// An absent section repairs to the defaults (the home-lab default
	// address applies: the module is configured out of the box; the
	// media source defaults to the server's pre-generated versions).
	cfg2 := &Config{Board: Board{}}
	d := cfg2.ImmichSettings()
	if d.URL != ImmichDefaultURL || d.Source != ImmichSourceAll || d.AlbumID != "" ||
		d.MediaSource != ImmichMediaSourceTranscoded ||
		d.IntervalSeconds != ImmichIntervalDefault || !d.Shuffle {
		t.Errorf("defaults = %+v", d)
	}
	if !cfg2.ImmichConfigured() {
		t.Error("ImmichConfigured = false, want true (the default address applies)")
	}

	// A stored original media source is kept (a deliberate pick, like a
	// deliberate videos off).
	cfg5 := &Config{Board: Board{Immich: &ImmichSettings{URL: "http://x", MediaSource: ImmichMediaSourceOriginal, IntervalSeconds: 8}}}
	if got := cfg5.ImmichSettings(); got.MediaSource != ImmichMediaSourceOriginal {
		t.Errorf("media_source = %q, want the stored original", got.MediaSource)
	}

	// An empty stored address repairs to the default (the settings UI's
	// "use the home-lab server" value).
	cfg3 := &Config{Board: Board{Immich: &ImmichSettings{URL: "   "}}}
	if got := cfg3.ImmichSettings(); got.URL != ImmichDefaultURL {
		t.Errorf("url = %q, want the default %q (the stored address is blank)", got.URL, ImmichDefaultURL)
	}

	// An album source without its album id repairs to all (the save path
	// rejects the combo; the freehand surface repairs it).
	cfg4 := &Config{Board: Board{Immich: &ImmichSettings{URL: "http://y", Source: ImmichSourceAlbum, IntervalSeconds: 8}}}
	if got := cfg4.ImmichSettings(); got.Source != ImmichSourceAll || got.AlbumID != "" {
		t.Errorf("album without id = %+v, want the source repaired to all", got)
	}
}
