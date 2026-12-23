package studio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

func TestObserverDashboardRoundTrip(t *testing.T) {
	a, err := New(nil, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	project := a.sessions[0].ProjectPath
	query := "?cwd=" + url.QueryEscape(project)
	preview := func() ProjectContextResult {
		var result ProjectContextResult
		raw := usageRequest(t, a, "GET", "/api/mcp/preview"+query, "", 200)
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	if ctx := preview(); ctx.Project != "Atlas API" || len(ctx.Observations) == 0 {
		t.Fatalf("missing project memory for %q: %+v", project, ctx)
	}
	read := func(q string) observerDashboard {
		var b observerDashboard
		if err := json.Unmarshal(usageRequest(t, a, "GET", "/api/observer?"+q, "", 200), &b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := read("agent=codex&kind=decision&q=" + url.QueryEscape("幂等键") + "&project=" + url.QueryEscape(project))
	if b.Total != 1 || !b.Items[0].Indexed || b.Indexed == 0 {
		t.Fatalf("%+v", b)
	}
	id := b.Items[0].ID
	all := read("")
	if b.Indexed != 1 || all.Indexed <= b.Indexed {
		t.Fatal("expected scoped counts")
	}
	hide := func(hidden bool) {
		usageRequest(t, a, "POST", "/api/observer/visibility", fmt.Sprintf(`{"id":%d,"hidden":%t}`, id, hidden), 200)
		for _, x := range preview().Observations {
			if hidden && x.ID == fmt.Sprintf("observer:%d", id) {
				t.Fatal("hidden memory leaked to preview")
			}
		}
	}
	hide(true)
	if h := read("hidden=true"); h.Total != 1 || h.Items[0].Indexed || h.Hidden != 1 || h.Indexed != all.Indexed-1 {
		t.Fatal("wrong visibility counts")
	}
	hide(false)
	if h := read(""); h.Indexed != all.Indexed || h.Hidden != 0 {
		t.Fatal("failed to restore")
	}
	usageRequest(t, a, "POST", "/api/observer/run", `{"sessionId":"demo-1"}`, 409)
	usageRequest(t, a, "POST", "/api/observer/settings", "{}", 409)
	usageRequest(t, a, "POST", "/api/observer/visibility", `{"id":3}`, 400)
	usageRequest(t, a, "GET", "/api/observer?page=-1", "", 400)
}

func TestObserverModelAndManualAPI(t *testing.T) {
	item := reviewTestSession()
	item.ProjectPath = t.TempDir()
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, batch []distill.Input) { observerReply(w, batch) })
	var s observerSettings
	if err := json.Unmarshal(usageRequest(t, a, "GET", "/api/observer/settings", "", 200), &s); err != nil {
		t.Fatal(err)
	}
	post := func(model string, status int) {
		s.Model = model
		content, _ := json.Marshal(s)
		usageRequest(t, a, "POST", "/api/observer/settings", string(content), status)
	}
	post("not-selected", 400)
	post("small", 200)
	if config, err := a.connectionConfig(s.ConnectionID); err != nil || config.Model != "large" {
		t.Fatal("observer changed default model")
	}
	run := func(code int) string {
		return string(usageRequest(t, a, "POST", "/api/observer/run", `{"sessionId":"checkpoint"}`, code))
	}
	run(200)
	deadline := time.Now().Add(4 * time.Second)
	for {
		state := usageRequest(t, a, "GET", "/api/observer?progress=true", "", 200)
		if strings.Contains(string(state), `"indexed":1`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("manual queue never completed: %s", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(run(200), `"queued":false`) {
		t.Fatal("unchanged session should not be billed twice")
	}
	usageRequest(t, a, "POST", "/api/history/archive", `{"ids":["checkpoint"],"archived":true}`, 200)
	run(409)
	if raw := usageRequest(t, a, "GET", "/api/observer?progress=true", "", 200); strings.Contains(string(raw), "checkpoint") {
		t.Fatal("archived session in dashboard")
	}
}

func TestObserverLocalPreviewAndRewrittenHistory(t *testing.T) {
	item := reviewTestSession()
	item.ProjectPath = t.TempDir()
	item.Messages[0].Text += " api_key=example-secret-long"
	item.Messages = append(item.Messages, sessions.Message{ID: "p", Role: "user", Text: "<private>never include</private>"}, sessions.Message{ID: "a", Role: "assistant", Text: "hidden reply"})
	var calls atomic.Int32
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, batch []distill.Input) {
		calls.Add(1)
		observerReply(w, batch)
	})
	ctx := t.Context()
	preview := "/api/observer/preview?sessionId=" + url.QueryEscape(item.ID)
	raw := string(usageRequest(t, a, "GET", preview, "", 200))
	if !strings.Contains(raw, `"kept":2`) || !strings.Contains(raw, "[REDACTED]") || strings.Contains(raw, "never include") || strings.Contains(raw, "example-secret") || strings.Contains(raw, "hidden reply") || calls.Load() != 0 {
		t.Fatalf("unsafe or paid local preview: %s", raw)
	}
	if err := a.processObservations(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		setReviewTestSession(a, item)
		if err := a.syncMemoryIndex(ctx); err != nil {
			t.Fatal(err)
		}
		res, err := a.Memory().GetProjectContext(ctx, item.ProjectPath, 5)
		if err != nil || len(res.Observations) != want {
			t.Fatalf("got %v %v", res, err)
		}
	}
	check(1)
	item.Messages = append(item.Messages, sessions.Message{ID: "q", Role: "user", Text: "继续排查超时问题"})
	check(1)
	item.Messages[1].Text = "原答复已撤回"
	check(0)
	if err := a.processObservations(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	check(1)
	item.Messages[1].Text = "相同条数的更改"
	check(0)
	if raw := string(usageRequest(t, a, "GET", "/api/observer?progress=true", "", 200)); !strings.Contains(raw, `"stale":true`) || !strings.Contains(raw, `"current":false`) {
		t.Fatalf("expected stale source: %s", raw)
	}
	usageRequest(t, a, "POST", "/api/history/archive", `{"ids":["checkpoint"],"archived":true}`, 200)
	usageRequest(t, a, "GET", preview, "", 409)
}

func TestObserverFailureOnlyBlocksSameTarget(t *testing.T) {
	item := reviewTestSession()
	item.Updated = time.Now().Add(-3 * time.Hour).Format(time.RFC3339)
	for i := range item.Messages {
		item.Messages[i].Timestamp = item.Updated
	}
	var calls atomic.Int32
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, batch []distill.Input) {
		calls.Add(1)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{}"}}]}`)
	})
	if _, err := a.db.Exec(`UPDATE settings SET content=json_set(content,'$.enabled',json('true')) WHERE name='observer'`); err != nil {
		t.Fatal(err)
	}
	check := func(want int32) {
		t.Helper()
		_ = a.processObservations(t.Context(), "")
		if calls.Load() != want {
			t.Fatalf("got %d model calls, want %d", calls.Load(), want)
		}
	}
	check(1)
	check(1)
	if _, err := a.db.Exec(`UPDATE observer_sessions SET failed_target=(
		SELECT json_extract(content,'$.connectionId') FROM settings WHERE name='observer') || ':' || checked_revision`); err != nil {
		t.Fatal(err)
	}
	check(1)
	item.Messages[0].Text = "如何避免二次扣费？"
	setReviewTestSession(a, item)
	check(2)
	if _, err := a.db.Exec("UPDATE observer_sessions SET failed_target='old-provider'"); err != nil {
		t.Fatal(err)
	}
	check(3)
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, `{"data":[{"id":"small"}]}`)
			return
		}
		calls.Add(1)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{}"}}]}`)
	}))
	defer next.Close()
	if _, err := a.db.Exec(`UPDATE settings SET content=json_set(content,'$.baseUrl',?) WHERE name LIKE 'model:%'`, next.URL+"/v1"); err != nil {
		t.Fatal(err)
	}
	check(4)
	check(4)
}

