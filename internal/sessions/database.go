package sessions

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func databaseName(agent string) string {
	switch agent {
	case "opencode":
		return "opencode.db"
	case "hermes":
		return "state.db"
	}
	return ""
}

func addSessionDatabases(home string, config func(string) string, add func(string, string, bool)) {
	data := filepath.Join(home, ".local", "share")
	openCode := func(dir string) { add("opencode", filepath.Join(dir, "opencode", "opencode.db"), false) }
	openCode(data)
	if dir := config("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		data = dir
		openCode(data)
	}
	if path := config("OPENCODE_DB"); path != "" && path != ":memory:" {
		if !filepath.IsAbs(path) {
			path = filepath.Join(data, "opencode", path)
		}
		add("opencode", path, false)
	}
	hermes := func(dir string) {
		add("hermes", filepath.Join(dir, "state.db"), false)
		profiles := filepath.Join(dir, "profiles")
		entries, _ := os.ReadDir(profiles)
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), ".") && (entry.IsDir() || entry.Type()&os.ModeSymlink != 0) {
				add("hermes", filepath.Join(profiles, entry.Name(), "state.db"), false)
			}
		}
	}
	hermes(filepath.Join(home, ".hermes"))
	if dir := config("HERMES_HOME"); filepath.IsAbs(dir) {
		if filepath.Base(filepath.Dir(dir)) == "profiles" {
			dir = filepath.Dir(filepath.Dir(dir))
		}
		hermes(dir)
	}
}

// A database and its WAL form one snapshot. Replace all its sessions together,
// so deleting a conversation also removes it from the next archive index.
func (s *Store) discoverDatabase(db source, root int, paths map[source]discoveredSource) error {
	snapshot, err := databaseSnapshot(db.path)
	if os.IsNotExist(err) {
		return err
	}
	files := make(map[source]*cachedFile)
	unchanged := false
	for src, file := range s.files {
		if src.path == db.path && src.agent == db.agent {
			unchanged = err == nil && snapshot.same(sqliteSnapshot{file.info, file.wal})
			files[src] = file
		}
	}
	if err == nil && len(files) == 0 {
		for src, entry := range s.disk {
			if src.path != db.path || src.agent != db.agent {
				continue
			}
			if entry.Size != snapshot.info.Size() || entry.MtimeUnix != snapshot.info.ModTime().UnixNano() ||
				entry.HasWAL != (snapshot.wal != nil) || snapshot.wal != nil && (entry.WALSize != snapshot.wal.Size() || entry.WALMtimeUnix != snapshot.wal.ModTime().UnixNano()) {
				clear(files)
				break
			}
			files[src] = entry.restore(snapshot.info, snapshot.wal)
		}
		unchanged = len(files) > 0
	}
	if err == nil && !unchanged {
		var next map[source]*cachedFile
		next, err = db.readDatabase(snapshot, "")
		if err == nil {
			s.diskDirty = s.diskDirty || len(next) > 0 || len(files) > 0
			files = next
		}
	}
	for src, file := range files {
		paths[src] = discoveredSource{source: src, root: root, databaseFile: file}
	}
	return err
}

func (src source) readDatabase(snapshot sqliteSnapshot, sessionID string) (map[source]*cachedFile, error) {
	files := make(map[source]*cachedFile)
	prefix := ""
	if src.agent == "hermes" {
		// Hermes profile stores may contain identical native session IDs.
		prefix = src.fallbackID() + "/"
	}
	err := snapshot.read(src.path, func(db *sql.DB) error {
		queries, err := sessionQueries(db, src.agent)
		if err != nil {
			return err
		}
		for _, query := range queries {
			id := strings.TrimPrefix(sessionID, src.agent+":"+prefix)
			rows, err := db.Query(query, sql.Named("limitBytes", maxLineBytes), sql.Named("sid", id))
			if err != nil {
				return err
			}
			if err := src.readSessionRows(rows, snapshot, prefix, files); err != nil {
				return err
			}
		}
		return nil
	})
	return files, err
}

func hermesQuery(db *sql.DB) ([]string, error) {
	columns, err := db.Query(`SELECT 's.'||name FROM pragma_table_info('sessions') UNION ALL SELECT 'm.'||name FROM pragma_table_info('messages')`)
	if err != nil {
		return nil, err
	}
	defer columns.Close()
	has := make(map[string]bool)
	for columns.Next() {
		var col string
		if err := columns.Scan(&col); err != nil {
			return nil, err
		}
		has[col] = true
	}
	if err := columns.Err(); err != nil {
		return nil, err
	}
	col := func(name, def string) string {
		if has[name] {
			return "coalesce(" + name + "," + def + ")"
		}
		return def
	}
	filter := ""
	if has["m.active"] {
		filter += " AND (coalesce(m.active,1)<>0 OR " + col("m.compacted", "0") + "<>0)"
	}
	if has["m.display_kind"] {
		filter += " AND coalesce(m.display_kind,'')!='hidden'"
	}
	if has["m.display_metadata"] {
		filter += " AND CASE WHEN json_valid(m.display_metadata) THEN coalesce(json_extract(m.display_metadata,'$.model_only'),0)=0 ELSE 1 END"
	}
	if has["s.hidden"] {
		filter += " AND coalesce(s.hidden,0)=0"
	}
	return []string{fmt.Sprintf(`SELECT s.id,%s,%s,%s,cast(s.started_at*1000 as integer),
			cast(max(%s,%s)*1000 as integer),m.rowid,m.role,cast(m.timestamp*1000 as integer),
			CASE WHEN length(cast(m.content AS blob))<=:limitBytes THEN m.content END
			FROM sessions s JOIN messages m ON s.id=m.session_id
			WHERE (:sid='' OR s.id=:sid) AND m.role IN ('user','assistant') AND m.content IS NOT NULL %s
			ORDER BY s.id,m.timestamp,m.rowid`, col("s.title", "''"), col("s.cwd", "''"), col("s.parent_session_id", "''"), col("s.ended_at", "0"), col("s.last_activity_at", "0"), filter)}, nil
}

