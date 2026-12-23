package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/xiejun23/Knooo/internal/studio"
)

func TestHookAcrossClients(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	db, err := studio.OpenMemoryStore(t.TempDir(), data, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	call := func(agent, event, dir, message string) string {
		t.Helper()
		var out bytes.Buffer
		raw, err := json.Marshal(map[string]string{"hook_event_name": event, "session_id": agent + "-test", "cwd": dir, "last_assistant_message": message})
		if err != nil {
			t.Fatal(err)
		}
		runHook([]string{"--data", data, "--agent", agent}, bytes.NewReader(raw), &out)
		return out.String()
	}
	for _, pair := range [][2]string{{"codex", "claude"}, {"claude", "codex"}} {
		message := pair[0] + " 修复了并发问题，下一步验证重试"
		if got := call(pair[0], "Stop", cwd, message); got != "" {
			t.Fatal(got)
		}
		if got := call(pair[1], "SessionStart", t.TempDir(), ""); got != "" {
			t.Fatal("cross-project leak", got)
		}
		var response struct {
			HookSpecificOutput struct{ HookEventName, AdditionalContext string }
		}
		got := call(pair[1], "SessionStart", cwd, "")
		if err := json.Unmarshal([]byte(got), &response); err != nil || response.HookSpecificOutput.HookEventName != "SessionStart" || !strings.Contains(response.HookSpecificOutput.AdditionalContext, message) {
			t.Fatalf("%q %v", got, err)
		}
	}
	for _, event := range []string{"PreToolUse", "UserPromptSubmit", ""} {
		if got := call("codex", event, cwd, ""); got != "" {
			t.Fatal(got)
		}
	}
}
