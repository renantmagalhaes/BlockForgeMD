package server

import (
	"context"
	"crypto/sha256"
	"log"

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
	var uid, keyID, keyName string
	var raw []byte
	var policy mcpPolicy
	if !ok || !strings.HasPrefix(token, "bfmcp_") || s.db.Conn.QueryRowContext(r.Context(), `
 UPDATE plugin_mcp_keys SET last_used=unixepoch()
 WHERE token_hash=? AND (expires_at IS NULL OR expires_at>unixepoch())
 AND user_id IN (SELECT id FROM users)
 RETURNING user_id,id,name,policy`, sum[:]).Scan(&uid, &keyID, &keyName, &raw) != nil || json.Unmarshal(raw, &policy) != nil || !policy.Enabled {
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
			outcome := "ok"
			if err != nil {
				outcome = "failed"
			}
			if auditErr := recordMCPEvent(s.db.Conn, uid, keyID, keyName, t.Name, outcome); auditErr != nil {
				log.Printf("MCP history: %v", auditErr)
			}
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
