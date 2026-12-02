package sessions

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestArchiveMigratesAndReopensWithoutChangingMessages(t *testing.T) {
	store, home := isolatedStore(t)
	cache := filepath.Join(t.TempDir(), "sessions-cache.v1.zst")
	path := filepath.Join(home, ".codex", "sessions", "rollout-archived-test.jsonl")
	putFile(t, path, []byte(
		"{\"type\":\"session_meta\",\"timestamp\":\"2020-01-01T00:00:00Z\",\"payload\":{\"id\":\"archive\",\"timestamp\":\"2020-01-01T00:00:00Z\"}}\n"+
			"{\"type\":\"event_msg\",\"timestamp\":\"2020-01-01T00:00:01Z\",\"payload\":{\"type\":\"user_message\",\"message\":\"检查配置 TEST \\\"Quoted\\\"\"}}\n"))
	store.SetCachePath(cache)
	expected := scanClean(t, store, nil)[0]

	open := func() *Store {
		t.Helper()
		indexed := New(home)
		indexed.SetCachePath(cache)
		if err := indexed.EnableArchive(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := indexed.Close(); err != nil {
				t.Error(err)
			}
		})
		return indexed
	}
	check := func(indexed *Store) Session {
		t.Helper()
		items, warnings, report := indexed.ScanReadOnly(nil)
		if len(warnings) != 0 || len(items) != 1 || items[0].Messages != nil || items[0].MessageCount() != 1 {
			t.Fatalf("expected one disk-backed session, got %d with warnings %v", len(items), warnings)
		}
		if report.MessageRevisions[items[0].ID] != MessageRevision(expected.Messages) {
			t.Fatal("archive changed the stored review revision")
		}
		loaded, err := items[0].WithMessages(context.Background())
		if err != nil || !reflect.DeepEqual(loaded, expected) {
			t.Fatalf("archive changed the original session: %v", err)
		}
		return items[0]
	}
	indexed := open()
	check(indexed)
	if err := indexed.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	indexed = open()
	old := check(indexed)
	for _, query := range []string{"置", "配置", "test", `"quoted"`, "配置 test"} {
		var matches []string
		err := MatchSessions(context.Background(), []Session{old}, query, 1, func(_ Session, m Message, _ string) bool {
			matches = append(matches, m.ID)
			return false
		})
		if err != nil || !reflect.DeepEqual(matches, []string{expected.Messages[0].ID}) {
			t.Fatalf("search for %q returned %v, %v", query, matches, err)
		}
	}
	start := time.Date(2020, 1, 1, 0, 0, 1, 0, time.UTC)
	if found, err := old.HasMessageInPeriod(context.Background(), start, start.Add(time.Nanosecond)); err != nil || !found {
		t.Fatalf("archive excluded a message on the inclusive report boundary: %v", err)
	}
	appendFile(t, path, "{\"type\":\"event_msg\",\"timestamp\":\"2020-01-01T00:00:02Z\",\"payload\":{\"type\":\"agent_message\",\"message\":\"第二条消息\"}}\n")
	items, warnings, _ := indexed.ScanReadOnly(nil)
	if len(warnings) != 0 || len(items) != 1 || items[0].MessageCount() != 2 {
		t.Fatalf("archive failed to index the edited session: %v", warnings)
	}
	loaded, err := old.WithMessages(context.Background())
	if err != nil || !reflect.DeepEqual(loaded, expected) {
		t.Fatalf("scan invalidated an in-flight historical snapshot: %v", err)
	}
}
