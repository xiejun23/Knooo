package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

func newObserverTest(t *testing.T, item sessions.Session, respond func(http.ResponseWriter, *http.Request, []distill.Input)) *app {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"small"}]}`)
			return
		}
		var req struct {
			Model    string
			Messages []struct{ Content string }
		}
		var batch []distill.Input
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "small" ||
			len(req.Messages) != 2 || json.Unmarshal([]byte(req.Messages[1].Content), &batch) != nil {
			t.Errorf("unexpected request to %s", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		respond(w, r, batch)
	}))
	t.Cleanup(s.Close)
	a := openReviewTestApp(t, t.TempDir(), item)
	draft, _ := json.Marshal(modelConnection{Preset: "gateway", Name: "local test", BaseURL: s.URL + "/v1", Model: "large", SelectedModels: []distill.Model{{ID: "large"}, {ID: "small"}}, OutputBudget: 384})
	var profile modelConnection
	if err := json.Unmarshal([]byte(reviewTestRequest(t, a, "POST", "/api/connections", string(draft))), &profile); err != nil {
		t.Fatal(err)
	}
	settings, _ := json.Marshal(observerSettings{ConnectionID: profile.ID, Model: "small", WindowDays: 7})
	if _, err := a.db.Exec(`INSERT INTO settings VALUES('observer',?)`, string(settings)); err != nil {
		t.Fatal(err)
	}
	return a
}

func observerReply(w http.ResponseWriter, batch []distill.Input) {
	topic := distill.Topic{Title: "消息处理策略", Problem: "如何处理重复支付通知？", Approach: "检查通知幂等性", Outcome: "已验证重复写入", Lesson: "验证 password=reply-secret", Kind: "decision", Status: "resolved", Evidence: []string{batch[0].ID, batch[1].ID}}
	if batch[0].ID == "u2" {
		topic.Title = "缓存过期策略"
		topic.Problem = "怎么修复失效缓存？"
	}
	content, _ := json.Marshal(map[string]any{"topics": []distill.Topic{topic}})
	fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}],"usage":{"prompt_tokens":20,"completion_tokens":10}}`, content)
}

func TestObserverWorkerIncrementalAndReplacement(t *testing.T) {
	item := reviewTestSession()
	item.Messages[0].Text += " token=request-secret"
	item.Messages = append(item.Messages, sessions.Message{ID: "ack", Role: "user", Text: "谢谢"})
	var calls atomic.Int32
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, batch []distill.Input) {
		calls.Add(1)
		if len(batch) != 2 || strings.Contains(batch[0].Text, "request-secret") {
			t.Error("invalid or unredacted batch")
			w.WriteHeader(400)
			return
		}
		observerReply(w, batch)
	})
	ctx := t.Context()
	if err := a.processObservations(ctx, ""); err != nil || calls.Load() != 0 {
		t.Fatalf("disabled worker: %v", err)
	}
	process := func(wantCalls, wantItems int) {
		t.Helper()
		setReviewTestSession(a, item)
		if err := a.processObservations(ctx, item.ID); err != nil {
			t.Fatal(err)
		}
		var saved, indexed, reviews, usage int
		if err := a.db.QueryRow(`SELECT (SELECT count(*) FROM observations),(SELECT count(*) FROM memory_items WHERE source_layer='observer'),(SELECT count(*) FROM reviews),(SELECT count(*) FROM model_usage WHERE model='small')`).Scan(&saved, &indexed, &reviews, &usage); err != nil {
			t.Fatal(err)
		}
		if saved != wantItems || indexed != saved || reviews != 0 || int(calls.Load()) != wantCalls || usage != wantCalls {
			t.Fatalf("observations=%d indexed=%d reviews=%d calls=%d usage=%d", saved, indexed, reviews, calls.Load(), usage)
		}
	}
	process(1, 1)
	process(1, 1)
	progress, err := a.observationCheckpoints(ctx)
	if p := progress[item.ID]; err != nil || p.kept != 2 || p.consumed != 3 || p.model != "small" {
		t.Fatalf("progress: %+v %v", p, err)
	}
	var raw string
	var topic distill.Topic
	if err := a.db.QueryRow(`SELECT content FROM observations`).Scan(&raw); err != nil || strings.Contains(raw, "reply-secret") || json.Unmarshal([]byte(raw), &topic) != nil || len(topic.EvidenceVersions) != 2 {
		t.Fatalf("unredacted or missing evidence: %v", err)
	}
	item.Messages = append(item.Messages, sessions.Message{ID: "u2", Role: "user", Text: "怎么修复失效缓存？"}, sessions.Message{ID: "a2", Role: "assistant", Text: "已增加缓存过期时间校验并验证正常。"})
	process(2, 2)
	item.Messages = item.Messages[3:]
	process(3, 1)
}

