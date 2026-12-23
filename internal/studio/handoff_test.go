package studio

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHookMemoryIsLocalShortLivedAndSeparate(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	for _, dir := range []string{".git", "sub", "other/.git"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	store, err := OpenMemoryStore(t.TempDir(), data, false)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	if _, err = store.db.Exec(`INSERT INTO memory_items(id,source_layer,session,root_key,status,title,approach)
 VALUES ('note:1','note','codex:s1',?,'verified','Confirmed change','Use stable IDs'),
 ('agent:1','agent_note','',?,'verified','Self reported','Ignore'),
 ('note:2','note','codex:s2',?,'verified','Other project','Ignore')`, ResolveProjectScope(root).RootKey, ResolveProjectScope(root).RootKey, ResolveProjectScope(filepath.Join(root, "other")).RootKey); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	event := MemoryHook{Event: "Stop", Cwd: filepath.Join(root, "sub"), SessionID: "s1", LastMessage: "verified the retry policy with trace 8124, password=secretvalue123"}
	if _, err := RunMemoryHook(ctx, data, "codex", event, now); err != nil {
		t.Fatal(err)
	}
	start := MemoryHook{Event: "SessionStart", Cwd: root, SessionID: "other-session"}
	result, err := RunMemoryHook(ctx, data, "claude", start, now.Add(time.Minute))
	if err != nil || !strings.Contains(result.Handoff, "8124") || strings.Contains(result.Handoff, "secretvalue") || len(result.Project.CuratedNotes) != 1 || result.Project.CuratedNotes[0].ID != "note:1" || result.Project.TotalMatches != 1 {
		t.Fatalf("recall %+v %v", result, err)
	}
	later, err := RunMemoryHook(ctx, data, "claude", start, now.Add(24*time.Hour))
	if err != nil || later.Handoff != "" {
		t.Fatalf("expired: %+v %v", later, err)
	}
	start.Cwd = filepath.Join(root, "other")
	other, err := RunMemoryHook(ctx, data, "claude", start, now)
	if err != nil || other.Handoff != "" || other.Project.TotalMatches != 1 || other.Project.CuratedNotes[0].ID != "note:2" {
		t.Fatalf("cross-project: %+v %v", other, err)
	}
	if _, err := store.db.Exec("INSERT INTO archived_sessions VALUES ('codex:s1')"); err != nil {
		t.Fatal(err)
	}
	start.Cwd = root
	hidden, err := RunMemoryHook(ctx, data, "claude", start, now)
	if err != nil || hidden.Handoff != "" || hidden.Project.TotalMatches != 0 {
		t.Fatalf("archived: %+v %v", hidden, err)
	}
}

func TestHookMemorySkipsPrivateOrUnscopedData(t *testing.T) {
	for _, message := range []string{"", "   ", "ok <private>Do not store</private>", "~~~\nprivate\n~~~", "-----BEGIN PRIVATE KEY-----\nnever copy", "<system-reminder>hidden</system-reminder>"} {
		if got := handoffExcerpt(message); got != "" {
			t.Errorf("unexpected handoff: %q", got)
		}
	}
	if got := handoffExcerpt(strings.Repeat("界", 1000)); len([]rune(got)) > 480 || got == "" {
		t.Fatalf("unexpected length: %d", len([]rune(got)))
	}
	for _, cwd := range []string{"", ".", "project", string(filepath.Separator)} {
		res, err := RunMemoryHook(t.Context(), t.TempDir(), "codex", MemoryHook{Event: "SessionStart", Cwd: cwd}, time.Now())
		if err != nil || res.Handoff != "" || res.Project.TotalMatches != 0 {
			t.Fatalf("unexpected result for %q", cwd)
		}
	}
}

func TestHandoffSkipsFencesAndMasksCredentials(t *testing.T) {
	for _, text := range []string{
		`{"password":"xyz123"}`, `{"api_key": "xyz123 and more"}`, "password=xyz123", "token=xyz123",
		"access_token: `xyz123`", "> ```sh\n> xyz123\n> ```", "~~~~\n~~~\nxyz123\n~~~\n~~~~",
	} {
		got := handoffExcerpt("tests passed\n" + text)
		if strings.Contains(got, "xyz123") {
			t.Errorf("leak in %q", got)
		}
	}
}

func TestHandoffFollowsPhysicalDirectory(t *testing.T) {
	data, base := t.TempDir(), t.TempDir()
	db, err := OpenMemoryStore(t.TempDir(), data, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	current := filepath.Join(base, "current")
	if err := os.Symlink(t.TempDir(), current); err != nil {
		t.Skip(err)
	}
	event := MemoryHook{Cwd: current, Event: "Stop", SessionID: "first", LastMessage: "project A"}
	if _, err := RunMemoryHook(t.Context(), data, "claude", event, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(current); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), current); err != nil {
		t.Fatal(err)
	}
	event.Event = "SessionStart"
	res, err := RunMemoryHook(t.Context(), data, "codex", event, time.Now())
	if err != nil || res.Handoff != "" {
		t.Fatalf("switched alias leaked previous root: %+v %v", res, err)
	}
}

func previewContext(t *testing.T, a *app, cwd string) (string, bool) {
	t.Helper()
	r := httptest.NewRequest("GET", "/?"+url.Values{"cwd": {cwd}}.Encode(), nil)
	w := httptest.NewRecorder()
	a.previewHandoff(w, r)
	var preview struct {
		Text    string
		Handoff bool
	}
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil || w.Code != 200 {
		t.Fatalf("invalid preview: %v %s", err, w.Body)
	}
	return preview.Text, preview.Handoff
}

func TestHandoffPreviewSharesHookScopeAndBudget(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	a, err := New(nil, data, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte(`[remote "origin"]
url = https://example.org/demo/service.git
`), 0600); err != nil {
		t.Fatal(err)
	}
	scope := ResolveProjectScope(root)
	if _, err := a.db.Exec(`WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<8)
	 INSERT INTO memory_items(id,source_layer,root_key,repo_key,title,lesson,status,session)
	 SELECT 'note:'||i,'note',?1,?2,'verified retry strategy '||i,?3,'verified','codex:bravo' FROM n
	 UNION ALL SELECT 'note:0','note','path:/another/checkout',?2,'unrelated checkout','','verified','codex:other'`,
		scope.RootKey, scope.RepoKey, strings.Repeat("数据校验", 30)); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(root, "sub")
	if err := os.Mkdir(cwd, 0700); err != nil {
		t.Fatal(err)
	}
	event := MemoryHook{Event: "Stop", Cwd: cwd, SessionID: "bravo", LastMessage: "重试已通过，password=example-secret"}
	ctx, now := t.Context(), time.Now()
	if _, err := RunMemoryHook(ctx, data, "codex", event, now); err != nil {
		t.Fatal(err)
	}
	hook, err := RunMemoryHook(ctx, data, "claude", MemoryHook{Event: "SessionStart", Cwd: cwd}, now)
	if err != nil {
		t.Fatal(err)
	}
	text, has := previewContext(t, a, cwd)
	if len(hook.Project.CuratedNotes) != 8 || !has || text != hook.AdditionalContext() ||
		!strings.Contains(text, "重试已通过") || !strings.Contains(text, "note:1") ||
		strings.Contains(text, "example-secret") || strings.Contains(text, "note:8") || strings.Contains(text, "unrelated checkout") {
		t.Fatalf("wrong session start: %q", text)
	}
	if _, err := a.db.Exec("UPDATE memory_handoffs SET expires=unixepoch()-1"); err != nil {
		t.Fatal(err)
	}
	if text, has := previewContext(t, a, cwd); has || strings.Contains(text, "重试已通过") || !strings.Contains(text, "note:1") {
		t.Fatalf("expired preview: %q", text)
	}
	if _, err := a.db.Exec("INSERT INTO archived_sessions VALUES('codex:bravo')"); err != nil {
		t.Fatal(err)
	}
	if text, has := previewContext(t, a, cwd); has || text != "" {
		t.Fatalf("archived preview: %q", text)
	}
}

func TestHandoffPreviewDemo(t *testing.T) {
	a, err := New(nil, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if text, has := previewContext(t, a, a.sessions[0].ProjectPath); has || !strings.Contains(text, "Atlas API") || !strings.Contains(text, "[observer:1]") {
		t.Fatalf("missing demo preview %q", text)
	}
	if text, has := previewContext(t, a, "Atlas API"); has || text != "" {
		t.Fatalf("name fallback leaked %q", text)
	}
	w := httptest.NewRecorder()
	a.previewHandoff(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 400 {
		t.Fatalf("missing cwd: %d", w.Code)
	}
}
