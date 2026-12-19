package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"blockforgemd/internal/parser"
)

type toolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func localTools() []toolSpec {
	var tools []toolSpec
	add := func(name, description, fields string, required ...string) {
		props := map[string]any{}
		for _, field := range strings.Fields(fields) {
			typ := "string"
			if field == "limit" || field == "offset" {
				typ = "integer"
			}
			props[field] = map[string]any{"type": typ}
		}
		schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		tools = append(tools, toolSpec{name, description, schema})
	}
	const filters = "workspace query status tag assignee start end"
	const list = filters + " limit offset"
	const dates = " Dates YYYY-MM-DD, start inclusive, end exclusive. Status open, completed or column name."
	add("search_pages", "Search title, path or content."+dates, list)
	add("list_tasks", "List task pages."+dates, list)
	add("list_appointments", "List all due-dated vault pages in date order."+dates, list)
	add("get_statistics", "Count pages, tasks and dated pages."+dates, filters)
	add("list_tags", "Count tags on matching pages."+dates, filters)
	add("get_backlinks", "List pages linking to a vault path.", "path limit offset", "path")
	add("get_page", "Read Markdown by workspace-relative vault path including workspace.", "path", "path")
	add("create_page", "Create a Markdown page under an existing workspace.", "path content", "path", "content")
	add("update_page", "Replace a Markdown page with complete Markdown content.", "path content", "path", "content")
	return tools
}

type toolItem struct {
	Path    string   `json:"path,omitempty"`
	Title   string   `json:"title"`
	DueDate string   `json:"dueDate,omitempty"`
	Status  string   `json:"status,omitempty"`
	Tags    []string `json:"tags,omitempty"`
}

func toolString(args map[string]any, key string) string { v, _ := args[key].(string); return v }
func toolPage(items []toolItem, args map[string]any) map[string]any {
	var offset, limit int
	fmt.Sscan(fmt.Sprint(args["offset"]), &offset)
	fmt.Sscan(fmt.Sprint(args["limit"]), &limit)
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	offset = min(max(0, offset), len(items))
	return map[string]any{"items": items[offset : offset+min(limit, len(items)-offset)], "total": len(items), "offset": offset}
}

func allowedToolPath(p string, scope []string) bool {
	if !fs.ValidPath(p) || strings.ContainsAny(p, "\\\x00") || !strings.HasSuffix(p, ".md") || isTrashRelPath(p) {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if strings.HasPrefix(seg, ".") || seg == "assets" {
			return false
		}
	}
	ws, _, nested := strings.Cut(p, "/")
	return scope == nil || (nested && slices.Contains(scope, ws))
}