func TestObserverBudgetIndependentOfReviewModel(t *testing.T) {
	item := reviewTestSession()
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, _ []distill.Input) {
		t.Error("budget exceeded")
		w.WriteHeader(400)
	})
	usageRequest(t, a, "POST", "/api/usage/settings", `{"observerBudgetAmount":1,"observerBudgetCurrency":"USD","observerBudgetPeriod":"monthly"}`, 200)
	reported := 1.0
	a.recordUsage(usageObserver, "other", "Other", false, distill.Usage{Model: "large", Known: true, Input: 1000, Output: 500, ReportedUSD: &reported})
	if err := a.processObservations(t.Context(), item.ID); !errors.Is(err, errObservationBudget) {
		t.Fatalf("manual budget: %v", err)
	}
}

func TestObserverAutoScopeAndFailureBackoff(t *testing.T) {
	item := reviewTestSession()
	now := time.Now()
	item.Updated = now.Format(time.RFC3339)
	var calls atomic.Int32
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, _ []distill.Input) {
		calls.Add(1)
		http.Error(w, "do not persist", 429)
	})
	if _, err := a.db.Exec(`UPDATE settings SET content=json_set(content,'$.enabled',json('true')) WHERE name='observer'`); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, age := range []time.Duration{0, 10 * 24 * time.Hour, 3 * time.Hour} {
		item.Updated = now.Add(-age).Format(time.RFC3339)
		for i := range item.Messages {
			item.Messages[i].Timestamp = item.Updated
		}
		setReviewTestSession(a, item)
		if age == 3*time.Hour {
			if _, err := a.db.Exec(`INSERT INTO archived_sessions VALUES(?)`, item.ID); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.processObservations(ctx, ""); err != nil || calls.Load() > 0 {
			t.Fatalf("excluded session: %v", err)
		}
	}
	if _, err := a.db.Exec("DELETE FROM archived_sessions"); err != nil {
		t.Fatal(err)
	}
	if err := a.processObservations(ctx, ""); err == nil {
		t.Fatal("unexpected success")
	}
	ps, err := a.observationCheckpoints(ctx)
	p := ps[item.ID]
	if err != nil || p.retryAt <= time.Now().Unix() || p.consumed != 0 || p.issue == "" || strings.Contains(p.issue, "do not persist") {
		t.Fatalf("unsafe failure: %+v %v", p, err)
	}
	if err := a.processObservations(ctx, ""); err != nil || calls.Load() != 1 {
		t.Fatalf("unexpected retry: %v", err)
	}
}

func TestObserverQueuedCancellation(t *testing.T) {
	item := reviewTestSession()
	entered := make(chan struct{}, 2)
	canceled := make(chan struct{}, 2)
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, _ []distill.Input) {
		entered <- struct{}{}
		select {
		case <-r.Context().Done():
			canceled <- struct{}{}
		case <-time.After(3 * time.Second):
			t.Error("timeout waiting for cancellation")
		}
	})
	if err := a.queueObservation(item.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("worker not started")
	}
	if err := a.queueObservation(item.ID); err != nil {
		t.Fatal(err)
	}
	if running, pending, _ := a.observerStatus(); running != item.ID || len(pending) != 0 {
		t.Fatalf("duplicate run: %s %v", running, pending)
	}
	a.wakeObserver()
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("inflight request not canceled")
	}
	a.observer.stop()
	if progress, err := a.observationCheckpoints(context.Background()); err != nil || len(progress) != 0 {
		t.Fatalf("canceled content persisted: %v %v", progress, err)
	}
}

