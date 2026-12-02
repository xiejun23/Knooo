package sessions

import (
	"context"
	"database/sql"
	"errors"
	"runtime"
	"slices"
)

// ReadMessageWindow reads at most limit messages and centers on anchor when offset is negative.
// The returned reference is the original anchor message, even if it is outside the window.
func (s Session) ReadMessageWindow(ctx context.Context, anchor string, offset, limit int) (int, []Message, *Message, error) {
	var original *Message
	if anchor != "" {
		position, message, err := s.locateMessage(ctx, anchor)
		if err != nil {
			return 0, nil, nil, err
		}
		original = message
		if offset < 0 && original != nil {
			offset = position - limit/2
		}
	}
	start := min(max(0, offset), max(0, s.MessageCount()-limit))
	end := min(start+limit, s.MessageCount())
	if s.body == nil {
		messages := s.Messages[start:end]
		if messages == nil {
			messages = []Message{}
		}
		return start, messages, original, nil
	}
	defer runtime.KeepAlive(s.body)
	rows, err := s.body.archive.db.QueryContext(ctx,
		`SELECT id,role,text,timestamp,line FROM transcript_messages
		 WHERE revision=? AND position>=? AND position<? ORDER BY position`, s.body.revision, start, end)
	if err != nil {
		return 0, nil, nil, err
	}
	defer rows.Close()
	messages := make([]Message, 0, end-start)
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Role, &m.Text, &m.Timestamp, &m.Line); err != nil {
			return 0, nil, nil, err
		}
		messages = append(messages, m)
	}
	if err := rows.Err(); err != nil {
		return 0, nil, nil, err
	}
	if len(messages) != end-start {
		return 0, nil, nil, errors.New("archived message window is incomplete")
	}
	return start, messages, original, nil
}

func (s Session) locateMessage(ctx context.Context, id string) (int, *Message, error) {
	if s.body == nil {
		at := slices.IndexFunc(s.Messages, func(m Message) bool { return m.ID == id })
		if at < 0 {
			return -1, nil, nil
		}
		return at, &s.Messages[at], nil
	}
	defer runtime.KeepAlive(s.body)
	var at int
	var m Message
	err := s.body.archive.db.QueryRowContext(ctx,
		`SELECT position,id,role,text,timestamp,line FROM transcript_messages
		 WHERE revision=? AND id=? ORDER BY position LIMIT 1`, s.body.revision, id).
		Scan(&at, &m.ID, &m.Role, &m.Text, &m.Timestamp, &m.Line)
	if errors.Is(err, sql.ErrNoRows) {
		return -1, nil, nil
	}
	if err != nil {
		return -1, nil, err
	}
	return at, &m, nil
}
