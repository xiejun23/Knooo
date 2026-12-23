package studio

import (
	"encoding/json"
	"math"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestMemoryPreviewScoring(t *testing.T) {
	a, err := New(nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	root := t.TempDir()
	key := ResolveProjectScope(root).RootKey
	data := map[string]memoryRow{
		"strict":  {Layer: "review", Title: "支付回调幂等键", Status: "verified", Updated: time.Now().UTC().Format(time.RFC3339), Session: "sess", Evidence: []string{"u1", "a1"}},
		"other":   {Layer: "note", Title: "支付回调重复使用幂等键", Status: "verified"},
		"partial": {Layer: "observer", Title: "并发回调按订单去重", Status: "observed"},
		"alias":   {Layer: "agent_note", Title: "托盘通知", Status: "verified"},
		"problem": {Layer: "review", Title: "切换环境后数据消失", Status: "resolved"},
	}
	for id, row := range data {
		row.ID, row.RootKey = id, key
		data[id] = row
	}
	tx, err := a.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := writeMemoryRows(t.Context(), tx, data, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"支付回调幂等键": "strict",
		"请问上次那个支付回调幂等键是如何实现的呀？":   "strict",
		"帮我查找支付回调幂等键":             "strict",
		"我想知道支付回调幂等键是怎么处理的":       "strict",
		"你能帮我查下之前的支付回调幂等键吗？":      "strict",
		"之前的支付回调幂等键问题是如何解决的？":     "strict",
		"帮我查一下之前的支付回调幂等键":         "strict",
		"我们上次是怎么处理托盘通知的呢":         "alias",
		"之前那个切换环境后数据消失的问题是怎么解决的？": "problem",
		"并发去重":      "partial",
		"tray":      "alias",
		"支付回调幂等键失败": "",
		"支付回调丢失幂等键": "",
		"之前那个并发回调加密是怎么处理的？": "",
	} {
		t.Run(query, func(t *testing.T) {
			path := "/api/mcp/preview?" + url.Values{"cwd": {root}, "q": {query}}.Encode()
			plain := usageRequest(t, a, "GET", path, "", 200)
			if strings.Contains(string(plain), `"explain"`) || strings.Contains(string(plain), `"evidence"`) {
				t.Fatalf("ordinary response carries preview metadata: %s", plain)
			}
			raw := usageRequest(t, a, "GET", path+"&explain=true", "", 200)
			var response struct{ Items []MemoryIndexItem }
			if err := json.Unmarshal(raw, &response); err != nil {
				t.Fatal(err)
			}
			if want == "" {
				if len(response.Items) > 0 {
					t.Errorf("unexpected hit %s", raw)
				}
				return
			}
			if len(response.Items) != 1 || response.Items[0].ID != want {
				t.Fatalf("want %q got %s", want, raw)
			}
			hit := response.Items[0]
			ex := hit.Explain
			if ex == nil {
				t.Fatal("no explanation")
			}
			if math.Abs(hit.Score-ex.Match-ex.Source-ex.Status-ex.Project-ex.Recency) > 1e-8 || ex.Match <= 0 || ex.Project != 6 {
				t.Errorf("wrong score terms: %s", raw)
			}
			if got, err := a.Memory().SearchMemory(t.Context(), SearchMemoryParams{Query: query, Cwd: root}); err != nil || len(got) != 1 || got[0].ID != hit.ID || got[0].Score != hit.Score {
				t.Fatalf("search differs: %+v, %v", got, err)
			}
			switch want {
			case "strict":
				if !ex.FTS || !ex.Literal || ex.Partial || ex.Source != 9 || ex.Status != 6 || ex.Recency != 6 || len(hit.Evidence) != 1 || hit.Evidence[0] != "u1" {
					t.Errorf("wrong exact hit %s", raw)
				}
			case "alias":
				if !ex.FTS || ex.Partial || ex.Source != 0 || ex.Status != 0 || (query == "tray" && ex.Literal) {
					t.Errorf("wrong alias hit %s", raw)
				}
			case "partial":
				if ex.FTS || ex.Literal || !ex.Partial || ex.Match != 1.5 {
					t.Errorf("wrong partial hit %s", raw)
				}
			}
		})
	}
}
