package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func boardFileFor(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "dashhome.json")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func rawDo(r *gin.Engine, method, path, rawBody string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(rawBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// modulesEqual reports whether got decodes to the same JSON value as want
// (the API's encoder compacts the stored raw message, so the bytes in a
// response are not expected to match the saved bytes).
func modulesEqual(t *testing.T, got json.RawMessage, want string) bool {
	t.Helper()
	var a, b map[string]any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Errorf("modules %s does not decode as a JSON object: %v", got, err)
		return false
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("want %s does not decode: %v", want, err)
		return false
	}
	aj, _ := json.Marshal(a)
	bj, _ := json.Marshal(b)
	return bytes.Equal(aj, bj)
}

// errorCode decodes the API's error field from a response body.
func errorCode(t *testing.T, body string) string {
	t.Helper()
	var resp struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode error body %s: %v", body, err)
	}
	return resp.Error
}

// TestPutConfigModules pins the opaque module-state save: a JSON object is
// stored verbatim and echoed back in the board, a non-object is refused
// with 400 bad_modules, a malformed body with 400 bad_request, and a
// missing board file path with 503 no_board_file.
func TestPutConfigModules(t *testing.T) {
	file := boardFileFor(t, `{"refresh_seconds": 30}`)
	cfg := cfgFor(t)
	cfg.BoardFile = file
	cfg.Board.RefreshSeconds = 30
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	// Object: stored and echoed back.
	w := rawDo(r, "PUT", "/api/config/modules", `{"calendar": {"enabled": true}}`)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Board struct {
			Modules json.RawMessage `json:"modules"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if !modulesEqual(t, resp.Board.Modules, `{"calendar": {"enabled": true}}`) {
		t.Errorf("board.modules = %s", resp.Board.Modules)
	}

	// The saved section must survive a later, unrelated save (the data
	// carry-over requirement).
	w = do(r, "PUT", "/api/config/refresh", map[string]any{"refresh_seconds": 60}, nil)
	if w.Code != 200 {
		t.Fatalf("refresh code = %d: %s", w.Code, w.Body.String())
	}
	w = do(r, "GET", "/api/config", nil, nil)
	var cfgResp struct {
		Board struct {
			Modules json.RawMessage `json:"modules"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&cfgResp); err != nil {
		t.Fatal(err)
	}
	if !modulesEqual(t, cfgResp.Board.Modules, `{"calendar": {"enabled": true}}`) {
		t.Errorf("modules lost after an unrelated save: %s", cfgResp.Board.Modules)
	}

	// Non-object: refused.
	w = rawDo(r, "PUT", "/api/config/modules", `["calendar"]`)
	if w.Code != 400 || errorCode(t, w.Body.String()) != "bad_modules" {
		t.Errorf("array body: code = %d, body = %s", w.Code, w.Body.String())
	}
	w = rawDo(r, "PUT", "/api/config/modules", `"calendar"`)
	if w.Code != 400 || errorCode(t, w.Body.String()) != "bad_modules" {
		t.Errorf("string body: code = %d, body = %s", w.Code, w.Body.String())
	}

	// Malformed: refused.
	w = rawDo(r, "PUT", "/api/config/modules", `{oops`)
	if w.Code != 400 || errorCode(t, w.Body.String()) != "bad_request" {
		t.Errorf("malformed body: code = %d, body = %s", w.Code, w.Body.String())
	}

	// No board file path: 503 no_board_file.
	cfg2 := cfgFor(t)
	cfg2.BoardFile = ""
	r2 := newServer(t, cfg2, nil, nil, nil, nil, nil, nil)
	w = rawDo(r2, "PUT", "/api/config/modules", `{}`)
	if w.Code != 503 || errorCode(t, w.Body.String()) != "no_board_file" {
		t.Errorf("no board file: code = %d, body = %s", w.Code, w.Body.String())
	}
}

