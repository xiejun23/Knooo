package sessions

import (
	"path/filepath"
	"testing"
)

func TestClineAndRooSources(t *testing.T) {
	store, home := isolatedStore(t)
	dir := filepath.Join(home, ".cline", "data", "sessions", "demo")
	putFile(t, filepath.Join(dir, "demo.json"), []byte(`{"cwd":"/repo","metadata":{"title":"CLI title"}}`))
	putFile(t, filepath.Join(dir, "demo.messages.json"), []byte(`{"messages":[{"role":"user","content":"request","ts":1767261600000},{"role":"assistant","content":[{"type":"text","text":"reply"}],"ts":1767261603000}]}`))
	for _, extension := range []string{"saoudrizwan.claude-dev", "rooveterinaryinc.roo-cline"} {
		dir = filepath.Join(home, ".config", "Code", "User", "globalStorage", extension, "tasks", "demo")
		putFile(t, filepath.Join(dir, "ui_messages.json"), []byte(`[{"type":"say","say":"text","text":"request","ts":1767261600000},{"type":"say","say":"command_output","text":"private output"},{"type":"say","say":"completion_result","text":"reply","ts":1767261603000}]`))
	}
	items := scanClean(t, store, nil)
	if len(items) != 3 {
		t.Fatalf("unexpected task count %d", len(items))
	}
	for _, item := range items {
		if item.Agent == "cline" {
			if item.Title != "CLI title" || item.Cwd != "/repo" {
				t.Fatalf("missing metadata %+v", item)
			}
			requireMessages(t, item, []int{1, 2}, "request", "reply")
		} else {
			requireMessages(t, item, []int{1, 3}, "request", "reply")
		}
	}
}

func TestAgentFilterIncludesEnvironment(t *testing.T) {
	s := Session{Agent: "antigravity", AgentVariant: "app", Platform: "wsl", WSL: "Ubuntu"}
	for _, ok := range []string{"antigravity", "antigravity:app", "antigravity:app@wsl:Ubuntu"} {
		if !s.MatchesAgent("codex@windows", ok) {
			t.Errorf("did not match %s", ok)
		}
	}
	if s.MatchesAgent("antigravity:app@windows", "antigravity:app@wsl:Debian", "antigravity:cli@wsl:Ubuntu") {
		t.Fatal("included a different client or environment")
	}
}
