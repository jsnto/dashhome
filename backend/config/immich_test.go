package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Immich module's settings (board.immich): the server address is a
// pure settings value (empty = the module is unconfigured), the source
// is "all" or "album", and the section repairs freehand edits the way
// the other board sections do.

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

	if err := cfg.SetImmich(ImmichSettings{
		URL: "  http://immich.local:2283  ", Source: ImmichSourceAll,
		IntervalSeconds: 8, Shuffle: true,
	}); err != nil {
		t.Fatalf("SetImmich: %v", err)
	}
	s := cfg.ImmichSettings()
	if s.URL != "http://immich.local:2283" || s.Source != ImmichSourceAll ||
		s.IntervalSeconds != 8 || !s.Shuffle {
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
		AlbumID: "album-1", IntervalSeconds: 15, Shuffle: false,
	}); err != nil {
		t.Fatalf("SetImmich (album): %v", err)
	}
	s = cfg.ImmichSettings()
	if s.Source != ImmichSourceAlbum || s.AlbumID != "album-1" ||
		s.IntervalSeconds != 15 || s.Shuffle {
		t.Errorf("ImmichSettings (album) = %+v", s)
	}

	// An empty address clears the module back to unconfigured (a save is a
	// complete statement, so the other fields persist as provided).
	if err := cfg.SetImmich(ImmichSettings{
		Source: ImmichSourceAll, IntervalSeconds: 10, Shuffle: true,
	}); err != nil {
		t.Fatalf("SetImmich (clear address): %v", err)
	}
	if cfg.ImmichConfigured() {
		t.Error("ImmichConfigured = true after clearing the address")
	}
	s = cfg.ImmichSettings()
	if s.URL != "" || s.Source != ImmichSourceAll || s.IntervalSeconds != 10 || !s.Shuffle {
		t.Errorf("ImmichSettings (after clear) = %+v, want the saved section", s)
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
	if stored.Immich == nil || stored.Immich.URL != "" || stored.Immich.Source != ImmichSourceAll {
		t.Errorf("board file immich after an unrelated save = %+v", stored.Immich)
	}

	// Validation: a bad source, an album source without an album id, an
	// out-of-bounds interval.
	if err := cfg.SetImmich(ImmichSettings{URL: "http://x", Source: "nope", IntervalSeconds: 8}); err == nil ||
		!strings.Contains(err.Error(), "immich.source") {
		t.Errorf("bad source: err = %v", err)
	}
	if err := cfg.SetImmich(ImmichSettings{URL: "http://x", Source: ImmichSourceAlbum, IntervalSeconds: 8}); err == nil ||
		!strings.Contains(err.Error(), "album_id") {
		t.Errorf("album without id: err = %v", err)
	}
	if err := cfg.SetImmich(ImmichSettings{URL: "http://x", Source: ImmichSourceAll, IntervalSeconds: ImmichIntervalMin - 1}); err == nil ||
		!strings.Contains(err.Error(), "interval_seconds") {
		t.Errorf("interval below the bound: err = %v", err)
	}
	if err := cfg.SetImmich(ImmichSettings{URL: "http://x", Source: ImmichSourceAll, IntervalSeconds: ImmichIntervalMax + 1}); err == nil ||
		!strings.Contains(err.Error(), "interval_seconds") {
		t.Errorf("interval above the bound: err = %v", err)
	}
}

func TestSetImmichNoBoardFile(t *testing.T) {
	cfg := &Config{Board: Board{}}
	if err := cfg.SetImmich(ImmichSettings{Source: ImmichSourceAll, IntervalSeconds: 8}); err != ErrNoBoardFile {
		t.Fatalf("err = %v, want ErrNoBoardFile", err)
	}
}

// TestImmichSettingsRepair pins the freehand-board-file repair: a stored
// section with junk values repairs to a valid setting (a bad source
// repairs to "all", an out-of-range interval to the default, the album
// ID is kept only for the album source), and an absent section repairs to
// the defaults (the module is unconfigured).
func TestImmichSettingsRepair(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	content := `{"immich": {"url": "  http://x  ", "source": "bogus", "album_id": "a1", "interval_seconds": 99999, "shuffle": false}}`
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
	if s.AlbumID != "" {
		t.Errorf("album_id = %q, want empty (the source repaired away from the album source)", s.AlbumID)
	}
	if s.IntervalSeconds != ImmichIntervalDefault {
		t.Errorf("interval_seconds = %d, want %d (repaired)", s.IntervalSeconds, ImmichIntervalDefault)
	}
	if s.Shuffle {
		t.Error("shuffle = true, want false (the stored value)")
	}
	if cfg.ImmichConfigured() == false {
		t.Error("ImmichConfigured = false, want true (the address is set)")
	}

	// An absent section repairs to the defaults (unconfigured).
	cfg2 := &Config{Board: Board{}}
	d := cfg2.ImmichSettings()
	if d.URL != "" || d.Source != ImmichSourceAll || d.AlbumID != "" ||
		d.IntervalSeconds != ImmichIntervalDefault || !d.Shuffle {
		t.Errorf("defaults = %+v", d)
	}
	if cfg2.ImmichConfigured() {
		t.Error("ImmichConfigured = true, want false (no section)")
	}
}
