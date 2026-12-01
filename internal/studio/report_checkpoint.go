package studio

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"time"
)

// Only the local evidence and connection ID are needed to retry the single model call.
type reportCheckpoint struct {
	Report     workReport    `json:"report"`
	Facts      []reportEntry `json:"facts"`
	Connection string        `json:"connectionId"`
}

func clearReportCheckpoint(ctx context.Context, tx *sql.Tx, scope string, files *reportStorage) error {
	var previous string
	err := tx.QueryRowContext(ctx, "DELETE FROM report_checkpoints WHERE scope=? RETURNING content", scope).Scan(&previous)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil {
		files.retire(previous)
	}
	return err
}

func (a *app) checkpointReport(ctx context.Context, scope string, point reportCheckpoint) (string, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var files reportStorage
	committed := false
	defer func() { files.finish(committed) }()
	if err = clearReportCheckpoint(ctx, tx, scope, &files); err != nil {
		return "", err
	}
	q, _ := url.ParseQuery(scope)
	from, to, _ := reviewWindow(q)
	layout, _ := reportLayoutFor(q.Get("kind"), from, to)
	data, err := json.Marshal(point)
	if err != nil {
		return "", err
	}
	content, err := a.stageReportFiles(ctx, tx, &files, from.Format(time.DateOnly)+"-"+layout.name+"-断点", point.Report.Title, data, "")
	if err != nil {
		return "", err
	}
	id := rand.Text()
	if _, err = tx.ExecContext(ctx, "INSERT INTO report_checkpoints VALUES(?,?,?)", scope, id, content); err != nil {
		return "", err
	}
	err = tx.Commit()
	committed = err == nil
	return id, err
}

func (a *app) loadReportCheckpoint(ctx context.Context, scope string) (reportCheckpoint, string, error) {
	var point reportCheckpoint
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return point, "", err
	}
	defer tx.Rollback()
	var id, content string
	if err = tx.QueryRowContext(ctx, "SELECT attempt,content FROM report_checkpoints WHERE scope=?", scope).Scan(&id, &content); err != nil {
		return point, "", err
	}
	data, err := readReportValue(content)
	if err == nil {
		err = json.Unmarshal(data, &point)
	}
	return point, id, err
}
