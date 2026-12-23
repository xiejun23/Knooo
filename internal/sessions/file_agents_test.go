package sessions

import (
	"crypto/md5"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestFileAgentDiscovery(t *testing.T) {
	store, home := isolatedStore(t)
	cwd := filepath.Join(home, "sample")
	path, _ := json.Marshal(cwd)
	write := func(name, lines string) {
		putFile(t, filepath.Join(home, name), []byte(strings.ReplaceAll(lines, "CWD", string(path))))
	}
	for _, agent := range []string{"qoder", "qoder-cn"} {
		putFile(t, filepath.Join(home, "."+agent, "projects", "sample", "chat.jsonl"), fixture(t, "claude", cwd))
	}
	putFile(t, filepath.Join(home, ".openclaw/agents/main/sessions/chat.jsonl"), fixture(t, "pi", cwd))
	putFile(t, filepath.Join(home, ".omp/profiles/team/agent/sessions/sample/chat.jsonl"), fixture(t, "pi", cwd))
	write(".codebuddy/projects/sample/chat.jsonl", `{"type":"message","role":"user","timestamp":1767261600000,"sessionId":"chat","cwd":CWD,"content":[{"type":"input_text","text":"ask"}]}
{"type":"message","role":"assistant","timestamp":1767261603000,"content":[{"type":"output_text","text":"answer"}]}`)
	write(".factory/sessions/sample/chat.jsonl", `{"type":"session_start","id":"chat","cwd":CWD,"title":"Droid chat","callingSessionId":"parent"}
{"type":"message","id":"m1","timestamp":"2026-01-01T10:00:00Z","message":{"role":"user","content":[{"type":"text","text":"<system-reminder>context</system-reminder>"},{"type":"text","text":"ask"}]}}
{"type":"message","id":"m2","timestamp":"2026-01-01T10:00:03Z","message":{"role":"assistant","content":"answer"}}`)
	write(".cursor/projects/sample/agent-transcripts/chat/chat.jsonl", `{"role":"user","cwd":CWD,"timestamp":"2026-01-01T10:00:00Z","message":{"content":[{"type":"text","text":"<rules>hidden</rules><user_query>ask</user_query>"}]}}
{"role":"assistant","message":{"timestamp":1767261603000,"content":[{"type":"tool-call","name":"read"},{"type":"text","text":"answer"}]}}`)
	write(".kimi-code/sessions/sample/chat/state.json", `{"workDir":CWD,"title":"Kimi chat","createdAt":1767261600000}`)
	write(".kimi-code/sessions/sample/chat/agents/main/wire.jsonl", `{"type":"turn.prompt","origin":{"kind":"user"},"input":[{"type":"text","text":"ask"}],"time":1767261600000}
{"type":"context.append_message","message":{"role":"user","content":"ask"},"time":1767261600000}
{"type":"turn.steer","origin":{"kind":"system_trigger"},"input":[{"type":"text","text":"hidden"}],"time":1767261601000}
{"type":"context.append_loop_event","event":{"type":"content.part","part":{"type":"text","text":"answer"}},"time":1767261603000}`)

	// Exclude unrelated logs, tool-only sessions and nested exports.
	write(".openclaw/agents/main/logs/other.jsonl", `not a transcript`)
	write(".cursor/projects/sample/agent-transcripts/chat/subagents/sub.jsonl", `not a transcript`)
	write(".cursor/projects/sample/agent-transcripts/empty.jsonl", `{"role":"assistant","message":{"content":[{"type":"tool-call"}]}}`)
	write(".kimi-code/sessions/sample/chat/agents/other/wire.jsonl", `not a transcript`)
	write(".factory/sessions/sample/no-header.jsonl", `{"type":"message","message":{"role":"user","content":"unrelated"}}`)
	write(".codebuddy/projects/sample/metadata.jsonl", `{"type":"session-meta","sessionId":"metadata"}`)
	items := scanClean(t, store, nil)
	got := make(map[string]Session)
	for _, item := range items {
		got[item.ID] = item
		if len(item.Messages) != 2 || item.ProjectPath != cwd || item.Project != "sample" || item.Start != "2026-01-01T10:00:00Z" || item.Messages[1].Timestamp != "2026-01-01T10:00:03Z" {
			t.Errorf("unexpected %s provenance or times: %+v", item.ID, item)
		}
	}
	if len(items) != 8 {
		t.Fatalf("expected 8 sessions, got %d", len(items))
	}
	for _, id := range []string{"qoder:claude-fixture", "qoder-cn:claude-fixture"} {
		requireMessages(t, got[id], []int{1, 2}, "Describe the sample.", "It is a fixture.\nIt uses fake data.")
	}
	for _, id := range []string{"omp:pi-fixture", "openclaw:pi-fixture"} {
		requireMessages(t, got[id], []int{2, 4}, "Explain the fixture.", "Active reply.")
	}
	requireMessages(t, got["codebuddy:chat"], []int{1, 2}, "ask", "answer")
	requireMessages(t, got["cursor:chat"], []int{1, 2}, "ask", "answer")
	requireMessages(t, got["droid:chat"], []int{2, 3}, "ask", "answer")
	requireMessages(t, got["kimi:chat"], []int{1, 4}, "ask", "answer")
	if got["droid:chat"].ParentID != "droid:parent" || got["kimi:chat"].Title != "Kimi chat" {
		t.Error("missing parent or title")
	}
	if !reflect.DeepEqual(items, scanClean(t, store, nil)) {
		t.Fatal("warm scan changed the snapshot")
	}
}

func TestUntimedExportsAndSharedBuddyRoot(t *testing.T) {
	store, home := isolatedStore(t)
	t.Setenv("CODEBUDDY_CONFIG_DIR", filepath.Join(home, ".workbuddy"))
	putFile(t, filepath.Join(home, ".workbuddy/projects/sample/chat.jsonl"), []byte(`{"type":"message","role":"user","content":"ask","sessionId":"chat"}`))
	cwd := filepath.Join(home, "legacy")
	path, _ := json.Marshal(cwd)
	putFile(t, filepath.Join(home, ".kimi/kimi.json"), []byte(`{"work_dirs":[{"path":`+string(path)+`}]}`))
	for name, line := range map[string]string{
		".cursor/projects/proj/agent-transcripts/chat.jsonl":                     `{"role":"user","message":{"content":"ask"}}`,
		fmt.Sprintf(".kimi/sessions/%x/old/context.jsonl", md5.Sum([]byte(cwd))): `{"role":"user","content":"ask"}`,
	} {
		file := filepath.Join(home, name)
		putFile(t, file, []byte(line))
		stamp := time.UnixMilli(1767261600000)
		if err := os.Chtimes(file, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	items := scanClean(t, store, nil)
	if len(items) != 3 {
		t.Fatalf("expected 3 sessions, got %d", len(items))
	}
	for _, item := range items {
		switch item.ID {
		case "workbuddy:chat":
		case "cursor:chat", "kimi:old":
			requireMessages(t, item, []int{1}, "ask")
			if item.Messages[0].Timestamp != "2026-01-01T10:00:00Z" || item.Agent == "cursor" && item.Project != "proj" || item.Agent == "kimi" && item.ProjectPath != cwd {
				t.Errorf("incorrect fallback: %+v", item)
			}
		default:
			t.Errorf("unexpected session %s", item.ID)
		}
	}
}

func TestKimiShareDirUsesSessionTime(t *testing.T) {
	store, home := isolatedStore(t)
	custom := filepath.Join(home, "custom")
	t.Setenv("KIMI_SHARE_DIR", custom)
	dir := filepath.Join(custom, "sessions", "project", "example")
	putFile(t, filepath.Join(dir, "state.json"), []byte(`{"createdAt":1767261600000,"updatedAt":1767261603000}`))
	putFile(t, filepath.Join(dir, "context.jsonl"), []byte(`{"role":"user","content":"ask"}`))
	items := scanClean(t, store, nil)
	if len(items) != 1 || items[0].Messages[0].Timestamp != "2026-01-01T10:00:00Z" || items[0].Updated != "2026-01-01T10:00:03Z" {
		t.Fatalf("missing session time: %+v", items)
	}
}
