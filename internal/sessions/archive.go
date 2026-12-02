package sessions

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"weak"

	_ "modernc.org/sqlite"
)

const hotTranscriptDays = 7

type transcriptArchive struct {
	db   *sql.DB
	refs map[string]weak.Pointer[archivedTranscript]
}

type archivedTranscript struct {
	archive  *transcriptArchive
	revision string
	count    int
	last     string
}

// EnableArchive keeps cold transcripts in a private, file-backed SQLite database.
func (s *Store) EnableArchive() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.archive != nil {
		return nil
	}
	path := ""
	if s.cachePath != "" {
		path = filepath.Join(filepath.Dir(s.cachePath), "session-bodies.v1.sqlite")
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA temp_store=FILE;
PRAGMA cache_size=-1024;
PRAGMA locking_mode=EXCLUSIVE;
CREATE TABLE IF NOT EXISTS transcript_messages (
	revision TEXT NOT NULL, position INTEGER NOT NULL, id TEXT NOT NULL, role TEXT NOT NULL,
	text TEXT NOT NULL, folded TEXT, timestamp TEXT NOT NULL, time_key TEXT, line INTEGER NOT NULL,
	PRIMARY KEY (revision, position)
);
CREATE VIRTUAL TABLE IF NOT EXISTS transcript_search
	USING fts5(text, content='', contentless_delete=1, detail=none, tokenize='trigram case_sensitive 1');
CREATE TRIGGER IF NOT EXISTS transcript_search_insert AFTER INSERT ON transcript_messages BEGIN
	INSERT INTO transcript_search(rowid,text) VALUES (new.rowid,COALESCE(new.folded,new.text));
END;
CREATE TRIGGER IF NOT EXISTS transcript_search_delete AFTER DELETE ON transcript_messages BEGIN
	DELETE FROM transcript_search WHERE rowid=old.rowid;
END;
PRAGMA user_version=1;`)
	if err != nil {
		db.Close()
		return err
	}
	archive := &transcriptArchive{db: db, refs: map[string]weak.Pointer[archivedTranscript]{}}
	if err := archive.loadRevisions(); err != nil {
		db.Close()
		return err
	}
	s.archive = archive
	return nil
}

func (a *transcriptArchive) loadRevisions() error {
	rows, err := a.db.Query("SELECT revision FROM transcript_messages WHERE position=0")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var revision string
		if err := rows.Scan(&revision); err != nil {
			return err
		}
		a.refs[revision] = weak.Pointer[archivedTranscript]{}
	}
	return rows.Err()
}

func (a *transcriptArchive) reference(revision string, count int, last string) *archivedTranscript {
	ref, exists := a.refs[revision]
	if !exists {
		return nil
	}
	if body := ref.Value(); body != nil {
		return body
	}
	body := &archivedTranscript{archive: a, revision: revision, count: count, last: last}
	a.refs[revision] = weak.Make(body)
	return body
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.archive == nil {
		return nil
	}
	a := s.archive
	s.archive = nil
	return a.db.Close()
}

func (a *transcriptArchive) storeCold(files []*cachedFile, coldBefore time.Time, progress *progressState) (bool, error) {
	var cold []*cachedFile
	for _, file := range files {
		if file != nil && len(file.parsed.session.Messages) > 0 && file.parsed.updated.Before(coldBefore) {
			cold = append(cold, file)
		}
	}
	if len(cold) > 0 {
		progress.start(scanIndexing, len(cold))
	}
	// Let bulk imports reuse more SQLite pages, then return to the small reader cache.
	if len(cold) >= 32 {
		if _, err := a.db.Exec("PRAGMA cache_size=-8192"); err != nil {
			return false, err
		}
		defer a.db.Exec("PRAGMA cache_size=-1024; PRAGMA shrink_memory;")
	}
	pending := make(map[*cachedFile]*archivedTranscript)
	newBodies := make(map[string]*archivedTranscript)
	tx, err := a.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var retired []string
	for revision, ref := range a.refs {
		if ref.Value() == nil {
			if _, err := tx.Exec("DELETE FROM transcript_messages WHERE revision=?", revision); err != nil {
				return false, err
			}
			retired = append(retired, revision)
		}
	}
	insert, err := tx.Prepare(`INSERT INTO transcript_messages
		(revision,position,id,role,text,folded,timestamp,time_key,line) VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT (revision,position) DO NOTHING`)
	if err != nil {
		return false, err
	}
	defer insert.Close()
	for _, file := range cold {
		messages := file.parsed.session.Messages
		if file.messageRevision == "" {
			file.messageRevision = MessageRevision(messages)
		}
		revision := file.messageRevision
		body := a.refs[revision].Value()
		if body == nil {
			body = newBodies[revision]
		}
		if body == nil {
			for position, message := range messages {
				var folded any
				if lower := strings.ToLower(message.Text); lower != message.Text {
					folded = lower
				}
				var when any
				if at, err := time.Parse(time.RFC3339Nano, message.Timestamp); err == nil {
					when = archiveTime(at)
				}
				if _, err := insert.Exec(revision, position, message.ID, message.Role, message.Text, folded, message.Timestamp, when, message.Line); err != nil {
					return false, err
				}
			}
			body = &archivedTranscript{archive: a, revision: revision, count: len(messages), last: messages[len(messages)-1].Timestamp}
			newBodies[revision] = body
		}
		pending[file] = body
		progress.advance()
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	for _, revision := range retired {
		delete(a.refs, revision)
	}
	for revision, body := range newBodies {
		a.refs[revision] = weak.Make(body)
	}
	for file, body := range pending {
		file.parsed.session.body = body
		file.parsed.session.Messages = nil
		file.records, file.offset = nil, 0
	}
	return len(pending) > 0, nil
}

func (s Session) MessageCount() int {
	if s.body != nil {
		return s.body.count
	}
	return len(s.Messages)
}

func (s Session) LastMessageTime() string {
	if s.body != nil {
		return s.body.last
	}
	if n := len(s.Messages); n > 0 {
		return s.Messages[n-1].Timestamp
	}
	return ""
}

func archiveTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

func (s Session) HasMessageInPeriod(ctx context.Context, from, to time.Time) (bool, error) {
	if s.body == nil {
		for _, message := range s.Messages {
			at, err := time.Parse(time.RFC3339Nano, message.Timestamp)
			if err == nil && !at.Before(from) && at.Before(to) {
				return true, nil
			}
		}
		return false, nil
	}
	defer runtime.KeepAlive(s.body)
	var found bool
	err := s.body.archive.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM transcript_messages
		WHERE revision=? AND time_key>=? AND time_key<?)`, s.body.revision, archiveTime(from), archiveTime(to)).Scan(&found)
	return found, err
}

