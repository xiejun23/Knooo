package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

type observerWorker struct {
	sync.Mutex
	wake      chan struct{}
	done      chan struct{}
	close     context.CancelFunc
	cancelRun context.CancelFunc
	running   string
	pending   []string
	issue     string
}

func (a *app) observerStatus() (running string, pending []string, issue string) {
	w := &a.observer
	w.Lock()
	defer w.Unlock()
	return w.running, slices.Clone(w.pending), w.issue
}

func (a *app) startObserver() {
	if a.demo {
		return
	}
	s, err := a.observerSettings(context.Background())
	if err != nil || !s.Enabled {
		return
	}
	a.observer.Lock()
	defer a.observer.Unlock()
	if a.observer.wake == nil {
		a.ensureObserverLocked()
		a.observer.signal()
	}
}

func (w *observerWorker) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (a *app) ensureObserverLocked() {
	w := &a.observer
	if w.wake == nil {
		ctx, cancel := context.WithCancel(context.Background())
		w.wake, w.done, w.close = make(chan struct{}, 1), make(chan struct{}), cancel
		go a.runObserver(ctx)
	}
}

func (w *observerWorker) stop() {
	w.Lock()
	cancel, done := w.close, w.done
	w.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// Configuration changes invalidate pending consent to send a session to the previous endpoint.
func (a *app) wakeObserver() {
	w := &a.observer
	w.Lock()
	defer w.Unlock()
	if w.cancelRun != nil {
		w.cancelRun()
	}
	w.pending, w.running, w.issue = nil, "", ""
	w.signal()
}

func (a *app) cancelArchivedObservations(ids []string) {
	w := &a.observer
	w.Lock()
	defer w.Unlock()
	match := func(id string) bool { return slices.Contains(ids, id) }
	w.pending = slices.DeleteFunc(w.pending, match)
	if w.cancelRun != nil && match(w.running) {
		w.cancelRun()
		w.signal()
	}
}

func (a *app) queueObservation(sessionID string) error {
	if a.demo || strings.TrimSpace(sessionID) == "" {
		return errors.New("无法观察该会话")
	}
	w := &a.observer
	w.Lock()
	defer w.Unlock()
	if w.running == sessionID || slices.Contains(w.pending, sessionID) {
		return nil
	}
	w.pending = append(w.pending, sessionID)
	w.issue = ""
	a.ensureObserverLocked()
	w.signal()
	return nil
}

func (a *app) runObserver(ctx context.Context) {
	w := &a.observer
	defer close(w.done)
	ticker := time.NewTicker(reviewInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-w.wake:
		}
		w.Lock()
		run, cancel := context.WithCancel(ctx)
		w.cancelRun = cancel
		manual := ""
		if len(w.pending) != 0 {
			manual, w.pending = w.pending[0], w.pending[1:]
		}
		w.running = manual
		w.Unlock()

		err := a.processObservations(run, manual)
		w.Lock()
		if run.Err() == nil {
			w.issue = ""
			if err != nil {
				w.issue = err.Error()
			}
		}
		cancel()
		w.running, w.cancelRun = "", nil
		if len(w.pending) > 0 {
			w.signal()
		}
		w.Unlock()
	}
}

type observationCheckpoint struct {
	revision     string
	stale        bool
	consumed     int
	kept         int
	model        string
	issue        string
	retryAt      int64
	failedTarget string
}

