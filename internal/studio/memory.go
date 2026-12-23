package studio

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
	_ "modernc.org/sqlite"
)

const memorySchema = observerSchema + handoffSchema + `
CREATE TABLE IF NOT EXISTS memory_sessions (
	session TEXT PRIMARY KEY,
	agent TEXT NOT NULL,
	agent_variant TEXT NOT NULL DEFAULT '',
	project TEXT NOT NULL DEFAULT '',
	project_path TEXT NOT NULL DEFAULT '',
	project_display_path TEXT NOT NULL DEFAULT '',
	cwd TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL DEFAULT '',
	wsl TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	updated TEXT NOT NULL DEFAULT '',
	repo_key TEXT NOT NULL DEFAULT '',
	root_key TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_memory_sessions_repo ON memory_sessions(repo_key);
CREATE INDEX IF NOT EXISTS idx_memory_sessions_root ON memory_sessions(root_key);

CREATE TABLE IF NOT EXISTS memory_items (
	id TEXT PRIMARY KEY,
	source_layer TEXT NOT NULL,
	session TEXT NOT NULL DEFAULT '',
	note_id INTEGER NOT NULL DEFAULT 0,
	agent TEXT NOT NULL DEFAULT '',
	agent_variant TEXT NOT NULL DEFAULT '',
	project TEXT NOT NULL DEFAULT '',
	repo_key TEXT NOT NULL DEFAULT '',
	root_key TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	problem TEXT NOT NULL DEFAULT '',
	approach TEXT NOT NULL DEFAULT '',
	outcome TEXT NOT NULL DEFAULT '',
	lesson TEXT NOT NULL DEFAULT '',
	exercise TEXT NOT NULL DEFAULT '',
	files_json TEXT NOT NULL DEFAULT '[]',
	evidence_json TEXT NOT NULL DEFAULT '[]',
	updated TEXT NOT NULL DEFAULT '',
	content_hash TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_memory_items_session ON memory_items(session);
CREATE INDEX IF NOT EXISTS idx_memory_items_repo_updated ON memory_items(repo_key, updated DESC);
CREATE INDEX IF NOT EXISTS idx_memory_items_root_updated ON memory_items(root_key, updated DESC);
CREATE INDEX IF NOT EXISTS idx_memory_items_layer ON memory_items(source_layer);

CREATE VIRTUAL TABLE IF NOT EXISTS memory_fts USING fts5(
	item_id UNINDEXED,
	title,
	body,
	files,
	tokenize='unicode61 remove_diacritics 2'
);

CREATE TABLE IF NOT EXISTS agent_memories (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	repo_key TEXT NOT NULL DEFAULT '',
	root_key TEXT NOT NULL DEFAULT '',
	project_name TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'discovery',
	status TEXT NOT NULL DEFAULT 'observed',
	title TEXT NOT NULL,
	problem TEXT NOT NULL DEFAULT '',
	approach TEXT NOT NULL DEFAULT '',
	outcome TEXT NOT NULL DEFAULT '',
	lesson TEXT NOT NULL DEFAULT '',
	files_json TEXT NOT NULL DEFAULT '[]',
	source_agent TEXT NOT NULL DEFAULT '',
	updated TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_agent_memories_repo ON agent_memories(repo_key, updated DESC);
CREATE INDEX IF NOT EXISTS idx_agent_memories_root ON agent_memories(root_key, updated DESC);
`

const standaloneCoreSchema = `
CREATE TABLE IF NOT EXISTS topics (session TEXT PRIMARY KEY, content TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS notes (id INTEGER PRIMARY KEY, session TEXT NOT NULL, content TEXT NOT NULL, UNIQUE(session, content));
CREATE TABLE IF NOT EXISTS settings (name TEXT PRIMARY KEY, content TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS archived_sessions (session TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS reviews (session TEXT PRIMARY KEY, revision TEXT NOT NULL, content TEXT NOT NULL);
`

// MemoryStore serves clean, project-scoped cross-agent memory over Knooo's SQLite index.
type MemoryStore struct {
	db             *sql.DB
	ownsDB         bool
	demo           bool
	home           string
	data           string
	platform       string
	environments   []sessions.Environment
	demoApp        *app
	sessionsHook   func() []sessions.Session
	readMessagesFn func(context.Context, string) ([]sessions.Message, sessions.Session, error)
	initMu         sync.Mutex
	initialized    bool
}

// MemoryIndexItem is the compact progressive-disclosure index row returned by search and timeline calls.
type MemoryIndexItem struct {
	ID        string       `json:"id"`
	Layer     string       `json:"layer"`
	Kind      string       `json:"kind"`
	Status    string       `json:"status"`
	Title     string       `json:"title"`
	Date      string       `json:"date"`
	Agent     string       `json:"agent,omitempty"`
	Project   string       `json:"project,omitempty"`
	Files     []string     `json:"files,omitempty"`
	Score     float64      `json:"score,omitempty"`
	SessionID string       `json:"sessionId,omitempty"`
	Evidence  []string     `json:"evidence,omitempty"`
	Explain   *memoryScore `json:"explain,omitempty"`
}

type memoryScore struct {
	Match   float64 `json:"match"`
	Source  float64 `json:"source"`
	Status  float64 `json:"status"`
	Project float64 `json:"project"`
	Recency float64 `json:"recency"`
	FTS     bool    `json:"fts"`
	Literal bool    `json:"literal"`
	Partial bool    `json:"partial"`
}

// MemoryDetail expands a single indexed memory entry with distilled reasoning and evidence IDs.
type MemoryDetail struct {
	MemoryIndexItem
	Problem  string `json:"problem,omitempty"`
	Approach string `json:"approach,omitempty"`
	Outcome  string `json:"outcome,omitempty"`
	Lesson   string `json:"lesson,omitempty"`
	Exercise string `json:"exercise,omitempty"`
	Updated  string `json:"updated,omitempty"`
}

// ProjectContextResult provides a compact cold-start brief for an agent entering a project.
type ProjectContextResult struct {
	Project      string            `json:"project"`
	DisplayPath  string            `json:"displayPath,omitempty"`
	RepoKey      string            `json:"repoKey,omitempty"`
	RootKey      string            `json:"rootKey,omitempty"`
	AgentsSeen   []string          `json:"agentsSeen,omitempty"`
	CuratedNotes []MemoryDetail    `json:"curatedNotes"`
	Observations []MemoryDetail    `json:"observations"`
	OpenItems    []MemoryDetail    `json:"openItems"`
	RecentIndex  []MemoryIndexItem `json:"recentIndex"`
	TotalMatches int               `json:"totalMatches"`
}

// SearchMemoryParams configures filtered, ranked index search.
type SearchMemoryParams struct {
	Query           string
	Cwd             string
	Scope           string // "project" (default) | "all"
	Kind            string
	File            string
	Agent           string
	Status          string
	IncludeObserved bool
	Limit           int
	explain         bool
}

// TimelineParams configures chronological context lookup around an anchor memory or project.
type TimelineParams struct {
	Cwd      string
	AnchorID string
	Scope    string // "project" (default) | "all"
	Before   int
	After    int
}

// EvidenceParams fetches bounded, cleaned transcript excerpts supporting a memory item or session.
type EvidenceParams struct {
	MemoryID     string
	SessionID    string
	MessageIDs   []string
	ContextTurns int
	MaxChars     int
}

// EvidenceMessage is one cleaned, secret-redacted transcript message.
type EvidenceMessage struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	Timestamp string `json:"timestamp,omitempty"`
	Line      int    `json:"line,omitempty"`
	Text      string `json:"text"`
	Requested bool   `json:"requested,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// EvidenceResult returns grounded transcript snippets without exposing raw full transcripts.
type EvidenceResult struct {
	SessionID    string            `json:"sessionId"`
	Agent        string            `json:"agent,omitempty"`
	Project      string            `json:"project,omitempty"`
	Title        string            `json:"title,omitempty"`
	Messages     []EvidenceMessage `json:"messages"`
	MissingIDs   []string          `json:"missingIds,omitempty"`
	TruncatedAll bool              `json:"truncatedAll,omitempty"`
}

// SaveKnowledgeParams saves durable knowledge contributed by an agent into Knooo.
type SaveKnowledgeParams struct {
	Cwd         string
	Project     string
	Title       string
	Kind        string
	Status      string
	Problem     string
	Approach    string
	Outcome     string
	Lesson      string
	Files       []string
	SourceAgent string
}

// SaveKnowledgeResult reports the persisted agent memory record.
type SaveKnowledgeResult struct {
	ID        string `json:"id"`
	Created   bool   `json:"created"`
	Project   string `json:"project"`
	RepoKey   string `json:"repoKey,omitempty"`
	RootKey   string `json:"rootKey,omitempty"`
	SourceDir string `json:"sourceDir,omitempty"`
}

// MCPStats summarizes what Knooo has indexed for MCP agent recall.
type MCPStats struct {
	Projects      int `json:"projects"`
	Sessions      int `json:"sessions"`
	MemoryItems   int `json:"memoryItems"`
	Notes         int `json:"notes"`
	Reviews       int `json:"reviews"`
	AgentMemories int `json:"agentMemories"`
	Observations  int `json:"observations"`
	OpenItems     int `json:"openItems"`
}

// MCPClientSnippet holds ready-to-paste MCP client configuration.
type MCPClientSnippet struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Format string `json:"format"`
	Path   string `json:"path"`
	Config string `json:"config"`
}

// MCPEnvironment describes one user environment scanned for local AI agent MCP configs.
type MCPEnvironment struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
	WSL      string `json:"wsl,omitempty"`
	Label    string `json:"label"`
	Home     string `json:"home,omitempty"`
	State    string `json:"state"`
}

// MCPInfoPayload powers the desktop UI MCP configuration card.
type MCPInfoPayload struct {
	ExecutablePath string             `json:"executablePath"`
	DataDir        string             `json:"dataDir,omitempty"`
	Platform       string             `json:"platform"`
	Home           string             `json:"home,omitempty"`
	DefaultHome    string             `json:"defaultHome,omitempty"`
	Demo           bool               `json:"demo"`
	Stats          MCPStats           `json:"stats"`
	Environments   []MCPEnvironment   `json:"environments,omitempty"`
	Clients        []MCPClientSnippet `json:"clients"`
	Targets        []MCPTarget        `json:"targets"`
}

// Memory returns a MemoryStore backed by this running studio app.
func (a *app) Memory() *MemoryStore {
	a.mu.RLock()
	envs := slices.Clone(a.coverage.Environments)
	a.mu.RUnlock()
	return &MemoryStore{
		db:           a.db,
		demo:         a.demo,
		home:         a.reader.Home(),
		data:         a.data,
		environments: envs,
		sessionsHook: a.sessionsSnapshot,
		readMessagesFn: func(ctx context.Context, sessionID string) ([]sessions.Message, sessions.Session, error) {
			s, ok := a.session(sessionID)
			if !ok {
				return nil, sessions.Session{}, fmt.Errorf("session %q not found", sessionID)
			}
			loaded, err := s.WithMessages(ctx)
			if err != nil {
				return nil, sessions.Session{}, err
			}
			return loaded.Messages, loaded, nil
		},
	}
}

// OpenMemoryStore opens Knooo's SQLite memory store for standalone CLI/MCP execution without
// launching the GUI or background LLM review workers.
func OpenMemoryStore(home, data string, demo bool) (*MemoryStore, error) {
	if demo {
		a, err := New(nil, "", true)
		if err != nil {
			return nil, err
		}
		m := a.Memory()
		m.demoApp = a
		return m, nil
	}
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, err
		}
	}
	if data == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		data = filepath.Join(dir, "Knooo")
	}
	if err := os.MkdirAll(data, 0700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(data, "studio.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL;` + standaloneCoreSchema + memorySchema); err != nil {
		db.Close()
		return nil, err
	}
	store := &MemoryStore{
		db:     db,
		ownsDB: true,
		home:   home,
		data:   data,
	}
	return store, nil
}

