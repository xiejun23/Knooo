package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

const observerSchema = `
CREATE TABLE IF NOT EXISTS observer_sessions (
 session TEXT PRIMARY KEY,
 revision TEXT NOT NULL DEFAULT '',
 consumed INTEGER NOT NULL DEFAULT 0,
 kept INTEGER NOT NULL DEFAULT 0,
 model TEXT NOT NULL DEFAULT '',
 updated TEXT NOT NULL DEFAULT '',
 issue TEXT NOT NULL DEFAULT '',
 retry_at INTEGER NOT NULL DEFAULT 0,
 failed_target TEXT NOT NULL DEFAULT '',
 checked_revision TEXT NOT NULL DEFAULT '',
 stale INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS observations (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 session TEXT NOT NULL,
 content TEXT NOT NULL,
 model TEXT NOT NULL,
 updated TEXT NOT NULL,
 hidden INTEGER NOT NULL DEFAULT 0,
 UNIQUE(session,content)
);
CREATE INDEX IF NOT EXISTS idx_observations_time ON observations(updated DESC,id DESC);
`

type observerSettings struct {
	ConnectionID string `json:"connectionId"`
	Model        string `json:"model"`
	Enabled      bool   `json:"enabled"`
	WindowDays   int    `json:"windowDays"`
}

func (a *app) observerSettings(ctx context.Context) (observerSettings, error) {
	s := observerSettings{WindowDays: 1}
	var content string
	err := a.db.QueryRowContext(ctx, "SELECT content FROM settings WHERE name='observer'").Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal([]byte(content), &s)
	return s, err
}

func (a *app) observerConfig(s observerSettings) (distill.Config, error) {
	if s.Model == "" {
		return distill.Config{}, errors.New("请先选择观察模型")
	}
	return a.taskModelConfig(s.ConnectionID, s.Model, usageObserver)
}

// Check once per changed transcript. An append preserves the indexed prefix, a rewrite invalidates it.
func validateObserverPrefixes(ctx context.Context, tx *sql.Tx, items []sessions.Session, revisions map[string]string) error {
	rows, err := tx.QueryContext(ctx, `SELECT session,revision,consumed,checked_revision FROM observer_sessions WHERE consumed>0 AND session NOT IN (SELECT session FROM archived_sessions)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	pending := map[string]observationCheckpoint{}
	for rows.Next() {
		var id, checked string
		var p observationCheckpoint
		if err = rows.Scan(&id, &p.revision, &p.consumed, &checked); err != nil {
			return err
		}
		if rev := revisions[id]; rev != "" && rev != checked {
			pending[id] = p
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	for _, item := range items {
		p, ok := pending[item.ID]
		if !ok {
			continue
		}
		rev := revisions[item.ID]
		stale := p.revision != rev
		if stale && p.consumed < item.MessageCount() {
			full, loadErr := item.WithMessages(ctx)
			if loadErr == nil {
				stale = reviewRevision(full.Messages[:p.consumed]) != p.revision
			} else {
				rev = ""
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE observer_sessions SET stale=?1,checked_revision=?2,
			issue=CASE WHEN revision=?2 THEN '' ELSE issue END,
			retry_at=CASE WHEN revision=?2 THEN 0 ELSE retry_at END
			WHERE session=?3`, stale, rev, item.ID); err != nil {
			return err
		}
	}
	return nil
}
