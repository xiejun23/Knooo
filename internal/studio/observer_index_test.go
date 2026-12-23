package studio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

func TestObserverIndexedForProjectWithEvidence(t *testing.T) {
	isolateSessionEnvironment(t)
	t.Setenv("WSL_DISTRO_NAME", "test-ubuntu")
	ctx, root, data := t.Context(), t.TempDir(), t.TempDir()
	a, err := New(nil, data, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s := sessions.Session{ID: "codex:project", Agent: "codex", Project: "project", ProjectPath: root, Updated: "2026-11-01T00:00:00Z",
		Messages: []sessions.Message{{ID: "u", Role: "user", Text: "任务重试怎么防止重复执行？"}, {ID: "a", Role: "assistant", Text: "保存幂等键。"}}}
	a.sessions = []sessions.Session{s}
	topic := distill.Topic{Title: "重试使用幂等键", Kind: "decision", Problem: "重复执行", Outcome: "改用幂等键", Lesson: "优先复用交易标识", Status: "observed", Evidence: []string{"u", "a"}}
	topic = stampTopicEvidence([]distill.Topic{topic}, s.Messages)[0]
	add := func(session string, topic distill.Topic) {
		t.Helper()
		b, err := json.Marshal(topic)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = a.db.Exec("INSERT INTO observations(session,content,model,updated) VALUES(?,?,'test','2026-12-01T00:00:00Z')", session, string(b)); err != nil {
			t.Fatal(err)
		}
	}
	add(s.ID, topic)
	add("missing", topic)
	stale := topic
	stale.EvidenceStale = true
	add(s.ID, stale)
	if _, err = a.saveReview(ctx, s.ID, reviewRevision(s.Messages), reviewCheckpoint{Consumed: 2, Topics: []distill.Topic{topic}}, storedReview{}); err != nil {
		t.Fatal(err)
	}
	refresh := func(sql string) {
		t.Helper()
		if _, err := a.db.Exec(sql); err != nil {
			t.Fatal(err)
		}
		if err := a.syncMemoryIndex(ctx); err != nil {
			t.Fatal(err)
		}
	}
	mem := a.Memory()
	var indexed int
	if err := a.db.QueryRow("SELECT COUNT(*) FROM memory_items WHERE source_layer='observer'").Scan(&indexed); err != nil || indexed != 1 {
		t.Fatalf("expected only the backed observation, got %d %v", indexed, err)
	}
	check := func(layer string) {
		t.Helper()
		hits, err := mem.SearchMemory(ctx, SearchMemoryParams{Cwd: root, Query: "重试使用幂等键"})
		if err != nil || (layer == "" && len(hits) != 0) || layer != "" && (len(hits) != 1 || hits[0].Layer != layer) {
			t.Fatalf("expected %s, got %+v %v", layer, hits, err)
		}
	}
	check("observer")
	hook, err := RunMemoryHook(ctx, data, "claude", MemoryHook{Cwd: root, Event: "SessionStart"}, time.Now())
	if err != nil || len(hook.Project.Observations) != 1 || hook.Project.Observations[0].Lesson != topic.Lesson {
		t.Fatalf("hook = %+v, %v", hook, err)
	}
	if hook.Project.Observations[0].Updated != s.Updated {
		t.Fatal("backfill displaced the date of the original work")
	}
	obsID := hook.Project.Observations[0].ID
	if timeline, err := mem.GetTimeline(ctx, TimelineParams{AnchorID: "review:codex:project:0"}); err != nil || len(timeline) != 1 || timeline[0].Layer != "review" {
		t.Fatalf("an observation displaced the timeline anchor: %+v %v", timeline, err)
	}
	ev, err := mem.GetEvidence(ctx, EvidenceParams{MemoryID: obsID})
	if err != nil || len(ev.Messages) != 2 || ev.Messages[1].Text != s.Messages[1].Text {
		t.Fatalf("evidence = %+v, %v", ev, err)
	}
	s.Messages[1].Text = "changed"
	if _, err := mem.GetEvidence(ctx, EvidenceParams{MemoryID: obsID}); err == nil {
		t.Fatal("stale observer evidence returned")
	}
	s.Messages[1].Text = "保存幂等键。"
	refresh("UPDATE observations SET hidden=1")
	check("review")
	if details, err := mem.GetMemoryDetails(ctx, []string{obsID}); err != nil || len(details) != 0 {
		t.Fatalf("hidden observer memory: %+v %v", details, err)
	}
	refresh("UPDATE observations SET hidden=0")
	check("observer")
	refresh("INSERT INTO notes(session, content) SELECT session,content FROM observations WHERE id=1")
	check("note")
	refresh("INSERT INTO archived_sessions VALUES('codex:project')")
	check("")
	var n int
	if err := a.db.QueryRow("SELECT COUNT(*) FROM memory_fts WHERE item_id LIKE 'observer:%'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("leaked observer FTS rows: %d %v", n, err)
	}
}

func TestObserverPreservesTopMatch(t *testing.T) {
	primary := memoryRow{ID: "best", Layer: "review", Title: "自动工作回顾输入过滤与证据保留优化", Status: "resolved"}
	noise := memoryRow{ID: "other", Layer: "review", Title: "实现自动工作回顾与日期报告", Status: "verified"}
	hits := deduplicateMemoryRows([]memoryRow{primary, noise}, map[string]float64{"best": 84, "other": 34})
	if hits[0].ID != primary.ID {
		t.Fatal("an unrelated but newer result displaced the highest ranked hit")
	}
}

func TestObserverSkipsEmptyHandoff(t *testing.T) {
	for _, message := range []string{"好的", "OK!", "谢谢。", "~~~\ncode\n~~~\n继续"} {
		if handoffExcerpt(message) != "" {
			t.Errorf("saved filler reply: %s", message)
		}
	}
	if !strings.Contains(handoffExcerpt("已修复幂等问题，下一步验证重试。"), "幂等") {
		t.Error("lost useful reply")
	}
}

func TestObserverHookKeepsOtherSources(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	store, err := OpenMemoryStore(t.TempDir(), data, false)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	key := ResolveProjectScope(root).RootKey
	if _, err := store.db.Exec(`WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i<50)
      INSERT INTO memory_items(id,source_layer,root_key,status,title)
      SELECT 'observer:'||i,'observer',?,'observed','observation '||i FROM n
      UNION ALL SELECT 'review:1:0','review',?,'verified','recent review'
      UNION ALL SELECT 'note:1','note',?,'verified','curated note'`, key, key, key); err != nil {
		t.Fatal(err)
	}
	hook, err := RunMemoryHook(t.Context(), data, "claude", MemoryHook{Cwd: root, Event: "SessionStart"}, time.Now())
	if err != nil || len(hook.Project.Observations) != 3 || len(hook.Project.CuratedNotes) != 1 || len(hook.Project.RecentIndex) != 1 || hook.Project.RecentIndex[0].Layer != "review" {
		t.Fatalf("backfill crowded out other layers: %+v %v", hook, err)
	}
}

func TestObserverEvidenceFollowsCodexCompression(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "rollout-project.jsonl")
	raw := `{"type":"session_meta","timestamp":"2026-12-10T09:00:00Z","payload":{"id":"project"}}
{"type":"event_msg","timestamp":"2026-12-10T09:01:00Z","payload":{"type":"user_message","message":"How do I retry?"}}
{"type":"event_msg","timestamp":"2026-12-10T09:02:00Z","payload":{"type":"agent_message","message":"Use exponential backoff."}}
`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	s := sessions.Session{ID: "codex:project", Agent: "codex", ProjectPath: root, Path: path}
	msgs, err := sessions.ReadTranscriptMessages(s.Agent, path, s.ID)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("invalid source messages: %v %v", msgs, err)
	}
	store, err := OpenMemoryStore(root, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	topic := distill.Topic{Title: "Retry policy", Lesson: "Exponential backoff", Evidence: []string{msgs[0].ID, msgs[1].ID}}
	content, err := json.Marshal(stampTopicEvidence([]distill.Topic{topic}, msgs)[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.db.Exec("INSERT INTO observations(session,content,model,updated) VALUES(?,?,'test','')", s.ID, string(content)); err != nil {
		t.Fatal(err)
	}
	if err = syncStudioMemory(t.Context(), store.db, []sessions.Session{s}); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	if err = os.WriteFile(path+".zst", enc.EncodeAll([]byte(raw), nil), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	ev, err := store.GetEvidence(t.Context(), EvidenceParams{MemoryID: "observer:1"})
	if err != nil || len(ev.Messages) != 2 {
		t.Fatalf("evidence not found after compression: %+v %v", ev, err)
	}
}

func TestObserverEvidenceProtectsTitleAndSurroundingMessages(t *testing.T) {
	s := reviewTestSession()
	s.Title = "修复回调 token=fixture-credential"
	s.Messages[0].Text = s.Title
	s.Messages = append(s.Messages, sessions.Message{ID: "private", Role: "user", Text: "<private>fixture-private-note</private>"})
	a := openReviewTestApp(t, "", s)
	ev, err := a.Memory().GetEvidence(t.Context(), EvidenceParams{SessionID: s.ID, MessageIDs: []string{s.Messages[1].ID}, ContextTurns: 1})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(ev)
	if strings.Contains(string(raw), "fixture-") || !strings.Contains(ev.Title, "[REDACTED]") || !strings.Contains(string(raw), s.Messages[1].Text) {
		t.Fatal("sensitive metadata or message escaped evidence filtering")
	}
}