func (a *app) observationCheckpoints(ctx context.Context) (map[string]observationCheckpoint, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT session,revision,consumed,kept,model,issue,retry_at,failed_target,stale FROM observer_sessions`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := map[string]observationCheckpoint{}
	for rows.Next() {
		var id string
		var p observationCheckpoint
		if err := rows.Scan(&id, &p.revision, &p.consumed, &p.kept, &p.model, &p.issue, &p.retryAt, &p.failedTarget, &p.stale); err != nil {
			return nil, err
		}
		states[id] = p
	}
	return states, rows.Err()
}

func (a *app) processObservations(ctx context.Context, manual string) error {
	settings, err := a.observerSettings(ctx)
	if err != nil {
		return errors.New("无法读取观察者设置")
	}
	if manual == "" {
		if !settings.Enabled {
			return nil
		}
		if settings.WindowDays != reviewWindowToday && settings.WindowDays != 3 && settings.WindowDays != 7 && settings.WindowDays != 30 {
			return errors.New("请重新设置自动观察范围")
		}
		a.ensureSessionIndexAge(reviewInterval)
	}
	archived, err := a.archivedSessions(ctx)
	if err != nil {
		return errors.New("无法检查会话归档")
	}
	progress, err := a.observationCheckpoints(ctx)
	if err != nil {
		return errors.New("无法读取观察进度")
	}

	items, revisions := a.reviewSnapshot()
	now := time.Now()
	var cfg distill.Config
	var model distill.Model
	var endpoint string
	var free bool
	for _, item := range items {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		id := item.ID
		if manual != "" && manual != id || archived[id] || item.MessageCount() == 0 {
			continue
		}
		revision := revisions[id]
		p := progress[id]
		if p.revision == revision && p.consumed == item.MessageCount() {
			continue
		}
		if manual == "" && (latestActivity(item).IsZero() || reviewOutsideWindow(item, settings.WindowDays, now) ||
			!reviewCooldownUntil(item, now).IsZero()) {
			continue
		}
		if endpoint == "" {
			profile, err := a.readSavedModelConnection(settings.ConnectionID)
			if err != nil {
				return errors.New("无法读取观察模型供应商")
			}
			config, err := profile.validatedConfig("")
			if err != nil {
				return err
			}
			endpoint = usageConnectionID(profile, config)
			free = isLocalFreeConnection(profile)
		}
		target := endpoint + ":" + revision
		// Older checkpoints only recorded the connection ID. Keep their paid retry limits.
		if p.model != settings.Model || (p.failedTarget != target && p.failedTarget != settings.ConnectionID+":"+revision) {
			p.issue, p.retryAt = "", 0
		}
		if manual == "" && p.issue != "" && (p.retryAt == 0 || p.retryAt > now.Unix()) {
			continue
		}
		w := &a.observer
		w.Lock()
		if manual == "" && len(w.pending) > 0 {
			w.Unlock()
			return nil
		}
		w.running = id
		w.Unlock()

		first := cfg.Model == ""
		if first {
			cfg, err = a.observerConfig(settings)
			if err != nil {
				return err
			}
		}
		if err := a.checkObserverBudget(ctx, free); err != nil {
			return err
		}
		if first {
			model = selectedModel(ctx, cfg)
		}

		item, err = item.WithMessages(ctx)
		if err != nil {
			return errors.New("无法读取观察会话正文")
		}
		p.failedTarget = target
		if err := a.observeSession(ctx, cfg, model, free, item, revision, p); err != nil {
			return err
		}
	}
	return nil
}

var errObservationBudget = errors.New("已达到费用额度上限，AI 记忆已暂停，请在用量中调整额度")
var errObservationStore = errors.New("保存 AI 记忆失败")
var errObservationChanged = errors.New("会话已变更或归档，本次观察已停止")

func (a *app) checkObserverBudget(ctx context.Context, free bool) error {
	if free {
		return nil
	}
	budget, err := a.usageSpending(ctx, time.Now(), usageObserver, true)
	if err != nil {
		return errors.New("无法读取当前费用额度，AI 记忆已暂停")
	}
	if budget.Pending {
		return errors.New("请先为 AI 记忆单独设置费用额度，再使用付费模型")
	}
	if budget.Exceeded {
		return errObservationBudget
	}
	return nil
}

func (a *app) observeSession(ctx context.Context, cfg distill.Config, model distill.Model, free bool, item sessions.Session, revision string, p observationCheckpoint) error {
	start := p.consumed
	replace := start > 0 && (start > len(item.Messages) || p.revision != reviewRevision(item.Messages[:start]))
	if replace {
		start = 0
		// Retire the old index now, but keep the last checkpoint until a new batch commits.
		if !p.stale {
			p.stale = true
			if err := a.storeObservations(ctx, item, revision, p.revision, p, nil, false); err != nil {
				return err
			}
		}
	}
	p.model = cfg.Model
	messages := inputs(item)
	if err := a.observationCurrent(ctx, a.db, item.ID, revision); err != nil {
		return err
	}
	var saveErr error
	cfg.BeforeRequest = func(ctx context.Context) error {
		saveErr = a.checkObserverBudget(ctx, free)
		return saveErr
	}
	err := distill.Observe(ctx, cfg, model, messages, start, func(consumed, kept int, topics []distill.Topic) error {
		prev := p.revision
		if replace {
			p.kept = 0
		}
		p.stale = false
		p.revision, p.consumed, p.kept = revision, consumed, p.kept+kept
		if consumed < len(messages) {
			p.revision = reviewRevision(item.Messages[:consumed])
		}
		p.issue, p.retryAt = "", 0
		saveErr = a.storeObservations(ctx, item, revision, prev, p, topics, replace)
		replace = false
		return saveErr
	})
	if err == nil {
		if p.kept > 0 {
			a.recordEvent(platformEvent{Area: "observer", Level: "info", Action: "完成 AI 记忆观察", SessionID: item.ID, Message: fmt.Sprintf("观察模型 %s，累计处理 %d 条消息，有效输入 %d 条。", distill.RedactSecrets(p.model), p.consumed, p.kept)})
		}
		return nil
	}
	if saveErr != nil || ctx.Err() != nil {
		return err
	}

	// A failed batch keeps its last committed prefix. Limit paid retries even after restart.
	event := platformEvent{Area: "observer", Level: "error", Action: "观察会话失败", SessionID: item.ID}
	if p.issue == "" && !errors.Is(err, distill.ErrObserverResponse) {
		retry := time.Now().Add(15 * time.Minute)
		p.retryAt = retry.Unix()
		event.RetryAt = retry.UTC().Format(time.RFC3339Nano)
	} else {
		p.retryAt = 0
	}
	p.issue = distill.RedactSecrets(err.Error())
	if errors.Is(err, distill.ErrObserverResponse) {
		p.issue = distill.ErrObserverResponse.Error()
	}
	if err := a.storeObservations(ctx, item, revision, p.revision, p, nil, false); err != nil {
		return err
	}
	event.Message = p.issue
	a.recordEvent(event)
	return errors.New(p.issue)
}

func (a *app) observationCurrent(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id, revision string) error {
	var archived bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM archived_sessions WHERE session=?)`, id).Scan(&archived); err != nil {
		return errObservationStore
	}
	a.mu.RLock()
	current := a.revisions[id]
	a.mu.RUnlock()
	if archived || current == "" || current != revision {
		return errObservationChanged
	}
	return nil
}

