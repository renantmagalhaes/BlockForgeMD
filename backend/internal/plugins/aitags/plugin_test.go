package aitags

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"blockforgemd/internal/db"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func mockHTTP(t *testing.T, reply func(*http.Request) string) {
	t.Helper()
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply(r)))}, nil
	})
}

type tagWriter struct {
	tags []string
}

func (w *tagWriter) UpdateFrontMatter(_ string, updates map[string]interface{}) error {
	w.tags = updates["tags"].([]string)
	return nil
}

func testPlugin(t *testing.T) (*Plugin, *tagWriter, string) {
	t.Helper()
	database, err := db.NewDB(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	user, err := database.CreateUser("test", "unused")
	if err != nil {
		t.Fatal(err)
	}
	writer := &tagWriter{}
	return New(database, writer, [32]byte{1}), writer, user.ID
}

func TestHostedProviderKeysAreSeparate(t *testing.T) {
	p, _, user := testPlugin(t)
	save := func(provider, key string) error {
		return p.SetConfig(user, provider, "", key, "model", false, false, 900, 5, nil)
	}
	for _, provider := range []string{"openrouter", "opencode", "opencode-go"} {
		if err := save(provider, "  "); err == nil {
			t.Fatalf("%s accepted a missing key", provider)
		}
		if err := save(provider, "secret-"+provider); err != nil {
			t.Fatal(err)
		}
	}
	for _, provider := range []string{"openrouter", "opencode", "opencode-go"} {
		if err := save(provider, ""); err != nil {
			t.Fatal(err)
		}
		key, err := p.providerKey(user, provider)
		if err != nil || key != "secret-"+provider {
			t.Fatalf("wrong key after switching back to %s", provider)
		}
		if other, err := p.providerKey("another-user", provider); err != nil || other != "" {
			t.Fatal("account key isolation failed")
		}
		config, err := p.GetConfig(user)
		if err != nil || config.Provider != provider || !config.HasAPIKey || !config.SavedKeys[provider] {
			t.Fatalf("incorrect configuration for %s: %+v, %v", provider, config, err)
		}
		data, err := json.Marshal(config)
		if err != nil || strings.Contains(string(data), "secret-") {
			t.Fatal("configuration must only expose key presence")
		}
	}
}

func TestOpenCodeModelCatalogs(t *testing.T) {
	for _, tc := range []struct {
		provider, path string
		want           []string
	}{
		{"opencode", "/inference/v1/models", []string{"alpha", "zeta"}},
		{"opencode-go", "/inference/go/v1/models", []string{"alpha", "free", "zeta"}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			mockHTTP(t, func(r *http.Request) string {
				if r.Method != "GET" || r.URL.String() != "https://opencode.ai"+tc.path || r.Header.Get("Authorization") != "" {
					t.Fatalf("unexpected model request to %s", r.URL)
				}
				return `{"data":[{"id":"zeta","type":"chat"},{"id":"free","type":"chat","cost":{"text":{"input":{"price":0}}}},{"id":"embed","type":"embedding"},{"id":"alpha","type":"chat"},{"id":"image","type":"image"}]}`
			})
			models, err := (&Plugin{}).ListModels(t.Context(), "test", tc.provider, "http://ollama.local", "unrelated-key")
			if err != nil || !slices.Equal(models, tc.want) {
				t.Fatalf("got %v, %v", models, err)
			}
		})
	}
}

func TestOpenCodeTagging(t *testing.T) {
	for _, tc := range []struct {
		provider, path string
		scheduled      bool
	}{
		{"opencode", "/inference/openai/v1/chat/completions", false},
		{"opencode-go", "/inference/go/openai/v1/chat/completions", true},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			p, writer, user := testPlugin(t)
			if err := p.SetConfig(user, tc.provider, "http://ollama.local", "test-key", "test-model", tc.scheduled, true, 900, 2, []string{"Work"}); err != nil {
				t.Fatal(err)
			}
			file := db.FileRecord{Path: "Work/note.md", Type: "document", Content: "---\ntitle: private-title\n---\nA gardening note"}
			if err := p.db.UpsertFile(file, map[string]interface{}{"tags": []string{"manual"}}, nil); err != nil {
				t.Fatal(err)
			}
			mockHTTP(t, func(r *http.Request) string {
				if r.Method != "POST" || r.URL.String() != "https://opencode.ai"+tc.path || r.Header.Get("Authorization") != "Bearer test-key" {
					t.Fatalf("incorrect request to %s", r.URL)
				}
				if !strings.HasPrefix(r.UserAgent(), "BlockForgeMD/") || r.Header.Get("X-OpenCode-Session") == "" {
					t.Fatal("missing client or session header")
				}
				var body struct {
					Model    string
					Messages []struct{ Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "test-model" || len(body.Messages) != 1 {
					t.Fatalf("invalid request body: %+v", body)
				}
				if prompt := body.Messages[0].Content; !strings.Contains(prompt, "gardening note") || strings.Contains(prompt, "private-title") {
					t.Fatalf("incorrect document excerpt: %s", prompt)
				}
				return `{"choices":[{"message":{"content":"{\"tags\":[\"Gardening\",\"gardening\",\"plants\",\"extra\"]}"}}]}`
			})
			if tc.scheduled {
				p.runScheduled(t.Context())
			} else if err := p.TagNow(t.Context(), user, file.Path); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(writer.tags, []string{"manual", "gardening", "plants"}) {
				t.Fatalf("unexpected tags: %v", writer.tags)
			}
		})
	}
}
