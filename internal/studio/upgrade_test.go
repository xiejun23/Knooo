package studio

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

// Also run this test against the installed executable from the release smoke checks.
func TestWorkspaceUpgrade(t *testing.T) {
	isolateSessionEnvironment(t)
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("WSL_DISTRO_NAME", "")
	t.Setenv("PATH", home)
	dir := filepath.Join(home, ".codex", "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const transcript = `{"type":"session_meta","timestamp":"2001-02-03T10:00:00Z","payload":{"id":"upgrade","timestamp":"2001-02-03T10:00:00Z"}}
{"type":"event_msg","timestamp":"2001-02-03T10:00:01Z","payload":{"type":"user_message","message":"核对升级验收"}}
{"type":"event_msg","timestamp":"2001-02-03T10:00:02Z","payload":{"type":"agent_message","message":"原文定位验证通过"}}
`
	if err := os.WriteFile(filepath.Join(dir, "rollout-upgrade.jsonl"), []byte(transcript), 0600); err != nil {
		t.Fatal(err)
	}
	legacy := sessions.New(home)
	cache := filepath.Join(data, "sessions-cache.v1.zst")
	legacy.SetCachePath(cache)
	items, _, _ := legacy.Scan(nil)
	if len(items) != 1 || len(items[0].Messages) != 2 {
		t.Fatal("legacy fixture did not discover the two original messages")
	}
	if _, err := os.Stat(cache); err != nil {
		t.Fatal(err)
	}
	session := items[0]
	from := time.Date(2001, 2, 3, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	reportQuery := url.Values{"kind": {"custom"}, "from": {from.Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}}
	seedOldWorkspace(t, data, session, reportDocumentScope(reportQuery, from, to))

	var get func(string) string
	if executable := os.Getenv("KNOOO_PACKAGED_UPGRADE_EXECUTABLE"); executable != "" {
		get = launchUpgradeCheck(t, executable, data)
	} else {
		upgraded, err := New(sessions.New(home), data, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = upgraded.Close() })
		get = func(path string) string {
			return reviewTestRequest(t, upgraded, http.MethodGet, path, "")
		}
	}
	var listing struct {
		Sessions []overviewItem
		Coverage sessions.ScanReport
	}
	readUpgradeResponse(t, get("/api/sessions"), &listing)
	if listing.Coverage.ArchiveIncomplete || len(listing.Sessions) != 1 || listing.Sessions[0].Count != 2 {
		t.Fatal("upgraded workspace did not finish indexing the original session")
	}
	if _, err := os.Stat(cache + ".index"); err != nil {
		t.Fatalf("missing migrated cache: %v", err)
	}
	var review struct{ Entries []reviewEntry }
	readUpgradeResponse(t, get("/api/reviews?"+reportQuery.Encode()), &review)
	if len(review.Entries) != 1 || review.Entries[0].State != "ready" || len(review.Entries[0].Topics) != 1 ||
		review.Entries[0].Topics[0].Title != "旧版回顾" || review.Entries[0].Topics[0].EvidenceStale {
		t.Fatal("saved review or its original evidence was lost during upgrade")
	}
	var document reportDocument
	readUpgradeResponse(t, get("/api/report/document?"+reportQuery.Encode()), &document)
	var draft workReport
	readUpgradeResponse(t, string(document.Draft), &draft)
	if draft.Title != "升级前的草稿" || document.ReportRevision != 2 || document.DraftRevision != 1 {
		t.Fatal("old report draft or revision was lost during upgrade")
	}
	var found searchPage
	query := url.Values{"q": {"定位"}, "page": {"1"}}
	readUpgradeResponse(t, get("/api/search?"+query.Encode()), &found)
	if len(found.Hits) != 1 || len(found.Hits[0].Matches) != 1 {
		t.Fatal("upgraded search did not find the original evidence")
	}
	match := found.Hits[0].Matches[0]
	if match.MessageID != session.Messages[1].ID || match.EvidenceVersion != messageEvidenceVersion(session.Messages[1]) {
		t.Fatal("upgraded search returned a different message anchor")
	}
	var detail struct {
		Session     sessions.Session
		StaleAnchor *bool
	}
	anchor := url.Values{"id": {session.ID}, "anchor": {match.MessageID}, "evidenceVersion": {match.EvidenceVersion}}
	readUpgradeResponse(t, get("/api/session?"+anchor.Encode()), &detail)
	if detail.StaleAnchor == nil || *detail.StaleAnchor || len(detail.Session.Messages) != 2 ||
		detail.Session.Messages[1] != session.Messages[1] {
		t.Fatal("upgraded reader did not resolve the original message")
	}
	var progress sessions.ScanProgress
	readUpgradeResponse(t, get("/api/scan-progress"), &progress)
	if progress.Phase != "idle" {
		t.Fatal("progress stayed active after the scan completed")
	}
}

func seedOldWorkspace(t *testing.T, data string, session sessions.Session, scope string) {
	t.Helper()
	old, err := New(nil, data, false)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	topics, err := json.Marshal([]distill.Topic{{
		Title: "旧版回顾", Problem: "升级验收", Outcome: "原文定位验证通过", Status: "verified",
		Evidence: []string{session.Messages[0].ID, session.Messages[1].ID},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// Legacy workspaces saved full reviews as a JSON array before checkpoints.
	if _, err := old.db.Exec("INSERT INTO reviews VALUES(?,?,?)", session.ID, sessions.MessageRevision(session.Messages), string(topics)); err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec("INSERT INTO report_documents VALUES(?,?,?,?,?)",
		scope, `{"title":"已保存的报告","mode":"local","sections":[]}`, 2,
		`{"title":"升级前的草稿","mode":"local","sections":[]}`, 1); err != nil {
		t.Fatal(err)
	}
}

func readUpgradeResponse(t *testing.T, raw string, output any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), output); err != nil {
		t.Fatal(err)
	}
}

func launchUpgradeCheck(t *testing.T, executable, data string) func(string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	command := exec.CommandContext(ctx, executable, "-no-open", "-listen", "127.0.0.1:0", "-data", data)
	stdout, err := command.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = command.Wait()
	})
	launch := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		launch <- strings.TrimSpace(line)
	}()
	var address *url.URL
	select {
	case line := <-launch:
		address, err = url.Parse(line)
	case <-ctx.Done():
		t.Fatal("installed app did not provide its launch address")
	}
	if err != nil || address.Scheme != "http" || address.Hostname() != "127.0.0.1" || !strings.HasPrefix(address.Fragment, "open=") {
		t.Fatal("installed app did not provide a valid loopback address")
	}
	token := strings.TrimPrefix(address.Fragment, "open=")
	address.Fragment = ""
	origin := strings.TrimSuffix(address.String(), "/")
	client := &http.Client{Transport: &http.Transport{}}
	t.Cleanup(client.CloseIdleConnections)
	return func(path string) string {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s returned HTTP %d", path, response.StatusCode)
		}
		raw, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
}
