package ha

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	websocket "nhooyr.io/websocket"
)

// --- fake Home Assistant WebSocket server ---------------------------------

type fakeCalls struct {
	mu       sync.Mutex
	Auth     int
	Commands []string
}

func (f *fakeCalls) commandCount(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.Commands {
		if c == name {
			n++
		}
	}
	return n
}

// fakeHAWS speaks just enough of the Home Assistant WebSocket API for the
// DashClient: auth_required -> auth -> auth_ok, then result replies for the
// dashboard commands of the given style, with failed results carrying the
// protocol's `error: {code, message}` object. A presentation of rejectToken
// is answered with auth_invalid without failing the test (for auth-error
// coverage); any other token mismatch is a test bug. `errorCommand` (if set)
// answers success=false with the not_found error and `errorMessage`.
func fakeHAWS(t *testing.T, style commandStyle, token, rejectToken string, errorCommand, errorMessage string) (string, *fakeCalls) {
	t.Helper()
	calls := &fakeCalls{}
	list := json.RawMessage(`[
		{"id":"default","url_path":null,"title":"My Home","icon":null,"require_admin":false,"show_in_sidebar":true,"mode":"storage"},
		{"id":"energy","url_path":"energy","title":"Energy","icon":"mdi:flash","require_admin":true,"show_in_sidebar":true,"mode":"yaml","filename":"energy.yaml"}
	]`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websocket" {
			http.NotFound(w, r)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		bctx := context.Background()
		send := func(v any) {
			b, err := json.Marshal(v)
			if err == nil {
				if err := conn.Write(bctx, websocket.MessageText, b); err != nil {
					t.Errorf("write: %v", err)
				}
			}
		}
		read := func(v any) error {
			for {
				mt, b, err := conn.Read(bctx)
				if err != nil {
					return err
				}
				if mt != websocket.MessageText {
					continue
				}
				return json.Unmarshal(b, v)
			}
		}

		send(map[string]string{"type": "auth_required"})
		var auth struct {
			Type        string `json:"type"`
			AccessToken string `json:"access_token"`
		}
		if err := read(&auth); err != nil {
			t.Errorf("read auth: %v", err)
			return
		}
		calls.mu.Lock()
		calls.Auth++
		calls.mu.Unlock()
		if auth.Type != "auth" {
			t.Errorf("first client message = %+v", auth)
		}
		if token != "" && auth.AccessToken != token && auth.AccessToken != rejectToken {
			t.Errorf("access_token = %q, want %q", auth.AccessToken, token)
		}
		if auth.AccessToken != token {
			send(map[string]string{"type": "auth_invalid"})
			return
		}
		send(map[string]any{"type": "auth_ok", "ha_version": "2026.1.0"})

		for {
			var cmd struct {
				ID   json.Number `json:"id"`
				Type string      `json:"type"`
			}
			if err := read(&cmd); err != nil {
				return // client hung up
			}
			calls.mu.Lock()
			calls.Commands = append(calls.Commands, cmd.Type)
			calls.mu.Unlock()

			switch cmd.Type {
			case cmdListNew, cmdListOld:
				if style == styleLegacy && cmd.Type == cmdListNew {
					send(unknownCommand(cmd.ID))
					break
				}
				if cmd.Type == errorCommand {
					send(result(cmd.ID, false, nil, "not_found", errorMessage))
					break
				}
				send(result(cmd.ID, true, list, "", ""))
			default:
				send(unknownCommand(cmd.ID))
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, calls
}

func result(id json.Number, success bool, res json.RawMessage, code, message string) map[string]any {
	out := map[string]any{"id": id, "type": "result", "success": success}
	if res != nil {
		out["result"] = json.RawMessage(res)
	}
	if message != "" {
		out["error"] = map[string]string{"code": code, "message": message}
	}
	return out
}

func unknownCommand(id json.Number) map[string]any {
	return result(id, false, nil, "unknown_command", "Unknown command.")
}

// --- tests -----------------------------------------------------------------

func TestDashListDashboardsModern(t *testing.T) {
	base, calls := fakeHAWS(t, styleLovelace, "ha-tok", "", "", "")
	c := NewDashClient(base, "ha-tok")

	list, err := c.ListDashboards(context.Background(), false)
	if err != nil {
		t.Fatalf("ListDashboards: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("len = %d, want 2", len(list))
	}
	d0 := list[0]
	if d0.ID != "default" || d0.URLPath != nil || d0.Title != "My Home" || d0.Mode != "storage" || !d0.ShowInSidebar || d0.RequireAdmin {
		t.Errorf("default = %+v", d0)
	}
	d1 := list[1]
	if d1.ID != "energy" || d1.URLPath == nil || *d1.URLPath != "energy" || d1.Icon != "mdi:flash" || !d1.RequireAdmin || d1.Mode != "yaml" || d1.Filename != "energy.yaml" {
		t.Errorf("energy = %+v", d1)
	}
	if n := calls.commandCount(cmdListNew); n != 1 {
		t.Errorf("list commands = %d, want 1 (got %v)", n, calls.Commands)
	}
	if got := calls.commandCount(cmdListOld); got != 0 {
		t.Errorf("legacy list commands = %d, want 0", got)
	}

	// Cached: a second call hits the cache, not the network.
	if _, err := c.ListDashboards(context.Background(), false); err != nil {
		t.Fatalf("cached ListDashboards: %v", err)
	}
	if n := calls.commandCount(cmdListNew); n != 1 {
		t.Errorf("list commands after cache hit = %d, want 1", n)
	}

	// force bypasses the cache.
	if _, err := c.ListDashboards(context.Background(), true); err != nil {
		t.Fatalf("forced ListDashboards: %v", err)
	}
	if n := calls.commandCount(cmdListNew); n != 2 {
		t.Errorf("list commands after force = %d, want 2", n)
	}
}

func TestDashListDashboardsLegacyProbe(t *testing.T) {
	base, calls := fakeHAWS(t, styleLegacy, "ha-tok", "", "", "")
	c := NewDashClient(base, "ha-tok")

	list, err := c.ListDashboards(context.Background(), false)
	if err != nil {
		t.Fatalf("ListDashboards: %v", err)
	}
	if len(list) != 2 || list[1].ID != "energy" {
		t.Fatalf("list = %+v", list)
	}
	// First use probes the modern name, then falls back and remembers.
	if n := calls.commandCount(cmdListNew); n != 1 {
		t.Errorf("modern probes = %d, want 1 (%v)", n, calls.Commands)
	}
	if n := calls.commandCount(cmdListOld); n != 1 {
		t.Errorf("legacy commands = %d, want 1", n)
	}

	// Second call goes straight to the legacy name.
	if _, err := c.ListDashboards(context.Background(), true); err != nil {
		t.Fatalf("forced ListDashboards: %v", err)
	}
	if n := calls.commandCount(cmdListNew); n != 1 {
		t.Errorf("modern commands after remember = %d, want 1", n)
	}
	if n := calls.commandCount(cmdListOld); n != 2 {
		t.Errorf("legacy commands after remember = %d, want 2", n)
	}
}



// A live settings switch (the settings UI flow) must invalidate the
// remembered command style: the new instance is re-probed from unknown,
// and no stale legacy command is sent to it.
func TestDashStyleReprobedOnSettingsChange(t *testing.T) {
	legacy, callsLegacy := fakeHAWS(t, styleLegacy, "old-tok", "", "", "")
	modern, callsModern := fakeHAWS(t, styleLovelace, "new-tok", "", "", "")
	base, tok := legacy, "old-tok"
	c := NewDashClientSettings(func() (string, string) { return base, tok })

	if _, err := c.ListDashboards(context.Background(), false); err != nil {
		t.Fatalf("legacy ListDashboards: %v", err)
	}
	if n := callsLegacy.commandCount(cmdListNew); n != 1 {
		t.Fatalf("legacy probes = %d, want 1 (%v)", n, callsLegacy.Commands)
	}

	base, tok = modern, "new-tok" // live settings switch, no restart
	if _, err := c.ListDashboards(context.Background(), false); err != nil {
		t.Fatalf("modern ListDashboards: %v", err)
	}
	if n := callsModern.commandCount(cmdListNew); n != 1 {
		t.Errorf("modern probes = %d, want 1 (%v)", n, callsModern.Commands)
	}
	if n := callsModern.commandCount(cmdListOld); n != 0 {
		t.Errorf("legacy commands on the modern instance = %d, want 0 (%v)", n, callsModern.Commands)
	}
}

func TestDashAuthInvalid(t *testing.T) {
	base, calls := fakeHAWS(t, styleLovelace, "ha-tok", "wrong-token", "", "")
	c := NewDashClient(base, "wrong-token")

	_, err := c.ListDashboards(context.Background(), false)
	if err == nil {
		t.Fatal("expected auth error")
	}
	if !strings.Contains(err.Error(), "HOMEASSISTANT_TOKEN") {
		t.Errorf("err = %v, want token hint", err)
	}
	if calls.Auth != 1 || len(calls.Commands) != 0 {
		t.Errorf("auth=%d commands=%v, want one auth and no commands", calls.Auth, calls.Commands)
	}
}

func TestDashCommandError(t *testing.T) {
	base, _ := fakeHAWS(t, styleLovelace, "ha-tok", "", cmdListNew, "Dashboard inventory unavailable")
	c := NewDashClient(base, "ha-tok")

	_, err := c.ListDashboards(context.Background(), false)
	if err == nil {
		t.Fatal("expected command error")
	}
	if !strings.Contains(err.Error(), "Dashboard inventory unavailable") {
		t.Errorf("err = %v, want the HA message", err)
	}
}

func TestDashDialErrors(t *testing.T) {
	if _, err := NewDashClient("not a url", "tok").ListDashboards(context.Background(), false); err == nil ||
		!strings.Contains(err.Error(), "invalid HOMEASSISTANT_URL") {
		t.Errorf("bad base URL: err = %v", err)
	}

	// Unreachable host: bounded by CallTimeout, not the 15 s default.
	c := NewDashClient("http://127.0.0.1:1", "tok")
	c.CallTimeout = 500 * time.Millisecond
	if _, err := c.ListDashboards(context.Background(), false); err == nil || !strings.Contains(err.Error(), "home assistant websocket") {
		t.Errorf("unreachable: err = %v", err)
	}

	// Handshake rejected with an auth status maps to the token hint,
	// same convention as the states client.
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "denied", status)
		}))
		t.Cleanup(srv.Close)
		c := NewDashClient(srv.URL, "tok")
		_, err := c.ListDashboards(context.Background(), false)
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("home assistant auth failed (status %d)", status)) ||
			!strings.Contains(err.Error(), "HOMEASSISTANT_TOKEN") {
			t.Errorf("handshake status %d: err = %v", status, err)
		}
	}
}

func TestDashCacheTTLElapses(t *testing.T) {
	base, calls := fakeHAWS(t, styleLovelace, "ha-tok", "", "", "")
	c := NewDashClient(base, "ha-tok")
	c.ListTTL = 30 * time.Millisecond

	must := func() {
		if _, err := c.ListDashboards(context.Background(), false); err != nil {
			t.Fatalf("list: %v", err)
		}
	}
	must()
	time.Sleep(60 * time.Millisecond)
	must()
	if n := calls.commandCount(cmdListNew); n != 2 {
		t.Errorf("list commands = %d, want 2 (TTL elapsed)", n)
	}
}

