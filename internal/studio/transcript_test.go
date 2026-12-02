package studio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xiejun23/Knooo/internal/sessions"
)

func TestArchivedTranscriptLoadsOnlyRequestedWindow(t *testing.T) {
	isolateSessionEnvironment(t)
	home := t.TempDir()
	t.Setenv("PATH", home)
	t.Setenv("WSL_DISTRO_NAME", "")
	dir := filepath.Join(home, ".codex", "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var fixture strings.Builder
	fixture.WriteString(`{"type":"session_meta","timestamp":"2001-01-01T00:00:00Z","payload":{"id":"long","timestamp":"2001-01-01T00:00:00Z"}}` + "\n")
	for i := 0; i < 180; i++ {
		fmt.Fprintf(&fixture, `{"type":"event_msg","timestamp":"2001-01-01T00:00:01Z","payload":{"type":"user_message","message":"配置 %d"}}`+"\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-long.jsonl"), []byte(fixture.String()), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := New(sessions.New(home), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	reviewTestRequest(t, app, http.MethodGet, "/api/sessions", "")
	session, ok := app.session("codex:long")
	if !ok || session.MessageCount() != 180 || session.Messages != nil {
		t.Fatal("fixture must start out archived")
	}
	var legacy struct{ Session sessions.Session }
	readUpgradeResponse(t, reviewTestRequest(t, app, http.MethodGet, "/api/session?id=codex:long", ""), &legacy)
	original := legacy.Session.Messages[120]
	query := url.Values{"id": {session.ID}, "anchor": {original.ID}, "evidenceVersion": {messageEvidenceVersion(original)}}
	getWindow := func(query url.Values) (int, string, bool, []sessions.Message) {
		t.Helper()
		var w struct {
			Session     sessions.Session
			Start       int
			Total       int
			Revision    string
			StaleAnchor bool
		}
		readUpgradeResponse(t, reviewTestRequest(t, app, http.MethodGet, "/api/session/messages?"+query.Encode(), ""), &w)
		if w.Total != 180 || len(w.Session.Messages) != transcriptWindowSize {
			t.Fatal("request returned more than one transcript window")
		}
		return w.Start, w.Revision, w.StaleAnchor, w.Session.Messages
	}
	start, revision, stale, messages := getWindow(query)
	if start != 80 || revision == "" || stale || messages[40] != original {
		t.Fatal("archived anchor did not resolve inside its original transcript")
	}
	query.Set("evidenceVersion", "changed")
	if _, _, stale, _ := getWindow(query); !stale {
		t.Fatal("changed evidence was not marked stale")
	}
	next := url.Values{"id": {session.ID}, "revision": {revision}, "offset": {"120"}}
	start, _, _, messages = getWindow(next)
	if start != 100 || !reflect.DeepEqual(messages, legacy.Session.Messages[100:]) {
		t.Fatal("overlapping window changed order or lost the last messages")
	}
	next.Set("revision", "older")
	recorder := httptest.NewRecorder()
	app.routes(http.NotFoundHandler(), "", "").ServeHTTP(recorder,
		httptest.NewRequest(http.MethodGet, "/api/session/messages?"+next.Encode(), nil))
	if recorder.Code != http.StatusConflict {
		t.Fatalf("changed transcript page must request a reload, got %d", recorder.Code)
	}
	var summary struct {
		Session      sessions.Session
		MessageCount int
	}
	readUpgradeResponse(t, reviewTestRequest(t, app, http.MethodGet, "/api/session?id=codex:long&view=topics", ""), &summary)
	if summary.MessageCount != 180 || summary.Session.Messages != nil {
		t.Fatal("topic view transferred the full transcript")
	}
}

func TestShortSearchPaginatesBeforeExpandingMatches(t *testing.T) {
	app, err := New(nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	for i := 0; i < 24; i++ {
		id := fmt.Sprintf("codex:%d", i)
		item := sessions.Session{ID: id, Title: id, Agent: "codex"}
		for line := 1; line <= 9; line++ {
			item.Messages = append(item.Messages, sessions.Message{ID: fmt.Sprintf("%s:%d", id, line), Text: "读取配置并核对结果"})
		}
		app.sessions = append(app.sessions, item)
	}
	query := "/api/search?q=" + url.QueryEscape("配置")
	var all []hit
	if err := json.Unmarshal([]byte(reviewTestRequest(t, app, http.MethodGet, query, "")), &all); err != nil {
		t.Fatal(err)
	}
	var page searchPage
	readUpgradeResponse(t, reviewTestRequest(t, app, http.MethodGet, query+"&page=2", ""), &page)
	if page.Total != len(all) || len(all) != 24 || !reflect.DeepEqual(page.Hits, all[searchPageSize:]) {
		t.Fatal("short-query optimization changed the matches or original evidence")
	}
}
