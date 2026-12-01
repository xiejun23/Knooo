package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xiejun23/Knooo/internal/distill"
)

func readReportHistory(t *testing.T, a *app) []reportHistoryItem {
	t.Helper()
	var history []reportHistoryItem
	if err := json.Unmarshal([]byte(reviewTestRequest(t, a, "GET", "/api/report/history", "")), &history); err != nil {
		t.Fatal(err)
	}
	return history
}

func TestReportHistoryClassifiesCustomDatesAndKeepsOriginalScope(t *testing.T) {
	a := openReviewTestApp(t, t.TempDir(), reviewTestSession())
	for _, test := range []struct{ kind, end, want string }{
		{"custom", "2026-11-02", "daily"}, // 25-hour day at the end of daylight saving time.
		{"custom", "2026-11-03", "custom"},
		{"weekly", "2026-11-08", "weekly"},
		{"monthly", "2026-12-01", "monthly"},
	} {
		q := url.Values{"kind": {test.kind}, "from": {"2026-11-01T00:00:00-04:00"}, "to": {test.end + "T00:00:00-05:00"}}
		from, to, err := reviewWindow(q)
		if err != nil {
			t.Fatal(err)
		}
		scope := reportDocumentScope(q, from, to)
		backupTestExec(t, a, "INSERT INTO report_documents(scope,report,draft) VALUES(?,?,?)", scope,
			`{"title":"生成稿"}`, `{"title":"手动编辑稿"}`)
		found := false
		for _, row := range readReportHistory(t, a) {
			if row.Scope == scope && row.Kind == test.want && row.Title == "手动编辑稿" {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %s report with original scope %s", test.want, scope)
		}
		if test.want == "daily" {
			layout, _ := reportLayoutFor(test.kind, from, to)
			if layout != reportLayouts["daily"] {
				t.Fatalf("one-day custom report generated with layout %+v", layout)
			}
		}
	}
}

func TestReportCheckpointsResumeEachPeriodAfterRestart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var recovered atomic.Bool
	var calls atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"report-test","context_window":4096}]}`)
			return
		}
		if calls.Add(1) == 1 {
			cancel()
		}
		if !recovered.Load() {
			http.Error(w, "unavailable", 503)
			return
		}
		const content = `{"items":[{"type":"bugfix","title":"回调去重","text":"拦截了重复请求","sources":[1]}]}`
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, content)
	}))
	defer gateway.Close()

	data, item := t.TempDir(), reviewTestSession()
	a := openReviewTestApp(t, data, item)
	insertLegacyReview(t, a, item, []distill.Topic{{Title: "支付回调", Problem: "防止重复写入", Outcome: "拦截了重复请求", Status: "verified", Evidence: []string{"old-user", "old-answer"}}})
	var connection modelConnection
	settings := backupTestJSON(t, modelConnection{Preset: "gateway", BaseURL: gateway.URL + "/v1", Model: "report-test", Name: "本机测试"})
	if err := json.Unmarshal([]byte(reviewTestRequest(t, a, "POST", "/api/connections", settings)), &connection); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"daily", "weekly", "monthly"} {
		query := strings.Replace(reviewTestWindow, "custom", kind, 1)
		body := backupTestJSON(t, map[string]string{"connectionId": connection.ID})
		if kind == "daily" {
			r := httptest.NewRequestWithContext(ctx, "POST", "/api/report?"+query, strings.NewReader(body))
			a.routes(http.NotFoundHandler(), "", "").ServeHTTP(httptest.NewRecorder(), r)
			var doc reportDocument
			if err := json.Unmarshal([]byte(reviewTestRequest(t, a, "GET", "/api/report/document?"+query, "")), &doc); err != nil || !doc.Resume || string(doc.Report) != "null" {
				t.Fatalf("interrupted report missing its checkpoint: %+v %v", doc, err)
			}
			continue
		}
		result := reviewTestRequest(t, a, "POST", "/api/report?"+query, body)
		if decodeTestReport(t, []byte(result)).Mode != "local" {
			t.Fatal(result)
		}
	}
	history := readReportHistory(t, a)
	if len(history) != 3 || calls.Load() != 3 {
		t.Fatalf("lost report scopes: %+v (%d calls)", history, calls.Load())
	}
	// The old session evidence disappears before the retry; only the persisted facts can complete it.
	backupTestExec(t, a, "DELETE FROM reviews")
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a = openReviewTestApp(t, data, item)
	recovered.Store(true)
	for _, row := range readReportHistory(t, a) {
		if !row.Resume {
			t.Fatalf("missing checkpoint: %+v", row)
		}
		point, old, err := a.loadReportCheckpoint(t.Context(), row.Scope)
		if err != nil || len(point.Facts) != 1 || point.Connection != connection.ID {
			t.Fatalf("invalid checkpoint %+v: %v", point, err)
		}
		if _, err = a.checkpointReport(t.Context(), row.Scope, point); err != nil {
			t.Fatal(err)
		}
		if err = a.finishReport(t.Context(), row.Scope, point.Report, old, false); err == nil {
			t.Fatal("superseded writer replaced the new checkpoint")
		}
		result := decodeTestReport(t, []byte(reviewTestRequest(t, a, "POST", "/api/report?"+row.Scope, `{"connectionId":"","resume":true}`)))
		if result.Mode != "model" || result.Coverage.Topics != 1 || !strings.Contains(result.Markdown, "拦截了重复请求") {
			t.Fatalf("did not resume persisted evidence: %+v", result)
		}
	}
	if calls.Load() != 6 {
		t.Fatalf("unexpected provider calls: %d", calls.Load())
	}
	for _, row := range readReportHistory(t, a) {
		if row.Resume {
			t.Fatalf("completed report still has a checkpoint: %+v", row)
		}
	}
}

func TestReportArchiveFolderAndLegacyHistory(t *testing.T) {
	a := openReviewTestApp(t, t.TempDir(), reviewTestSession())
	ctx := t.Context()
	q, _ := url.ParseQuery(reviewTestWindow)
	from, to, _ := reviewWindow(q)
	scope := reportDocumentScope(q, from, to)
	legacy := workReport{Title: "原有报告", Sections: []reportSection{}, Mode: "local", Markdown: "# 原有报告"}
	backupTestExec(t, a, "INSERT INTO report_documents(scope,report) VALUES(?,?)", scope, backupTestJSON(t, legacy))
	if len(readReportHistory(t, a)) != 1 || !strings.Contains(reviewTestRequest(t, a, "GET", "/api/report/document?"+scope, ""), legacy.Title) {
		t.Fatal("legacy inline report missing")
	}
	dir := t.TempDir()
	reviewTestRequest(t, a, "POST", "/api/report/directory", backupTestJSON(t, map[string]string{"path": dir}))
	if err := a.storeGeneratedReport(ctx, scope, legacy); err != nil {
		t.Fatal(err)
	}
	var ref reportFile
	var stored string
	if err := a.db.QueryRow("SELECT report FROM report_documents WHERE scope=?", scope).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(stored), &ref); err != nil || filepath.Dir(ref.File) != dir || strings.Contains(stored, legacy.Markdown) {
		t.Fatalf("expected a small index pointing to selected directory, got %s", stored)
	}
	md := filepath.Join(ref.File, "报告.md")
	if data, err := os.ReadFile(md); err != nil || string(data) != legacy.Markdown {
		t.Fatalf("archive markdown: %s (%v)", data, err)
	}
	if err := os.WriteFile(md, []byte("用户在编辑器里修改过"), 0600); err != nil {
		t.Fatal(err)
	}
	newDir := t.TempDir()
	reviewTestRequest(t, a, "POST", "/api/report/directory", backupTestJSON(t, map[string]string{"path": newDir}))
	var doc reportDocument
	if err := json.Unmarshal([]byte(reviewTestRequest(t, a, "GET", "/api/report/document?"+scope, "")), &doc); err != nil || doc.MarkdownPath != md {
		t.Fatalf("old folder became unreadable: %+v %v", doc, err)
	}
	if err := os.Remove(newDir); err != nil {
		t.Fatal(err)
	}
	if err := a.storeGeneratedReport(ctx, scope, legacy); err == nil {
		t.Fatal("missing custom folder silently recreated")
	}
	if err := os.Mkdir(newDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.storeGeneratedReport(ctx, scope, legacy); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(md); err != nil || string(data) != "用户在编辑器里修改过" {
		t.Fatalf("external edits lost: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(ref.File, "document.json")); !os.IsNotExist(err) {
		t.Fatalf("obsolete document was retained: %v", err)
	}
	if rows := readReportHistory(t, a); len(rows) != 1 || rows[0].Title != legacy.Title {
		t.Fatalf("duplicate or missing history: %+v", rows)
	}
}
