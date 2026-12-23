package studio

import (
	"fmt"
	"testing"
)

func TestMemoryQualitySearch(t *testing.T) {
	app, err := New(nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	root := t.TempDir()
	project := ResolveProjectScope(root)
	rows := map[string]memoryRow{
		"review": {Title: "自动回顾配置", Agent: "claude"},
		"dedup":  {Title: "并发回调按订单去重", Files: []string{"internal/pay/callback.go"}},
		"cache":  {Title: "并发缓存", Approach: "CacheInvalidation"},
		"tray":   {Title: "托盘通知", Outcome: "重连时指数退避"},
		"other":  {Title: "通知模板", Outcome: "author portrait"},
		"db":     {Title: "数据库连接"},
	}
	for id, row := range rows {
		row.ID, row.RootKey, row.Layer, row.Status = id, project.RootKey, "review", "verified"
		rows[id] = row
	}
	for i := 0; i < 251; i++ {
		id := fmt.Sprint(i)
		rows[id] = memoryRow{ID: id, RootKey: "path:/other", Layer: "review", Status: "verified", Title: "claude claude claude"}
	}
	tx, err := app.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := writeMemoryRows(t.Context(), tx, rows, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"量子纠缠的自动回顾配置":   "",
		"不存在的术语 回顾":     "",
		"cache missing": "",
		"SQLite":        "db",
		"auth":          "",
		"CacheRefresh":  "",
		"tray":          "tray",
		"tray retry":    "tray",
		"之前并发回调怎么去重？":   "dedup",
		"之前的托盘通知是怎么处理的？":  "tray",
		"上次并发回调是怎么做的？":    "dedup",
		"托盘通知怎么处理的呢？":     "tray",
		"上次我们是怎么处理托盘通知的？": "tray",
		"之前是怎么解决并发去重的？":   "dedup",
		"上次托盘通知是如何处理的？":   "tray",
		"并发 去重":                    "dedup",
		"并发去重":                     "dedup",
		"cacheInvalidation":        "cache",
		"Cache Invalidation":       "cache",
		"internal/pay/callback.go": "dedup",
		"claude":                   "review",
	} {
		got, err := app.Memory().SearchMemory(t.Context(), SearchMemoryParams{Query: query, Cwd: root})
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && len(got) > 0 || want != "" && (len(got) != 1 || got[0].ID != want) {
			var ids []string
			for _, r := range got {
				ids = append(ids, r.ID)
			}
			t.Errorf("query %q: got %v, want %q", query, ids, want)
		}
	}
}

func TestMemoryQualityContext(t *testing.T) {
	rows := []memoryRow{
		{ID: "a", Layer: "review", Title: "自动工作回顾输入过滤与证据保留优化", Problem: "缺少输入", Status: "open", Updated: "2026-01-31T00:00:00Z"},
		{ID: "b", Layer: "review", Title: "实现自动工作回顾与日期报告", Problem: "没有日期报告", Status: "verified", Updated: "2026-02-01T00:00:00Z"},
		{ID: "old", Layer: "review", Title: "服务重启后的轮询", Status: "open", Updated: "2026-01-01T00:00:00Z"},
	}
	got := buildProjectContext(ProjectIdentity{}, rows, nil, 12)
	if len(got.OpenItems) != 1 || got.OpenItems[0].ID != "a" {
		t.Errorf("lost independent follow-up: %+v", got.OpenItems)
	}
	if len(got.RecentIndex) != 1 || got.RecentIndex[0].ID != "b" {
		t.Errorf("stale follow-up leaked: %+v", got.RecentIndex)
	}
}

func TestMemoryQualityDistinctSolutions(t *testing.T) {
	row := memoryRow{ID: "a", Layer: "review", Title: "支付回调去重机制", Problem: "并发重复", Approach: "订单锁", Outcome: "已通过验证"}
	other := row
	other.ID, other.Approach = "b", "唯一索引"
	if got := deduplicateMemoryRows([]memoryRow{row, other}, nil); len(got) != 2 {
		t.Fatalf("lost distinct solution: %+v", got)
	}
}

func TestMemoryProjectKeepsUnkeyedSessions(t *testing.T) {
	a, err := New(nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.db.Exec(`INSERT INTO memory_items(id,source_layer,repo_key,root_key) VALUES
		('this','review','repo','path:/dev/service'),
		('path','observer','','path:/dev/service'),
		('other','review','different','path:/dev/service')`); err != nil {
		t.Fatal(err)
	}
	candidates, err := a.Memory().memoryRowsForRepo(t.Context(), "repo")
	if err != nil || len(candidates) != 2 {
		t.Fatalf("wrong candidates: %+v %v", candidates, err)
	}
	for _, candidate := range candidates {
		if candidate.ID == "other" {
			t.Fatal("unrelated repository loaded")
		}
	}
}
