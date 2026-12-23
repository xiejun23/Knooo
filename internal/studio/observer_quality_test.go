package studio

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

func TestObserverQuality(t *testing.T) {
	a, err := New(nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	now := time.Now().UTC()
	const path = "/mnt/d/work/payment"
	add := func(id, agent, project, wsl, model, approach, status string, age int, hidden bool) {
		t.Helper()
		item := reviewTestSession()
		item.ID, item.Agent, item.ProjectPath, item.WSL = id, agent, project, wsl
		item.Updated = now.AddDate(0, 0, -age).Format(time.RFC3339)
		a.sessions = append(a.sessions, item)
		topic := distill.Topic{Title: "支付幂等", Problem: "并发支付如何去重？", Approach: approach, Status: status,
			Evidence: []string{"old-user", "old-answer"}}
		topic = stampTopicEvidence([]distill.Topic{topic}, item.Messages)[0]
		switch id {
		case "stale":
			if _, err := a.db.Exec(`INSERT INTO observer_sessions(session,stale) VALUES (?,1)`, id); err != nil {
				t.Fatal(err)
			}
		case "missing":
			delete(topic.EvidenceVersions, "old-answer")
		case "noise":
			topic.Title = "git push"
		case "archived":
			if _, err := a.db.Exec("INSERT INTO archived_sessions VALUES(?)", id); err != nil {
				t.Fatal(err)
			}
		}
		raw, err := json.Marshal(topic)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.db.Exec("INSERT INTO observations(session,content,model,updated,hidden) VALUES(?,?,?,?,?)",
			id, string(raw), model, now.Format(time.RFC3339), hidden); err != nil {
			t.Fatal(err)
		}
	}

	add("primary", "codex", path, "Ubuntu", "A", "唯一索引", "verified", 0, false)
	add("alternative", "claude", path, "Ubuntu", "B", "订单锁", "open", 18, false)
	add("hidden", "codex", path, "Ubuntu", "A", "never-visible", "verified", 1, true)
	add("archived", "claude", path, "Ubuntu", "B", "never-archived", "verified", 1, false)
	add("different-env", "codex", path, "Debian", "A", "队列", "resolved", 1, false)
	add("different-project", "codex", path+"-other", "Ubuntu", "A", "队列", "resolved", 1, false)
	add("stale", "codex", path, "Ubuntu", "A", "旧方案", "verified", 0, false)
	add("missing", "codex", path, "Ubuntu", "B", "失效方案", "verified", 0, false)
	add("noise", "codex", path, "Ubuntu", "B", "推送", "observed", 0, false)
	add("old", "claude", path+"-other", "Ubuntu", "B", "队列。", "open", 18, false)
	if err := a.syncMemoryIndex(t.Context()); err != nil {
		t.Fatal(err)
	}

	read := func(q string) qualityReport {
		t.Helper()
		w := httptest.NewRecorder()
		a.observerQuality(w, httptest.NewRequest("GET", "/api/observer/quality?"+q, nil))
		var result qualityReport
		if w.Code != 200 || strings.Contains(w.Body.String(), "never-") || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("unexpected quality report: %d %s", w.Code, w.Body.String())
		}
		return result
	}
	all := read("")
	if all.Total != 9 || all.Hidden != 1 || all.Indexed != 5 || all.Flagged != 6 || all.Stale != 2 ||
		all.Conflict != 2 || all.Noise != 1 || all.Aged != 1 || len(all.Items) != 6 {
		t.Fatalf("unexpected metrics %+v", all)
	}
	filtered := read("reason=conflict&model=A")
	if filtered.Matches != 1 || filtered.Flagged != 6 || len(filtered.Items) != 1 || filtered.Items[0].SessionID != "primary" ||
		filtered.Items[0].Peer == nil || filtered.Items[0].Peer.SessionID != "alternative" {
		t.Fatalf("expected a scoped comparison, got %+v", filtered)
	}
	if len(all.Models) != 2 || *all.Models[0] != (qualityModel{Model: "A", Total: 5, Indexed: 3, Hidden: 1, Flagged: 2, Verified: 1}) {
		t.Fatalf("unexpected model metrics %+v", all.Models)
	}
	scope := url.Values{"agent": {"codex@wsl:Ubuntu"}, "project": {path}, "location": {"wsl:Ubuntu"}}
	if only := read(scope.Encode()); only.Total != 5 || only.Flagged != 3 || only.Conflict != 0 || only.Indexed != 1 {
		t.Fatalf("cross-scope peer %+v", only)
	}
	scope.Set("from", "1990-01-01T00:00:00Z")
	scope.Set("to", "1990-01-02T00:00:00Z")
	if empty := read(scope.Encode()); empty.Total != 0 || empty.Page != 1 || empty.Items == nil || empty.Models == nil {
		t.Fatalf("incorrect empty report %+v", empty)
	}
	for _, bad := range []string{"page=0", "reason=invalid", "location=Ubuntu", "from=invalid"} {
		w := httptest.NewRecorder()
		a.observerQuality(w, httptest.NewRequest("GET", "/api/observer/quality?"+bad, nil))
		if w.Code != 400 {
			t.Errorf("query %q returned %d", bad, w.Code)
		}
	}
}

