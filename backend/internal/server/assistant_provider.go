package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"blockforgemd/internal/cryptoutil"
	"github.com/go-chi/chi/v5"
)

func (s *Server) registerAssistantRoutes(r chi.Router) {
	r.Get("/plugins/llm-providers/config", s.handleAssistantProvider)
	r.Post("/plugins/llm-providers/config", s.handleAssistantProvider)
	r.Post("/plugins/ai-assistant/ask", s.handleAssistantAsk)
}

type assistantProvider struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	APIKey   string `json:"apiKey,omitempty"`
}

func (p assistantProvider) endpoint() string {
	switch p.Provider {
	case "opencode-go":
		return "https://opencode.ai/inference/go/openai/v1/chat/completions"
	case "opencode":
		return "https://opencode.ai/inference/openai/v1/chat/completions"
	case "openrouter":
		return "https://openrouter.ai/api/v1/chat/completions"
	case "openai":
		return "https://api.openai.com/v1/chat/completions"
	case "deepseek":
		return "https://api.deepseek.com/chat/completions"
	case "ollama":
		// Only the instance operator may choose the private network destination.
		host := strings.TrimSpace(os.Getenv("OLLAMA_HOST"))
		if host == "" {
			host = "http://127.0.0.1:11434"
		}
		if !strings.Contains(host, "://") {
			host = "http://" + host
		}
		u, err := url.Parse(host)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return ""
		}
		return strings.TrimRight(host, "/") + "/v1/chat/completions"
	default:
		return ""
	}
}

// Keep credentials and their destination in one atomic, encrypted record.
func (s *Server) assistantProvider(userID string) (assistantProvider, error) {
	var p assistantProvider
	raw, err := s.db.GetEncryptedSecret("llm-provider:" + userID)
	if err != nil || raw == nil {
		return p, err
	}
	data, err := cryptoutil.Decrypt(s.encKey, raw)
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(data, &p)
	return p, err
}

func (s *Server) handleAssistantProvider(w http.ResponseWriter, r *http.Request) {
	userID := userFromCtx(r).ID
	p, err := s.assistantProvider(userID)
	if err != nil {
		http.Error(w, "Could not load provider", 500)
		return
	}
	if r.Method == http.MethodPost {
		var req struct {
			assistantProvider
			Clear bool `json:"clearApiKey"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req) != nil {
			http.Error(w, "Invalid provider configuration", 400)
			return
		}
		next := req.assistantProvider
		next.Model = strings.TrimSpace(next.Model)
		next.APIKey = strings.TrimSpace(next.APIKey)
		if next.endpoint() == "" || len(next.Model) > 256 || (next.Model == "" && !req.Clear) {
			http.Error(w, "Choose a supported provider and model", 400)
			return
		}
		if next.APIKey == "" && next.Provider == p.Provider {
			next.APIKey = p.APIKey
		}
		if req.Clear || next.Provider == "ollama" {
			next.APIKey = ""
		} else if next.APIKey == "" || strings.ContainsAny(next.APIKey, "\r\n") {
			http.Error(w, "Enter an API key for this provider", 400)
			return
		}
		data, _ := json.Marshal(next)
		raw, err := cryptoutil.Encrypt(s.encKey, data)
		if err != nil || s.db.SetEncryptedSecret("llm-provider:"+userID, raw) != nil {
			http.Error(w, "Could not save provider", 500)
			return
		}
		p = next
	}
	respondJSON(w, map[string]any{"provider": p.Provider, "model": p.Model, "hasApiKey": p.APIKey != ""})
}

type assistantUsage struct {
	Input  int `json:"inputTokens"`
	Output int `json:"outputTokens"`
}

func (p assistantProvider) complete(ctx context.Context, session, system, prompt string, plan bool, usage *assistantUsage) (string, error) {
	body := map[string]any{
		"model":      p.Model,
		"messages":   []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": prompt}},
		"max_tokens": 1024,
	}
	if plan {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint(), bytes.NewReader(data))
	if err != nil {
		return "", errors.New("invalid provider destination")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "BlockForgeMD/1.0 (AI Assistant)")
	if p.Provider != "ollama" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	if p.Provider == "opencode" || p.Provider == "opencode-go" {
		req.Header.Set("X-OpenCode-Session", session)
	}
	client := &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("could not reach the configured language model")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return "", fmt.Errorf("%s returned HTTP %d. Check your model, API key and usage limits", p.Provider, res.StatusCode)
	}
	var reply struct {
		Choices []struct{ Message struct{ Content string } }
		Usage   struct {
			Input  int `json:"prompt_tokens"`
			Output int `json:"completion_tokens"`
		}
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&reply) != nil || len(reply.Choices) == 0 || strings.TrimSpace(reply.Choices[0].Message.Content) == "" {
		return "", errors.New("no usable answer from model")
	}
	usage.Input += reply.Usage.Input
	usage.Output += reply.Usage.Output
	return strings.TrimSpace(reply.Choices[0].Message.Content), nil
}