func (m *MemoryStore) ensureReady(ctx context.Context) error {
	if m == nil || m.db == nil || m.demo || m.sessionsHook != nil {
		return nil
	}
	m.initMu.Lock()
	defer m.initMu.Unlock()
	if m.initialized {
		return nil
	}
	if err := m.ensureIndexed(ctx, false); err != nil {
		return err
	}
	m.initialized = true
	return nil
}

// Close closes standalone resources owned by MemoryStore.
func (m *MemoryStore) Close() error {
	if m == nil {
		return nil
	}
	if m.demoApp != nil {
		return m.demoApp.Close()
	}
	if m.ownsDB && m.db != nil {
		return m.db.Close()
	}
	return nil
}

// Sync rebuilds/updates memory items from Knooo's workspace tables, optionally refreshing session metadata.
func (m *MemoryStore) Sync(ctx context.Context, refreshSessions bool) error {
	if m == nil || m.db == nil {
		return nil
	}
	return m.ensureIndexed(ctx, refreshSessions)
}

func (m *MemoryStore) ensureIndexed(ctx context.Context, forceScan bool) error {
	if m.sessionsHook != nil {
		return syncStudioMemory(ctx, m.db, m.sessionsHook())
	}
	needsScan := forceScan
	if !needsScan {
		var missingSessions bool
		err := m.db.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM (
				SELECT session FROM notes
				UNION SELECT session FROM reviews
				UNION SELECT session FROM topics
				UNION SELECT session FROM observations WHERE hidden=0
			) src WHERE src.session <> '' AND NOT EXISTS (SELECT 1 FROM memory_sessions ms WHERE ms.session = src.session)
		)`).Scan(&missingSessions)
		if err != nil {
			return err
		}
		if missingSessions {
			needsScan = true
		} else {
			var count int
			if err := m.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM memory_sessions`).Scan(&count); err == nil && count == 0 {
				needsScan = true
			}
		}
	}
	var scanned []sessions.Session
	if needsScan && !m.demo {
		cachePath := ""
		if m.data != "" {
			cachePath = filepath.Join(m.data, "sessions-cache.v1.zst")
		}
		cached, ok := sessions.ReadCachedSessionHeaders(cachePath)
		if ok && m.cacheCoversReferencedSessions(ctx, cached) {
			scanned = cached
		} else {
			sources := map[string][]string{}
			var rawSources string
			if err := m.db.QueryRowContext(ctx, `SELECT content FROM settings WHERE name='sources'`).Scan(&rawSources); err == nil {
				_ = json.Unmarshal([]byte(rawSources), &sources)
			}
			reader := sessions.New(m.home)
			if cachePath != "" {
				reader.SetCachePath(cachePath)
			}
			// Standalone MCP never enables session-bodies.v1.sqlite archive because the desktop app
			// may hold an exclusive lock on that file.
			scanned, _, _ = reader.ScanReadOnly(sources)
		}
	}
	return syncStudioMemory(ctx, m.db, scanned)
}

func (m *MemoryStore) cacheCoversReferencedSessions(ctx context.Context, cached []sessions.Session) bool {
	byID := make(map[string]bool, len(cached))
	for _, s := range cached {
		byID[s.ID] = true
	}
	rows, err := m.db.QueryContext(ctx, `SELECT session FROM notes UNION SELECT session FROM reviews UNION SELECT session FROM topics UNION SELECT session FROM observations WHERE hidden=0`)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return false
		}
		if id != "" && !byID[id] {
			return false
		}
	}
	return rows.Err() == nil
}

