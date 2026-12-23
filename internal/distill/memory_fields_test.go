package distill

import (
	"reflect"
	"testing"
)

func TestTopicKindAndFilesExtraction(t *testing.T) {
	raw := `{"topics":[{
		"title":"修复托盘图标刷新",
		"problem":"检查 cmd/knooo/desktop_windows.go 和 https://example.com/docs/a.go 里的状态",
		"approach":"调整 internal/studio/startup.go 的配置",
		"outcome":"托盘状态恢复正常",
		"status":"verified",
		"kind":"FIX",
		"files":["./cmd/knooo/desktop_windows.go", "cmd\\knooo\\desktop_windows.go", "https://ignored.dev/foo.go"],
		"evidence":["u1","a1"]
	}]}`
	topics, err := parseTopics(raw, map[string]int{"u1": 1, "a1": 1})
	if err != nil {
		t.Fatalf("parseTopics failed: %v", err)
	}
	if len(topics) != 1 {
		t.Fatalf("expected 1 topic, got %d", len(topics))
	}
	if topics[0].Kind != "bugfix" {
		t.Fatalf("expected normalized kind 'bugfix', got %q", topics[0].Kind)
	}
	wantFiles := []string{"cmd/knooo/desktop_windows.go"}
	if !reflect.DeepEqual(topics[0].Files, wantFiles) {
		t.Fatalf("expected normalized files %v, got %v", wantFiles, topics[0].Files)
	}
	extracted := ExtractTopicFiles(topics[0])
	wantExtracted := []string{"cmd/knooo/desktop_windows.go", "internal/studio/startup.go"}
	if !reflect.DeepEqual(extracted, wantExtracted) {
		t.Fatalf("expected extracted files %v, got %v", wantExtracted, extracted)
	}

	legacy := Topic{Title: "架构选型改用 SQLite WAL", Problem: "多进程读写并发冲突", Status: "resolved", Evidence: []string{"u1"}}
	if got := InferTopicKind(legacy); got != "decision" {
		t.Fatalf("expected inferred kind 'decision', got %q", got)
	}

	nonPaths := Topic{
		Title:    "补齐 WSL/Windows 会话发现",
		Problem:  "在 WSL/Linux 下检查 wsl.go 的行为",
		Status:   "verified",
		Evidence: []string{"u1"},
	}
	gotNonPaths := ExtractTopicFiles(nonPaths)
	if !reflect.DeepEqual(gotNonPaths, []string{"wsl.go"}) {
		t.Fatalf("expected only real file wsl.go (not WSL/Windows or WSL/Linux), got %v", gotNonPaths)
	}
}
