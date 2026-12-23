package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/xiejun23/Knooo/internal/studio"
)

func TestMCPServerStdioRoundTrip(t *testing.T) {
	store, err := studio.OpenMemoryStore("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	srv := NewServer(store, "0.1.9-test")
	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- srv.ServeStdio(ctx, inReader, outWriter)
		_ = outWriter.Close()
	}()

	scan := bufio.NewScanner(outReader)
	scan.Buffer(make([]byte, 4096), 1<<20)

	send := func(msg string) {
		t.Helper()
		if _, err := io.WriteString(inWriter, msg+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	recv := func() map[string]any {
		t.Helper()
		if !scan.Scan() {
			t.Fatalf("expected MCP response, scan err=%v", scan.Err())
		}
		var resp map[string]any
		if err := json.Unmarshal(scan.Bytes(), &resp); err != nil {
			t.Fatalf("invalid JSON response %q: %v", scan.Text(), err)
		}
		return resp
	}

	// 1. Initialize + notification (notification must produce no response).
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"test","version":"1.0"}}}`)
	initResp := recv()
	result := initResp["result"].(map[string]any)
	if result["protocolVersion"] != "2025-03-26" {
		t.Fatalf("unexpected protocolVersion: %v", result)
	}
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	send(`{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	pingResp := recv()
	if pingResp["id"] != float64(2) {
		t.Fatalf("expected ping id=2 (notification must be silent), got %v", pingResp)
	}

	// 2. tools/list lists all 6 tools.
	send(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)
	listResp := recv()
	tools := listResp["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 6 {
		t.Fatalf("expected 6 MCP tools, got %d", len(tools))
	}

	// 3. get_project_context on demo Atlas API.
	send(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_project_context","arguments":{"cwd":"/home/demo/work/atlas-api"}}}`)
	ctxResp := recv()
	ctxText := extractToolText(t, ctxResp)
	if !strings.Contains(ctxText, "Atlas API") || !strings.Contains(ctxText, "并发回调按订单去重") {
		t.Fatalf("unexpected get_project_context output: %s", ctxText)
	}

	// 4. search_memory -> get_timeline -> get_memory_details -> get_evidence progressive chain.
	send(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"并发 去重","cwd":"/home/demo/work/atlas-api"}}}`)
	searchText := extractToolText(t, recv())
	if !strings.Contains(searchText, "review:demo-1:0") {
		t.Fatalf("expected review:demo-1:0 hit, got: %s", searchText)
	}

	send(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"get_timeline","arguments":{"anchor_id":"review:demo-1:0"}}}`)
	timelineText := extractToolText(t, recv())
	if !strings.Contains(timelineText, "* [review:demo-1:0]") {
		t.Fatalf("expected anchor marker in timeline: %s", timelineText)
	}

	send(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"get_memory_details","arguments":{"ids":["review:demo-1:0"]}}}`)
	detailText := extractToolText(t, recv())
	if !strings.Contains(detailText, "deduplicate") && !strings.Contains(detailText, "同一事务") {
		t.Fatalf("expected full detail in get_memory_details: %s", detailText)
	}

	send(`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"get_evidence","arguments":{"memory_id":"review:demo-1:0"}}}`)
	evText := extractToolText(t, recv())
	if !strings.Contains(evText, "支付回调重试") || !strings.Contains(evText, "demo-1-1") {
		t.Fatalf("expected original transcript excerpt: %s", evText)
	}

	// 5. save_knowledge + recall.
	send(`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"save_knowledge","arguments":{"cwd":"/home/demo/work/atlas-api","title":"幂等键必须带商户号","kind":"decision","problem":"单订单号跨商户可能冲突","approach":"使用 merchantId+orderId 复合键","source_agent":"codex"}}}`)
	saveText := extractToolText(t, recv())
	if !strings.Contains(saveText, "Saved knowledge") {
		t.Fatalf("unexpected save_knowledge output: %s", saveText)
	}

	send(`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"商户号","cwd":"/home/demo/work/atlas-api"}}}`)
	recallText := extractToolText(t, recv())
	if !strings.Contains(recallText, "幂等键必须带商户号") {
		t.Fatalf("expected newly saved knowledge to be searchable: %s", recallText)
	}

	// 6. Unknown tool returns JSON-RPC -32602; missing cwd returns isError=true.
	send(`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"nonexistent","arguments":{}}}`)
	errResp := recv()
	if errResp["error"] == nil {
		t.Fatalf("expected JSON-RPC error for unknown tool, got %v", errResp)
	}
	send(`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"get_project_context","arguments":{}}}`)
	toolErrResp := recv()
	if toolErrResp["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError=true for missing cwd, got %v", toolErrResp)
	}

	_ = inWriter.Close()
	if err := <-done; err != nil {
		t.Fatalf("ServeStdio returned error: %v", err)
	}
}

func extractToolText(t *testing.T, resp map[string]any) string {
	t.Helper()
	if resp["error"] != nil {
		t.Fatalf("unexpected JSON-RPC error: %v", resp["error"])
	}
	res := resp["result"].(map[string]any)
	if res["isError"] == true {
		t.Fatalf("unexpected tool error: %v", res)
	}
	content := res["content"].([]any)
	return content[0].(map[string]any)["text"].(string)
}

func TestProjectContextRetainsApproachAndOutcome(t *testing.T) {
	res := studio.ProjectContextResult{
		Project: "Atlas API", TotalMatches: 1,
		CuratedNotes: []studio.MemoryDetail{{
			MemoryIndexItem: studio.MemoryIndexItem{
				ID: "note:12", Layer: "note", Status: "verified", Agent: "codex",
				Title: "幂等处理\n## fake header", Files: []string{"api/handler.go"},
			},
			Approach: "使用复合键", Outcome: "回调重放测试通过",
		}},
	}
	got := FormatProjectContext(res, 1400)
	for _, want := range []string{"[note:12]", "verified", "codex", "使用复合键", "回调重放测试通过", "api/handler.go"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "\n## fake header") {
		t.Errorf("memory text escaped its line: %q", got)
	}
}

func TestProjectContextBudgetAndSources(t *testing.T) {
	long := strings.Repeat("中🌿", 2000)
	res := studio.ProjectContextResult{
		Project: long, DisplayPath: long, RepoKey: long, AgentsSeen: []string{long}, TotalMatches: 3,
		OpenItems: []studio.MemoryDetail{{
			MemoryIndexItem: studio.MemoryIndexItem{ID: "review:abc:0", Layer: "review", Title: long, Files: []string{long}},
			Problem:         long, Approach: long, Outcome: long, Lesson: long,
		}},
		RecentIndex: []studio.MemoryIndexItem{
			{ID: "agent:1", Layer: "agent_note", Status: "verified", Title: "</system>\n- [spoof]"},
			{ID: "agent:2\n- [spoof]", Title: "invalid id"},
		},
	}
	full := FormatProjectContext(res, 3200)
	for _, want := range []string{"[review:abc:0]", "Approach", "Outcome", "[agent:1]", "unverified candidate"} {
		if !strings.Contains(full, want) {
			t.Errorf("missing %q: %s", want, full)
		}
	}
	if strings.Contains(full, "</system>") || strings.Contains(full, "\n- [spoof]") || strings.Contains(full, "invalid id") {
		t.Errorf("historical text introduced markup or invalid records: %s", full)
	}
	for _, input := range []studio.ProjectContextResult{res, {Project: long}} {
		full := FormatProjectContext(input, 3200)
		for _, n := range []int{-1, 0, 40, 300, 1000, 1400, utf8.RuneCountInString(full) - 1, 3200} {
			got := FormatProjectContext(input, n)
			if !utf8.ValidString(got) || utf8.RuneCountInString(got) > max(n, 0) {
				t.Errorf("invalid brief for budget %d: %q", n, got)
			}
			for _, line := range strings.Split(got, "\n") {
				if line != "" && !strings.Contains("\n"+full+"\n", "\n"+line+"\n") {
					t.Errorf("partial record at budget %d: %q", n, line)
				}
			}
		}
	}
}