func (a *app) syncMemoryIndex(ctx context.Context) error {
	if a == nil || a.db == nil {
		return nil
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = a.syncMemoryIndexTx(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *app) syncMemoryIndexTx(ctx context.Context, tx *sql.Tx) error {
	items, revisions := a.reviewSnapshot()
	if len(revisions) > 0 {
		if err := validateObserverPrefixes(ctx, tx, items, revisions); err != nil {
			return err
		}
	}
	return syncStudioMemoryTx(ctx, tx, items)
}

func (a *app) syncSessionMemory(ctx context.Context, sessionID string) error {
	if a == nil || a.db == nil {
		return nil
	}
	var matched []sessions.Session
	if s, ok := a.session(sessionID); ok {
		matched = []sessions.Session{s}
	}
	return syncStudioMemory(ctx, a.db, matched)
}

type memoryRow struct {
	ID           string
	Layer        string
	Session      string
	NoteID       int64
	Agent        string
	AgentVariant string
	Project      string
	RepoKey      string
	RootKey      string
	Kind         string
	Status       string
	Title        string
	Problem      string
	Approach     string
	Outcome      string
	Lesson       string
	Exercise     string
	Files        []string
	Evidence     []string
	Updated      string
	ContentHash  string
}

type sessionMetaRow struct {
	Session            string
	Agent              string
	AgentVariant       string
	Project            string
	ProjectPath        string
	ProjectDisplayPath string
	Cwd                string
	Platform           string
	WSL                string
	Path               string
	Title              string
	Updated            string
	RepoKey            string
	RootKey            string
}

func syncStudioMemory(ctx context.Context, db *sql.DB, snapshot []sessions.Session) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := syncStudioMemoryTx(ctx, tx, snapshot); err != nil {
		return err
	}
	return tx.Commit()
}

func syncStudioMemoryTx(ctx context.Context, tx *sql.Tx, snapshot []sessions.Session) error {
	return syncMemoryLayer(ctx, tx, snapshot, "")
}

// An observer batch or visibility edit only changes observations in one session.
func syncMemoryLayer(ctx context.Context, tx *sql.Tx, snapshot []sessions.Session, observerSession string) error {
	if len(snapshot) > 0 {
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO memory_sessions(
			session, agent, agent_variant, project, project_path, project_display_path, cwd, platform, wsl, path, title, updated, repo_key, root_key
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(session) DO UPDATE SET
			agent=excluded.agent,
			agent_variant=excluded.agent_variant,
			project=excluded.project,
			project_path=excluded.project_path,
			project_display_path=excluded.project_display_path,
			cwd=excluded.cwd,
			platform=excluded.platform,
			wsl=excluded.wsl,
			path=excluded.path,
			title=excluded.title,
			updated=excluded.updated,
			repo_key=excluded.repo_key,
			root_key=excluded.root_key`)
		if err != nil {
			return err
		}
		for _, s := range snapshot {
			// Older WSL cache headers lack the location added by a live scan.
			if s.Platform == "" && s.WSL == "" && runtime.GOOS == "linux" && filepath.IsAbs(s.ProjectPath) {
				s.WSL = os.Getenv("WSL_DISTRO_NAME")
			}
			id := resolveSessionProject(s)
			if _, err := stmt.ExecContext(ctx,
				s.ID, s.Agent, s.AgentVariant, id.ProjectName, s.ProjectPath, s.ProjectDisplayPath,
				s.Cwd, s.Platform, s.WSL, s.Path, s.Title, s.Updated, id.RepoKey, id.RootKey,
			); err != nil {
				stmt.Close()
				return err
			}
		}
		stmt.Close()
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM memory_handoffs WHERE expires<=unixepoch() OR session IN (SELECT session FROM archived_sessions)`); err != nil {
		return err
	}
	archived := make(map[string]bool)
	archRows, err := tx.QueryContext(ctx, `SELECT session FROM archived_sessions`)
	if err != nil {
		return err
	}
	for archRows.Next() {
		var id string
		if err := archRows.Scan(&id); err != nil {
			archRows.Close()
			return err
		}
		archived[id] = true
	}
	if err := archRows.Err(); err != nil {
		archRows.Close()
		return err
	}
	archRows.Close()

	metas := make(map[string]sessionMetaRow)
	metaQuery := `SELECT session, agent, agent_variant, project, project_path, project_display_path, cwd, platform, wsl, path, title, updated, repo_key, root_key FROM memory_sessions`
	var params []any
	if observerSession != "" {
		metaQuery += " WHERE session=?"
		params = []any{observerSession}
	}
	metaRows, err := tx.QueryContext(ctx, metaQuery, params...)
	if err != nil {
		return err
	}
	for metaRows.Next() {
		var row sessionMetaRow
		if err := metaRows.Scan(&row.Session, &row.Agent, &row.AgentVariant, &row.Project, &row.ProjectPath, &row.ProjectDisplayPath, &row.Cwd, &row.Platform, &row.WSL, &row.Path, &row.Title, &row.Updated, &row.RepoKey, &row.RootKey); err != nil {
			metaRows.Close()
			return err
		}
		metas[row.Session] = row
	}
	if err := metaRows.Err(); err != nil {
		metaRows.Close()
		return err
	}
	metaRows.Close()

	desired := make(map[string]memoryRow)
	addTopic := func(id, layer, sessionID string, noteID int64, topic distill.Topic, updatedOverride string, skipNoise bool) {
		if sessionID != "" && archived[sessionID] {
			return
		}
		if skipNoise && isLowSignalTopic(topic) {
			return
		}
		if strings.TrimSpace(topic.Title) == "" {
			return
		}
		meta := metas[sessionID]
		updated := updatedOverride
		if updated == "" {
			updated = meta.Updated
		}
		row := memoryRow{
			ID:           id,
			Layer:        layer,
			Session:      sessionID,
			NoteID:       noteID,
			Agent:        meta.Agent,
			AgentVariant: meta.AgentVariant,
			Project:      meta.Project,
			RepoKey:      meta.RepoKey,
			RootKey:      meta.RootKey,
			Kind:         distill.InferTopicKind(topic),
			Status:       normalizeMemoryStatus(topic.Status),
			Title:        distill.RedactSecrets(strings.TrimSpace(topic.Title)),
			Problem:      distill.RedactSecrets(strings.TrimSpace(topic.Problem)),
			Approach:     distill.RedactSecrets(strings.TrimSpace(topic.Approach)),
			Outcome:      distill.RedactSecrets(strings.TrimSpace(topic.Outcome)),
			Lesson:       distill.RedactSecrets(strings.TrimSpace(topic.Lesson)),
			Exercise:     distill.RedactSecrets(strings.TrimSpace(topic.Exercise)),
			Files:        distill.ExtractTopicFiles(topic),
			Evidence:     slices.Clone(topic.Evidence),
			Updated:      updated,
		}
		row.ContentHash = hashMemoryRow(row)
		desired[id] = row
	}

	// Observations coexist with human-facing reviews, including when one is hidden.
	obsQuery := `SELECT id,session,content,updated FROM observations WHERE hidden=0 AND session NOT IN (SELECT session FROM observer_sessions WHERE stale=1)`
	if observerSession != "" {
		obsQuery += " AND session=?"
	}
	observations, err := tx.QueryContext(ctx, obsQuery, params...)
	if err != nil {
		return err
	}
	for observations.Next() {
		var id int64
		var session, content, updated string
		if err := observations.Scan(&id, &session, &content, &updated); err != nil {
			observations.Close()
			return err
		}
		meta, ok := metas[session]
		if !ok || archived[session] {
			continue
		}
		var topic distill.Topic
		if json.Unmarshal([]byte(content), &topic) != nil || observationExclusion(topic) != "" {
			continue
		}
		// A backfilled memory belongs to the original session's timeline.
		if meta.Updated != "" {
			updated = meta.Updated
		}
		addTopic(fmt.Sprintf("observer:%d", id), "observer", session, 0, topic, updated, false)
	}
	if err := observations.Err(); err != nil {
		observations.Close()
		return err
	}
	observations.Close()

	if observerSession != "" {
		return writeMemoryRows(ctx, tx, desired, observerSession)
	}

	// 1. Curated notes (highest trust).
	noteRows, err := tx.QueryContext(ctx, `SELECT id, session, content FROM notes ORDER BY id`)
	if err != nil {
		return err
	}
	type rawNote struct {
		id      int64
		session string
		content string
	}
	var notesList []rawNote
	for noteRows.Next() {
		var r rawNote
		if err := noteRows.Scan(&r.id, &r.session, &r.content); err != nil {
			noteRows.Close()
			return err
		}
		notesList = append(notesList, r)
	}
	if err := noteRows.Err(); err != nil {
		noteRows.Close()
		return err
	}
	noteRows.Close()
	for _, n := range notesList {
		var topic distill.Topic
		if json.Unmarshal([]byte(n.content), &topic) == nil {
			addTopic(fmt.Sprintf("note:%d", n.id), "note", n.session, n.id, topic, "", false)
		}
	}

	// 2. Automated work reviews.
	hasReview := make(map[string]bool)
	reviewRows, err := tx.QueryContext(ctx, `SELECT session, revision, content FROM reviews`)
	if err != nil {
		return err
	}
	type rawReview struct {
		session, revision, content string
	}
	var reviewsList []rawReview
	for reviewRows.Next() {
		var r rawReview
		if err := reviewRows.Scan(&r.session, &r.revision, &r.content); err != nil {
			reviewRows.Close()
			return err
		}
		reviewsList = append(reviewsList, r)
	}
	if err := reviewRows.Err(); err != nil {
		reviewRows.Close()
		return err
	}
	reviewRows.Close()
	for _, r := range reviewsList {
		if archived[r.session] {
			continue
		}
		var stored storedReview
		stored.revision = r.revision
		if stored.decode(r.content) != nil {
			continue
		}
		topics := publicReviewTopics(stored.Topics)
		if len(topics) > 0 {
			hasReview[r.session] = true
		}
		for idx, topic := range topics {
			addTopic(fmt.Sprintf("review:%s:%d", r.session, idx), "review", r.session, 0, topic, "", true)
		}
	}

	// 3. Manual distilled topics (only when reviews didn't supersede them and not raw Local stubs).
	topicRows, err := tx.QueryContext(ctx, `SELECT session, content FROM topics`)
	if err != nil {
		return err
	}
	type rawTopic struct {
		session, content string
	}
	var topicsList []rawTopic
	for topicRows.Next() {
		var r rawTopic
		if err := topicRows.Scan(&r.session, &r.content); err != nil {
			topicRows.Close()
			return err
		}
		topicsList = append(topicsList, r)
	}
	if err := topicRows.Err(); err != nil {
		topicRows.Close()
		return err
	}
	topicRows.Close()
	for _, r := range topicsList {
		if archived[r.session] || hasReview[r.session] {
			continue
		}
		var list []distill.Topic
		if json.Unmarshal([]byte(r.content), &list) != nil {
			continue
		}
		for idx, topic := range list {
			addTopic(fmt.Sprintf("topic:%s:%d", r.session, idx), "topic", r.session, 0, topic, "", true)
		}
	}

	// 4. Agent-contributed durable memories.
	agentRows, err := tx.QueryContext(ctx, `SELECT id, repo_key, root_key, project_name, kind, status, title, problem, approach, outcome, lesson, files_json, source_agent, updated FROM agent_memories ORDER BY id`)
	if err != nil {
		return err
	}
	for agentRows.Next() {
		var id int64
		var repoKey, rootKey, projectName, kind, status, title, problem, approach, outcome, lesson, filesJSON, sourceAgent, updated string
		if err := agentRows.Scan(&id, &repoKey, &rootKey, &projectName, &kind, &status, &title, &problem, &approach, &outcome, &lesson, &filesJSON, &sourceAgent, &updated); err != nil {
			agentRows.Close()
			return err
		}
		var files []string
		_ = json.Unmarshal([]byte(filesJSON), &files)
		row := memoryRow{
			ID:       fmt.Sprintf("agent:%d", id),
			Layer:    "agent_note",
			NoteID:   id,
			Agent:    sourceAgent,
			Project:  projectName,
			RepoKey:  repoKey,
			RootKey:  rootKey,
			Kind:     distill.NormalizeTopicKind(kind),
			Status:   normalizeMemoryStatus(status),
			Title:    distill.RedactSecrets(strings.TrimSpace(title)),
			Problem:  distill.RedactSecrets(strings.TrimSpace(problem)),
			Approach: distill.RedactSecrets(strings.TrimSpace(approach)),
			Outcome:  distill.RedactSecrets(strings.TrimSpace(outcome)),
			Lesson:   distill.RedactSecrets(strings.TrimSpace(lesson)),
			Files:    distill.NormalizeTopicFiles(files),
			Updated:  updated,
		}
		if row.Kind == "" {
			row.Kind = distill.InferTopicKind(distill.Topic{Title: row.Title, Problem: row.Problem, Approach: row.Approach, Outcome: row.Outcome, Lesson: row.Lesson, Status: row.Status})
		}
		row.ContentHash = hashMemoryRow(row)
		desired[row.ID] = row
	}
	if err := agentRows.Err(); err != nil {
		agentRows.Close()
		return err
	}
	agentRows.Close()

	return writeMemoryRows(ctx, tx, desired, "")
}

func writeMemoryRows(ctx context.Context, tx *sql.Tx, desired map[string]memoryRow, observerSession string) error {
	// Diff against existing memory_items so unchanged items touch zero FTS rows.
	existing := make(map[string]string)
	query := "SELECT id,content_hash FROM memory_items"
	var args []any
	if observerSession != "" {
		query += " WHERE session=? AND source_layer='observer'"
		args = []any{observerSession}
	}
	existRows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	for existRows.Next() {
		var id, hash string
		if err := existRows.Scan(&id, &hash); err != nil {
			existRows.Close()
			return err
		}
		existing[id] = hash
	}
	if err := existRows.Err(); err != nil {
		existRows.Close()
		return err
	}
	existRows.Close()

	for id := range existing {
		if _, keep := desired[id]; !keep {
			if _, err := tx.ExecContext(ctx, `DELETE FROM memory_items WHERE id=?`, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM memory_fts WHERE item_id=?`, id); err != nil {
				return err
			}
		}
	}

	upsertItem, err := tx.PrepareContext(ctx, `INSERT INTO memory_items(
		id, source_layer, session, note_id, agent, agent_variant, project, repo_key, root_key,
		kind, status, title, problem, approach, outcome, lesson, exercise, files_json, evidence_json, updated, content_hash
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		source_layer=excluded.source_layer,
		session=excluded.session,
		note_id=excluded.note_id,
		agent=excluded.agent,
		agent_variant=excluded.agent_variant,
		project=excluded.project,
		repo_key=excluded.repo_key,
		root_key=excluded.root_key,
		kind=excluded.kind,
		status=excluded.status,
		title=excluded.title,
		problem=excluded.problem,
		approach=excluded.approach,
		outcome=excluded.outcome,
		lesson=excluded.lesson,
		exercise=excluded.exercise,
		files_json=excluded.files_json,
		evidence_json=excluded.evidence_json,
		updated=excluded.updated,
		content_hash=excluded.content_hash`)
	if err != nil {
		return err
	}
	defer upsertItem.Close()

	delFTS, err := tx.PrepareContext(ctx, `DELETE FROM memory_fts WHERE item_id=?`)
	if err != nil {
		return err
	}
	defer delFTS.Close()

	insFTS, err := tx.PrepareContext(ctx, `INSERT INTO memory_fts(item_id, title, body, files) VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	defer insFTS.Close()

	for id, row := range desired {
		if prevHash, ok := existing[id]; ok && prevHash == row.ContentHash {
			continue
		}
		filesRaw, _ := json.Marshal(nonNilStrings(row.Files))
		evRaw, _ := json.Marshal(nonNilStrings(row.Evidence))
		if _, err := upsertItem.ExecContext(ctx,
			row.ID, row.Layer, row.Session, row.NoteID, row.Agent, row.AgentVariant,
			row.Project, row.RepoKey, row.RootKey, row.Kind, row.Status, row.Title,
			row.Problem, row.Approach, row.Outcome, row.Lesson, row.Exercise,
			string(filesRaw), string(evRaw), row.Updated, row.ContentHash,
		); err != nil {
			return err
		}
		if _, err := delFTS.ExecContext(ctx, row.ID); err != nil {
			return err
		}
		titleTok := tokenizeSearchText(row.Title)
		bodyTok := tokenizeSearchText(strings.Join([]string{
			row.Problem, row.Approach, row.Outcome, row.Lesson, row.Exercise, row.Project, row.Kind, row.Agent,
		}, " "))
		filesTok := tokenizeSearchText(strings.Join(row.Files, " "))
		if _, err := insFTS.ExecContext(ctx, row.ID, titleTok, bodyTok, filesTok); err != nil {
			return err
		}
	}

	return nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

var mechanicalNoiseTitle = regexp.MustCompile(`(?i)^(?:(?:推送|提交|合并|拉取|同步|清理).*(?:暂存区|远端|远程|分支|代码)|git\s+(?:push|commit|pull|merge|rebase|stash|status)\b)`)

func isLowSignalTopic(t distill.Topic) bool {
	title := strings.TrimSpace(t.Title)
	problem := strings.TrimSpace(t.Problem)
	approach := strings.TrimSpace(t.Approach)
	outcome := strings.TrimSpace(t.Outcome)
	lesson := strings.TrimSpace(t.Lesson)
	if title == "" {
		return true
	}
	if problem == "" && approach == "" && outcome == "" && lesson == "" {
		return true
	}
	if normalizeMemoryStatus(t.Status) == "observed" && approach == "" && outcome == "" && lesson == "" {
		return true
	}
	if mechanicalNoiseTitle.MatchString(title) && lesson == "" && utf8.RuneCountInString(approach) < 40 {
		return true
	}
	return false
}

func normalizeMemoryStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "verified", "resolved", "open", "observed":
		return strings.ToLower(strings.TrimSpace(status))
	default:
		return "observed"
	}
}

func hashMemoryRow(r memoryRow) string {
	raw, _ := json.Marshal(struct {
		Layer, Session, Agent, AgentVariant, Project, RepoKey, RootKey, Kind, Status string
		NoteID                                                                       int64
		Title, Problem, Approach, Outcome, Lesson, Exercise, Updated                 string
		Files, Evidence                                                              []string
	}{
		r.Layer, r.Session, r.Agent, r.AgentVariant, r.Project, r.RepoKey, r.RootKey, r.Kind, r.Status,
		r.NoteID, r.Title, r.Problem, r.Approach, r.Outcome, r.Lesson, r.Exercise, r.Updated,
		r.Files, r.Evidence,
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func memoryIndexFromRow(r memoryRow) MemoryIndexItem {
	return MemoryIndexItem{
		ID:        r.ID,
		Layer:     r.Layer,
		Kind:      r.Kind,
		Status:    r.Status,
		Title:     r.Title,
		Date:      formatMemoryDate(r.Updated),
		Agent:     formatAgentDisplay(r.Agent, r.AgentVariant),
		Project:   r.Project,
		Files:     r.Files,
		SessionID: r.Session,
	}
}

func memoryDetailFromRow(r memoryRow) MemoryDetail {
	index := memoryIndexFromRow(r)
	index.Evidence = r.Evidence
	return MemoryDetail{
		MemoryIndexItem: index,
		Problem:         r.Problem,
		Approach:        r.Approach,
		Outcome:         r.Outcome,
		Lesson:          r.Lesson,
		Exercise:        r.Exercise,
		Updated:         r.Updated,
	}
}

func formatAgentDisplay(agent, variant string) string {
	if agent == "" {
		return ""
	}
	if variant != "" {
		return agent + ":" + variant
	}
	return agent
}

func formatMemoryDate(updated string) string {
	if updated == "" {
		return ""
	}
	if ts, err := time.Parse(time.RFC3339Nano, updated); err == nil {
		return ts.Local().Format("2006-01-02")
	}
	if len(updated) >= 10 {
		return updated[:10]
	}
	return updated
}

func scanMemoryRows(rows *sql.Rows) ([]memoryRow, error) {
	var out []memoryRow
	for rows.Next() {
		var r memoryRow
		var filesJSON, evJSON string
		if err := rows.Scan(
			&r.ID, &r.Layer, &r.Session, &r.NoteID, &r.Agent, &r.AgentVariant,
			&r.Project, &r.RepoKey, &r.RootKey, &r.Kind, &r.Status, &r.Title,
			&r.Problem, &r.Approach, &r.Outcome, &r.Lesson, &r.Exercise,
			&filesJSON, &evJSON, &r.Updated,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(filesJSON), &r.Files)
		_ = json.Unmarshal([]byte(evJSON), &r.Evidence)
		out = append(out, r)
	}
	return out, rows.Err()
}

const selectMemoryColumns = `id, source_layer, session, note_id, agent, agent_variant, project, repo_key, root_key, kind, status, title, problem, approach, outcome, lesson, exercise, files_json, evidence_json, updated`

func (m *MemoryStore) memoryRowsForRepo(ctx context.Context, repoKey string) ([]memoryRow, error) {
	query := `SELECT ` + selectMemoryColumns + ` FROM memory_items`
	var args []any
	if repoKey != "" {
		// Sessions without Git metadata can still match by project path.
		query += ` WHERE repo_key IN (?, '')`
		args = []any{repoKey}
	}
	rows, err := m.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMemoryRows(rows)
}

func (m *MemoryStore) loadProjectMatchedRows(ctx context.Context, cwd, scopeName, anchorID string) (ProjectIdentity, []memoryRow, map[string]int, error) {
	var scope ProjectIdentity
	scopeName = strings.ToLower(strings.TrimSpace(scopeName))
	cwd = strings.TrimSpace(cwd)
	switch scopeName {
	case "", "project":
		if cwd == "" && anchorID == "" {
			return scope, nil, nil, errors.New("cwd is required for project scope")
		}
		scope = ResolveProjectScope(cwd)
	case "all":
	default:
		return scope, nil, nil, errors.New("scope must be project or all")
	}
	if err := m.ensureReady(ctx); err != nil {
		return scope, nil, nil, err
	}
	all, err := m.memoryRowsForRepo(ctx, scope.RepoKey)
	if err != nil {
		return scope, nil, nil, err
	}
	if scopeName == "all" {
		strength := make(map[string]int, len(all))
		for _, r := range all {
			strength[r.ID] = 1
		}
		return scope, all, strength, nil
	}
	if cwd == "" {
		idx := slices.IndexFunc(all, func(r memoryRow) bool { return r.ID == anchorID })
		if idx < 0 {
			return scope, nil, nil, errors.New("timeline anchor not found")
		}
		anchor := all[idx]
		scope.RepoKey, scope.RootKey, scope.ProjectName = anchor.RepoKey, anchor.RootKey, anchor.Project
		scope.Explicit = scope.RepoKey == "" && scope.RootKey == ""
	}

	matched := make([]memoryRow, 0, len(all))
	strength := make(map[string]int)
	for _, r := range all {
		score := matchesProjectScope(scope, r.RepoKey, r.RootKey, r.Project, m.demo)
		// A timeline anchor identifies a specific root, not its parent or nested projects.
		if cwd == "" && !scope.Explicit && score < 3 {
			continue
		}
		if score > 0 {
			matched = append(matched, r)
			strength[r.ID] = score
		}
	}
	return scope, matched, strength, nil
}

// GetProjectContext builds a compact cold-start context brief across all agents for one project.
func (m *MemoryStore) GetProjectContext(ctx context.Context, cwd string, limit int) (ProjectContextResult, error) {
	if limit <= 0 {
		limit = 12
	}
	if limit > 30 {
		limit = 30
	}
	scope, rows, strengths, err := m.loadProjectMatchedRows(ctx, cwd, "project", "")
	if err != nil {
		return ProjectContextResult{}, err
	}
	return buildProjectContext(scope, rows, strengths, limit), nil
}

func buildProjectContext(scope ProjectIdentity, rows []memoryRow, strengths map[string]int, limit int) ProjectContextResult {
	res := ProjectContextResult{
		Project:      scope.ProjectName,
		DisplayPath:  scope.DisplayPath,
		RepoKey:      scope.RepoKey,
		RootKey:      scope.RootKey,
		CuratedNotes: []MemoryDetail{},
		Observations: []MemoryDetail{},
		OpenItems:    []MemoryDetail{},
		RecentIndex:  []MemoryIndexItem{},
		TotalMatches: len(rows),
	}
	if len(rows) == 0 {
		return res
	}

	// Sort deterministically: higher authority & higher project match & newer timestamp first.
	slices.SortStableFunc(rows, func(a, b memoryRow) int {
		if c := cmp.Compare(strengths[b.ID], strengths[a.ID]); c != 0 {
			return c
		}
		if c := cmp.Compare(layerAuthority(b.Layer), layerAuthority(a.Layer)); c != 0 {
			return c
		}
		if c := compareTimeDesc(a.Updated, b.Updated); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	rows = deduplicateMemoryRows(rows, nil)
	res.TotalMatches = len(rows)

	agentSet := make(map[string]bool)
	for _, r := range rows {
		if r.Layer != "agent_note" && r.Project != "" && strengths[r.ID] >= 3 && (res.Project == "" || strings.EqualFold(res.Project, scope.ProjectName)) {
			res.Project = r.Project
		}
		if res.RepoKey == "" && r.RepoKey != "" && strengths[r.ID] >= 3 {
			res.RepoKey = r.RepoKey
		}
		if a := formatAgentDisplay(r.Agent, r.AgentVariant); a != "" {
			agentSet[a] = true
		}
	}
	for a := range agentSet {
		res.AgentsSeen = append(res.AgentsSeen, a)
	}
	slices.Sort(res.AgentsSeen)

	used := make(map[string]bool)
	const maxCurated, maxObservations = 8, 3
	now := time.Now()
	for _, r := range rows {
		if r.Layer == "note" && len(res.CuratedNotes) < maxCurated {
			res.CuratedNotes = append(res.CuratedNotes, memoryDetailFromRow(r))
			used[r.ID] = true
		}
		if r.Layer == "observer" && len(res.Observations) < maxObservations && !agedObservation(r.Status, r.Updated, now) {
			res.Observations = append(res.Observations, memoryDetailFromRow(r))
			used[r.ID] = true
		}
	}

	// Collect recent, non-superseded open follow-ups across all agents sorted newest first.
	var latestProjectTime time.Time
	var resolvedRows []memoryRow
	for _, r := range rows {
		// Inferred knowledge should not close or age out human-facing follow-ups.
		if r.Layer == "agent_note" || r.Layer == "observer" {
			continue
		}
		if ts, err := time.Parse(time.RFC3339Nano, r.Updated); err == nil && ts.After(latestProjectTime) {
			latestProjectTime = ts
		}
		if r.Status == "verified" || r.Status == "resolved" {
			resolvedRows = append(resolvedRows, r)
		}
	}
	openRows := make([]memoryRow, 0)
	for _, r := range rows {
		if used[r.ID] || r.Layer == "agent_note" || r.Layer == "observer" || r.Status != "open" {
			continue
		}
		if !latestProjectTime.IsZero() {
			if ts, err := time.Parse(time.RFC3339Nano, r.Updated); err == nil && latestProjectTime.Sub(ts) > 14*24*time.Hour {
				continue
			}
		}
		if isSupersededOpen(r, resolvedRows) {
			continue
		}
		openRows = append(openRows, r)
	}
	slices.SortStableFunc(openRows, func(a, b memoryRow) int {
		if c := compareTimeDesc(a.Updated, b.Updated); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	const maxOpen = 8
	for _, r := range openRows {
		if len(res.OpenItems) >= maxOpen {
			break
		}
		res.OpenItems = append(res.OpenItems, memoryDetailFromRow(r))
		used[r.ID] = true
	}

	// Keep unsourced agent titles discoverable after the project highlights.
	recentRows := make([]memoryRow, 0)
	for _, r := range rows {
		if !used[r.ID] && r.Layer != "observer" && (r.Status != "open" || r.Layer == "agent_note") {
			recentRows = append(recentRows, r)
		}
	}
	slices.SortStableFunc(recentRows, func(a, b memoryRow) int {
		if (a.Layer == "agent_note") != (b.Layer == "agent_note") {
			return cmp.Compare(layerAuthority(b.Layer), layerAuthority(a.Layer))
		}
		if c := compareTimeDesc(a.Updated, b.Updated); c != 0 {
			return c
		}
		if c := cmp.Compare(statusWeight(b.Status), statusWeight(a.Status)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	for _, r := range recentRows {
		if len(res.RecentIndex) >= limit {
			break
		}
		res.RecentIndex = append(res.RecentIndex, memoryIndexFromRow(r))
	}
	return res
}

// SearchMemory searches Knooo's indexed knowledge and work reviews with FTS5 + quality ranking.
func (m *MemoryStore) SearchMemory(ctx context.Context, params SearchMemoryParams) ([]MemoryIndexItem, error) {
	_, scopedRows, strengths, err := m.loadProjectMatchedRows(ctx, params.Cwd, params.Scope, "")
	if err != nil {
		return nil, err
	}
	return m.rankMemory(ctx, params, scopedRows, strengths)
}

// rankMemory filters and reorders scopedRows in place.
func (m *MemoryStore) rankMemory(ctx context.Context, params SearchMemoryParams, scopedRows []memoryRow, strengths map[string]int) ([]MemoryIndexItem, error) {
	limit := params.Limit
	if limit <= 0 {
		limit = 15
	}
	if limit > 40 {
		limit = 40
	}
	if len(scopedRows) == 0 {
		return []MemoryIndexItem{}, nil
	}
	kindFilter := distill.NormalizeTopicKind(params.Kind)
	fileFilter := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(params.File, `\`, "/")))
	agentFilter := strings.ToLower(strings.TrimSpace(params.Agent))
	statusFilter := strings.ToLower(strings.TrimSpace(params.Status))

	matchesFilters := func(r memoryRow) bool {
		if !params.IncludeObserved && r.Status == "observed" && r.Layer != "note" && r.Layer != "agent_note" && r.Layer != "observer" && r.Outcome == "" && r.Lesson == "" {
			return false
		}
		if kindFilter != "" && r.Kind != kindFilter {
			return false
		}
		if statusFilter != "" && r.Status != statusFilter {
			return false
		}
		if agentFilter != "" {
			full := strings.ToLower(formatAgentDisplay(r.Agent, r.AgentVariant))
			if strings.ToLower(r.Agent) != agentFilter && full != agentFilter {
				return false
			}
		}
		if fileFilter != "" {
			hitFile := false
			for _, f := range r.Files {
				if strings.Contains(strings.ToLower(f), fileFilter) {
					hitFile = true
					break
				}
			}
			if !hitFile {
				combined := strings.ToLower(strings.ReplaceAll(r.Title+" "+r.Problem+" "+r.Approach+" "+r.Outcome, `\`, "/"))
				if !strings.Contains(combined, fileFilter) {
					return false
				}
			}
		}
		return true
	}

	candidates := slices.DeleteFunc(scopedRows, func(r memoryRow) bool { return !matchesFilters(r) })
	ftsScores := make(map[string]float64)
	query := strings.TrimSpace(params.Query)
	var lowerQuery string
	var bigrams []string
	if query != "" && len(candidates) > 0 {
		keywords := strings.TrimSpace(memoryQuestionPhrases.ReplaceAllString(query, " "))
		if expr := buildMemoryFTSQuery(keywords); expr != "" {
			// Apply the project and user filters before scoring. A global top-N drops
			// valid project hits whenever another repository dominates the results.
			ids := make([]string, len(candidates))
			for i, row := range candidates {
				ids[i] = row.ID
			}
			rawIDs, _ := json.Marshal(ids)
			rows, err := m.db.QueryContext(ctx,
				`SELECT item_id, -bm25(memory_fts, 0, 3.0, 1.5, 2.5)
				 FROM memory_fts WHERE memory_fts MATCH ? AND item_id IN (SELECT value FROM json_each(?))`, expr, string(rawIDs))
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			for rows.Next() {
				var id string
				var score float64
				if err := rows.Scan(&id, &score); err != nil {
					return nil, err
				}
				ftsScores[id] = score + 4.0
			}
			if err := rows.Err(); err != nil {
				return nil, err
			}
		}
		lowerQuery = strings.ToLower(strings.ReplaceAll(keywords, `\`, "/"))
		if len(ftsScores) == 0 && keywords != "" && strings.IndexFunc(keywords, func(r rune) bool { return !isHanRune(r) }) < 0 {
			bigrams = strings.Fields(tokenizeSearchText(keywords))[1:]
		}
	}

	now := time.Now()
	scored := make(map[string]float64, len(candidates))
	var explanations map[string]memoryScore
	if params.explain && query != "" {
		explanations = make(map[string]memoryScore)
	}
	candidates = slices.DeleteFunc(candidates, func(r memoryRow) bool {
		fts, matched := ftsScores[r.ID]
		literal, partial := literalQueryBonus(r, lowerQuery, bigrams)
		if query != "" && !matched && literal == 0 {
			return true
		}
		s := memoryScore{
			Match:   fts + literal,
			Source:  float64(layerAuthority(r.Layer)) * 3.0,
			Project: float64(strengths[r.ID]) * 2.0,
			Recency: recencyScore(r.Updated, now),
			FTS:     matched,
			Literal: literal > 0 && !partial,
			Partial: partial,
		}
		if r.Layer != "agent_note" {
			s.Status = float64(statusWeight(r.Status)) * 1.5
		}
		scored[r.ID] = s.Match + s.Source + s.Status + s.Project + s.Recency
		if explanations != nil {
			explanations[r.ID] = s
		}
		return false
	})

	slices.SortStableFunc(candidates, func(a, b memoryRow) int {
		if c := cmp.Compare(scored[b.ID], scored[a.ID]); c != 0 {
			return c
		}
		if c := compareTimeDesc(a.Updated, b.Updated); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	candidates = deduplicateMemoryRows(candidates, scored)
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}

	out := make([]MemoryIndexItem, 0, len(candidates))
	for _, r := range candidates {
		item := memoryIndexFromRow(r)
		item.Score = float64(int(scored[r.ID]*100)) / 100
		if explanations != nil {
			s := explanations[r.ID]
			s.Match = float64(int(s.Match*100)) / 100
			item.Explain = &s
			item.Evidence = r.Evidence[:min(1, len(r.Evidence))]
		}
		out = append(out, item)
	}
	return out, nil
}

// GetTimeline returns chronological cross-agent memory entries around an anchor ID or at the tail of a project.
func (m *MemoryStore) GetTimeline(ctx context.Context, params TimelineParams) ([]MemoryIndexItem, error) {
	before := params.Before
	if before <= 0 {
		before = 5
	}
	after := params.After
	if after <= 0 {
		after = 5
	}
	before = min(before, 20)
	after = min(after, 20)

	anchorID := strings.TrimSpace(params.AnchorID)
	_, rows, _, err := m.loadProjectMatchedRows(ctx, params.Cwd, params.Scope, anchorID)
	if err != nil {
		return nil, err
	}
	return sliceTimeline(rows, anchorID, before, after), nil
}

func sliceTimeline(rows []memoryRow, anchorID string, before, after int) []MemoryIndexItem {
	if len(rows) == 0 {
		return []MemoryIndexItem{}
	}
	slices.SortStableFunc(rows, func(a, b memoryRow) int {
		if c := compareTimeAsc(a.Updated, b.Updated); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	// Keep the requested anchor even when a note or observation duplicates it.
	var anchorPriority map[string]float64
	if anchorID != "" {
		anchorPriority = map[string]float64{anchorID: 1}
	}
	rows = deduplicateMemoryRows(rows, anchorPriority)
	start, end := max(0, len(rows)-(before+after+1)), len(rows)
	if anchorID != "" {
		if idx := slices.IndexFunc(rows, func(r memoryRow) bool { return r.ID == anchorID }); idx >= 0 {
			start = max(0, idx-before)
			end = min(len(rows), idx+after+1)
		}
	}
	out := make([]MemoryIndexItem, 0, end-start)
	for _, r := range rows[start:end] {
		out = append(out, memoryIndexFromRow(r))
	}
	return out
}

// GetMemoryDetails returns full distilled details for the requested memory IDs.
func (m *MemoryStore) GetMemoryDetails(ctx context.Context, ids []string) ([]MemoryDetail, error) {
	if err := m.ensureReady(ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []MemoryDetail{}, nil
	}
	if len(ids) > 20 {
		ids = ids[:20]
	}
	placeholders := strings.Repeat("?,", len(ids)-1) + "?"
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := m.db.QueryContext(ctx, `SELECT `+selectMemoryColumns+` FROM memory_items WHERE id IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanMemoryRows(rows)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]MemoryDetail, len(list))
	for _, r := range list {
		byID[r.ID] = memoryDetailFromRow(r)
	}
	out := make([]MemoryDetail, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if detail, ok := byID[id]; ok {
			out = append(out, detail)
		}
	}
	return out, nil
}

func safeTranscriptText(text string) string {
	lower := strings.ToLower(text)
	if strings.Contains(lower, "<private") || strings.Contains(lower, "</private") || strings.Contains(text, "-----BEGIN ") {
		return "[REDACTED]"
	}
	return distill.RedactSecrets(text)
}

// GetEvidence retrieves cleaned, secret-redacted transcript excerpts for specific evidence IDs.
func (m *MemoryStore) GetEvidence(ctx context.Context, params EvidenceParams) (EvidenceResult, error) {
	if err := m.ensureReady(ctx); err != nil {
		return EvidenceResult{}, err
	}
	sessionID := strings.TrimSpace(params.SessionID)
	wantedIDs := slices.Clone(params.MessageIDs)
	if params.MemoryID != "" {
		var memSession, evJSON string
		err := m.db.QueryRowContext(ctx, `SELECT session, evidence_json FROM memory_items WHERE id=?`, strings.TrimSpace(params.MemoryID)).Scan(&memSession, &evJSON)
		if errors.Is(err, sql.ErrNoRows) {
			return EvidenceResult{}, fmt.Errorf("memory item %q not found", params.MemoryID)
		}
		if err != nil {
			return EvidenceResult{}, err
		}
		if sessionID != "" && sessionID != memSession {
			return EvidenceResult{}, errors.New("sessionId does not match the memory")
		}
		sessionID = memSession
		if len(wantedIDs) == 0 {
			_ = json.Unmarshal([]byte(evJSON), &wantedIDs)
		}
	}
	if sessionID == "" {
		return EvidenceResult{}, errors.New("sessionId or memoryId with a backing session is required")
	}
	var isArchived bool
	if err := m.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM archived_sessions WHERE session=?)`, sessionID).Scan(&isArchived); err != nil {
		return EvidenceResult{}, err
	}
	if isArchived {
		return EvidenceResult{}, fmt.Errorf("session %q is archived and excluded from memory recall", sessionID)
	}

	var messages []sessions.Message
	var meta sessionMetaRow
	if m.readMessagesFn != nil {
		loaded, sess, err := m.readMessagesFn(ctx, sessionID)
		if err != nil {
			return EvidenceResult{}, err
		}
		messages = loaded
		meta = sessionMetaRow{
			Session:      sess.ID,
			Agent:        sess.Agent,
			AgentVariant: sess.AgentVariant,
			Project:      sess.Project,
			Title:        sess.Title,
		}
	} else {
		err := m.db.QueryRowContext(ctx, `SELECT session, agent, agent_variant, project, path, title FROM memory_sessions WHERE session=?`, sessionID).
			Scan(&meta.Session, &meta.Agent, &meta.AgentVariant, &meta.Project, &meta.Path, &meta.Title)
		if errors.Is(err, sql.ErrNoRows) {
			return EvidenceResult{}, fmt.Errorf("session %q metadata not found", sessionID)
		}
		if err != nil {
			return EvidenceResult{}, err
		}
		var readErr error
		messages, readErr = sessions.ReadTranscriptMessages(meta.Agent, meta.Path, meta.Session)
		if errors.Is(readErr, os.ErrNotExist) && meta.Agent == "codex" && strings.HasSuffix(meta.Path, ".jsonl") {
			messages, readErr = sessions.ReadTranscriptMessages(meta.Agent, meta.Path+".zst", meta.Session)
		}
		if readErr != nil {
			return EvidenceResult{}, fmt.Errorf("read session transcript: %w", readErr)
		}
	}

	if id, ok := strings.CutPrefix(strings.TrimSpace(params.MemoryID), "observer:"); ok {
		var content string
		if err := m.db.QueryRowContext(ctx, `SELECT content FROM observations WHERE id=? AND session=? AND hidden=0`, id, sessionID).Scan(&content); err != nil {
			return EvidenceResult{}, err
		}
		var topic distill.Topic
		if json.Unmarshal([]byte(content), &topic) != nil || topic.EvidenceStale || len(topic.Evidence) == 0 ||
			checkTopicEvidence([]distill.Topic{topic}, messages)[0].EvidenceStale {
			return EvidenceResult{}, errors.New("observer evidence has changed; review the original transcript")
		}
	}

	contextTurns := max(0, min(params.ContextTurns, 2))
	maxChars := params.MaxChars
	if maxChars <= 0 {
		maxChars = 6000
	}
	if maxChars > 16000 {
		maxChars = 16000
	}

	wanted := make(map[string]bool, len(wantedIDs))
	for _, id := range wantedIDs {
		if id = strings.TrimSpace(id); id != "" {
			wanted[id] = true
		}
	}
	include := make([]bool, len(messages))
	found := make(map[string]bool, len(wanted))
	if len(wanted) == 0 {
		// If no specific message IDs requested, return the last few clean messages instead of dumping the whole transcript.
		start := max(0, len(messages)-4)
		for i := start; i < len(messages); i++ {
			include[i] = true
		}
	} else {
		for i, msg := range messages {
			if wanted[msg.ID] {
				found[msg.ID] = true
				for j := max(0, i-contextTurns); j <= min(len(messages)-1, i+contextTurns); j++ {
					include[j] = true
				}
			}
		}
	}
	var missing []string
	for _, id := range wantedIDs {
		if id = strings.TrimSpace(id); id != "" && !found[id] {
			missing = append(missing, id)
		}
	}

	result := EvidenceResult{
		SessionID:  sessionID,
		Agent:      formatAgentDisplay(meta.Agent, meta.AgentVariant),
		Project:    distill.RedactSecrets(meta.Project),
		Title:      safeTranscriptText(meta.Title),
		Messages:   []EvidenceMessage{},
		MissingIDs: missing,
	}
	const maxPerMessageRunes = 1800
	usedChars := 0
	var privacy distill.TranscriptPrivacy
	for i, msg := range messages {
		hidden := privacy.Skip(msg.Text)
		if !include[i] {
			continue
		}
		if hidden {
			msg.Text = "[REDACTED]"
		}
		cleaned, ok := distill.CleanInputText(msg.Text)
		if !ok {
			if !wanted[msg.ID] {
				continue
			}
			cleaned = strings.TrimSpace(msg.Text)
		}
		cleaned = safeTranscriptText(cleaned)
		if cleaned == "" {
			continue
		}
		msgTruncated := false
		if utf8.RuneCountInString(cleaned) > maxPerMessageRunes {
			cleaned = clipMemoryRunes(cleaned, maxPerMessageRunes)
			msgTruncated = true
		}
		runeLen := utf8.RuneCountInString(cleaned)
		if usedChars > 0 && usedChars+runeLen > maxChars {
			result.TruncatedAll = true
			break
		}
		usedChars += runeLen
		result.Messages = append(result.Messages, EvidenceMessage{
			ID:        msg.ID,
			Role:      msg.Role,
			Timestamp: msg.Timestamp,
			Line:      msg.Line,
			Text:      cleaned,
			Requested: wanted[msg.ID],
			Truncated: msgTruncated,
		})
	}
	return result, nil
}

// SaveKnowledge stores a clean, durable memory contributed by an agent and updates the FTS index.
func (m *MemoryStore) SaveKnowledge(ctx context.Context, params SaveKnowledgeParams) (SaveKnowledgeResult, error) {
	if strings.TrimSpace(params.Cwd) == "" {
		return SaveKnowledgeResult{}, errors.New("cwd is required")
	}
	title := distill.RedactSecrets(strings.TrimSpace(params.Title))
	problem := distill.RedactSecrets(strings.TrimSpace(params.Problem))
	approach := distill.RedactSecrets(strings.TrimSpace(params.Approach))
	outcome := distill.RedactSecrets(strings.TrimSpace(params.Outcome))
	lesson := distill.RedactSecrets(strings.TrimSpace(params.Lesson))
	if title == "" {
		return SaveKnowledgeResult{}, errors.New("title is required")
	}
	if problem == "" && approach == "" && outcome == "" && lesson == "" {
		return SaveKnowledgeResult{}, errors.New("at least one of problem, approach, outcome, or lesson is required")
	}

	if err := m.ensureReady(ctx); err != nil {
		return SaveKnowledgeResult{}, err
	}
	scope := ResolveProjectScope(params.Cwd)
	projectName := strings.TrimSpace(params.Project)
	if projectName == "" {
		projectName = scope.ProjectName
	}
	if projectName == "" && scope.DisplayPath != "" {
		projectName = pathBaseAny(scope.DisplayPath)
	}

	kind := distill.NormalizeTopicKind(params.Kind)
	if kind == "" {
		kind = distill.InferTopicKind(distill.Topic{
			Title: title, Problem: problem, Approach: approach, Outcome: outcome, Lesson: lesson, Status: params.Status,
		})
	}
	status := normalizeMemoryStatus(params.Status)
	files := distill.ExtractTopicFiles(distill.Topic{
		Title: title, Problem: problem, Approach: approach, Outcome: outcome, Lesson: lesson, Files: params.Files,
	})
	filesRaw, _ := json.Marshal(nonNilStrings(files))
	sourceAgent := strings.TrimSpace(params.SourceAgent)
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return SaveKnowledgeResult{}, err
	}
	defer tx.Rollback()

	// The first statement must acquire SQLite's write lock before checking for a concurrent retry.
	const duplicate = `SELECT id FROM agent_memories WHERE repo_key=? AND root_key=?
		AND (root_key<>'' OR project_name=? COLLATE NOCASE)
		AND title=? COLLATE NOCASE AND outcome=? COLLATE NOCASE
		AND (?='' OR problem=?) AND (?='' OR approach=?) AND (?='' OR lesson=?) LIMIT 1`
	match := []any{scope.RepoKey, scope.RootKey, projectName, title, outcome, problem, problem, approach, approach, lesson, lesson}
	values := []any{scope.RepoKey, scope.RootKey, projectName, kind, status, title, problem, approach, outcome, lesson, string(filesRaw), sourceAgent, now}
	var id int64
	err = tx.QueryRowContext(ctx,
		`INSERT INTO agent_memories(repo_key, root_key, project_name, kind, status, title, problem, approach, outcome, lesson, files_json, source_agent, updated)
		 SELECT ?,?,?,?,?,?,?,?,?,?,?,?,? WHERE NOT EXISTS (`+duplicate+`) RETURNING id`,
		append(values, match...)...,
	).Scan(&id)
	created := err == nil
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, duplicate, match...).Scan(&id)
	}
	if err != nil {
		return SaveKnowledgeResult{}, err
	}
	if created {
		if err := syncStudioMemoryTx(ctx, tx, nil); err != nil {
			return SaveKnowledgeResult{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return SaveKnowledgeResult{}, err
	}
	return SaveKnowledgeResult{
		ID:        fmt.Sprintf("agent:%d", id),
		Created:   created,
		Project:   projectName,
		RepoKey:   scope.RepoKey,
		RootKey:   scope.RootKey,
		SourceDir: scope.DisplayPath,
	}, nil
}

// Info collects live index statistics and ready-to-copy MCP client configurations.
func (m *MemoryStore) Info(ctx context.Context) (MCPInfoPayload, error) {
	return m.InfoForHome(ctx, "")
}

// InfoForHome collects MCP status for either the default user home or an explicit custom directory.
func (m *MemoryStore) InfoForHome(ctx context.Context, customHome string) (MCPInfoPayload, error) {
	var stats MCPStats
	err := m.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(DISTINCT CASE WHEN repo_key <> '' THEN repo_key WHEN root_key <> '' THEN root_key ELSE project END) FROM memory_items),
		(SELECT COUNT(*) FROM memory_sessions),
		(SELECT COUNT(*) FROM memory_items),
		(SELECT COUNT(*) FROM memory_items WHERE source_layer='note'),
		(SELECT COUNT(*) FROM memory_items WHERE source_layer IN ('review','topic')),
		(SELECT COUNT(*) FROM memory_items WHERE source_layer='agent_note'),
		(SELECT COUNT(*) FROM memory_items WHERE source_layer='observer'),
		(SELECT COUNT(*) FROM memory_items WHERE status='open')`,
	).Scan(&stats.Projects, &stats.Sessions, &stats.MemoryItems, &stats.Notes, &stats.Reviews, &stats.AgentMemories, &stats.Observations, &stats.OpenItems)
	if err != nil {
		return MCPInfoPayload{}, err
	}

	defaultHome := resolveMCPHome(m.home)
	activeHome := defaultHome
	isCustomHome := false
	if trimmed := strings.TrimSpace(customHome); trimmed != "" {
		cleaned := filepath.Clean(trimmed)
		fi, statErr := os.Stat(cleaned)
		if statErr != nil || !fi.IsDir() {
			return MCPInfoPayload{}, fmt.Errorf("所选用户目录不存在或无法访问：%s", trimmed)
		}
		activeHome = cleaned
		isCustomHome = filepath.Clean(activeHome) != filepath.Clean(defaultHome)
	}

	exe, args := mcpCommandArgs(m.data, m.demo)
	platform := strings.TrimSpace(m.platform)
	if platform == "" {
		platform = runtime.GOOS
	}

	envs := []MCPEnvironment{{
		ID:       "local",
		Platform: platform,
		Label:    mcpLocalEnvLabel(platform),
		Home:     activeHome,
		State:    "scanned",
	}}
	targets := discoverMCPTargetsForEnv(activeHome, exe, args, !isCustomHome)
	for i := range targets {
		targets[i].Environment = platform
		if platform == "linux" && !isCustomHome {
			targets[i].WSL = os.Getenv("WSL_DISTRO_NAME")
		}
	}

	// Only Windows hosts expose WSL distro partitions; macOS/Linux stay scoped to the local user.
	if platform == "windows" {
		wslExe := windowsPathToWSL(exe)
		for _, env := range m.environments {
			if env.Platform != "wsl" || strings.TrimSpace(env.WSL) == "" {
				continue
			}
			envs = append(envs, MCPEnvironment{
				ID:       "wsl:" + env.WSL,
				Platform: "wsl",
				WSL:      env.WSL,
				Label:    "WSL · " + env.WSL,
				Home:     env.Home,
				State:    env.State,
			})
			if env.State != "scanned" || strings.TrimSpace(env.Home) == "" {
				continue
			}
			wslTargets := discoverMCPTargetsForEnv(env.Home, wslExe, args, false)
			for i := range wslTargets {
				wslTargets[i].ID = "wsl:" + env.WSL + ":" + wslTargets[i].ID
				wslTargets[i].Environment = "wsl"
				wslTargets[i].WSL = env.WSL
			}
			targets = append(targets, wslTargets...)
		}
	}

	mcpJSON, _ := json.MarshalIndent(map[string]any{
		"mcpServers": map[string]any{
			"knooo": map[string]any{
				"command": exe,
				"args":    args,
			},
		},
	}, "", "  ")

	var codexArgs []string
	for _, a := range args {
		codexArgs = append(codexArgs, strconv.Quote(a))
	}
	codexTOML := fmt.Sprintf("[mcp_servers.knooo]\ncommand = %s\nargs = [%s]", strconv.Quote(exe), strings.Join(codexArgs, ", "))

	var cliParts []string
	cliParts = append(cliParts, strconv.Quote(exe))
	for _, a := range args {
		cliParts = append(cliParts, a)
	}
	claudeCLI := "claude mcp add --scope user knooo -- " + strings.Join(cliParts, " ")

	return MCPInfoPayload{
		ExecutablePath: exe,
		DataDir:        m.data,
		Platform:       platform,
		Home:           activeHome,
		DefaultHome:    defaultHome,
		Demo:           m.demo,
		Stats:          stats,
		Environments:   envs,
		Targets:        targets,
		Clients: []MCPClientSnippet{
			{
				ID:     "claude-cli",
				Name:   "Claude Code (CLI)",
				Format: "shell",
				Path:   "终端一键添加",
				Config: claudeCLI,
			},
			{
				ID:     "mcp-json",
				Name:   "Antigravity / Cursor / Claude JSON",
				Format: "json",
				Path:   "mcpServers 配置",
				Config: string(mcpJSON),
			},
			{
				ID:     "codex",
				Name:   "Codex CLI",
				Format: "toml",
				Path:   "~/.codex/config.toml",
				Config: codexTOML,
			},
		},
	}, nil
}

// InstallTarget writes or removes Knooo's MCP entry in a local agent's configuration file.
func (m *MemoryStore) InstallTarget(ctx context.Context, targetID string, enabled bool) (MCPTarget, error) {
	return m.InstallTargetForHome(ctx, "", targetID, enabled)
}

// InstallTargetForHome writes or removes Knooo's MCP entry in either the default user home or a custom directory.
func (m *MemoryStore) InstallTargetForHome(ctx context.Context, customHome, targetID string, enabled bool) (MCPTarget, error) {
	if m.demo {
		return MCPTarget{}, errors.New("演示工作区不修改本机 Agent 配置")
	}
	exe, args := mcpCommandArgs(m.data, false)
	platform := strings.TrimSpace(m.platform)
	if platform == "" {
		platform = runtime.GOOS
	}
	trimmedID := strings.TrimSpace(targetID)
	if strings.HasPrefix(trimmedID, "wsl:") {
		if platform != "windows" {
			return MCPTarget{}, errors.New("当前系统不支持写入 WSL Agent 配置")
		}
		parts := strings.SplitN(strings.TrimPrefix(trimmedID, "wsl:"), ":", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return MCPTarget{}, fmt.Errorf("无效的 WSL 目标标识 %q", trimmedID)
		}
		distro, innerID := parts[0], parts[1]
		var wslHome string
		for _, env := range m.environments {
			if env.Platform == "wsl" && env.WSL == distro && strings.TrimSpace(env.Home) != "" {
				wslHome = env.Home
				break
			}
		}
		if wslHome == "" {
			return MCPTarget{}, fmt.Errorf("未找到可写入的 WSL 发行版 %s 用户目录", distro)
		}
		target, err := setMCPTargetEnabledForEnv(wslHome, innerID, windowsPathToWSL(exe), args, enabled, false)
		if err != nil {
			return MCPTarget{}, err
		}
		target.ID = trimmedID
		target.Environment = "wsl"
		target.WSL = distro
		return target, nil
	}
	defaultHome := resolveMCPHome(m.home)
	activeHome := defaultHome
	isCustomHome := false
	if trimmed := strings.TrimSpace(customHome); trimmed != "" {
		cleaned := filepath.Clean(trimmed)
		fi, statErr := os.Stat(cleaned)
		if statErr != nil || !fi.IsDir() {
			return MCPTarget{}, fmt.Errorf("所选用户目录不存在或无法访问：%s", trimmed)
		}
		activeHome = cleaned
		isCustomHome = filepath.Clean(activeHome) != filepath.Clean(defaultHome)
	}
	target, err := setMCPTargetEnabledForEnv(activeHome, trimmedID, exe, args, enabled, !isCustomHome)
	if err != nil {
		return MCPTarget{}, err
	}
	target.Environment = platform
	return target, nil
}

func mcpLocalEnvLabel(platform string) string {
	switch platform {
	case "windows":
		return "Windows 本机"
	case "darwin":
		return "macOS 本机"
	case "linux":
		return "Linux 本机"
	default:
		return "本机用户"
	}
}

func layerAuthority(layer string) int {
	switch layer {
	case "note":
		return 7
	case "observer":
		return 5
	case "review":
		return 3
	case "topic":
		return 2
	default:
		return 0
	}
}

func statusWeight(status string) int {
	switch status {
	case "verified":
		return 4
	case "open":
		return 3
	case "resolved":
		return 2
	case "observed":
		return 1
	default:
		return 0
	}
}

func recencyScore(updated string, now time.Time) float64 {
	if updated == "" {
		return 0
	}
	ts, err := time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return 0
	}
	age := now.Sub(ts)
	switch {
	case age <= 7*24*time.Hour:
		return 6
	case age <= 30*24*time.Hour:
		return 4
	case age <= 90*24*time.Hour:
		return 2
	default:
		return 0
	}
}

func literalQueryBonus(r memoryRow, lowerQuery string, bigrams []string) (float64, bool) {
	if lowerQuery == "" {
		return 0, false
	}
	titleLower := strings.ToLower(r.Title)
	filesLower := strings.ToLower(strings.ReplaceAll(strings.Join(r.Files, " "), `\`, "/"))
	bodyLower := strings.ToLower(strings.Join([]string{r.Problem, r.Approach, r.Outcome, r.Lesson, r.Exercise}, " "))
	identifier := identifierQuery(lowerQuery)
	matches := func(text string) bool {
		at := strings.Index(text, lowerQuery)
		return at >= 0 && (!identifier || exactIdentifier(text, lowerQuery, at))
	}
	bonus := 0.0
	if matches(titleLower) {
		bonus += 8.0
	}
	if matches(filesLower) {
		bonus += 6.0
	}
	if matches(bodyLower) {
		bonus += 3.0
	}
	// A split phrase like 并发去重 may match 并发回调按订单去重, but no character may be lost.
	if bonus == 0 && len(bigrams) > 1 {
		all := titleLower + " " + filesLower + " " + bodyLower
		hits := 0
		previous := false
		for _, term := range bigrams {
			found := strings.Contains(all, term)
			if !found && !previous {
				return 0, false
			}
			if found {
				hits++
			}
			previous = found
		}
		if previous && hits*3 >= len(bigrams)*2 {
			return 1.5, true
		}
	}
	return bonus, false
}

func deduplicateMemoryRows(rows []memoryRow, ranked map[string]float64) []memoryRow {
	if len(rows) <= 1 {
		return rows
	}
	// Only compare titles within the same problem and solution. Grouping first
	// avoids a quadratic title comparison across unrelated project history.
	type solution struct {
		repo, root, problem, approach, outcome, lesson, exactTitle string
	}
	seen := make(map[solution][]int, len(rows))
	out := make([]memoryRow, 0, len(rows))

	betterThan := func(a, b memoryRow) bool {
		// A looser title match cannot take a higher-scoring search hit's slot.
		if ranked != nil && ranked[a.ID] != ranked[b.ID] {
			return ranked[a.ID] > ranked[b.ID]
		}
		if layerAuthority(a.Layer) != layerAuthority(b.Layer) {
			return layerAuthority(a.Layer) > layerAuthority(b.Layer)
		}
		if dedupStatusWeight(a.Status) != dedupStatusWeight(b.Status) {
			return dedupStatusWeight(a.Status) > dedupStatusWeight(b.Status)
		}
		return compareTimeDesc(a.Updated, b.Updated) < 0
	}

	for _, r := range rows {
		// Agent saves are deduplicated on write. A similar title cannot verify or replace a solution.
		title := normalize(r.Title)
		if r.Layer == "agent_note" || title == "" {
			out = append(out, r)
			continue
		}
		key := solution{
			repo: r.RepoKey, root: r.RootKey, problem: normalize(r.Problem),
			approach: normalize(r.Approach), outcome: normalize(r.Outcome), lesson: normalize(r.Lesson),
		}
		if key.problem == "" {
			key.exactTitle = title
		}
		match := -1
		for _, idx := range seen[key] {
			prev := out[idx]
			if title == normalize(prev.Title) || (key.problem != "" && r.Layer != "observer" && prev.Layer != "observer" &&
				isNearDuplicateTitle(titleSimTokens(r.Title), titleSimTokens(prev.Title))) {
				match = idx
				break
			}
		}
		if match < 0 {
			seen[key] = append(seen[key], len(out))
			out = append(out, r)
		} else if betterThan(r, out[match]) {
			out[match] = r
		}
	}
	return out
}

func dedupStatusWeight(status string) int {
	switch status {
	case "verified":
		return 4
	case "resolved":
		return 3
	case "open":
		return 2
	case "observed":
		return 1
	default:
		return 0
	}
}

var simBoilerplateBigrams = map[string]bool{
	"实现": true, "完成": true, "新增": true, "支持": true, "优化": true, "修复": true,
	"升级": true, "补齐": true, "整理": true, "检查": true, "排查": true, "验证": true,
	"纳入": true, "发布": true, "版本": true, "问题": true, "功能": true, "以及": true,
	"进行": true, "处理": true, "相关": true, "应用": true, "桌面": true, "并将": true,
	"在新": true, "新版": true, "本发": true,
}

func isHanGlueRune(r rune) bool {
	switch r {
	case '的', '与', '和', '及', '并', '在', '为', '将', '把', '对', '从', '向', '到', '了', '着', '也', '已', '等', '版':
		return true
	default:
		return false
	}
}

func titleSimTokens(title string) map[string]bool {
	set := make(map[string]bool)
	var hanRun []rune
	var asciiBuf strings.Builder
	flushHan := func() {
		if len(hanRun) == 0 {
			return
		}
		if len(hanRun) >= 2 {
			for i := 0; i+1 < len(hanRun); i++ {
				bg := string(hanRun[i : i+2])
				if !simBoilerplateBigrams[bg] {
					set[bg] = true
				}
			}
		}
		hanRun = hanRun[:0]
	}
	flushASCII := func() {
		if asciiBuf.Len() == 0 {
			return
		}
		word := strings.ToLower(asciiBuf.String())
		asciiBuf.Reset()
		if len(word) >= 2 && word != "the" && word != "and" && word != "for" && word != "with" {
			set[word] = true
		}
	}
	for _, r := range title {
		switch {
		case isHanRune(r) && !isHanGlueRune(r):
			flushASCII()
			hanRun = append(hanRun, r)
		case isASCIIWordRune(r):
			flushHan()
			asciiBuf.WriteRune(r)
		default:
			flushHan()
			flushASCII()
		}
	}
	flushHan()
	flushASCII()
	return set
}

func isHanRune(r rune) bool {
	return r >= 0x4E00 && r <= 0x9FFF
}

func sameMemoryIssue(a, b memoryRow) bool {
	return a.RepoKey == b.RepoKey && a.RootKey == b.RootKey &&
		a.Problem != "" && strings.EqualFold(a.Problem, b.Problem)
}

func isNearDuplicateTitle(a, b map[string]bool) bool {
	overlap, jaccard := tokenOverlapAndJaccard(a, b)
	return overlap >= 0.55 || jaccard >= 0.45
}

func isSupersededOpen(openRow memoryRow, resolvedRows []memoryRow) bool {
	openToks := titleSimTokens(openRow.Title)
	if len(openToks) < 3 {
		return false
	}
	for _, res := range resolvedRows {
		if !sameMemoryIssue(res, openRow) || compareTimeDesc(res.Updated, openRow.Updated) > 0 {
			continue
		}
		resToks := titleSimTokens(res.Title)
		if len(resToks) < 3 {
			continue
		}
		overlap, _ := tokenOverlapAndJaccard(openToks, resToks)
		if overlap >= 0.5 {
			return true
		}
	}
	return false
}

func tokenOverlapAndJaccard(a, b map[string]bool) (overlap, jaccard float64) {
	if len(a) == 0 || len(b) == 0 {
		return 0, 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	if inter < 3 {
		return 0, 0
	}
	minLen := min(len(a), len(b))
	union := len(a) + len(b) - inter
	return float64(inter) / float64(minLen), float64(inter) / float64(union)
}

func compareTimeDesc(x, y string) int {
	return compareTime(y, x)
}

func compareTimeAsc(x, y string) int {
	return compareTime(x, y)
}

func clipMemoryRunes(text string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return text
	}
	count := 0
	for i := range text {
		if count == limit {
			return text[:i] + "…"
		}
		count++
	}
	return text
}