func TestObserverQualityPages(t *testing.T) {
	a := openReviewTestApp(t, "", sessions.Session{ID: "s"})
	for i := 0; i < 22; i++ {
		if _, err := a.db.Exec("INSERT INTO observations(session,content,model,updated) VALUES('s',?,'A','')", fmt.Sprintf(`{"title":"missing-%02d"}`, i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.db.Exec("UPDATE observations SET content='broken' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	a.observerQuality(w, httptest.NewRequest("GET", "/api/observer/quality?page=90", nil))
	var result qualityReport
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Page != 2 || result.Matches != 22 || len(result.Items) != 2 || result.Items[1].ID != 1 || result.Items[1].Topic.Evidence == nil {
		t.Fatalf("invalid page: %+v %v", result, err)
	}
}

func TestObserverQualityMatchesIndexAdmission(t *testing.T) {
	session := reviewTestSession()
	session.ProjectPath = t.TempDir()
	session.Updated = time.Now().AddDate(0, 0, -20).Format(time.RFC3339)
	a := openReviewTestApp(t, "", session)
	topics := stampTopicEvidence([]distill.Topic{
		{Title: "引用不完整", Outcome: "使用幂等键", Evidence: []string{"old-user"}},
		{Title: "进度", Outcome: "好的，继续。", Evidence: []string{"old-user", "old-answer"}},
		{Title: "超期待验证", Status: "open", Approach: "验证重复扣款", Evidence: []string{"old-user", "old-answer"}},
		{Title: "已确认的做法", Status: "resolved", Lesson: "支付回调使用订单幂等键", Evidence: []string{"old-user", "old-answer"}},
	}, session.Messages)
	for _, item := range topics {
		raw, _ := json.Marshal(item)
		if _, err := a.db.Exec("INSERT INTO observations(session,content,model,updated) VALUES(?,?,'model',?)", session.ID, string(raw), session.Updated); err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	if err := a.syncMemoryIndex(ctx); err != nil {
		t.Fatal(err)
	}
	var report qualityReport
	if err := json.Unmarshal(usageRequest(t, a, "GET", "/api/observer/quality", "", 200), &report); err != nil {
		t.Fatal(err)
	}
	if report.Total != 4 || report.Hidden != 0 || report.Indexed != 2 || report.Aged != 1 || report.Noise != 1 || report.Stale != 1 {
		t.Errorf("total=%d hidden=%d indexed=%d aged=%d noise=%d stale=%d", report.Total, report.Hidden, report.Indexed, report.Aged, report.Noise, report.Stale)
	}
	got, err := a.Memory().GetProjectContext(ctx, session.ProjectPath, 10)
	if err != nil || len(got.Observations) != 1 || got.Observations[0].Title != "已确认的做法" {
		t.Errorf("unexpected startup observations: %d, %v", len(got.Observations), err)
	}
	hits, err := a.Memory().SearchMemory(ctx, SearchMemoryParams{Cwd: session.ProjectPath, Query: "超期待验证"})
	if err != nil || len(hits) != 1 {
		t.Errorf("aged follow-up should remain searchable: %v %v", hits, err)
	}
}