// WithMessages loads one transcript and retains its original message order.
func (s Session) WithMessages(ctx context.Context) (Session, error) {
	if s.body == nil || s.Messages != nil {
		return s, nil
	}
	messages := make([]Message, 0, min(1024, s.body.count))
	err := s.body.visit(ctx, "", func(m Message, _ string) bool {
		messages = append(messages, m)
		return true
	})
	if err != nil {
		return Session{}, err
	}
	if len(messages) != s.body.count {
		return Session{}, errors.New("archived transcript has an unexpected message count")
	}
	s.Messages = messages
	s.body = nil
	return s, nil
}

// MatchMessages visits literal case-insensitive matches in message order.
func (s Session) MatchMessages(ctx context.Context, foldedQuery string, visit func(Message, string) bool) error {
	if s.body != nil {
		return s.body.visit(ctx, foldedQuery, visit)
	}
	for _, m := range s.Messages {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		folded := strings.ToLower(m.Text)
		if strings.Contains(folded, foldedQuery) && !visit(m, folded) {
			break
		}
	}
	return nil
}

// MatchSessions searches the current transcripts in batches.
// The callback's return value controls whether to visit more matches in that session.
func MatchSessions(ctx context.Context, items []Session, query string, limit int, visit func(Session, Message, string) bool) error {
	archives := map[*transcriptArchive]map[string]Session{}
	for _, item := range items {
		if item.body == nil {
			if err := item.MatchMessages(ctx, query, func(m Message, folded string) bool {
				more := visit(item, m, folded)
				return more && limit != 1
			}); err != nil {
				return err
			}
			continue
		}
		a := item.body.archive
		if archives[a] == nil {
			archives[a] = map[string]Session{}
		}
		archives[a][item.body.revision] = item
	}
	for a, byRevision := range archives {
		keys := make([]string, 0, len(byRevision))
		for revision := range byRevision {
			keys = append(keys, revision)
		}
		for batch := range slices.Chunk(keys, 900) {
			if err := a.matchBatch(ctx, byRevision, batch, query, limit, visit); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *transcriptArchive) matchBatch(ctx context.Context, items map[string]Session, revisions []string, query string, limit int, visit func(Session, Message, string) bool) error {
	defer runtime.KeepAlive(items)
	useIndex := utf8.ValidString(query) && utf8.RuneCountInString(query) >= 3 && !strings.ContainsRune(query, 0)
	where := "revision IN (" + strings.Repeat("?,", len(revisions)-1) + "?) AND instr(COALESCE(folded,text),?)>0"
	statement := `SELECT revision,id,role,text,timestamp,line,COALESCE(folded,text)
		FROM transcript_messages WHERE ` + where + " ORDER BY revision,position"
	if !useIndex && limit > 0 {
		statement = "WITH requested(revision) AS (VALUES " + strings.Repeat("(?),", len(revisions)-1) + "(?))" +
			` SELECT m.revision,m.id,m.role,m.text,m.timestamp,m.line,COALESCE(m.folded,m.text)
			FROM requested r JOIN transcript_messages m ON m.rowid IN (
				SELECT rowid FROM transcript_messages
				WHERE revision=r.revision AND instr(COALESCE(folded,text),?)>0 ORDER BY position LIMIT ?
			) ORDER BY m.revision,m.position`
	}
	if useIndex {
		indexHits := ` FROM transcript_search JOIN transcript_messages n ON n.rowid=transcript_search.rowid
			WHERE n.revision IN (` + strings.Repeat("?,", len(revisions)-1) + `?) AND transcript_search MATCH ?
			AND instr(COALESCE(n.folded,n.text),?)>0`
		if limit == 1 {
			statement = `WITH hits AS (
				SELECT n.revision,MIN(n.position) AS position` + indexHits + ` GROUP BY n.revision
			)
			SELECT m.revision,m.id,m.role,m.text,m.timestamp,m.line,COALESCE(m.folded,m.text)
			FROM hits h JOIN transcript_messages m ON m.revision=h.revision AND m.position=h.position`
		} else {
			statement = `WITH hits AS MATERIALIZED (
				SELECT n.rowid,n.revision,n.position` + indexHits + `
			)
			SELECT m.revision,m.id,m.role,m.text,m.timestamp,m.line,COALESCE(m.folded,m.text)
			FROM hits h JOIN transcript_messages m ON m.rowid=h.rowid ORDER BY h.revision,h.position`
		}
	}
	args := make([]any, 0, len(revisions)+1)
	for _, revision := range revisions {
		args = append(args, revision)
	}
	if useIndex {
		// The index narrows candidates. The literal check above preserves exact matches.
		runes := []rune(query)
		middle := (len(runes) - 3) / 2
		var terms []string
		for _, text := range [][]rune{runes[:3], runes[middle : middle+3], runes[len(runes)-3:]} {
			term := "\"" + strings.ReplaceAll(string(text), "\"", "\"\"") + "\""
			if !slices.Contains(terms, term) {
				terms = append(terms, term)
			}
		}
		args = append(args, strings.Join(terms, " AND "))
	}
	args = append(args, query)
	if !useIndex && limit > 0 {
		args = append(args, limit)
	}
	rows, err := a.db.QueryContext(ctx, statement, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var done string
	for rows.Next() {
		var revision, folded string
		var m Message
		if err := rows.Scan(&revision, &m.ID, &m.Role, &m.Text, &m.Timestamp, &m.Line, &folded); err != nil {
			return err
		}
		if revision != done && !visit(items[revision], m, folded) {
			done = revision
		}
	}
	return rows.Err()
}

func (b *archivedTranscript) visit(ctx context.Context, query string, visit func(Message, string) bool) error {
	defer runtime.KeepAlive(b)
	statement := "SELECT id,role,text,timestamp,line,"
	if query == "" {
		statement += "'' FROM transcript_messages WHERE revision=? ORDER BY position"
	} else {
		statement += "COALESCE(folded,text) FROM transcript_messages WHERE revision=? AND instr(COALESCE(folded,text),?)>0 ORDER BY position"
	}
	args := []any{b.revision}
	if query != "" {
		args = append(args, query)
	}
	rows, err := b.archive.db.QueryContext(ctx, statement, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m Message
		var folded string
		if err := rows.Scan(&m.ID, &m.Role, &m.Text, &m.Timestamp, &m.Line, &folded); err != nil {
			return err
		}
		if !visit(m, folded) {
			break
		}
	}
	return rows.Err()
}
