package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var mcpIdentity = &mcp.Implementation{Name: "BlockForgeMD", Version: "1.0"}

func (s *Server) initMCP() error {
	_, err := s.db.Conn.Exec(`CREATE TABLE IF NOT EXISTS plugin_mcp_access (
 user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 token_hash BLOB UNIQUE, policy TEXT NOT NULL
 )`)
	return err
}

func (s *Server) registerMCPRoutes(r chi.Router) {
	r.Get("/plugins/mcp-access/config", s.mcpAccessConfig)
	r.Post("/plugins/mcp-access/config", s.mcpAccessConfig)
	r.Get("/plugins/mcp-servers/config", s.mcpServersConfig)
	r.Post("/plugins/mcp-servers/config", s.mcpServersConfig)
	r.Post("/plugins/mcp-servers/tools", s.mcpDiscover)
}

type mcpPolicy struct {
	Enabled    bool     `json:"enabled"`
	ReadOnly   bool     `json:"readOnly"`
	Workspaces []string `json:"workspaces"`
	Tools      []string `json:"tools"`
}

func (s *Server) mcpAccessConfig(w http.ResponseWriter, r *http.Request) {
	uid := userFromCtx(r).ID
	w.Header().Set("Cache-Control", "no-store")
	policy := mcpPolicy{ReadOnly: true, Workspaces: []string{}, Tools: []string{}}
	var hash, raw []byte
	err := s.db.Conn.QueryRow("SELECT token_hash,policy FROM plugin_mcp_access WHERE user_id=?", uid).Scan(&hash, &raw)
	if err != sql.ErrNoRows && (err != nil || json.Unmarshal(raw, &policy) != nil) {
		http.Error(w, "Unable to load MCP permissions", 500)
		return
	}
	var available []string
	for _, t := range localTools() {
		available = append(available, t.Name)
	}
	if r.Method == http.MethodGet {
		respondJSON(w, map[string]any{"enabled": policy.Enabled, "readOnly": policy.ReadOnly, "tools": policy.Tools, "workspaces": policy.Workspaces, "availableTools": available, "hasToken": len(hash) > 0})
		return
	}
	var req struct {
		mcpPolicy
		Rotate bool `json:"rotate"`
	}
	req.ReadOnly = true
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&req) != nil || req.Tools == nil || req.Workspaces == nil {
		http.Error(w, "Specify tools and workspaces", 400)
		return
	}
	for _, tool := range req.Tools {
		if !slices.Contains(available, tool) {
			http.Error(w, "Unknown tool", 400)
			return
		}
	}
	token := ""
	// Keep an existing token in SQL so a concurrent save cannot restore a revoked token.
	var next []byte
	if req.Enabled && (req.Rotate || len(hash) == 0) {
		token = "bfmcp_" + rand.Text()
		sum := sha256.Sum256([]byte(token))
		next = sum[:]
	}
	raw, _ = json.Marshal(req.mcpPolicy)
	_, err = s.db.Conn.Exec(`INSERT INTO plugin_mcp_access(user_id,token_hash,policy) VALUES(?,?,?)
 ON CONFLICT(user_id) DO UPDATE SET policy=excluded.policy,
 token_hash=CASE WHEN ? THEN coalesce(excluded.token_hash,token_hash) ELSE NULL END`, uid, next, string(raw), req.Enabled)
	if err != nil {
		http.Error(w, "Unable to save MCP permissions", 500)
		return
	}
	respondJSON(w, map[string]string{"token": token})
}

// This route accepts only dedicated MCP credentials. A normal session or API
// key cannot bypass the owner's explicit tool and workspace grants.
func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	w.Header().Del("Access-Control-Allow-Origin")
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) || (u.Scheme != "https" && u.Scheme != "http") {
			http.Error(w, "Invalid origin", 403)
			return
		}
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	sum := sha256.Sum256([]byte(token))
	var uid string
	var raw []byte
	var policy mcpPolicy
	if !ok || !strings.HasPrefix(token, "bfmcp_") || s.db.Conn.QueryRow(`SELECT user_id,policy FROM plugin_mcp_access JOIN users ON id=user_id WHERE token_hash=?`, sum[:]).Scan(&uid, &raw) != nil || json.Unmarshal(raw, &policy) != nil || !policy.Enabled {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "Invalid MCP token", 401)
		return
	}
	srv := mcp.NewServer(mcpIdentity, nil)
	for _, t := range localTools() {
		if len(policy.Workspaces) == 0 || !slices.Contains(policy.Tools, t.Name) || (policy.ReadOnly && (t.Name == "create_page" || t.Name == "update_page")) {
			continue
		}
		srv.AddTool(&mcp.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := map[string]any{}
			if len(req.Params.Arguments) > 0 && json.Unmarshal(req.Params.Arguments, &args) != nil {
				return nil, errors.New("invalid arguments")
			}
			output, err := s.callLocalTool(ctx, uid, policy.Workspaces, t.Name, args)
			if err != nil {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil
			}
			data, err := json.Marshal(output)
			if err != nil {
				return nil, err
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil
		})
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	handler.ServeHTTP(w, r)
}
