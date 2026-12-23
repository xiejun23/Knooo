package studio

import (
	"encoding/json"
	"net/url"
	"testing"
)

func TestMemoryChecksReplayOnlyActiveTargets(t *testing.T) {
	a, err := New(nil, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	const path = "/api/observer/checks"
	cwd := a.sessions[0].ProjectPath
	add := func(project, question string, status int) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"cwd": project, "question": question, "target": "observer:1"})
		usageRequest(t, a, "POST", path, string(body), status)
	}
	read := func(project string) []recallCheck {
		t.Helper()
		var got []recallCheck
		if err := json.Unmarshal(usageRequest(t, a, "GET", path+"?cwd="+url.QueryEscape(project), "", 200), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	add(cwd, "token=fixture-confidential", 400)
	add(cwd, "调试 Authorization: Bearer test-key 流程", 400)
	add(cwd, "请查 https://demo:fixturepass@example.org/token 的连接问题", 400)
	add(cwd, "<private>不要保存</private>", 400)
	add(cwd, "   ", 400)
	add(cwd, "幂等键", 200)
	add(cwd, "幂等键", 409)
	add(cwd, "无关的天文知识", 200)
	rows := read(cwd)
	if len(rows) != 2 || rows[0].Rank != 0 || rows[1].Rank != 1 || rows[1].Baseline != 1 || rows[1].Title == "" {
		t.Fatalf("unexpected baseline: %+v", rows)
	}
	other := t.TempDir()
	if len(read(other)) != 0 {
		t.Fatal("leaked project checks")
	}
	add(other, "幂等键", 409)
	if err := a.setObservationHidden(t.Context(), 1, true); err != nil {
		t.Fatal(err)
	}
	for _, row := range read(cwd) {
		if row.Title != "" || row.Question != "" || row.Rank != 0 {
			t.Fatal("inactive case exposed saved text")
		}
	}
	add(cwd, "支付回调", 409)
	if err := a.setObservationHidden(t.Context(), 1, false); err != nil {
		t.Fatal(err)
	}
	if got := read(cwd); len(got) != 2 || got[1].Rank != 1 {
		t.Fatalf("restore: %+v", got)
	}
	remove := func(project string, status int) {
		body, _ := json.Marshal(map[string]any{"cwd": project, "remove": rows[1].ID})
		usageRequest(t, a, "POST", path, string(body), status)
	}
	remove(other, 404)
	remove(cwd, 200)
	if got := read(cwd); len(got) != 1 || got[0].ID != rows[0].ID {
		t.Fatal("wrong case removed")
	}
	if _, err := a.db.Exec(`UPDATE memory_items SET lesson=? WHERE id='observer:1'`, "改变了结论"); err != nil {
		t.Fatal(err)
	}
	if got := read(cwd); got[0].Title != "" || got[0].Question != "" {
		t.Fatal("changed target counted as the original")
	}
}