func TestObserverDoesNotPublishStaleOrArchivedBatches(t *testing.T) {
	item := reviewTestSession()
	a := openReviewTestApp(t, t.TempDir(), item)
	ctx := t.Context()
	rev := reviewRevision(item.Messages)
	p := observationCheckpoint{revision: rev, consumed: 2, kept: 2, model: "small"}
	fresh := []distill.Topic{{Title: "按消息定位证据", Approach: "对照消息 ID 核对引用", Evidence: []string{"old-user", "old-answer"}}}
	save := func() error { return a.storeObservations(ctx, item, rev, "", p, fresh, false) }
	if _, err := a.db.Exec(`INSERT INTO archived_sessions VALUES(?)`, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := save(); !errors.Is(err, errObservationChanged) {
		t.Fatalf("archived session accepted: %v", err)
	}
	if _, err := a.db.Exec("DELETE FROM archived_sessions"); err != nil {
		t.Fatal(err)
	}
	other := item
	other.Messages = item.Messages[:1]
	setReviewTestSession(a, other)
	if err := save(); !errors.Is(err, errObservationChanged) {
		t.Fatalf("edited session accepted: %v", err)
	}
	setReviewTestSession(a, item)
	if _, err := a.db.Exec(`CREATE TRIGGER failObservations BEFORE INSERT ON observations BEGIN SELECT RAISE(ABORT, 'failed'); END;`); err != nil {
		t.Fatal(err)
	}
	if err := save(); !errors.Is(err, errObservationStore) {
		t.Fatalf("unexpected transaction outcome: %v", err)
	}
	if progress, err := a.observationCheckpoints(ctx); err != nil || len(progress) != 0 {
		t.Fatalf("progress committed without observations: %v %v", progress, err)
	}
}

func TestObserverRepeatedConclusionStaysHidden(t *testing.T) {
	item := reviewTestSession()
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, batch []distill.Input) { observerReply(w, batch) })
	if err := a.processObservations(t.Context(), item.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.setObservationHidden(t.Context(), 1, true); err != nil {
		t.Fatal(err)
	}
	item.Messages = append(item.Messages, sessions.Message{ID: "repeat-user", Role: "user", Text: "如何处理重复支付通知？"}, sessions.Message{ID: "repeat-answer", Role: "assistant", Text: "已使用相同策略验证过。"})
	setReviewTestSession(a, item)
	if err := a.processObservations(t.Context(), item.ID); err != nil {
		t.Fatal(err)
	}
	var count, hidden int
	if err := a.db.QueryRow("SELECT count(*),sum(hidden) FROM observations").Scan(&count, &hidden); err != nil || count != 1 || hidden != 1 {
		t.Fatalf("duplicate was exposed: count %d hidden %d error %v", count, hidden, err)
	}
}

