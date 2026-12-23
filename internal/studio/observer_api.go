package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

func (a *app) observerConnectionChanged(id string) {
	if s, err := a.observerSettings(context.Background()); err == nil && s.ConnectionID == id {
		a.wakeObserver()
	}
}

func (a *app) getObserverSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := a.observerSettings(r.Context())
	if err != nil {
		http.Error(w, "无法读取观察设置", 500)
		return
	}
	jsonReply(w, settings)
}

func (a *app) setObserverSettings(w http.ResponseWriter, r *http.Request) {
	if a.demo {
		http.Error(w, "演示工作区不调用观察模型", 409)
		return
	}
	var s observerSettings
	if !decode(w, r, &s) {
		return
	}
	s.Model = strings.TrimSpace(s.Model)
	if s.WindowDays != 1 && s.WindowDays != 3 && s.WindowDays != 7 && s.WindowDays != 30 {
		http.Error(w, "请选择有效的自动观察范围", 400)
		return
	}
	if s.Enabled || s.ConnectionID != "" || s.Model != "" {
		if _, err := a.observerConfig(s); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	content, _ := json.Marshal(s)
	if _, err := a.db.ExecContext(r.Context(), "INSERT INTO settings(name,content) VALUES('observer',?) ON CONFLICT(name) DO UPDATE SET content=excluded.content", string(content)); err != nil {
		http.Error(w, "无法保存观察设置", 500)
		return
	}
	a.wakeObserver()
	a.startObserver()
	jsonReply(w, s)
}

func (a *app) requestObservation(w http.ResponseWriter, r *http.Request) {
	if a.demo {
		http.Error(w, "演示工作区不调用观察模型", 409)
		return
	}
	var body struct {
		SessionID string `json:"sessionId"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx := r.Context()
	a.ensureSessionIndex()
	s, err := a.observerSettings(ctx)
	if err != nil {
		http.Error(w, "无法读取观察设置", 500)
		return
	}
	if _, err = a.observerConfig(s); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	item, revision, ok := a.sessionWithRevision(body.SessionID)
	if !ok || item.MessageCount() == 0 {
		http.Error(w, "会话不存在或没有可观察的消息", 400)
		return
	}
	var archived, done bool
	err = a.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM archived_sessions WHERE session=?),
 EXISTS(SELECT 1 FROM observer_sessions WHERE session=? AND revision=? AND consumed=? AND issue='')`, item.ID, item.ID, revision, item.MessageCount()).Scan(&archived, &done)
	if err != nil {
		http.Error(w, "无法读取观察进度", 500)
		return
	}
	if archived {
		http.Error(w, "已归档的会话不参与观察", 409)
		return
	}
	if !done {
		if err = a.queueObservation(item.ID); err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
	}
	jsonReply(w, map[string]bool{"queued": !done})
}

func (a *app) observationVisibility(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID     int64 `json:"id"`
		Hidden *bool `json:"hidden"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.ID <= 0 || body.Hidden == nil {
		http.Error(w, "请指定记忆与可见性", 400)
		return
	}
	ctx := r.Context()
	err := a.setObservationHidden(ctx, body.ID, *body.Hidden)
	if err == sql.ErrNoRows {
		http.Error(w, "未找到该记忆", 404)
		return
	}
	if err != nil {
		http.Error(w, "无法同步记忆可见性", 500)
		return
	}
	jsonReply(w, map[string]bool{"ok": true})
}

func (a *app) setObservationHidden(ctx context.Context, id int64, hidden bool) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var session string
	if err = tx.QueryRowContext(ctx, `UPDATE observations SET hidden=? WHERE id=? AND session NOT IN (SELECT session FROM archived_sessions) RETURNING session`, hidden, id).Scan(&session); err != nil {
		return err
	}
	if err = syncMemoryLayer(ctx, tx, nil, session); err != nil {
		return err
	}
	return tx.Commit()
}

type observerProgress struct {
	Current   bool   `json:"current"`
	Stale     bool   `json:"stale"`
	SessionID string `json:"sessionId"`
	Consumed  int    `json:"consumed"`
	Kept      int    `json:"kept"`
	Saved     int    `json:"saved"`
	Model     string `json:"model"`
	Updated   string `json:"updated"`
	Issue     string `json:"issue,omitempty"`
	RetryAt   int64  `json:"retryAt,omitempty"`
}

type observationEntry struct {
	ID        int64         `json:"id"`
	SessionID string        `json:"sessionId"`
	Project   string        `json:"project"`
	Agent     string        `json:"agent"`
	Model     string        `json:"model"`
	Updated   string        `json:"updated"`
	Hidden    bool          `json:"hidden"`
	Indexed   bool          `json:"indexed"`
	Topic     distill.Topic `json:"topic"`
}

type observerDashboard struct {
	Consumed int                `json:"consumed"`
	Kept     int                `json:"kept"`
	Settings observerSettings   `json:"settings"`
	Running  string             `json:"running"`
	Pending  []string           `json:"pending"`
	Issue    string             `json:"issue,omitempty"`
	Progress []observerProgress `json:"progress"`
	Items    []observationEntry `json:"items"`
	Indexed  int                `json:"indexed"`
	Hidden   int                `json:"hidden"`
	Total    int                `json:"total"`
	Page     int                `json:"page"`
}

// Resolve UI filters against the same session metadata used by work reviews.
// One JSON parameter keeps large selections below SQLite's bind-variable limit.
func observerScope(items []sessions.Session, q url.Values) (string, error) {
	projects, locations := q["project"], q["location"]
	if len(locations) > 0 && len(locations) != len(projects) {
		return "", errors.New("项目与环境不匹配")
	}
	var from, to time.Time
	if q.Has("from") || q.Has("to") {
		var err error
		from, to, err = reviewWindow(q)
		if err != nil {
			return "", err
		}
	}
	if from.IsZero() && len(projects) == 0 && len(q["agent"]) == 0 {
		return "", nil
	}
	ids := []string{}
	for _, item := range items {
		if !item.MatchesAgent(q["agent"]...) || !from.IsZero() && !inReviewWindow(item.Updated, from, to) {
			continue
		}
		matched := len(projects) == 0
		for i, path := range projects {
			location := ""
			if len(locations) > 0 {
				location = locations[i]
			}
			if inProject(item, path, location) {
				matched = true
				break
			}
		}
		if matched {
			ids = append(ids, item.ID)
		}
	}
	data, err := json.Marshal(ids)
	return string(data), err
}

func (a *app) observerBoard(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, ok := parsePositiveInt(q.Get("page"), 1)
	kind := q.Get("kind")
	if !ok || len(q.Get("q")) > 512 || distill.NormalizeTopicKind(kind) != kind {
		http.Error(w, "请检查页码和检索条件", 400)
		return
	}
	a.ensureSessionIndex()
	items, revisions := a.reviewSnapshot()
	scope, err := observerScope(items, q)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if q.Get("progress") != "true" {
		revisions = nil
	}
	board := observerDashboard{Page: page, Progress: []observerProgress{}, Items: []observationEntry{}}
	board.Running, board.Pending, board.Issue = a.observerStatus()
	ctx := r.Context()
	board.Settings, err = a.observerSettings(ctx)
	if err == nil {
		err = board.load(ctx, a.db, q, revisions, scope)
	}
	if err != nil {
		http.Error(w, "无法读取 AI 记忆", 500)
		return
	}
	jsonReply(w, board)
}

// Read one consistent snapshot. Only the requested page includes observation text.
func (b *observerDashboard) load(ctx context.Context, db *sql.DB, q url.Values, revisions map[string]string, scope string) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	whereSession := "o.session NOT IN (SELECT session FROM archived_sessions)"
	var scopeArgs []any
	if scope != "" {
		whereSession += " AND o.session IN (SELECT value FROM json_each(?))"
		scopeArgs = []any{scope}
	}
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(consumed),0),coalesce(sum(kept),0) FROM observer_sessions o WHERE `+whereSession, scopeArgs...).Scan(&b.Consumed, &b.Kept); err != nil {
		return err
	}
	if revisions != nil {
		progress, err := tx.QueryContext(ctx, `SELECT o.session,o.revision,o.stale,o.consumed,o.kept,o.model,o.updated,o.issue,o.retry_at,
 (SELECT count(*) FROM observations m WHERE m.session=o.session)
 FROM observer_sessions o WHERE `+whereSession+` ORDER BY o.updated DESC`, scopeArgs...)
		if err != nil {
			return err
		}
		defer progress.Close()
		for progress.Next() {
			var item observerProgress
			var revision string
			if err := progress.Scan(&item.SessionID, &revision, &item.Stale, &item.Consumed, &item.Kept, &item.Model, &item.Updated, &item.Issue, &item.RetryAt, &item.Saved); err != nil {
				return err
			}
			item.Current = revision != "" && revisions[item.SessionID] == revision
			b.Progress = append(b.Progress, item)
		}
		if err := progress.Err(); err != nil {
			return err
		}
	}
	base := ` FROM observations o LEFT JOIN memory_sessions m ON m.session=o.session
 LEFT JOIN memory_items i ON i.id='observer:'||o.id WHERE ` + whereSession
	if err := tx.QueryRowContext(ctx, "SELECT count(i.id),coalesce(sum(o.hidden),0)"+base, scopeArgs...).Scan(&b.Indexed, &b.Hidden); err != nil {
		return err
	}
	if q.Get("statsOnly") == "true" {
		return nil
	}
	kind, keyword, hidden := q.Get("kind"), strings.TrimSpace(q.Get("q")), q.Get("hidden") == "true"
	where := base + " AND o.hidden=?"
	args := append(scopeArgs, hidden)
	if kind != "" {
		where += " AND json_extract(o.content,'$.kind')=?"
		args = append(args, kind)
	}
	if keyword != "" {
		where += ` AND instr(lower(concat_ws(' ',json_extract(o.content,'$.title'),json_extract(o.content,'$.problem'),
   json_extract(o.content,'$.approach'),json_extract(o.content,'$.outcome'),json_extract(o.content,'$.lesson'),json_extract(o.content,'$.files'))),?)>0`
		args = append(args, strings.ToLower(keyword))
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*)"+where, args...).Scan(&b.Total); err != nil {
		return err
	}
	const size = 20
	b.Page = min(b.Page, max(1, (b.Total+size-1)/size))
	rows, err := tx.QueryContext(ctx, `SELECT o.id,o.session,coalesce(m.project,''),coalesce(m.agent,''),o.content,o.model,o.updated,o.hidden,i.id IS NOT NULL`+where+`
 ORDER BY o.updated DESC,o.id DESC LIMIT ? OFFSET ?`, append(args, size, (b.Page-1)*size)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item observationEntry
		var content string
		if err := rows.Scan(&item.ID, &item.SessionID, &item.Project, &item.Agent, &content, &item.Model, &item.Updated, &item.Hidden, &item.Indexed); err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(content), &item.Topic); err != nil {
			return err
		}
		b.Items = append(b.Items, item)
	}
	return rows.Err()
}

func (a *app) previewObservation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.URL.Query().Get("sessionId")
	a.ensureSessionIndex()
	item, ok := a.session(id)
	if !ok {
		http.Error(w, "未找到会话", 404)
		return
	}
	archived, err := a.archivedSessions(ctx)
	if err != nil || archived[id] {
		http.Error(w, "无法预览此会话", 409)
		return
	}
	cfg := distill.Config{}
	if !a.demo {
		settings, err := a.observerSettings(ctx)
		if err != nil {
			http.Error(w, "无法读取观察设置", 500)
			return
		}
		if settings.Model != "" {
			cfg, err = a.observerConfig(settings)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
	}
	item, err = item.WithMessages(ctx)
	if err != nil {
		http.Error(w, "无法读取会话内容", 500)
		return
	}
	sample, kept, err := distill.PreviewObserver(ctx, cfg, inputs(item))
	if err != nil {
		http.Error(w, "无法预览，请检查观察模型的输入预算", 400)
		return
	}
	jsonReply(w, map[string]any{"total": len(item.Messages), "kept": kept, "sample": sample})
}
