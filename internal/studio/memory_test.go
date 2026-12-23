package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

func TestProjectIdentityCrossAgentWorktreeAndOS(t *testing.T) {
	tmp := t.TempDir()
	mainRepo := filepath.Join(tmp, "Knooo")
	worktreeRepo := filepath.Join(tmp, "Knooo-wt")
	subDir := filepath.Join(mainRepo, "ui", "src")
	if err := os.MkdirAll(filepath.Join(mainRepo, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainRepo, ".git", "config"), []byte("[remote \"origin\"]\n\turl = git@github.com:XieJun23/Knooo.git\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Simulate a git worktree pointing back to mainRepo/.git.
	wtGitDir := filepath.Join(mainRepo, ".git", "worktrees", "wt1")
	if err := os.MkdirAll(wtGitDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGitDir, "commondir"), []byte("../..\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(worktreeRepo, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktreeRepo, ".git"), []byte("gitdir: "+wtGitDir+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	mainScope := ResolveProjectScope(mainRepo)
	subScope := ResolveProjectScope(subDir)
	wtScope := ResolveProjectScope(worktreeRepo)
	if mainScope.RepoKey != "github.com/xiejun23/knooo" {
		t.Fatalf("unexpected repoKey: %+v", mainScope)
	}
	if subScope.RepoKey != mainScope.RepoKey || wtScope.RepoKey != mainScope.RepoKey {
		t.Fatalf("expected repoKey match across main=%+v sub=%+v wt=%+v", mainScope, subScope, wtScope)
	}

	// Windows D:\dev\app and WSL /mnt/d/dev/app must normalize identically.
	winKey := normalizeProjectRootKey(`D:\dev\app`, "windows", "")
	wslMountKey := normalizeProjectRootKey(`/mnt/d/dev/app`, "wsl", "Ubuntu")
	if winKey != wslMountKey || winKey != "win:d:/dev/app" {
		t.Fatalf("expected Windows and WSL mount paths to match: win=%q wsl=%q", winKey, wslMountKey)
	}

	// Distinct WSL distros at the same Linux path must stay isolated when distro is known.
	ubuntu := ResolveProjectScope(`\\wsl.localhost\Ubuntu\home\dev\app`)
	debianKey := normalizeProjectRootKey(`/home/dev/app`, "wsl", "Debian")
	if matchesProjectScope(ubuntu, "", debianKey, "app", false) != 0 {
		t.Fatal("expected distinct WSL distributions at identical paths not to mix")
	}

	// Generic home directory sessions must never leak into a child project.
	homeScopeKey := normalizeProjectRootKey(`/home/xebron`, "linux", "")
	childRepo := ProjectIdentity{
		RepoKey:     "github.com/xiejun23/knooo",
		RootKey:     normalizeProjectRootKey(`/home/xebron/develop/Knooo`, "linux", ""),
		ProjectName: "Knooo",
	}
	if matchesProjectScope(childRepo, "", homeScopeKey, "xebron", false) != 0 {
		t.Fatal("expected parent home directory not to match child git repository")
	}
	// Non-git parent home directory must also not match child non-git project.
	childNonGit := ProjectIdentity{
		RootKey:     normalizeProjectRootKey(`/home/xebron/develop/scratch`, "linux", ""),
		ProjectName: "scratch",
	}
	if matchesProjectScope(childNonGit, "", homeScopeKey, "xebron", false) != 0 {
		t.Fatal("expected parent home directory not to leak into child directory")
	}
}

func TestMemoryStoreFunnelSearchEvidenceAndConcurrency(t *testing.T) {
	isolateSessionEnvironment(t)
	home := t.TempDir()
	data := t.TempDir()
	projDir := filepath.Join(home, "workspace", "payment-svc")
	if err := os.MkdirAll(filepath.Join(projDir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".git", "config"), []byte("[remote \"origin\"]\n\turl = https://github.com/acme/payment-svc.git\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create real Codex and Claude transcripts for the same project.
	codexDir := filepath.Join(home, ".codex", "sessions")
	claudeDir := filepath.Join(home, ".claude", "projects", "payment")
	if err := os.MkdirAll(codexDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(claudeDir, 0700); err != nil {
		t.Fatal(err)
	}

	codexTranscript := strings.Join([]string{
		`{"type":"session_meta","timestamp":"2026-12-10T09:00:00Z","payload":{"id":"codex-pay-1","cwd":` + jsonStringTest(projDir) + `}}`,
		`{"type":"event_msg","timestamp":"2026-12-10T09:01:00Z","payload":{"type":"user_message","message":"<environment_context>hidden</environment_context>\n支付回调并发扣款两次，使用 sk-proj-secret1234567890abcdef 测试失败"}}`,
		`{"type":"event_msg","timestamp":"2026-12-10T09:02:00Z","payload":{"type":"agent_message","message":"已在 internal/pay/callback.go 改为订单幂等键加事务锁，并发测试通过。"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(codexDir, "rollout-pay-1.jsonl"), []byte(codexTranscript), 0600); err != nil {
		t.Fatal(err)
	}

	claudeTranscript := strings.Join([]string{
		`{"type":"user","sessionId":"claude-pay-2","uuid":"cu1","cwd":` + jsonStringTest(projDir) + `,"timestamp":"2026-12-11T10:00:00Z","message":{"role":"user","content":"托盘和队列重连退避怎么处理？"}}`,
		`{"type":"assistant","sessionId":"claude-pay-2","uuid":"ca1","cwd":` + jsonStringTest(projDir) + `,"timestamp":"2026-12-11T10:01:00Z","message":{"role":"assistant","content":"首次立即重连，后续按指数退避等待。待补集成测试。"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(claudeDir, "session-2.jsonl"), []byte(claudeTranscript), 0600); err != nil {
		t.Fatal(err)
	}

	// Open running desktop studio app (which enables exclusive archive on session-bodies.v1.sqlite).
	desktop, err := New(sessions.New(home), data, false)
	if err != nil {
		t.Fatal(err)
	}
	defer desktop.Close()
	desktop.ensureSessionIndex()
	if len(desktop.sessionsSnapshot()) != 2 {
		t.Fatalf("expected 2 scanned sessions, got %d", len(desktop.sessionsSnapshot()))
	}

	var codexID, claudeID string
	var codexMsgs, claudeMsgs []sessions.Message
	for _, s := range desktop.sessionsSnapshot() {
		loaded, err := s.WithMessages(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if s.Agent == "codex" {
			codexID, codexMsgs = s.ID, loaded.Messages
		} else {
			claudeID, claudeMsgs = s.ID, loaded.Messages
		}
	}
	if codexID == "" || claudeID == "" || len(codexMsgs) != 2 || len(claudeMsgs) != 2 {
		t.Fatalf("unexpected scanned sessions: codex=%q(%d) claude=%q(%d)", codexID, len(codexMsgs), claudeID, len(claudeMsgs))
	}

	// Save review for Codex session + promote to Notes (tests deduplication + secret redaction).
	ctx := context.Background()
	codexTopic := distill.Topic{
		Title:    "并发回调按订单去重",
		Problem:  "避免同一订单被扣款两次 (sk-proj-secret1234567890abcdef)",
		Approach: "在 internal/pay/callback.go 改为订单幂等键并同事务提交",
		Outcome:  "并发回调测试通过",
		Status:   "verified",
		Kind:     "bugfix",
		Evidence: []string{codexMsgs[0].ID, codexMsgs[1].ID},
	}
	if _, err := desktop.saveReview(ctx, codexID, reviewRevision(codexMsgs), reviewCheckpoint{
		Consumed: len(codexMsgs),
		Topics:   []distill.Topic{codexTopic},
	}, storedReview{}); err != nil {
		t.Fatal(err)
	}

	// Save the same topic to Notes via HTTP API (higher authority).
	notePayload, _ := json.Marshal(note{SessionID: codexID, Topic: stampTopicEvidence([]distill.Topic{codexTopic}, codexMsgs)[0]})
	w := httptest.NewRecorder()
	desktop.routes(http.NotFoundHandler(), "", "").ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/notes", strings.NewReader(string(notePayload))))
	if w.Code != http.StatusOK {
		t.Fatalf("save note failed: %d %s", w.Code, w.Body.String())
	}

	// Save an open review on Claude session, plus a low-signal Local stub in topics table on Claude (must be ignored).
	claudeTopic := distill.Topic{
		Title:    "跟进队列重连退避与托盘通知",
		Problem:  "托盘和队列断线后的重连策略尚未补充集成测试",
		Approach: "首次立即重连，后续指数退避",
		Outcome:  "待补集成测试",
		Status:   "open",
		Evidence: []string{claudeMsgs[0].ID, claudeMsgs[1].ID},
	}
	if _, err := desktop.saveReview(ctx, claudeID, reviewRevision(claudeMsgs), reviewCheckpoint{
		Consumed: len(claudeMsgs),
		Topics:   []distill.Topic{claudeTopic},
	}, storedReview{}); err != nil {
		t.Fatal(err)
	}
	// Also test manual stub in topics on a dummy unreviewed session -> must be filtered as low signal.
	localStub, _ := json.Marshal([]distill.Topic{{Title: "本地摘录草稿", Problem: "随便看看", Status: "observed", Evidence: []string{"m1"}}})
	if _, err := desktop.db.Exec(`INSERT INTO topics(session, content) VALUES('stub-session', ?)`, string(localStub)); err != nil {
		t.Fatal(err)
	}
	if err := desktop.syncMemoryIndex(ctx); err != nil {
		t.Fatal(err)
	}

	// Now open a STANDALONE MemoryStore concurrently while desktop is still open!
	mcpStore, err := OpenMemoryStore(home, data, false)
	if err != nil {
		t.Fatalf("OpenMemoryStore while desktop open failed: %v", err)
	}
	defer mcpStore.Close()

	// 1. Project context from a subdirectory or worktree (different path, same repo) merges codex + claude!
	subCtx, err := mcpStore.GetProjectContext(ctx, filepath.Join(projDir, "internal"), 12)
	if err != nil {
		t.Fatalf("GetProjectContext failed: %v", err)
	}
	if len(subCtx.AgentsSeen) != 2 || len(subCtx.CuratedNotes) != 1 || len(subCtx.OpenItems) != 1 {
		t.Fatalf("unexpected cross-agent project context: %+v", subCtx)
	}
	if strings.Contains(subCtx.CuratedNotes[0].Problem, "sk-proj-secret") || !strings.Contains(subCtx.CuratedNotes[0].Problem, "[REDACTED]") {
		t.Fatalf("secret was not redacted in memory: %q", subCtx.CuratedNotes[0].Problem)
	}
	// Duplicate review copy of codexTopic must have been suppressed by Note authority.
	if subCtx.TotalMatches != 2 {
		t.Fatalf("expected deduplicated TotalMatches=2 (1 note + 1 open claude review), got %d", subCtx.TotalMatches)
	}

	// 2. Bilingual & CJK 2-char FTS5 search ("tray" hits "托盘", "去重" hits "并发回调按订单去重", file filter works).
	trayHits, err := mcpStore.SearchMemory(ctx, SearchMemoryParams{Query: "tray", Cwd: projDir})
	if err != nil || len(trayHits) != 1 || trayHits[0].SessionID != claudeID {
		t.Fatalf("expected bilingual 'tray' -> '托盘' hit on claude session, got %+v (err=%v)", trayHits, err)
	}
	dedupHits, err := mcpStore.SearchMemory(ctx, SearchMemoryParams{Query: "去重", Cwd: projDir, File: "callback.go"})
	if err != nil || len(dedupHits) != 1 || dedupHits[0].Layer != "note" {
		t.Fatalf("expected 2-char CJK '去重' + file filter hit on note, got %+v (err=%v)", dedupHits, err)
	}

	// 3. Standalone GetEvidence reads original transcript file without touching exclusive session-bodies DB,
	// strips <environment_context>, and redacts secrets!
	ev, err := mcpStore.GetEvidence(ctx, EvidenceParams{MemoryID: dedupHits[0].ID})
	if err != nil {
		t.Fatalf("GetEvidence failed: %v", err)
	}
	if len(ev.Messages) != 2 || strings.Contains(ev.Messages[0].Text, "environment_context") || strings.Contains(ev.Messages[0].Text, "sk-proj-secret") {
		t.Fatalf("unexpected evidence output (noise or secret leak): %+v", ev.Messages)
	}

	// 4. SaveKnowledge writes safely under WAL while desktop is open and becomes searchable immediately.
	saved, err := mcpStore.SaveKnowledge(ctx, SaveKnowledgeParams{
		Cwd:         projDir,
		Title:       "禁止在回调外拆开事务",
		Kind:        "pitfall",
		Problem:     "拆分扣款与状态更新会导致竞态",
		Lesson:      "始终在同一数据库事务更新订单与流水",
		SourceAgent: "codex",
	})
	if err != nil || !saved.Created {
		t.Fatalf("SaveKnowledge failed: %+v (err=%v)", saved, err)
	}
	// Repeat save is idempotent.
	savedAgain, err := mcpStore.SaveKnowledge(ctx, SaveKnowledgeParams{
		Cwd:     projDir,
		Title:   "禁止在回调外拆开事务",
		Problem: "拆分扣款与状态更新会导致竞态",
	})
	if err != nil || savedAgain.Created || savedAgain.ID != saved.ID {
		t.Fatalf("expected idempotent SaveKnowledge, got %+v (err=%v)", savedAgain, err)
	}
	pitfallHits, err := mcpStore.SearchMemory(ctx, SearchMemoryParams{Query: "竞态", Cwd: projDir, Kind: "pitfall"})
	if err != nil || len(pitfallHits) != 1 || pitfallHits[0].ID != saved.ID {
		t.Fatalf("expected saved pitfall in search, got %+v (err=%v)", pitfallHits, err)
	}

	// 5. Archiving a session removes all its memories and blocks GetEvidence.
	archiveBody, _ := json.Marshal(map[string]any{"ids": []string{codexID}, "archived": true})
	aw := httptest.NewRecorder()
	desktop.routes(http.NotFoundHandler(), "", "").ServeHTTP(aw, httptest.NewRequest(http.MethodPost, "/api/history/archive", strings.NewReader(string(archiveBody))))
	if aw.Code != http.StatusOK {
		t.Fatalf("archive failed: %d %s", aw.Code, aw.Body.String())
	}
	afterArchive, err := mcpStore.SearchMemory(ctx, SearchMemoryParams{Query: "去重", Cwd: projDir})
	if err != nil || len(afterArchive) != 0 {
		t.Fatalf("expected archived session memories to disappear, got %+v (err=%v)", afterArchive, err)
	}
	if _, err := mcpStore.GetEvidence(ctx, EvidenceParams{SessionID: codexID}); err == nil {
		t.Fatal("expected GetEvidence on archived session to fail")
	}

	// 6. Verify HTTP /api/mcp, /api/notes (includes agent memory), and /api/notes/delete for agent memory.
	mw := httptest.NewRecorder()
	desktop.routes(http.NotFoundHandler(), "", "").ServeHTTP(mw, httptest.NewRequest(http.MethodGet, "/api/mcp", nil))
	if mw.Code != http.StatusOK {
		t.Fatalf("/api/mcp failed: %d %s", mw.Code, mw.Body.String())
	}
	var info MCPInfoPayload
	if err := json.Unmarshal(mw.Body.Bytes(), &info); err != nil || info.Stats.AgentMemories != 1 || len(info.Clients) < 3 {
		t.Fatalf("unexpected /api/mcp payload: %s (err=%v)", mw.Body.String(), err)
	}

	nw := httptest.NewRecorder()
	desktop.routes(http.NotFoundHandler(), "", "").ServeHTTP(nw, httptest.NewRequest(http.MethodGet, "/api/notes", nil))
	if nw.Code != http.StatusOK {
		t.Fatalf("/api/notes failed: %d %s", nw.Code, nw.Body.String())
	}
	var listedNotes []note
	if err := json.Unmarshal(nw.Body.Bytes(), &listedNotes); err != nil {
		t.Fatalf("decode /api/notes: %v", err)
	}
	var agentNoteID int64
	for _, n := range listedNotes {
		if n.Source == "agent" && n.Topic.Title == "禁止在回调外拆开事务" {
			agentNoteID = n.ID
		}
	}
	if agentNoteID == 0 {
		t.Fatalf("expected agent-saved memory to appear in /api/notes, got %+v", listedNotes)
	}
	delBody, _ := json.Marshal(map[string]any{"id": agentNoteID, "source": "agent"})
	dw := httptest.NewRecorder()
	desktop.routes(http.NotFoundHandler(), "", "").ServeHTTP(dw, httptest.NewRequest(http.MethodPost, "/api/notes/delete", strings.NewReader(string(delBody))))
	if dw.Code != http.StatusOK {
		t.Fatalf("delete agent memory failed: %d %s", dw.Code, dw.Body.String())
	}
	afterDel, err := mcpStore.SearchMemory(ctx, SearchMemoryParams{Query: "竞态", Cwd: projDir, Kind: "pitfall"})
	if err != nil || len(afterDel) != 0 {
		t.Fatalf("expected deleted agent memory to be removed from search, got %+v (err=%v)", afterDel, err)
	}
}

func TestNearDuplicateCollapseAndOpenSuppression(t *testing.T) {
	a, err := New(nil, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	proj := "/home/dev/knooo-app"
	a.sessions = []sessions.Session{
		{ID: "s-old-open", Agent: "codex", Project: "Knooo", ProjectPath: proj, Updated: "2026-11-26T10:00:00Z", Messages: []sessions.Message{{ID: "u1", Role: "user", Text: "做托盘"}}},
		{ID: "s-new-verified", Agent: "codex", Project: "Knooo", ProjectPath: proj, Updated: "2026-11-26T16:00:00Z", Messages: []sessions.Message{{ID: "u2", Role: "user", Text: "托盘验收"}}},
		{ID: "s-stale-open", Agent: "codex", Project: "Knooo", ProjectPath: proj, Updated: "2026-11-01T10:00:00Z", Messages: []sessions.Message{{ID: "u3", Role: "user", Text: "旧事项"}}},
		{ID: "s-git-noise", Agent: "codex", Project: "Knooo", ProjectPath: proj, Updated: "2026-12-15T10:00:00Z", Messages: []sessions.Message{{ID: "u4", Role: "user", Text: "推送"}}},
		{ID: "s-latest-open", Agent: "claude", Project: "Knooo", ProjectPath: proj, Updated: "2026-12-15T11:00:00Z", Messages: []sessions.Message{{ID: "u5", Role: "user", Text: "新功能"}}},
	}
	ctx := context.Background()
	save := func(id, title, problem, status string) {
		t.Helper()
		_, err := a.saveReview(ctx, id, reviewRevision(a.sessions[0].Messages), reviewCheckpoint{
			Consumed: 1,
			Topics:   []distill.Topic{{Title: title, Problem: problem, Outcome: "处理中", Status: status, Evidence: []string{a.sessions[0].Messages[0].ID}}},
		}, storedReview{})
		if err != nil {
			t.Fatal(err)
		}
	}
	save("s-old-open", "实现 Windows 独立窗口、托盘与开机自启并纳入新版本发布", "Windows 托盘", "open")
	save("s-new-verified", "将 Windows 版升级为独立窗口、托盘驻留与登录自启应用", "Windows 托盘", "verified")
	save("s-stale-open", "早期未完成的日志样式调整", "旧的样式问题", "open")
	save("s-git-noise", "推送暂存区到远端", "需要将暂存区中的改动推送到远端仓库。", "open")
	save("s-latest-open", "补齐 MCP 桌面端预览入口", "需要在本机设置新增预览", "open")

	mem := a.Memory()
	if _, err := mem.SaveKnowledge(ctx, SaveKnowledgeParams{
		Cwd: proj, Title: "补齐 MCP 桌面端预览入口", Status: "verified", Outcome: "已完成",
	}); err != nil {
		t.Fatal(err)
	}
	hits, err := mem.SearchMemory(ctx, SearchMemoryParams{Query: "托盘", Cwd: proj})
	if err != nil || len(hits) != 1 || hits[0].Status != "verified" {
		t.Fatalf("expected near-duplicate托盘 items to collapse to verified one, got %+v (err=%v)", hits, err)
	}

	projCtx, err := mem.GetProjectContext(ctx, proj, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(projCtx.OpenItems) != 1 || projCtx.OpenItems[0].Title != "补齐 MCP 桌面端预览入口" {
		t.Fatalf("expected only fresh non-noise open item, got %+v", projCtx.OpenItems)
	}
}

func jsonStringTest(v string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestMemoryRequiresProjectOrExplicitScope(t *testing.T) {
	m, err := OpenMemoryStore("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	if _, err := m.GetProjectContext(ctx, "  ", 1); err == nil {
		t.Error("missing cwd should not return an all-project brief")
	}
	if _, err := m.SaveKnowledge(ctx, SaveKnowledgeParams{Project: "atlas", Title: "test", Lesson: "test"}); err == nil {
		t.Error("project label must not replace cwd")
	}
	for _, scope := range []string{"", "project", "typo"} {
		if _, err := m.SearchMemory(ctx, SearchMemoryParams{Cwd: " ", Scope: scope}); err == nil {
			t.Errorf("search accepted missing cwd for scope %q", scope)
		}
		if _, err := m.GetTimeline(ctx, TimelineParams{Scope: scope}); err == nil {
			t.Errorf("timeline accepted missing cwd for scope %q", scope)
		}
	}
	const project = "/home/demo/work/atlas-api"
	if _, err := m.SearchMemory(ctx, SearchMemoryParams{Cwd: project, Scope: "typo"}); err == nil {
		t.Error("search accepted unknown scope with cwd")
	}
	if _, err := m.GetTimeline(ctx, TimelineParams{AnchorID: "review:demo-1:0", Scope: "typo"}); err == nil {
		t.Error("timeline accepted unknown scope with anchor")
	}
	if hits, err := m.SearchMemory(ctx, SearchMemoryParams{Scope: "all"}); err != nil || len(hits) == 0 {
		t.Fatalf("explicit all search: %+v, %v", hits, err)
	}
	if items, err := m.GetTimeline(ctx, TimelineParams{Scope: "all"}); err != nil || len(items) == 0 {
		t.Fatalf("explicit all timeline: %+v, %v", items, err)
	}
	if items, err := m.GetTimeline(ctx, TimelineParams{AnchorID: "review:demo-1:0"}); err != nil || len(items) == 0 {
		t.Fatalf("anchor-only timeline: %+v, %v", items, err)
	} else {
		for _, item := range items {
			if item.Project != "Atlas API" {
				t.Fatalf("anchor crossed into other project: %+v", item)
			}
		}
	}
}

func TestAgentMemoryCandidatesPreserveSolutions(t *testing.T) {
	m, err := OpenMemoryStore("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	p := SaveKnowledgeParams{
		Cwd: "/home/demo/work/atlas-api", Title: "并发回调按订单去重",
		Approach: "事务锁", Outcome: "测试通过",
	}
	first, err := m.SaveKnowledge(ctx, p)
	if err != nil || !first.Created {
		t.Fatalf("first save: %+v, %v", first, err)
	}
	p.Approach = "唯一索引"
	p.Status = "verified"
	second, err := m.SaveKnowledge(ctx, p)
	if err != nil || !second.Created || second.ID == first.ID {
		t.Fatalf("changed solution lost: %+v, %v", second, err)
	}
	if retry, err := m.SaveKnowledge(ctx, p); err != nil || retry.Created || retry.ID != second.ID {
		t.Fatalf("duplicate write: %+v, %v", retry, err)
	}
	details, err := m.GetMemoryDetails(ctx, []string{first.ID, second.ID})
	if err != nil || len(details) != 2 || details[0].Layer != "agent_note" || details[0].Status != "observed" ||
		details[1].Status != "verified" || details[0].Approach != "事务锁" || details[1].Approach != "唯一索引" {
		t.Fatalf("candidate details: %+v, %v", details, err)
	}
	hits, err := m.SearchMemory(ctx, SearchMemoryParams{Cwd: p.Cwd, Query: p.Title})
	if err != nil || len(hits) < 3 || hits[0].Layer != "review" {
		t.Fatalf("agent claims displaced verified review or lost a solution: %+v, %v", hits, err)
	}
	brief, err := m.GetProjectContext(ctx, p.Cwd, 1)
	if err != nil || len(brief.RecentIndex) != 1 || brief.RecentIndex[0].Layer != "review" {
		t.Fatalf("expected reviewed context: %+v, %v", brief, err)
	}
	brief, err = m.GetProjectContext(ctx, p.Cwd, 30)
	if err != nil || len(brief.RecentIndex) < 3 || brief.RecentIndex[len(brief.RecentIndex)-1].Layer != "agent_note" {
		t.Fatalf("expected candidate titles in the remaining slots: %+v, %v", brief, err)
	}
	for _, n := range brief.CuratedNotes {
		if n.Layer == "agent_note" {
			t.Fatalf("ungrounded candidate treated as curated: %+v", n)
		}
	}
}

func TestConcurrentAgentMemorySave(t *testing.T) {
	isolateSessionEnvironment(t)
	home, data := t.TempDir(), t.TempDir()
	ctx := context.Background()
	var writers [2]*MemoryStore
	for i := range writers {
		m, err := OpenMemoryStore(home, data, false)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		if err := m.ensureReady(ctx); err != nil {
			t.Fatal(err)
		}
		writers[i] = m
	}
	p := SaveKnowledgeParams{Cwd: t.TempDir(), Title: "重试", Lesson: "写入幂等"}
	start := make(chan struct{})
	done := make(chan SaveKnowledgeResult, len(writers))
	for _, m := range writers {
		go func() {
			<-start
			saved, err := m.SaveKnowledge(ctx, p)
			if err != nil {
				t.Errorf("concurrent save failed: %v", err)
			}
			done <- saved
		}()
	}
	close(start)
	a, b := <-done, <-done
	if a.ID == "" || a.ID != b.ID || a.Created == b.Created {
		t.Fatalf("expected one successful insert: %+v, %+v", a, b)
	}
	hits, err := writers[0].SearchMemory(ctx, SearchMemoryParams{Cwd: p.Cwd})
	if err != nil || len(hits) != 1 || hits[0].ID != a.ID {
		t.Fatalf("expected exactly one indexed memory: %+v, %v", hits, err)
	}
}