// Each query returns the same session and message columns, ordered by
// conversation so a single scan can build one transcript at a time.
func sessionQueries(db *sql.DB, agent string) ([]string, error) {
	if agent == "hermes" {
		return hermesQuery(db)
	}
	var v1, v2, kv bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE name='session'),
		EXISTS(SELECT 1 FROM sqlite_master WHERE name='session_v2'),EXISTS(SELECT 1 FROM sqlite_master WHERE name='kv')`).Scan(&v1, &v2, &kv); err != nil {
		return nil, err
	}
	var queries []string
	exclude := ""
	if v2 {
		queries = append(queries, `SELECT s.id,coalesce(s.title,''),coalesce(s.directory,''),coalesce(s.parent_id,''),s.time_created,s.time_updated,
			m.id,m.type,m.time_created,CASE WHEN length(cast(m.data as blob))<=:limitBytes THEN m.data END
			FROM session_v2 s JOIN session_message m ON s.id=m.session_id
			WHERE (:sid='' OR s.id=:sid) AND m.type IN ('user','assistant') ORDER BY s.id,m.seq`)
		exclude = " AND NOT EXISTS (SELECT 1 FROM session_v2 WHERE id=s.id)"
		if v1 && kv {
			var completed bool
			if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM kv WHERE key='migration.v1-v2' AND CASE WHEN json_valid(value) THEN json_extract(value,'$.phase')='completed' END)`).Scan(&completed); err != nil {
				return nil, err
			}
			v1 = !completed
		}
	}
	if v1 {
		queries = append(queries, `SELECT s.id,coalesce(s.title,''),coalesce(s.directory,''),coalesce(s.parent_id,''),s.time_created,s.time_updated,
			m.id,CASE WHEN json_valid(m.data) THEN json_extract(m.data,'$.role') END,m.time_created,
			CASE WHEN length(cast(p.data as blob))<=:limitBytes THEN p.data END
			FROM session s JOIN message m ON s.id=m.session_id JOIN part p ON m.id=p.message_id
			WHERE (:sid='' OR s.id=:sid)`+exclude+` ORDER BY s.id,m.time_created,m.id,p.id`)
	}
	if len(queries) == 0 {
		return nil, errors.New("missing OpenCode session tables")
	}
	return queries, nil
}

type openCodePart struct {
	Type, Text         string
	Synthetic, Ignored bool
}

func openCodeText(raw []byte) (string, error) {
	var message struct {
		openCodePart
		Content []openCodePart
	}
	if err := json.Unmarshal(raw, &message); err != nil {
		return "", err
	}
	if message.Ignored || message.Synthetic || message.Type != "" && message.Type != "text" {
		return "", nil
	}
	if message.Text != "" {
		return message.Text, nil
	}
	var text []string
	for _, part := range message.Content {
		if part.Type == "text" && !part.Ignored && !part.Synthetic && part.Text != "" {
			text = append(text, part.Text)
		}
	}
	return strings.Join(text, "\n"), nil
}

func (src source) readSessionRows(rows *sql.Rows, snapshot sqliteSnapshot, prefix string, files map[source]*cachedFile) error {
	defer rows.Close()
	var records []record
	var bad int
	flush := func() {
		if len(records) < 2 && bad == 0 {
			return
		}
		entry := src.buildSession(records, snapshot.info.ModTime(), recordActivity{})
		key := src
		key.sessionID = entry.session.ID
		files[key] = &cachedFile{info: snapshot.info, wal: snapshot.wal, parsed: entry, badLines: bad}
	}
	for rows.Next() {
		var header record
		var start, updated, at sql.NullInt64
		var message Message
		var role sql.NullString
		var raw []byte
		if err := rows.Scan(&header.id, &header.title, &header.cwd, &header.parent, &start, &updated, &message.ID, &role, &at, &raw); err != nil {
			return err
		}
		if header.id == "" {
			continue
		}
		header.id = prefix + header.id
		if len(records) == 0 || records[0].id != header.id {
			flush()
			if header.parent != "" {
				header.parent = prefix + header.parent
			}
			header.kind = "session"
			if start.Int64 > 0 {
				header.started = time.UnixMilli(start.Int64)
			}
			if updated.Int64 > 0 {
				header.at = time.UnixMilli(updated.Int64)
			}
			records = []record{header}
			bad = 0
		}
		if raw == nil || !role.Valid || !at.Valid {
			bad++
			continue
		}
		message.Role = role.String
		if message.Role != "user" && message.Role != "assistant" {
			continue
		}
		if src.agent == "hermes" {
			message.Text = string(raw)
			if data, ok := strings.CutPrefix(message.Text, "\x00json:"); ok {
				if !json.Valid([]byte(data)) {
					bad++
					continue
				}
				message.Text = contentText([]byte(data))
			}
		} else {
			var err error
			message.Text, err = openCodeText(raw)
			if err != nil {
				bad++
				continue
			}
		}
		if strings.TrimSpace(message.Text) == "" {
			continue
		}
		if previous := &records[len(records)-1].message; previous.ID == message.ID && message.ID != "" {
			previous.Text += "\n" + message.Text
			continue
		}
		when := time.UnixMilli(at.Int64)
		message.Timestamp = formatTime(when)
		message.Line = len(records)
		records = append(records, record{kind: "message", at: when, message: message})
	}
	flush()
	return rows.Err()
}
