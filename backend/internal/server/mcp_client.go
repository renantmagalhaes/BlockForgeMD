package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"blockforgemd/internal/cryptoutil"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpRemote struct {
	Name     string   `json:"name"`
	URL      string   `json:"url"`
	Enabled  bool     `json:"enabled"`
	Token    string   `json:"token,omitempty"`
	HasToken bool     `json:"hasToken"`
	Tools    []string `json:"tools"`
}
type mcpConnections struct {
	Servers []mcpRemote `json:"servers"`
}

func (s *Server) mcpConnections(uid string) (mcpConnections, error) {
	c := mcpConnections{Servers: []mcpRemote{}}
	enc, err := s.db.GetEncryptedSecret("mcp-servers:" + uid)
	if err != nil || enc == nil {
		return c, err
	}
	plain, err := cryptoutil.Decrypt(s.encKey, enc)
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(plain, &c)
	return c, err
}

var mcpName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,24}$`)
var mcpToolName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func (server mcpRemote) alias(tool string) string { return "mcp_" + server.Name + "__" + tool }
func mcpAllowPrivate() bool                       { return os.Getenv("BLOCKFORGEMD_MCP_ALLOW_PRIVATE") == "true" }
func (server mcpRemote) validate() error {
	if !mcpName.MatchString(server.Name) || strings.Contains(server.Name, "__") || strings.HasSuffix(server.Name, "_") {
		return errors.New("Use 1–24 letters, numbers, hyphens or underscores, with no trailing or double underscore")
	}
	u, err := url.Parse(server.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || (u.Scheme != "https" && !(mcpAllowPrivate() && u.Scheme == "http")) {
		return errors.New("Use an HTTPS MCP URL without credentials, query or fragment")
	}
	if strings.ContainsAny(server.Token, "\r\n") {
		return errors.New("Invalid bearer token")
	}
	for _, tool := range server.Tools {
		if !mcpToolName.MatchString(server.alias(tool)) || tool == "" {
			return fmt.Errorf("Unsupported MCP tool name on %s", server.Name)
		}
	}
	return nil
}

func (s *Server) mcpServersConfig(w http.ResponseWriter, r *http.Request) {
	uid := userFromCtx(r).ID
	current, err := s.mcpConnections(uid)
	if err != nil {
		http.Error(w, "Unable to load MCP connections", 500)
		return
	}
	if r.Method == http.MethodGet {
		for i, c := range current.Servers {
			current.Servers[i].Token = ""
			current.Servers[i].HasToken = c.Token != ""
		}
		respondJSON(w, current)
		return
	}
	var req mcpConnections
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&req) != nil || req.Servers == nil || len(req.Servers) > 12 {
		http.Error(w, "Specify up to 12 servers", 400)
		return
	}
	seen := map[string]bool{}
	for i, c := range req.Servers {
		if err := c.validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if seen[c.Name] {
			http.Error(w, "Use unique server names", 400)
			return
		}
		seen[c.Name] = true
		if c.Tools == nil {
			req.Servers[i].Tools = []string{}
		}
		for _, prev := range current.Servers {
			if prev.Name == c.Name && prev.URL == c.URL && c.Token == "" {
				req.Servers[i].Token = prev.Token
			}
		}
	}
	plain, _ := json.Marshal(req)
	enc, err := cryptoutil.Encrypt(s.encKey, plain)
	if err != nil || s.db.SetEncryptedSecret("mcp-servers:"+uid, enc) != nil {
		http.Error(w, "Unable to save MCP connections", 500)
		return
	}
	respondJSON(w, map[string]string{"status": "ok"})
}

// Check the actual dial address after DNS resolution on every connection.
// Do not forward credentials via redirects or environment proxy settings.
func mcpCheckAddress(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&192 == 64) {
		return errors.New("Private MCP addresses require BLOCKFORGEMD_MCP_ALLOW_PRIVATE=true")
	}
	return nil
}

type mcpTransport struct {
	base  *http.Transport
	token string
}
type mcpBody struct {
	io.Reader
	io.Closer
}

func (t mcpTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	if t.token != "" {
		r.Header.Set("Authorization", "Bearer "+t.token)
	}
	res, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	res.Body = mcpBody{io.LimitReader(res.Body, 2<<20), res.Body}
	return res, nil
}

func (c mcpRemote) run(ctx context.Context, fn func(context.Context, *mcp.ClientSession) error) error {
	if err := c.validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !mcpAllowPrivate() {
		dialer.Control = mcpCheckAddress
	}
	base := &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second}
	defer base.CloseIdleConnections()
	client := &http.Client{Transport: mcpTransport{base, c.Token}, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	transport := &mcp.StreamableClientTransport{Endpoint: c.URL, HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1, MaxEventSize: 2 << 20}
	session, err := mcp.NewClient(mcpIdentity, nil).Connect(ctx, transport, nil)
	if err != nil {
		return fmt.Errorf("Cannot connect to MCP server %s. Check endpoint, network policy and token", c.Name)
	}
	defer session.Close()
	return fn(ctx, session)
}

func (c mcpRemote) discover(ctx context.Context, all bool) ([]toolSpec, error) {
	out := []toolSpec{}
	err := c.run(ctx, func(ctx context.Context, session *mcp.ClientSession) error {
		seen := map[string]bool{}
		for t, err := range session.Tools(ctx, nil) {
			if err != nil || t == nil || seen[t.Name] || len(seen) >= 512 {
				return fmt.Errorf("Invalid or oversized tool list from %s", c.Name)
			}
			seen[t.Name] = true
			schema, ok := t.InputSchema.(map[string]any)
			if !ok || t.Name == "" || !mcpToolName.MatchString(c.alias(t.Name)) {
				continue
			}
			name := t.Name
			if !all {
				if !slices.Contains(c.Tools, t.Name) {
					continue
				}
				name = c.alias(t.Name)
			}
			out = append(out, toolSpec{Name: name, Description: t.Description, InputSchema: schema})
		}
		return nil
	})
	return out, err
}

func (s *Server) mcpDiscover(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		http.Error(w, "Specify server name", 400)
		return
	}
	cfg, err := s.mcpConnections(userFromCtx(r).ID)
	if err != nil {
		http.Error(w, "Unable to load connections", 500)
		return
	}
	for _, c := range cfg.Servers {
		if c.Name != req.Name {
			continue
		}
		tools, err := c.discover(r.Context(), true)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		respondJSON(w, map[string]any{"tools": tools})
		return
	}
	http.Error(w, "Save the server before discovering tools", 404)
}

func (s *Server) remoteTools(ctx context.Context, userID string) ([]toolSpec, error) {
	cfg, err := s.mcpConnections(userID)
	if err != nil {
		return nil, err
	}
	var out []toolSpec
	for _, c := range cfg.Servers {
		if c.Enabled && len(c.Tools) > 0 {
			tools, err := c.discover(ctx, false)
			if err != nil {
				return nil, err
			}
			out = append(out, tools...)
		}
	}
	return out, nil
}

func (s *Server) callRemoteTool(ctx context.Context, userID, name string, args map[string]any) (any, error) {
	cfg, err := s.mcpConnections(userID)
	if err != nil {
		return nil, err
	}
	for _, c := range cfg.Servers {
		if !c.Enabled {
			continue
		}
		for _, tool := range c.Tools {
			if c.alias(tool) != name {
				continue
			}
			var output any
			err := c.run(ctx, func(ctx context.Context, session *mcp.ClientSession) error {
				result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
				if err != nil || result == nil || result.IsError {
					return fmt.Errorf("MCP tool %s failed", name)
				}
				output = result.StructuredContent
				if output == nil {
					output = result.Content
					if len(result.Content) == 1 {
						if text, ok := result.Content[0].(*mcp.TextContent); ok {
							output = text.Text
						}
					}
				}
				return nil
			})
			return output, err
		}
	}
	return nil, errors.New("MCP tool is not allowed")
}
