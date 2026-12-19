package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVaultToolScopeAndQueries(t *testing.T) {
	s, root := newTestServer(t)
	for _, ws := range []string{"Work", "Private"} {
		if err := os.Mkdir(filepath.Join(root, ws), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../Private", filepath.Join(root, "Work", "escape")); err != nil {
		t.Fatal(err)
	}
	run := func(name string, args map[string]any) any {
		t.Helper()
		v, err := s.callLocalTool(t.Context(), "user", []string{"Work"}, name, args)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, p := range []string{"Private/a.md", "Work/../Private/a.md", "Work/escape/a.md", "Work/.secret.md", "Work/a.txt", "Work/Trash/a.md"} {
		if _, err := s.callLocalTool(t.Context(), "user", []string{"Work"}, "create_page", map[string]any{"path": p, "content": "test"}); err == nil {
			t.Errorf("accepted %q", p)
		}
	}
	args := map[string]any{"path": "Work/a.md", "content": "---\ntype: task\ndueDate: \"2026-03-01T10:00\"\ntags: [sales]\n---\n# Visit\n"}
	run("create_page", args)
	if _, err := s.callLocalTool(t.Context(), "user", nil, "create_page", args); err == nil {
		t.Fatal("overwrote page")
	}
	run("create_page", map[string]any{"path": "Work/b.md", "content": "---\ntype: task\nstatus: Done\ndueDate: \"2026-04-01\"\n---\n[Visit](/Work/a.md)"})
	run("create_page", map[string]any{"path": "Work/c.md", "content": "---\ntype: task\n---\nUndated"})
	check := func(name string, args map[string]any, want string) {
		t.Helper()
		out := run(name, args).(map[string]any)
		if out["total"] != 1 || out["items"].([]toolItem)[0].Path != want {
			t.Fatalf("%s: %#v", name, out)
		}
	}
	check("list_appointments", map[string]any{"start": "2026-03-01", "end": "2026-04-01"}, "Work/a.md")
	check("list_tasks", map[string]any{"status": "open", "end": "2026-05-01"}, "Work/a.md")
	check("get_backlinks", map[string]any{"path": "Work/a.md"}, "Work/b.md")
	check("search_pages", map[string]any{"tag": "sales"}, "Work/a.md")
	if run("list_tags", nil).(map[string]int)["sales"] != 1 {
		t.Fatal("missing tag")
	}
	args["content"] = "# Updated"
	run("update_page", args)
	if run("get_page", args).(map[string]string)["content"] != "# Updated" {
		t.Fatal("wrong content")
	}
	check("search_pages", map[string]any{"query": "updated"}, "Work/a.md")
}

func TestAssistantLastMonthNoCredentials(t *testing.T) {
	s, root := newTestServer(t)
	cookie := testSessionCookie(t, s)
	date := time.Now().UTC().Format("2006-01") + "-01"
	first, _ := time.Parse(time.DateOnly, date)
	for _, ws := range []string{"Work", "Private"} {
		if err := os.Mkdir(filepath.Join(root, ws), 0755); err != nil {
			t.Fatal(err)
		}
		_, err := s.callLocalTool(t.Context(), "user", nil, "create_page", map[string]any{"path": ws + "/appointment.md", "content": "---\ndueDate: \"" + first.AddDate(0, 0, -1).Format(time.DateOnly) + "\"\n---\n# Dentist"})
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest("POST", "/api/plugins/ai-assistant/ask", strings.NewReader(`{"question":"Give me all the appointments I had last month","workspace":"Work","timeZone":"UTC"}`))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var response struct {
		Mode   string
		Result struct {
			Items []toolItem
			Total int
		}
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &response) != nil || response.Mode != "local" || response.Result.Total != 1 || response.Result.Items[0].Path != "Work/appointment.md" {
		t.Fatal(rec.Body.String())
	}
}