func TestObserverArchiveCancelsOnlySelectedJobs(t *testing.T) {
	a := openReviewTestApp(t, "", reviewTestSession())
	a.observer.pending = []string{"keep", "checkpoint", "other"}
	usageRequest(t, a, "POST", "/api/history/archive", `{"ids":["checkpoint"],"archived":true}`, 200)
	if _, pending, _ := a.observerStatus(); strings.Join(pending, ",") != "keep,other" {
		t.Fatalf("lost unrelated queue: %v", pending)
	}
}

func TestObserverDashboardScope(t *testing.T) {
	a, err := New(nil, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	query := url.Values{
		"agent":    {"codex@wsl:Ubuntu", "claude@wsl:Ubuntu"},
		"project":  {projectPath(a.sessions[0]), projectPath(a.sessions[3])},
		"location": {"wsl:Ubuntu", "wsl:Ubuntu"},
		"progress": {"true"},
	}
	check := func(want int) {
		t.Helper()
		var board observerDashboard
		raw := usageRequest(t, a, "GET", "/api/observer?"+query.Encode(), "", 200)
		if err := json.Unmarshal(raw, &board); err != nil {
			t.Fatal(err)
		}
		if board.Total != want || board.Indexed != want || board.Kept != want*2 || board.Consumed != want*2 || len(board.Progress) != want || len(board.Items) != want {
			t.Fatalf("inconsistent scoped dashboard: want %d memories, got total=%d indexed=%d consumed=%d kept=%d progress=%d items=%d", want, board.Total, board.Indexed, board.Consumed, board.Kept, len(board.Progress), len(board.Items))
		}
	}
	check(4)
	query.Set("agent", "codex@wsl:Ubuntu")
	check(2)
	query["location"][0] = "wsl:Debian"
	check(1)
	query.Set("from", "1990-01-01T00:00:00Z")
	query.Set("to", "1990-01-02T00:00:00Z")
	check(0)
	query.Set("to", "invalid")
	usageRequest(t, a, "GET", "/api/observer?"+query.Encode(), "", 400)
}

func TestObserverArchiveIndexFailureRollsBack(t *testing.T) {
	item := reviewTestSession()
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, batch []distill.Input) { observerReply(w, batch) })
	ctx := t.Context()
	if err := a.processObservations(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`CREATE TRIGGER failDelete BEFORE DELETE ON memory_items BEGIN SELECT RAISE(ABORT,'index failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.importBackup(ctx, workspaceBackup{ArchivedSessions: []string{item.ID}}); err == nil {
		t.Error("backup committed archive despite index failure")
	}
	usageRequest(t, a, "POST", "/api/history/archive", `{"ids":["checkpoint"],"archived":true}`, 500)
	var archived, indexed, fts int
	if err := a.db.QueryRow(`SELECT (SELECT count(*) FROM archived_sessions),(SELECT count(*) FROM memory_items),(SELECT count(*) FROM memory_fts)`).Scan(&archived, &indexed, &fts); err != nil || archived != 0 || indexed != 1 || fts != 1 {
		t.Fatalf("archive and index diverged: %v archived=%d indexed=%d fts=%d", err, archived, indexed, fts)
	}
}
