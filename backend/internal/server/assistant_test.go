package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"blockforgemd/internal/db"
)

func TestAssistantLocalQuestions(t *testing.T) {
	now := time.Date(2024, 3, 31, 20, 0, 0, 0, time.UTC)
	for _, tt := range []struct{ q, name, start, end, status string }{
		{"Give me all the appointments I had last month?", "list_appointments", "2024-02-01", "2024-03-01", ""},
		{"My meetings this week", "list_appointments", "2024-03-25", "2024-04-01", ""},
		{"Appointments tomorrow", "list_appointments", "2024-04-01", "2024-04-02", ""},
		{"Show my overdue tasks", "list_tasks", "", "2024-03-31", "open"},
		{"Completed tasks last month", "list_tasks", "2024-02-01", "2024-03-01", "completed"},
		{"List tags", "list_tags", "", "", ""},
		{"Workspace statistics", "get_statistics", "", "", ""},
		{"Search for design", "search_pages", "", "", ""},
		{"My appointments with Jane last month", "", "", "", ""},
		{"Delete tasks", "", "", "", ""},
	} {
		p, ok := parseAssistantQuestion(tt.q, now)
		if ok != (tt.name != "") || p.Tool != tt.name || toolString(p.Arguments, "start") != tt.start || toolString(p.Arguments, "end") != tt.end || toolString(p.Arguments, "status") != tt.status {
			t.Errorf("%q: %#v", tt.q, p)
		}
	}
}

func TestAssistantProviderAndBoundaries(t *testing.T) {
	database, err := db.NewDB(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s := &Server{db: database}
	request := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.handleAssistantProvider(w, req.WithContext(context.WithValue(req.Context(), ctxUserKey, &db.UserRecord{ID: "first"})))
		return w
	}
	now := time.Now()
	local, err := s.askAssistant(t.Context(), "first", assistantQuestion{Question: "appointments last month"}, now)
	if err != nil || local.Mode != "local" || local.Usage.Input != 0 {
		t.Fatal(local, err)
	}
	w := request(`{"provider":"openai","model":"test","apiKey":"private-key"}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), "private-key") || !strings.Contains(w.Body.String(), `"hasApiKey":true`) {
		t.Fatal(w.Body.String())
	}
	if p, err := s.assistantProvider("second"); err != nil || p.APIKey != "" {
		t.Fatal("leaked provider settings")
	}
	if request(`{"provider":"openrouter","model":"test"}`).Code != 400 {
		t.Fatal("accepted key reuse on different host")
	}
	if request(`{"provider":"ollama","model":"test"}`).Code != 200 {
		t.Fatal("could not save Ollama")
	}
	responses := []string{`{"tool":"update_page","arguments":{"path":"Vault/page.md","content":"bad"}}`, `{"tool":"get_statistics"}`, "No pages."}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "" {
			t.Error("wrong endpoint or leaked key")
		}
		var body struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 2 || strings.Contains(body.Messages[0].Content, "update_page") {
			t.Error("bad request or write tools visible")
		}
		if len(responses) == 0 {
			t.Error("unexpected provider call")
			return
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}],"usage":{"prompt_tokens":12,"completion_tokens":9}}`, responses[0])
		responses = responses[1:]
	}))
	defer api.Close()
	t.Setenv("OLLAMA_HOST", api.URL)
	q := assistantQuestion{Question: "How many pages do I have?"}
	if _, err := s.askAssistant(t.Context(), "first", q, now); err == nil || !strings.Contains(err.Error(), "unavailable tool") {
		t.Fatalf("write tool not rejected: %v", err)
	}
	q.Summarize = true
	answer, err := s.askAssistant(t.Context(), "first", q, now)
	if err != nil || answer.Answer != "No pages." || answer.Usage.Input != 24 || answer.Usage.Output != 18 {
		t.Fatal(answer, err)
	}
}
