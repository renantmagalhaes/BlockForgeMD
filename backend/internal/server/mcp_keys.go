package server

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/mattn/go-sqlite3"
)

// Move each old token hash and its exact grants together. Removing the old
// row in the same transaction prevents revoked credentials returning on restart.
func (s *Server) initMCP() error {
	tx, err := s.db.Conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`
 CREATE TABLE IF NOT EXISTS plugin_mcp_keys (
 id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 name TEXT NOT NULL COLLATE NOCASE, token_hash BLOB UNIQUE NOT NULL, policy TEXT NOT NULL,
 created_at INTEGER NOT NULL DEFAULT (unixepoch()), expires_at INTEGER, last_used INTEGER,
 UNIQUE(user_id,name));
 CREATE TABLE IF NOT EXISTS plugin_mcp_events (
 id INTEGER PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 key_id TEXT NOT NULL, name TEXT NOT NULL, event TEXT NOT NULL, outcome TEXT NOT NULL,
 at INTEGER NOT NULL DEFAULT (unixepoch()));
 CREATE INDEX IF NOT EXISTS mcp_events_owner ON plugin_mcp_events(user_id,id);
 CREATE TRIGGER IF NOT EXISTS mcp_trim_history AFTER INSERT ON plugin_mcp_events
 BEGIN
 DELETE FROM plugin_mcp_events WHERE user_id=NEW.user_id AND id <=
 (SELECT id FROM plugin_mcp_events WHERE user_id=NEW.user_id ORDER BY id DESC LIMIT 1 OFFSET 100);
 END;`)
	if err != nil {
		return err
	}
	var legacy bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='plugin_mcp_access')").Scan(&legacy); err != nil {
		return err
	}
	if legacy {
		_, err = tx.Exec(`INSERT INTO plugin_mcp_keys(id,user_id,name,token_hash,policy)
 SELECT lower(hex(randomblob(16))),user_id,'Original key',token_hash,policy FROM plugin_mcp_access
 WHERE token_hash IS NOT NULL AND user_id IN (SELECT id FROM users);
 DROP TABLE plugin_mcp_access;`)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

type mcpKey struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Created  int64  `json:"createdAt"`
	LastUsed *int64 `json:"lastUsed"`
	Expires  *int64 `json:"expiresAt"`
	mcpPolicy
}
type mcpEvent struct {
	KeyID   string `json:"keyId"`
	Name    string `json:"name"`
	Event   string `json:"event"`
	Outcome string `json:"outcome"`
	At      int64  `json:"at"`
}

func recordMCPEvent(db interface {
	Exec(string, ...any) (sql.Result, error)
}, uid, id, name, event, outcome string) error {
	_, err := db.Exec("INSERT INTO plugin_mcp_events(user_id,key_id,name,event,outcome) VALUES(?,?,?,?,?)", uid, id, name, event, outcome)
	return err
}

func (s *Server) listMCPKeys(uid string) ([]mcpKey, []mcpEvent, error) {
	keys := []mcpKey{}
	events := []mcpEvent{}
	rows, err := s.db.Conn.Query("SELECT id,name,created_at,last_used,expires_at,policy FROM plugin_mcp_keys WHERE user_id=? ORDER BY name", uid)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k mcpKey
		var raw []byte
		if err := rows.Scan(&k.ID, &k.Name, &k.Created, &k.LastUsed, &k.Expires, &raw); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal(raw, &k.mcpPolicy); err != nil {
			return nil, nil, err
		}
		keys = append(keys, k)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	history, err := s.db.Conn.Query("SELECT key_id,name,event,outcome,at FROM plugin_mcp_events WHERE user_id=? ORDER BY id DESC LIMIT 100", uid)
	if err != nil {
		return nil, nil, err
	}
	defer history.Close()
	for history.Next() {
		var e mcpEvent
		if err := history.Scan(&e.KeyID, &e.Name, &e.Event, &e.Outcome, &e.At); err != nil {
			return nil, nil, err
		}
		events = append(events, e)
	}
	return keys, events, history.Err()
}