// TestPutConfigCalendars pins the calendar-list save: the list is replaced
// (blank/duplicate IDs dropped, first occurrence wins), an empty list is
// accepted (all calendars), a blank ID is refused, and the other board
// fields survive.
func TestPutConfigCalendars(t *testing.T) {
	file := boardFileFor(t, `{"calendars": [{"id": "old@example.com", "label": "Old"}], "refresh_seconds": 30}`)
	cfg := cfgFor(t)
	cfg.BoardFile = file
	cfg.Board.RefreshSeconds = 30
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "PUT", "/api/config/calendars", map[string]any{
		"calendars": []map[string]any{
			{"id": "a@example.com", "label": "A"},
			{"id": "a@example.com", "label": "Duplicate"},
			{"id": "b@example.com"},
		},
	}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Board struct {
			Calendars        []struct {
				ID    string `json:"id"`
				Label string `json:"label"`
			} `json:"calendars"`
			RefreshSeconds int `json:"refresh_seconds"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Board.Calendars) != 2 || resp.Board.Calendars[0].ID != "a@example.com" ||
		resp.Board.Calendars[0].Label != "A" || resp.Board.Calendars[1].ID != "b@example.com" {
		t.Errorf("board.calendars = %+v", resp.Board.Calendars)
	}
	if resp.Board.RefreshSeconds != 30 {
		t.Errorf("refresh_seconds = %d, want 30 (untouched)", resp.Board.RefreshSeconds)
	}

	// Empty list: accepted (restores "all calendars").
	w = do(r, "PUT", "/api/config/calendars", map[string]any{"calendars": []map[string]any{}}, nil)
	if w.Code != 200 {
		t.Fatalf("empty list code = %d: %s", w.Code, w.Body.String())
	}
	var emptyResp struct {
		Board struct {
			Calendars []struct {
				ID string `json:"id"`
			} `json:"calendars"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&emptyResp); err != nil {
		t.Fatal(err)
	}
	if len(emptyResp.Board.Calendars) != 0 {
		t.Errorf("board.calendars after empty save = %+v, want empty", emptyResp.Board.Calendars)
	}

	// A blank ID is refused with 400.
	w = do(r, "PUT", "/api/config/calendars", map[string]any{
		"calendars": []map[string]any{{"id": "   "}},
	}, nil)
	if w.Code != 400 || errorCode(t, w.Body.String()) != "bad_calendars" {
		t.Errorf("blank id: code = %d, body = %s", w.Code, w.Body.String())
	}

	// A missing list is refused with 400 bad_request.
	w = do(r, "PUT", "/api/config/calendars", map[string]any{}, nil)
	if w.Code != 400 || errorCode(t, w.Body.String()) != "bad_request" {
		t.Errorf("missing list: code = %d, body = %s", w.Code, w.Body.String())
	}
}

// TestPutConfigHAAEmbed pins the embed-settings save: url_path and
// token_url are both required, an empty url_path normalizes to the
// default dashboard (null), and the other board fields survive.
func TestPutConfigHAAEmbed(t *testing.T) {
	file := boardFileFor(t, `{"refresh_seconds": 30}`)
	cfg := cfgFor(t)
	cfg.BoardFile = file
	cfg.Board.RefreshSeconds = 30
	r := newServer(t, cfg, nil, nil, nil, nil, nil, nil)

	w := do(r, "PUT", "/api/config/ha-embed", map[string]any{"url_path": "energy", "token_url": true}, nil)
	if w.Code != 200 {
		t.Fatalf("code = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Board struct {
			RefreshSeconds int    `json:"refresh_seconds"`
			HAEmbed        *struct {
				URLPath  *string `json:"url_path"`
				TokenURL bool    `json:"token_url"`
			} `json:"ha_embed"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Board.HAEmbed == nil || resp.Board.HAEmbed.URLPath == nil || *resp.Board.HAEmbed.URLPath != "energy" ||
		!resp.Board.HAEmbed.TokenURL {
		t.Errorf("board.ha_embed = %+v", resp.Board.HAEmbed)
	}
	if resp.Board.RefreshSeconds != 30 {
		t.Errorf("refresh_seconds = %d, want 30 (untouched)", resp.Board.RefreshSeconds)
	}

	// An explicit null url_path stores the default-dashboard setting.
	w = do(r, "PUT", "/api/config/ha-embed", map[string]any{"url_path": nil, "token_url": false}, nil)
	if w.Code != 200 {
		t.Fatalf("null url_path code = %d: %s", w.Code, w.Body.String())
	}
	var nullResp struct {
		Board struct {
			HAEmbed *struct {
				URLPath  *string `json:"url_path"`
				TokenURL bool    `json:"token_url"`
			} `json:"ha_embed"`
		} `json:"board"`
	}
	if err := json.NewDecoder(w.Body).Decode(&nullResp); err != nil {
		t.Fatal(err)
	}
	if nullResp.Board.HAEmbed == nil || nullResp.Board.HAEmbed.URLPath != nil || nullResp.Board.HAEmbed.TokenURL {
		t.Errorf("board.ha_embed after null url_path = %+v", nullResp.Board.HAEmbed)
	}

	// An empty url_path normalizes to the default dashboard (null).
	w = do(r, "PUT", "/api/config/ha-embed", map[string]any{"url_path": "", "token_url": false}, nil)
	if w.Code != 200 {
		t.Fatalf("empty url_path code = %d: %s", w.Code, w.Body.String())
	}

	// A missing field is refused with 400.
	w = do(r, "PUT", "/api/config/ha-embed", map[string]any{"url_path": "energy"}, nil)
	if w.Code != 400 || errorCode(t, w.Body.String()) != "bad_request" {
		t.Errorf("missing token_url: code = %d, body = %s", w.Code, w.Body.String())
	}

	// No board file path: 503 no_board_file.
	cfg2 := cfgFor(t)
	cfg2.BoardFile = ""
	r2 := newServer(t, cfg2, nil, nil, nil, nil, nil, nil)
	w = do(r2, "PUT", "/api/config/ha-embed", map[string]any{"url_path": nil, "token_url": false}, nil)
	if w.Code != 503 || errorCode(t, w.Body.String()) != "no_board_file" {
		t.Errorf("no board file: code = %d, body = %s", w.Code, w.Body.String())
	}
}
