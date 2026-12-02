package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The board file's modules section is opaque to the backend: it must load,
// round-trip every board-file write byte-for-byte, and coexist with the
// legacy sections (the data carry-over requirement).

const modulesSection = `{"calendar":{"enabled":true,"widgets":{"events":true}},"home_assistant":{"enabled":true,"widgets":{"tiles":true}},"hermes":{"enabled":false,"widgets":{"chat":false}}}`

// TestModulesPassthroughAcrossWrites pins the carry-over contract: a board
// file with a modules section and every legacy field survives a save
// through an unrelated endpoint (refresh_seconds) with the modules
// section semantically intact and the legacy fields preserved. (The write
// re-indents the whole file, so the comparison is on the JSON value, not
// the bytes.)
func TestModulesPassthroughAcrossWrites(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	content := `{
  "ha_entities": ["climate.thermo"],
  "ha_labels": {"climate.thermo": "Living heat"},
  "calendars": [{"id": "c1@example.com", "label": "Family"}],
  "refresh_seconds": 30,
  "grid": {"cols": 12, "rows": 12},
  "ha_embed": {"url_path": "energy", "token_url": false},
  "views": {"order": ["calendar","chat","home","push","ha-1"], "hidden": ["push"], "calendar_mode": "month",
             "sizes": {"calendar": "m"}, "geometry": {"home": {"x": 1, "y": 2, "w": 3, "h": 2}},
             "ha_tiles": [{"id": "ha-1", "entity": "light.kitchen", "kind": "button"}]},
  "modules": ` + modulesSection + `
}`
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !modulesSemanticEqual(t, cfg.Board.Modules, modulesSection) {
		t.Fatalf("loaded modules = %s, want %s (semantically equal)", cfg.Board.Modules, modulesSection)
	}

	// A save through an unrelated endpoint must preserve the section.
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
	if !modulesSemanticEqual(t, stored.Modules, modulesSection) {
		t.Errorf("board file modules after SetRefreshSeconds = %s, want %s", stored.Modules, modulesSection)
	}
	if len(stored.HAEntityIDs) != 1 || stored.HAEntityIDs[0] != "climate.thermo" ||
		stored.HALabels["climate.thermo"] != "Living heat" {
		t.Errorf("board file lost ha_entities/ha_labels after SetRefreshSeconds: %+v", stored)
	}
	if stored.HAEmbed == nil || stored.HAEmbed.URLPath == nil || *stored.HAEmbed.URLPath != "energy" {
		t.Errorf("board file lost ha_embed after SetRefreshSeconds: %+v", stored.HAEmbed)
	}
	if stored.Views == nil ||
		stored.Views.CalendarMode != "month" ||
		!containsString(stored.Views.Order, "push") ||
		!containsString(stored.Views.Hidden, "push") ||
		len(stored.Views.HATiles) != 1 || stored.Views.HATiles[0].ID != "ha-1" ||
		stored.Views.HATiles[0].Entity != "light.kitchen" || stored.Views.HATiles[0].Kind != "button" {
		t.Errorf("board file lost views after SetRefreshSeconds: %+v", stored.Views)
	}
	if stored.RefreshSeconds != 60 {
		t.Errorf("refresh_seconds = %d, want 60 (saved): %s", stored.RefreshSeconds, data)
	}

	// And a fresh load sees the same section.
	cfg2, err := Load()
	if err != nil {
		t.Fatalf("Load (after write): %v", err)
	}
	if !modulesSemanticEqual(t, cfg2.Board.Modules, modulesSection) {
		t.Fatalf("reloaded modules = %s", cfg2.Board.Modules)
	}
}

// containsString reports whether list contains s.
func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// modulesSemanticEqual reports whether raw and want decode to the same
// JSON value (the write path re-indents the board file, so the stored
// bytes are not expected to match the source's bytes).
func modulesSemanticEqual(t *testing.T, raw json.RawMessage, want string) bool {
	t.Helper()
	var a, b map[string]any
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Errorf("modules %s does not decode as a JSON object: %v", raw, err)
		return false
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("test fixture %s does not decode: %v", want, err)
	}
	aj, _ := json.Marshal(a)
	bj, _ := json.Marshal(b)
	return bytes.Equal(aj, bj)
}

