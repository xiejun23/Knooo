package sessions

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func sessionDatabase(t *testing.T, path, setup string) *sql.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(setup); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestOpenCodeDatabaseRefresh(t *testing.T) {
	store, home := isolatedStore(t)
	path := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	client := sessionDatabase(t, path, `
	PRAGMA journal_mode=WAL;
	PRAGMA wal_autocheckpoint=0;
	CREATE TABLE session(id TEXT, title TEXT, directory TEXT, parent_id TEXT, time_created INTEGER, time_updated INTEGER);
	CREATE TABLE message(id TEXT,session_id TEXT,time_created INTEGER,data TEXT);
	CREATE TABLE part(id TEXT,message_id TEXT,data TEXT);
	INSERT INTO session VALUES ('old','Old','/project',NULL,1700000000000,1700000001000), ('new','Legacy','/other',NULL,1700000000000,1700000001000);
	INSERT INTO message VALUES ('q','old',1700000000100,'{"role":"user"}'),('dup','new',1700000000000,'{"role":"user"}');
	INSERT INTO part VALUES ('a','q','{"type":"text","text":"First"}'),('b','q','{"type":"text","text":"hidden","synthetic":true}'),('c','q','{"type":"text","text":"Second"}'),('d','dup','{"type":"text","text":"duplicate"}');
	CREATE TABLE session_v2 AS SELECT * FROM session WHERE 0;
	CREATE TABLE session_message(id TEXT,session_id TEXT,type TEXT,seq INTEGER,time_created INTEGER,data TEXT);
	INSERT INTO session_v2 VALUES ('new',NULL,'/project','old',1700000002000,1700000003000);
	INSERT INTO session_message VALUES ('a','new','assistant',2,1700000003000,'{"content":[{"type":"reasoning","text":"hidden"},{"type":"text","text":"Reply"}]}'),
	('u','new','user',1,1700000002000,'{"text":"Question"}');`)
	cache := filepath.Join(home, "cache")
	store.SetCachePath(cache)
	items := scanClean(t, store, nil)
	if len(items) != 2 || items[0].ID != "opencode:new" || items[0].ParentID != "opencode:old" || items[0].Path != path || items[0].Title != "Question" || items[0].Cwd != "/project" || items[1].Title != "Old" {
		t.Fatalf("sessions: %+v", items)
	}
	requireMessages(t, items[0], []int{1, 2}, "Question", "Reply")
	requireMessages(t, items[1], []int{1}, "First\nSecond")
	messages, err := ReadTranscriptMessages("opencode", path, items[1].ID)
	if err != nil || len(messages) != 1 || messages[0].Text != "First\nSecond" {
		t.Fatalf("read one: %+v %v", messages, err)
	}
	store = New(home)
	store.SetCachePath(cache)
	if items = scanClean(t, store, nil); len(items) != 2 {
		t.Fatalf("reload: %+v", items)
	}
	first := items[0].Messages[0].ID
	if _, err := client.Exec(`DELETE FROM session; UPDATE session_message SET data='{"text":"Edited"}' WHERE id='u'`); err != nil {
		t.Fatal(err)
	}
	items = scanClean(t, store, nil)
	if len(items) != 1 || items[0].Messages[0].Text != "Edited" || items[0].Messages[0].ID != first {
		t.Fatalf("WAL mutation: %+v", items)
	}
	if _, err := client.Exec("DROP TABLE session_message"); err != nil {
		t.Fatal(err)
	}
	items, warnings, _ := store.Scan(nil)
	if len(warnings) == 0 || len(items) != 1 || items[0].Messages[0].Text != "Edited" {
		t.Fatalf("fallback: %+v %v", items, warnings)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if len(scanClean(t, store, nil)) != 0 {
		t.Fatal("removed database still present")
	}
	if items, ok := ReadCachedSessionHeaders(cache); ok || len(items) != 0 {
		t.Fatalf("deleted sessions cached: %+v", items)
	}
}

func TestHermesProfiles(t *testing.T) {
	store, home := isolatedStore(t)
	root := filepath.Join(home, "custom")
	t.Setenv("HERMES_HOME", root)
	for _, dir := range []string{root, filepath.Join(root, "profiles", "work")} {
		db := sessionDatabase(t, filepath.Join(dir, "state.db"), `
		CREATE TABLE sessions(id TEXT,title TEXT,cwd TEXT,started_at REAL,last_activity_at REAL);
		CREATE TABLE messages(id INTEGER PRIMARY KEY,session_id TEXT,role TEXT,content TEXT,timestamp REAL,display_kind TEXT,display_metadata TEXT);
		INSERT INTO sessions VALUES ('same',NULL,'/src',1700000000,1700000004);
		INSERT INTO messages VALUES (1,'same','user','secret',1700000001,'hidden',NULL),(2,'same','tool','tool',1700000002,NULL,NULL),(3,'same','assistant','ok',1700000003,NULL,NULL),(4,'same','user','meta',1700000003,NULL,'{"model_only":true}');`)
		if _, err := db.Exec("INSERT INTO messages VALUES (5,'same','user',?,1700000000.25,NULL,NULL)", "\x00json:"+`[{"type":"text","text":"Ask"},{"type":"image","text":"hidden"}]`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN active INTEGER;
			ALTER TABLE messages ADD COLUMN compacted INTEGER;
			UPDATE messages SET active=0, compacted=1 WHERE id=3;
			INSERT INTO messages VALUES (6,'same','user','withdrawn',1700000003,NULL,NULL,0,0)`); err != nil {
			t.Fatal(err)
		}
	}
	items := scanClean(t, store, nil)
	if len(items) != 2 || items[0].ID == items[1].ID {
		t.Fatalf("profiles: %+v", items)
	}
	for _, s := range items {
		requireMessages(t, s, []int{1, 2}, "Ask", "ok")
		if s.Title != "Ask" || s.Messages[0].Timestamp != "2023-11-14T22:13:20.25Z" || s.Updated != "2023-11-14T22:13:24Z" {
			t.Fatalf("session: %+v", s)
		}
	}
}

func TestSessionDatabaseAbsentOrBroken(t *testing.T) {
	store, home := isolatedStore(t)
	path := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if len(scanClean(t, store, nil)) != 0 {
		t.Fatal("invented a session")
	}
	putFile(t, path, []byte("broken"))
	items, warnings, _ := store.Scan(nil)
	if len(items) != 0 || len(warnings) != 1 {
		t.Fatalf("broken db: %v %v", items, warnings)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected database sidecars: %v %v", entries, err)
	}
}

func TestSessionDatabaseBadRowsAndUnchangedCache(t *testing.T) {
	store, home := isolatedStore(t)
	path := filepath.Join(home, "xdg", "opencode", "custom.db")
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "xdg"))
	t.Setenv("OPENCODE_DB", "custom.db")
	sessionDatabase(t, path, `
	CREATE TABLE session_v2(id TEXT,title TEXT,directory TEXT,parent_id TEXT,time_created INTEGER,time_updated INTEGER);
	CREATE TABLE session_message(id TEXT,session_id TEXT,type TEXT,seq INTEGER,time_created INTEGER,data TEXT);
	INSERT INTO session_v2 VALUES ('s','Task','/src',NULL,1700000000000,1700000003000);
	INSERT INTO session_message VALUES ('bad','s','assistant',1,1700000001000,'invalid'),
	('ok','s','assistant',2,1700000002000,'{"content":[{"type":"text","text":"ignore","ignored":true},{"type":"text","text":"ok"}]}');`)
	items, warnings, report := store.Scan(nil)
	if len(items) != 1 || len(warnings) != 1 {
		t.Fatalf("bad rows: %+v %v", items, warnings)
	}
	requireMessages(t, items[0], []int{1}, "ok")
	for _, root := range report.Roots {
		if root.Agent == "opencode" && (root.State != "partial" || root.Sessions != 1) {
			t.Fatalf("coverage: %+v", root)
		}
	}
	key := source{agent: "opencode", path: path, sessionID: "opencode:s"}
	before := store.files[key]
	store.Scan(nil)
	if before == nil || before != store.files[key] {
		t.Fatal("unchanged session reloaded")
	}
}
