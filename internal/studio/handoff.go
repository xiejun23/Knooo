package studio

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
)

// Short-lived turn excerpts must never enter the knowledge index or the workspace export.
const handoffSchema = `
CREATE TABLE IF NOT EXISTS memory_handoffs (
 root_key TEXT PRIMARY KEY,
 repo_key TEXT NOT NULL,
 session TEXT NOT NULL,
 excerpt TEXT NOT NULL,
 expires INTEGER NOT NULL
);`

type MemoryHook struct {
	Event       string `json:"hook_event_name"`
	Cwd         string `json:"cwd"`
	SessionID   string `json:"session_id"`
	LastMessage string `json:"last_assistant_message"`
}

type HookContext struct {
	Project ProjectContextResult
	Handoff string
}

func handoffExcerpt(text string) string {
	text, ok := distill.CleanInputText(text)
	if !ok || strings.Contains(strings.ToLower(text), "<private") || strings.Contains(text, "-----BEGIN ") {
		return ""
	}
	// Skip code blocks, including an unfinished block at the end of a reply.
	var lines []string
	fence := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimLeft(line, "> \t")
		if fence != "" {
			if strings.HasPrefix(line, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:len(line)-len(strings.TrimLeft(line, line[:1]))]
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	reply := strings.Join(strings.Fields(distill.RedactSecrets(strings.Join(lines, "\n"))), " ")
	if distill.LowSignalReply(reply) {
		return ""
	}
	excerpt := []rune(reply)
	if len(excerpt) > 480 {
		return string(excerpt[:479]) + "…"
	}
	return string(excerpt)
}

func hookProject(cwd string) ProjectIdentity {
	if !filepath.IsAbs(cwd) {
		return ProjectIdentity{}
	}
	if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
		return ProjectIdentity{}
	}
	physical, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return ProjectIdentity{}
	}
	scope := ResolveProjectScope(physical)
	_, root := splitRootKey(scope.RootKey)
	if scope.RootKey == "" || isGenericContainerPath(root) {
		return ProjectIdentity{}
	}
	return scope
}

// RunMemoryHook only touches the ready desktop index. A hook must not scan transcripts or start a model.
func RunMemoryHook(ctx context.Context, data, agent string, event MemoryHook, now time.Time) (HookContext, error) {
	var result HookContext
	if agent != "codex" && agent != "claude" || event.Event != "SessionStart" && event.Event != "Stop" {
		return result, nil
	}
	scope := hookProject(event.Cwd)
	if scope.RootKey == "" {
		return result, nil
	}
	if data == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return result, err
		}
		data = filepath.Join(base, "Knooo")
	}
	path := filepath.Join(data, "studio.sqlite")
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return result, nil
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return result, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout=250"); err != nil {
		return result, err
	}
	if event.Event == "Stop" {
		if event.SessionID == "" || len(event.SessionID) > 256 {
			return result, nil
		}
		excerpt := handoffExcerpt(event.LastMessage)
		if excerpt == "" {
			return result, nil
		}
		session := agent + ":" + event.SessionID
		_, err = db.ExecContext(ctx, `INSERT INTO memory_handoffs(root_key,repo_key,session,excerpt,expires)
    SELECT ?,?,?,?,? WHERE NOT EXISTS (SELECT 1 FROM archived_sessions WHERE session=?)
    ON CONFLICT(root_key) DO UPDATE SET repo_key=excluded.repo_key,session=excluded.session,excerpt=excluded.excerpt,expires=excluded.expires`,
			scope.RootKey, scope.RepoKey, session, excerpt, now.Add(24*time.Hour).Unix(), session)
		return result, err
	}

	return readSessionStart(ctx, db, scope, now)
}

func readSessionStart(ctx context.Context, db *sql.DB, scope ProjectIdentity, now time.Time) (HookContext, error) {
	var result HookContext
	// Require the physical project root even when two checkouts advertise the same Git remote.
	err := db.QueryRowContext(ctx, `SELECT excerpt FROM memory_handoffs WHERE root_key=? AND repo_key=? AND expires>?
   AND session NOT IN (SELECT session FROM archived_sessions)`, scope.RootKey, scope.RepoKey, now.Unix()).Scan(&result.Handoff)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	// Bound each source separately so a long backfill cannot evict recent work.
	rows, err := db.QueryContext(ctx, `WITH scoped AS NOT MATERIALIZED (
   SELECT `+selectMemoryColumns+` FROM memory_items
   WHERE root_key=? AND repo_key=? AND session NOT IN (SELECT session FROM archived_sessions)
  )
  SELECT * FROM (SELECT * FROM scoped WHERE source_layer='note' ORDER BY updated DESC,id LIMIT 8)
  UNION ALL SELECT * FROM (SELECT * FROM scoped WHERE source_layer='observer' ORDER BY updated DESC,id LIMIT 8)
  UNION ALL SELECT * FROM (SELECT * FROM scoped WHERE source_layer IN ('review','topic')
   AND status IN ('verified','resolved','open') ORDER BY updated DESC,id LIMIT 48)`, scope.RootKey, scope.RepoKey)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	items, err := scanMemoryRows(rows)
	if err != nil {
		return result, err
	}
	result.Project = buildProjectContext(scope, items, nil, 5)
	return result, nil
}

func (a *app) previewHandoff(w http.ResponseWriter, r *http.Request) {
	cwd := r.URL.Query().Get("cwd")
	if strings.TrimSpace(cwd) == "" {
		http.Error(w, "请提供项目路径", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var scope ProjectIdentity
	if a.demo {
		scope.DisplayPath = cwd
		err := a.db.QueryRowContext(ctx, `SELECT root_key,repo_key,project FROM memory_sessions WHERE project_path=? LIMIT 1`, cwd).
			Scan(&scope.RootKey, &scope.RepoKey, &scope.ProjectName)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "无法读取演示项目", http.StatusInternalServerError)
			return
		}
	} else {
		scope = hookProject(cwd)
	}
	var result HookContext
	if scope.RootKey != "" {
		var err error
		result, err = readSessionStart(ctx, a.db, scope, time.Now())
		if err != nil {
			http.Error(w, "无法读取自动接续内容", http.StatusInternalServerError)
			return
		}
	}
	jsonReply(w, map[string]any{"text": result.AdditionalContext(), "handoff": result.Handoff != ""})
}