// TestSetModules pins the explicit save path: the section is stored
// verbatim (the in-memory copy is decoupled from the caller's buffer), the
// other board fields keep their values, and a missing board file path is
// ErrNoBoardFile.
func TestSetModules(t *testing.T) {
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

	raw := json.RawMessage(`{"calendar": {"enabled": true}}`)
	if err := cfg.SetModules(raw); err != nil {
		t.Fatalf("SetModules: %v", err)
	}
	if got := cfg.Board.Modules; !bytes.Equal(got, raw) {
		t.Errorf("stored modules = %s, want %s", got, raw)
	}
	// The stored copy must not alias the caller's buffer.
	raw[0] = 'x'
	if got := cfg.Board.Modules; !bytes.Equal(got, []byte(`{"calendar": {"enabled": true}}`)) {
		t.Errorf("stored modules aliased the caller's buffer: %s", got)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var stored Board
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("board file no longer parses: %v\n%s", err, data)
	}
	if !modulesSemanticEqual(t, stored.Modules, `{"calendar": {"enabled": true}}`) {
		t.Errorf("board file modules after SetModules = %s", stored.Modules)
	}
	if stored.RefreshSeconds != 30 {
		t.Errorf("refresh_seconds = %d, want 30 (untouched): %s", stored.RefreshSeconds, data)
	}

	// Replacing the section overwrites it wholesale.
	if err := cfg.SetModules(json.RawMessage(`{"hermes": {"enabled": false}}`)); err != nil {
		t.Fatalf("SetModules (replace): %v", err)
	}
	if got := cfg.Board.Modules; !bytes.Equal(got, []byte(`{"hermes": {"enabled": false}}`)) {
		t.Errorf("replaced modules = %s", got)
	}
}

func TestSetModulesNoBoardFile(t *testing.T) {
	cfg := &Config{Board: Board{}}
	if err := cfg.SetModules(json.RawMessage(`{}`)); err != ErrNoBoardFile {
		t.Fatalf("err = %v, want ErrNoBoardFile", err)
	}
}

// TestSetCalendars pins the calendar-list save: the list is replaced,
// blank and duplicate IDs are dropped (first occurrence wins), an empty
// list restores "all calendars", and the other board fields survive.
func TestSetCalendars(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "dashhome.json")
	if err := os.WriteFile(file, []byte(`{"calendars": [{"id": "old@example.com", "label": "Old"}], "refresh_seconds": 30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", file)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if err := cfg.SetCalendars([]CalendarRef{
		{ID: "a@example.com", Label: "A"},
		{ID: "a@example.com", Label: "A duplicate"},
		{ID: "  "},
		{ID: "b@example.com"},
	}); err != nil {
		t.Fatalf("SetCalendars: %v", err)
	}
	got := cfg.CalendarFilter()
	if len(got) != 2 || got[0] != "a@example.com" || got[1] != "b@example.com" {
		t.Errorf("CalendarFilter = %v", got)
	}
	if cfg.RefreshSeconds() != 30 {
		t.Errorf("RefreshSeconds = %d, want 30 (untouched)", cfg.RefreshSeconds())
	}

	// An empty list restores the "all calendars" state (nil filter).
	if err := cfg.SetCalendars(nil); err != nil {
		t.Fatalf("SetCalendars (empty): %v", err)
	}
	if got := cfg.CalendarFilter(); got != nil {
		t.Errorf("CalendarFilter after empty save = %v, want nil (all)", got)
	}
}

// TestSetHAEmbed pins the embed-settings save: a full section is stored
// (an empty url_path is normalized to the default dashboard, i.e. nil), a
// nil embed clears the section, and the other board fields survive.
func TestSetHAEmbed(t *testing.T) {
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

	path := "energy"
	if err := cfg.SetHAEmbed(&HAEmbed{URLPath: &path, TokenURL: true}); err != nil {
		t.Fatalf("SetHAEmbed: %v", err)
	}
	e := cfg.HAEmbed()
	if e == nil || e.URLPath == nil || *e.URLPath != "energy" || !e.TokenURL {
		t.Errorf("HAEmbed = %+v", e)
	}
	if cfg.RefreshSeconds() != 30 {
		t.Errorf("RefreshSeconds = %d, want 30 (untouched)", cfg.RefreshSeconds())
	}

	// An empty path normalizes to the default dashboard (nil URLPath).
	empty := ""
	if err := cfg.SetHAEmbed(&HAEmbed{URLPath: &empty, TokenURL: false}); err != nil {
		t.Fatalf("SetHAEmbed (empty path): %v", err)
	}
	e = cfg.HAEmbed()
	if e == nil || e.URLPath != nil || e.TokenURL {
		t.Errorf("HAEmbed (empty path) = %+v, want {URLPath:<nil> TokenURL:false}", e)
	}

	// Clearing stores no section at all.
	if err := cfg.SetHAEmbed(nil); err != nil {
		t.Fatalf("SetHAEmbed (clear): %v", err)
	}
	if e := cfg.HAEmbed(); e != nil {
		t.Errorf("HAEmbed after clear = %+v, want nil", e)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var stored Board
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("board file no longer parses: %v\n%s", err, data)
	}
	if stored.HAEmbed != nil {
		t.Errorf("board file kept ha_embed after clearing: %+v", stored.HAEmbed)
	}
}
