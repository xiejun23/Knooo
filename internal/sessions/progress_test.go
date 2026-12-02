package sessions

import (
	"path/filepath"
	"testing"
	"time"
)

func TestProgressDoesNotWaitForArchiveWrites(t *testing.T) {
	store, home := isolatedStore(t)
	t.Setenv("PATH", home)
	t.Setenv("WSL_DISTRO_NAME", "")
	store.SetCachePath(filepath.Join(t.TempDir(), "sessions-cache.v1.zst"))
	if err := store.EnableArchive(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	putFile(t, filepath.Join(home, ".codex", "sessions", "rollout-progress.jsonl"), []byte(
		`{"type":"session_meta","timestamp":"2001-02-03T10:00:00Z","payload":{"id":"progress","timestamp":"2001-02-03T10:00:00Z"}}
{"type":"event_msg","timestamp":"2001-02-03T10:00:01Z","payload":{"type":"user_message","message":"Scan progress"}}
`))
	tx, err := store.archive.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	done := make(chan struct{})
	go func() {
		defer close(done)
		store.ScanReadOnly(nil)
	}()
	stop := make(chan struct{})
	defer close(stop)
	indexing := make(chan ScanProgress, 1)
	go func() {
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if state := store.Progress(); state.Phase == scanIndexing {
					indexing <- state
					return
				}
			}
		}
	}()
	select {
	case state := <-indexing:
		if state.Completed != 0 || state.Total != 1 {
			t.Fatalf("unexpected progress while the archive is blocked: %+v", state)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("progress was unavailable during indexing")
	}

	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		if state := store.Progress(); state.Phase != scanIdle {
			t.Fatalf("finished scan still appears active: %+v", state)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("scan did not finish after releasing the archive")
	}
}