func TestObserverRewriteFailurePreservesHistoryWithoutPublishing(t *testing.T) {
	item := reviewTestSession()
	var calls atomic.Int32
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, batch []distill.Input) {
		if calls.Add(1) == 2 {
			http.Error(w, "busy", 429)
			return
		}
		observerReply(w, batch)
	})
	ctx := t.Context()
	if err := a.processObservations(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	previous := reviewRevision(item.Messages)
	item.Messages[0].Text += "还要防止重复入账。"
	setReviewTestSession(a, item)
	if err := a.processObservations(ctx, item.ID); err == nil {
		t.Fatal("expected retryable failure")
	}
	var stale bool
	var revision string
	var saved, indexed, fts int
	if err := a.db.QueryRow(`SELECT revision,stale,(SELECT count(*) FROM observations),
		(SELECT count(*) FROM memory_items),(SELECT count(*) FROM memory_fts) FROM observer_sessions`).Scan(&revision, &stale, &saved, &indexed, &fts); err != nil {
		t.Fatal(err)
	}
	if revision != previous || !stale || saved != 1 || indexed != 0 || fts != 0 {
		t.Fatalf("rewrite failure lost history or exposed stale data: previous=%t stale=%t saved=%d indexed=%d fts=%d", revision == previous, stale, saved, indexed, fts)
	}
	setReviewTestSession(a, reviewTestSession())
	if err := a.syncMemoryIndex(ctx); err != nil {
		t.Fatal(err)
	}
	restored, err := a.observationCheckpoints(ctx)
	if p := restored[item.ID]; err != nil || p.issue != "" || p.retryAt != 0 || p.stale {
		t.Fatalf("reverted session still needs retry: %+v %v", p, err)
	}
	setReviewTestSession(a, item)
	if err := a.processObservations(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRow(`SELECT stale,(SELECT count(*) FROM observations),(SELECT count(*) FROM memory_items) FROM observer_sessions`).Scan(&stale, &saved, &indexed); err != nil || stale || saved != 1 || indexed != 1 {
		t.Fatalf("retry failed: %v stale=%t saved=%d indexed=%d", err, stale, saved, indexed)
	}
}

func TestObserverHiddenSurvivesRewriteAndLaterBatch(t *testing.T) {
	item := reviewTestSession()
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, batch []distill.Input) { observerReply(w, batch) })
	ctx := t.Context()
	if err := a.processObservations(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.setObservationHidden(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	item.Messages[0].Text += "请仔细核对。"
	item.Messages = append([]sessions.Message{
		{ID: "u2", Role: "user", Text: "怎么修复失效缓存？"},
		{ID: "a2", Role: "assistant", Text: "已增加缓存过期时间校验并验证正常。"},
	}, item.Messages...)
	setReviewTestSession(a, item)
	if err := a.syncMemoryIndex(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.processObservations(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	var saved, hidden, indexed, fts int
	if err := a.db.QueryRow(`SELECT count(*),sum(hidden),
		(SELECT count(*) FROM memory_items),(SELECT count(*) FROM memory_fts) FROM observations`).Scan(&saved, &hidden, &indexed, &fts); err != nil || saved != 2 || hidden != 1 || indexed != 1 || fts != 1 {
		t.Fatalf("hidden conclusion resurfaced: %v saved=%d hidden=%d indexed=%d fts=%d", err, saved, hidden, indexed, fts)
	}
	if err := a.setObservationHidden(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	ev, err := a.Memory().GetEvidence(ctx, EvidenceParams{MemoryID: "observer:1"})
	if err != nil || len(ev.Messages) != 2 || ev.Messages[0].Text != item.Messages[2].Text {
		t.Fatalf("restored record has outdated evidence: %v %+v", err, ev)
	}
}

func TestObserverSkipsUntraceableOrMechanicalTopics(t *testing.T) {
	item := reviewTestSession()
	item.Messages = append(item.Messages, sessions.Message{ID: "old-answer", Role: "assistant", Text: "重复的消息 ID。"})
	a := openReviewTestApp(t, t.TempDir(), item)
	rev := reviewRevision(item.Messages)
	p := observationCheckpoint{revision: rev, consumed: 3, kept: 2, model: "small"}
	topics := []distill.Topic{
		{Title: "回调去重", Approach: "基于幂等键去重", Evidence: []string{"old-user", "old-answer"}},
		{Title: "git push", Outcome: "已推送", Evidence: []string{"old-user"}},
	}
	if err := a.storeObservations(t.Context(), item, rev, "", p, topics, false); err != nil {
		t.Fatal(err)
	}
	var saved int
	if err := a.db.QueryRow("SELECT count(*) FROM observations").Scan(&saved); err != nil || saved != 0 {
		t.Fatalf("persisted %d unusable memories: %v", saved, err)
	}
}

func TestObserverPrivateSpanAcrossResumeAndEvidence(t *testing.T) {
	item := reviewTestSession()
	item.Messages = []sessions.Message{
		{ID: "start", Role: "user", Text: "token=local<private>"},
		{ID: "u", Role: "user", Text: "如何更新内部付款方式？"},
		{ID: "a", Role: "assistant", Text: "使用内部付款后台。"},
	}
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, batch []distill.Input) {
		t.Errorf("private content sent in %d messages", len(batch))
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"topics\":[]}"}}]}`)
	})
	ctx := t.Context()
	run := func() {
		t.Helper()
		setReviewTestSession(a, item)
		if err := a.processObservations(ctx, item.ID); err != nil {
			t.Fatal(err)
		}
	}
	run()
	item.Messages = append(item.Messages,
		sessions.Message{ID: "followup", Role: "user", Text: "如何更新内部付款方式的证书？"},
		sessions.Message{ID: "result", Role: "assistant", Text: "联系财务签发。"},
		sessions.Message{ID: "end", Role: "user", Text: "</private>"})
	run()
	ev, err := a.Memory().GetEvidence(ctx, EvidenceParams{SessionID: item.ID, MessageIDs: []string{"followup"}, ContextTurns: 1})
	if err != nil || len(ev.Messages) != 3 {
		t.Fatalf("private context: %v, %d messages", err, len(ev.Messages))
	}
	for _, msg := range ev.Messages {
		if msg.Text != "[REDACTED]" {
			t.Errorf("private message exposed at ID %q", msg.ID)
		}
	}
}