func (s *Server) mcpAccessConfig(w http.ResponseWriter, r *http.Request) {
	uid := userFromCtx(r).ID
	w.Header().Set("Cache-Control", "no-store")
	var available []string
	for _, t := range localTools() {
		available = append(available, t.Name)
	}
	if r.Method == http.MethodGet {
		keys, history, err := s.listMCPKeys(uid)
		if err != nil {
			http.Error(w, "Unable to load MCP access keys", 500)
			return
		}
		respondJSON(w, map[string]any{"keys": keys, "history": history, "availableTools": available})
		return
	}
	var req struct {
		Action  string `json:"action"`
		ID      string `json:"id"`
		Name    string `json:"name"`
		Expires *int64 `json:"expiresAt"`
		mcpPolicy
	}
	req.ReadOnly = true
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&req) != nil {
		http.Error(w, "Invalid key request", 400)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Action == "create" || req.Action == "update" {
		if req.Name == "" || len(req.Name) > 100 || len(req.Workspaces) == 0 || len(req.Tools) == 0 {
			http.Error(w, "Provide a name, workspaces and tools", 400)
			return
		}
		for _, ws := range req.Workspaces {
			if strings.TrimSpace(ws) == "" || strings.HasPrefix(ws, ".") || strings.ContainsAny(ws, "/\\") {
				http.Error(w, "Invalid workspace", 400)
				return
			}
		}
		for _, tool := range req.Tools {
			if !slices.Contains(available, tool) || req.ReadOnly && (tool == "create_page" || tool == "update_page") {
				http.Error(w, "Invalid tool for this access level", 400)
				return
			}
		}
		if req.Expires != nil && (*req.Expires <= time.Now().Unix() || *req.Expires > 253402300799) {
			http.Error(w, "Choose a future expiration", 400)
			return
		}
	}
	req.Enabled = true
	raw, _ := json.Marshal(req.mcpPolicy)
	token := ""
	var hash [32]byte
	if req.Action == "create" || req.Action == "rotate" {
		token = "bfmcp_" + rand.Text()
		hash = sha256.Sum256([]byte(token))
	}
	tx, err := s.db.Conn.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "Unable to save key", 500)
		return
	}
	defer tx.Rollback()
	switch req.Action {
	case "create":
		req.ID = rand.Text()
		_, err = tx.Exec("INSERT INTO plugin_mcp_keys(id,user_id,name,token_hash,policy,expires_at) VALUES(?,?,?,?,?,?)", req.ID, uid, req.Name, hash[:], string(raw), req.Expires)
	case "update":
		err = tx.QueryRow(`UPDATE plugin_mcp_keys SET name=?,policy=?,expires_at=? WHERE user_id=? AND id=? AND (expires_at IS NULL OR expires_at>unixepoch()) RETURNING name`, req.Name, string(raw), req.Expires, uid, req.ID).Scan(&req.Name)
	case "rotate":
		err = tx.QueryRow(`UPDATE plugin_mcp_keys SET token_hash=?,last_used=NULL WHERE user_id=? AND id=? AND (expires_at IS NULL OR expires_at>unixepoch()) RETURNING name`, hash[:], uid, req.ID).Scan(&req.Name)
	case "revoke":
		err = tx.QueryRow("DELETE FROM plugin_mcp_keys WHERE user_id=? AND id=? RETURNING name", uid, req.ID).Scan(&req.Name)
	default:
		http.Error(w, "Choose create, update, rotate or revoke", 400)
		return
	}
	var sqliteErr sqlite3.Error
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "Key not found or expired", 404)
		return
	}
	if errors.As(err, &sqliteErr) && sqliteErr.ExtendedCode == sqlite3.ErrConstraintUnique {
		http.Error(w, "Choose a different key name", 409)
		return
	}
	if err != nil || recordMCPEvent(tx, uid, req.ID, req.Name, req.Action, "ok") != nil || tx.Commit() != nil {
		http.Error(w, "Unable to save MCP key", 500)
		return
	}
	respondJSON(w, map[string]string{"id": req.ID, "token": token})
}