func (a *app) storeObservations(ctx context.Context, item sessions.Session, revision, prev string, p observationCheckpoint, topics []distill.Topic, reset bool) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return errObservationStore
	}
	defer tx.Rollback()
	if err := a.observationCurrent(ctx, tx, item.ID, revision); err != nil {
		return err
	}
	at := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `INSERT INTO observer_sessions(session,revision,consumed,kept,model,updated,issue,retry_at,failed_target,checked_revision,stale) VALUES(?,?,?,?,?,?,?,?,?,?,?)
	 ON CONFLICT(session) DO UPDATE SET revision=excluded.revision,consumed=excluded.consumed,kept=excluded.kept,model=excluded.model,
	 updated=excluded.updated,issue=excluded.issue,retry_at=excluded.retry_at,failed_target=excluded.failed_target,checked_revision=excluded.checked_revision,stale=excluded.stale
	 WHERE observer_sessions.revision=?`, item.ID, p.revision, p.consumed, p.kept, p.model, at, p.issue, p.retryAt, p.failedTarget, revision, p.stale, prev)
	if err != nil {
		return errObservationStore
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return errObservationChanged
	}
	if reset {
		if _, err := tx.ExecContext(ctx, `DELETE FROM observations WHERE session=? AND hidden=0`, item.ID); err != nil {
			return errObservationStore
		}
		// A hidden conclusion may recur in a later batch. Its old citations are no longer valid.
		if _, err := tx.ExecContext(ctx, `UPDATE observations SET content=json_set(content,'$.evidenceStale',json('true')) WHERE session=? AND hidden=1`, item.ID); err != nil {
			return errObservationStore
		}
	}
	for _, t := range stampTopicEvidence(topics, item.Messages) {
		if observationExclusion(t) != "" {
			continue
		}
		t.Title, t.Problem = distill.RedactSecrets(t.Title), distill.RedactSecrets(t.Problem)
		t.Approach, t.Outcome, t.Lesson = distill.RedactSecrets(t.Approach), distill.RedactSecrets(t.Outcome), distill.RedactSecrets(t.Lesson)
		for i := range t.Files {
			t.Files[i] = distill.RedactSecrets(t.Files[i])
		}
		raw, err := json.Marshal(t)
		if err != nil {
			return errObservationStore
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO observations(id,session,content,model,updated)
   VALUES((SELECT id FROM observations WHERE session=?1 AND
     json_remove(content,'$.evidence','$.evidenceVersions','$.evidenceStale')=json_remove(?2,'$.evidence','$.evidenceVersions')),
     ?1,?2,?3,?4)
   ON CONFLICT(id) DO UPDATE SET content=excluded.content,model=excluded.model,updated=excluded.updated
   WHERE json_extract(observations.content,'$.evidenceStale')`, item.ID, string(raw), p.model, at); err != nil {
			return errObservationStore
		}
	}
	if reset || p.stale || len(topics) > 0 {
		if err := syncMemoryLayer(ctx, tx, []sessions.Session{item}, item.ID); err != nil {
			return errObservationStore
		}
	}
	if tx.Commit() != nil {
		return errObservationStore
	}
	return nil
}