func (s *Server) callLocalTool(ctx context.Context, userID string, scope []string, name string, args map[string]any) (any, error) {
	if userID == "" {
		return nil, errors.New("authentication required")
	}
	arg := func(k string) string { return toolString(args, k) }
	target := arg("path")
	switch name {
	case "get_page", "create_page", "update_page", "get_backlinks":
		if !allowedToolPath(target, scope) {
			return nil, errors.New("invalid or unauthorized page path")
		}
		if name != "get_backlinks" {
			return s.toolFile(target, name, args)
		}
	case "list_tasks", "list_appointments", "search_pages", "list_tags", "get_statistics":
	default:
		return nil, errors.New("unknown tool")
	}
	start, end := arg("start"), arg("end")
	for _, d := range []string{start, end} {
		if d != "" {
			if _, err := time.Parse(time.DateOnly, d); err != nil {
				return nil, errors.New("expected YYYY-MM-DD")
			}
		}
	}
	if end != "" && start >= end {
		return nil, errors.New("end must follow start")
	}
	query := strings.ToLower(strings.TrimSpace(arg("query")))
	// Fetch only the fields needed for the question. In particular, dates
	// and counts never require loading Markdown bodies or checklist data.
	rows, err := s.db.Conn.QueryContext(ctx, `SELECT f.path,f.title,f.type,
 CASE WHEN ? THEN coalesce(f.content,'') ELSE '' END,
 coalesce(d.value,''),coalesce(a.value,''),coalesce(st.value,''),coalesce(t.value,'')
 FROM files f
 LEFT JOIN front_matter d ON d.file_path=f.path AND d.key='dueDate'
 LEFT JOIN front_matter a ON a.file_path=f.path AND a.key='assignee'
 LEFT JOIN front_matter st ON st.file_path=f.path AND st.key='status'
 LEFT JOIN front_matter t ON t.file_path=f.path AND t.key='tags'
 WHERE (?='' OR instr(f.path,?||'/')=1)
 AND (? OR f.type='task') AND (? OR d.value IS NOT NULL)`,
		query != "" || name == "get_backlinks", arg("workspace"), arg("workspace"), name != "list_tasks", name != "list_appointments" && start == "" && end == "")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []toolItem{}
	counts := map[string]int{"pages": 0, "tasks": 0, "dated": 0}
	tags := map[string]int{}
	for rows.Next() {
		var p, title, kind, body, due, assignee, column, rawTags string
		if err := rows.Scan(&p, &title, &kind, &body, &due, &assignee, &column, &rawTags); err != nil {
			return nil, err
		}
		if !allowedToolPath(p, scope) {
			continue
		}
		if name == "get_backlinks" {
			if p == target {
				continue
			}
			found := false
			for _, m := range mdLinkRe.FindAllStringSubmatch(body, -1) {
				if strings.TrimPrefix(m[2], "/") == target || path.Join(path.Dir(p), m[2]) == target {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if query != "" && !strings.Contains(strings.ToLower(p+" "+title), query) && !strings.Contains(strings.ToLower(body), query) {
			continue
		}
		due = strings.Trim(due, "\"")
		if name == "list_appointments" || start != "" || end != "" {
			if len(due) < 10 || due < start || end != "" && due >= end {
				continue
			}
			if _, err := time.Parse(time.DateOnly, due[:10]); err != nil {
				continue
			}
		}
		if a := arg("assignee"); a != "" && !strings.EqualFold(a, assignee) {
			continue
		}
		status := strings.ToLower(column)
		done := doneColumnNames[status]
		switch st := strings.ToLower(arg("status")); st {
		case "open":
			if done {
				continue
			}
		case "completed":
			if !done {
				continue
			}
		case "":
		default:
			if st != status {
				continue
			}
		}
		var labels []string
		if raw := rawTags; raw != "" && json.Unmarshal([]byte(raw), &labels) != nil {
			labels = strings.Split(raw, ",")
		}
		for i := range labels {
			labels[i] = strings.TrimSpace(labels[i])
		}
		if tag := arg("tag"); tag != "" && !slices.ContainsFunc(labels, func(t string) bool { return strings.EqualFold(t, tag) }) {
			continue
		}
		for _, label := range labels {
			tags[label]++
		}
		counts["pages"]++
		if kind == "task" {
			counts["tasks"]++
		}
		if due != "" {
			counts["dated"]++
		}
		items = append(items, toolItem{p, title, due, column, labels})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if name == "list_tags" {
		return tags, nil
	}
	if name == "get_statistics" {
		return counts, nil
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.DueDate == b.DueDate {
			return a.Path < b.Path
		}
		return a.DueDate != "" && (b.DueDate == "" || a.DueDate < b.DueDate)
	})
	return toolPage(items, args), nil
}

// Refuse symlink components even within the vault, since a link could cross
// workspace boundaries. Root also confines file operations to the vault.
func (s *Server) toolFile(p, name string, args map[string]any) (any, error) {
	root, err := os.OpenRoot(s.rootPath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	create := name == "create_page"
	for segment := p; segment != "."; segment = path.Dir(segment) {
		info, err := root.Lstat(segment)
		if segment == p && create && os.IsNotExist(err) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 || segment == p && !info.Mode().IsRegular() {
			return nil, errors.New("invalid page or missing parent directory")
		}
	}
	if name == "get_page" {
		data, err := root.ReadFile(p)
		if err != nil {
			return nil, err
		}
		return map[string]string{"path": p, "content": string(data)}, nil
	}
	content, ok := args["content"].(string)
	if !ok || len(content) > 2<<20 {
		return nil, errors.New("Markdown content required (maximum 2 MiB)")
	}
	s.watcher.LockPath(p)
	defer s.watcher.UnlockPath(p)
	flags := os.O_WRONLY
	if create {
		flags |= os.O_CREATE | os.O_EXCL
	} else {
		s.saveFileBackup(p, content)
		flags |= os.O_TRUNC
	}
	file, err := root.OpenFile(p, flags, 0644)
	if err != nil {
		return nil, err
	}
	_, err = file.WriteString(content)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return nil, errors.New("page write failed")
	}
	parsed, err := parser.ParseFile(s.rootPath, p)
	if err != nil {
		return nil, err
	}
	if err = s.db.UpsertFile(parsed.Record, parsed.FrontMatter, parsed.Tasks); err != nil {
		return nil, err
	}
	s.broadcastEvent(p)
	return map[string]string{"path": p, "status": "saved"}, nil
}
