package server

import (
	"blockforgemd/internal/db"
	"blockforgemd/internal/watcher"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise both transports together, including the actual chi auth boundary.
func TestMCPStreamableRoundTrip(t *testing.T) {
	t.Setenv("BLOCKFORGEMD_MCP_ALLOW_PRIVATE", "true")
	dir := t.TempDir()
	database, err := db.NewDB(filepath.Join(dir, "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	watch, err := watcher.NewWatcher(dir, database)
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()
	s := NewServer(dir, database, watch, [32]byte{})
	defer s.StopPlugins()
	user, err := database.CreateUser("alice", "unused")
	if err != nil {
		t.Fatal(err)
	}
	session, err := database.CreateSession(user.ID, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	request := func(endpoint string, body string, want int) string {
		t.Helper()
		method := http.MethodPost
		if body == "" {
			method = http.MethodGet
		}
		req := httptest.NewRequest(method, "/api/"+endpoint, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: "bf_session", Value: session})
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s returned %d: %s", endpoint, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	request("mcp", "{}", 401)
	const access = "plugins/mcp-access/config"
	const remote = "plugins/mcp-servers/config"
	const policy = `{"action":"create","name":"Client","readOnly":true,"tools":["get_page","list_tags"],"workspaces":["Work"]}`
	var token struct{ ID, Token string }
	if err = json.Unmarshal([]byte(request(access, policy, 200)), &token); err != nil || token.Token == "" {
		t.Fatalf("missing token: %v", err)
	}
	if strings.Contains(request(access, "", 200), token.Token) {
		t.Fatal("access token exposed")
	}
	server := httptest.NewServer(s)
	defer server.Close()
	c := mcpRemote{Name: "local", URL: server.URL + "/api/mcp", Token: token.Token, Enabled: true, Tools: []string{"get_page"}}
	save := func() {
		data, _ := json.Marshal(mcpConnections{Servers: []mcpRemote{c}})
		request(remote, string(data), 200)
	}
	save()
	if strings.Contains(request(remote, "", 200), token.Token) {
		t.Fatal("remote token exposed")
	}
	c.Token = ""
	save()
	list := request("plugins/mcp-servers/tools", `{"name":"local"}`, 200)
	if !strings.Contains(list, "get_page") || !strings.Contains(list, "list_tags") || strings.Contains(list, "create_page") {
		t.Fatalf("read-only tools: %s", list)
	}
	tools, err := s.remoteTools(t.Context(), user.ID)
	if err != nil || len(tools) != 1 || tools[0].Name != "mcp_local__get_page" {
		t.Fatalf("allowlist: %v %v", tools, err)
	}
	if _, err = s.callRemoteTool(t.Context(), user.ID, "mcp_local__list_tags", nil); err == nil {
		t.Fatal("unapproved tool accepted")
	}
	for _, ws := range []string{"Work", "Home"} {
		if err = os.MkdirAll(filepath.Join(dir, ws), 0755); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, ws, "test.md"), []byte("only-"+ws), 0644); err != nil {
			t.Fatal(err)
		}
		result, err := s.callRemoteTool(t.Context(), user.ID, tools[0].Name, map[string]any{"path": ws + "/test.md"})
		data, _ := json.Marshal(result)
		if ws == "Work" && (err != nil || !bytes.Contains(data, []byte("only-Work"))) {
			t.Fatalf("read: %s %v", data, err)
		}
		if ws == "Home" && err == nil {
			t.Fatal("unauthorized workspace exposed")
		}
	}
	request(access, fmt.Sprintf(`{"action":"update","name":"Client","id":"%s","readOnly":false,"tools":["create_page"],"workspaces":["Work"]}`, token.ID), 200)
	tools, err = s.remoteTools(t.Context(), user.ID)
	if err != nil || len(tools) != 0 {
		t.Fatalf("revoked tools still listed: %v %v", tools, err)
	}
	c.Tools = []string{"create_page"}
	save()
	_, err = s.callRemoteTool(t.Context(), user.ID, "mcp_local__create_page", map[string]any{"path": "Work/new.md", "content": "new content"})
	if err != nil {
		t.Fatalf("explicit write: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "Work", "new.md"))
	if err != nil || string(data) != "new content" {
		t.Fatalf("unexpected page: %q %v", data, err)
	}
	// Appointment queries use indexed Markdown even without a calendar account.
	for _, ws := range []string{"Work", "Home"} {
		_, err = s.callLocalTool(t.Context(), user.ID, nil, "create_page", map[string]any{
			"path": ws + "/visit.md", "content": "---\ndueDate: \"2026-11-15T14:30\"\n---\n# Visit " + ws,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	request(access, fmt.Sprintf(`{"action":"update","name":"Client","id":"%s","readOnly":true,"tools":["list_appointments"],"workspaces":["Work"]}`, token.ID), 200)
	c.Tools = []string{"list_appointments"}
	save()
	visits, err := s.callRemoteTool(t.Context(), user.ID, "mcp_local__list_appointments", map[string]any{"start": "2026-11-01", "end": "2026-12-01"})
	raw, _ := json.Marshal(visits)
	if err != nil || !bytes.Contains(raw, []byte("Work/visit.md")) || bytes.Contains(raw, []byte("Home/visit.md")) {
		t.Fatalf("local appointments: %s %v", raw, err)
	}
	history := request(access, "", 200)
	if !strings.Contains(history, `"event":"list_appointments"`) || !strings.Contains(history, `"outcome":"failed"`) || strings.Contains(history, "visit.md") || strings.Contains(history, `"lastUsed":null`) {
		t.Fatal(history)
	}
	request(access, fmt.Sprintf(`{"action":"rotate","id":"%s"}`, token.ID), 200)
	if _, err = s.remoteTools(t.Context(), user.ID); err == nil {
		t.Fatal("rotated credential still valid")
	}
}

func TestMCPNetworkPolicy(t *testing.T) {
	t.Setenv("BLOCKFORGEMD_MCP_ALLOW_PRIVATE", "")
	for _, address := range []string{"127.0.0.1:8080", "[::1]:443", "169.254.169.254:80", "192.168.1.1:443", "100.64.1.1:443"} {
		if mcpCheckAddress("tcp", address, nil) == nil {
			t.Fatalf("accepted %s", address)
		}
	}
	if (mcpRemote{Name: "x", URL: "http://example.org/mcp"}).validate() == nil {
		t.Fatal("accepted plaintext URL")
	}
}

func TestMCPKeyLifecycle(t *testing.T) {
	s, _ := newTestServer(t)
	alice := testSessionCookie(t, s)
	bob, err := s.db.CreateUser("bob", "unused")
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.db.CreateSession(bob.ID, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	other := &http.Cookie{Name: "bf_session", Value: session}
	type key struct{ ID, Token string }
	change := func(cookie *http.Cookie, body string, want int) key {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/plugins/mcp-access/config", strings.NewReader(body))
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
		var k key
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &k); err != nil {
				t.Fatal(err)
			}
		}
		return k
	}
	check := func(token string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"tools/list","id":1}`))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
	}
	const create = `{"action":"create","name":"A","workspaces":["Work"],"tools":["list_tasks"]}`
	a := change(alice, create, 200)
	b := change(alice, strings.Replace(create, `"A"`, `"B"`, 1), 200)
	change(alice, create, 409)
	change(alice, strings.Replace(create, "list_tasks", "update_page", 1), 400)
	change(alice, strings.Replace(create, `"action"`, `"expiresAt":1,"action"`, 1), 400)
	check(a.Token, 200)
	check(b.Token, 200)
	rotate := fmt.Sprintf(`{"action":"rotate","id":"%s"}`, a.ID)
	change(other, rotate, 404)
	next := change(alice, rotate, 200)
	check(a.Token, 401)
	check(next.Token, 200)
	check(b.Token, 200)
	revoke := fmt.Sprintf(`{"action":"revoke","id":"%s"}`, a.ID)
	change(other, revoke, 404)
	change(alice, revoke, 200)
	check(next.Token, 401)
	check(b.Token, 200)
	if _, err := s.db.Conn.Exec("UPDATE plugin_mcp_keys SET expires_at=unixepoch() WHERE id=?", b.ID); err != nil {
		t.Fatal(err)
	}
	check(b.Token, 401)
	change(alice, strings.Replace(rotate, a.ID, b.ID, 1), 404)
	// Simulate upgrading an existing deployment.
	hash := sha256.Sum256([]byte("bfmcp_legacy"))
	if _, err := s.db.Conn.Exec(`CREATE TABLE plugin_mcp_access(user_id TEXT,token_hash BLOB,policy TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Conn.Exec(`INSERT INTO plugin_mcp_access VALUES(?,?,?)`, bob.ID, hash[:], `{"enabled":true,"readOnly":true,"workspaces":["Work"],"tools":["list_tasks"]}`); err != nil {
		t.Fatal(err)
	}
	if err := s.initMCP(); err != nil {
		t.Fatal(err)
	}
	check("bfmcp_legacy", 200)
	keys, events, err := s.listMCPKeys(bob.ID)
	if err != nil || len(keys) != 1 || keys[0].Name != "Original key" || len(events) != 0 {
		t.Fatal(keys, events, err)
	}
	change(other, fmt.Sprintf(`{"action":"revoke","id":"%s"}`, keys[0].ID), 200)
	if err := s.initMCP(); err != nil {
		t.Fatal(err)
	}
	check("bfmcp_legacy", 401)
}
