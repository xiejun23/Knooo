package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"time"
)

func reportDocumentScope(query url.Values, from, to time.Time) string {
	agents := slices.DeleteFunc(slices.Clone(query["agent"]), func(agent string) bool { return agent == "" })
	slices.Sort(agents)
	scope := url.Values{
		"kind": {query.Get("kind")}, "from": {from.Format(time.RFC3339Nano)}, "to": {to.Format(time.RFC3339Nano)},
		"project": {query.Get("project")}, "location": {query.Get("location")}, "agent": slices.Compact(agents),
	}
	return scope.Encode()
}

func requestedReportScope(w http.ResponseWriter, r *http.Request) (string, bool) {
	query := r.URL.Query()
	from, to, err := reviewWindow(query)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return "", false
	}
	if _, ok := reportLayoutFor(query.Get("kind"), from, to); !ok {
		http.Error(w, "无效的报告类型", http.StatusBadRequest)
		return "", false
	}
	return reportDocumentScope(query, from, to), true
}

func (a *app) storeGeneratedReport(ctx context.Context, scope string, report workReport) error {
	return a.finishReport(ctx, scope, report, "", false)
}

func (a *app) finishReport(ctx context.Context, scope string, report workReport, attempt string, keepCheckpoint bool) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var files reportStorage
	committed := false
	defer func() { files.finish(committed) }()
	var previous string
	err = tx.QueryRowContext(ctx, "SELECT report FROM report_documents WHERE scope=?", scope).Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if attempt != "" {
		var current string
		if err := tx.QueryRowContext(ctx, "SELECT attempt FROM report_checkpoints WHERE scope=?", scope).Scan(&current); err != nil || current != attempt {
			return errors.New("报告生成请求已更新")
		}
	}
	value, err := a.stageReport(ctx, tx, &files, scope, report, false)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO report_documents(scope,report) VALUES(?,?)
		ON CONFLICT(scope) DO UPDATE SET report=excluded.report, report_revision=report_revision+1`, scope, value)
	if err != nil {
		return err
	}
	files.retire(previous)
	if !keepCheckpoint {
		if err := clearReportCheckpoint(ctx, tx, scope, &files); err != nil {
			return err
		}
	}
	err = tx.Commit()
	committed = err == nil
	return err
}

type reportDocument struct {
	MarkdownPath   string          `json:"markdownPath,omitempty"`
	Resume         bool            `json:"resume,omitempty"`
	Report         json.RawMessage `json:"report"`
	ReportRevision int64           `json:"reportRevision"`
	Draft          json.RawMessage `json:"draft"`
	DraftRevision  int64           `json:"draftRevision"`
}

func (a *app) savedReport(w http.ResponseWriter, r *http.Request) {
	scope, ok := requestedReportScope(w, r)
	if !ok {
		return
	}
	var result reportDocument
	var report string
	var draft sql.NullString
	tx, err := a.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		http.Error(w, "无法读取已保存的报告", 500)
		return
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(r.Context(), `SELECT report,report_revision,draft,draft_revision FROM report_documents WHERE scope=?`, scope).
		Scan(&report, &result.ReportRevision, &draft, &result.DraftRevision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "无法读取已保存的报告", 500)
		return
	}
	visible := report
	if draft.Valid {
		visible = draft.String
	}
	if ref := archivedReportFile(visible); ref.File != "" {
		result.MarkdownPath = filepath.Join(ref.File, "报告.md")
	}
	if result.Report, err = readReportValue(report); err == nil {
		result.Draft, err = readReportValue(draft.String)
	}
	if err != nil {
		http.Error(w, "无法读取报告文件，请检查原归档目录是否可访问", 500)
		return
	}
	err = tx.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM report_checkpoints WHERE scope=?)", scope).Scan(&result.Resume)
	if err != nil {
		http.Error(w, "无法读取报告断点", 500)
		return
	}
	jsonReply(w, result)
}

const reportEditConflict = "已保存的报告发生变化。可导出当前内容，或放弃本次编辑查看已保存的版本。"

func (a *app) saveReportDraft(w http.ResponseWriter, r *http.Request) {
	scope, ok := requestedReportScope(w, r)
	if !ok {
		return
	}
	var input struct {
		Draft          json.RawMessage `json:"draft"`
		DraftRevision  *int64          `json:"draftRevision"`
		ReportRevision int64           `json:"reportRevision"`
	}
	// Leave room for edits to reports that already exceed the default body limit.
	maxBytes := int64(1 << 20)
	var previous, generated string
	var observedRevision int64
	err := a.db.QueryRowContext(r.Context(), "SELECT report,coalesce(draft,''),draft_revision FROM report_documents WHERE scope=?", scope).Scan(&generated, &previous, &observedRevision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "无法读取报告", 500)
		return
	}
	var savedBytes int64
	for _, value := range []string{generated, previous} {
		size := int64(len(value))
		if ref := archivedReportFile(value); ref.File != "" {
			size = ref.Bytes
		}
		savedBytes = max(savedBytes, size)
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes+savedBytes))
	d.DisallowUnknownFields()
	if err := d.Decode(&input); err != nil || d.Decode(new(any)) != io.EOF || input.DraftRevision == nil ||
		*input.DraftRevision < 0 || len(input.Draft) == 0 {
		http.Error(w, "报告编辑内容无效或过长", http.StatusBadRequest)
		return
	}
	if *input.DraftRevision != observedRevision {
		http.Error(w, reportEditConflict, http.StatusConflict)
		return
	}
	var edited *workReport
	if string(input.Draft) != "null" {
		edited = new(workReport)
		if err := json.Unmarshal(input.Draft, edited); err != nil || edited.Sections == nil ||
			(edited.Mode != "local" && edited.Mode != "model") || slices.ContainsFunc(edited.Sections, invalidDraftSection) {
			http.Error(w, "报告编辑内容无效", http.StatusBadRequest)
			return
		}
	} else if input.ReportRevision <= 0 {
		http.Error(w, "生成稿版本无效", http.StatusBadRequest)
		return
	}
	var result struct {
		DraftRevision int64 `json:"draftRevision"`
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "无法保存报告编辑", 500)
		return
	}
	defer tx.Rollback()
	var files reportStorage
	committed := false
	defer func() { files.finish(committed) }()
	var draft any
	if edited != nil {
		draft, err = a.stageReport(r.Context(), tx, &files, scope, *edited, true)
		if err != nil {
			http.Error(w, "无法写入报告目录，请检查路径及权限", 500)
			return
		}
	}
	err = tx.QueryRowContext(r.Context(), `UPDATE report_documents SET draft=?, draft_revision=draft_revision+1
		WHERE scope=? AND draft_revision=? AND (? IS NOT NULL OR report_revision=?) RETURNING draft_revision`,
		draft, scope, *input.DraftRevision, draft, input.ReportRevision).Scan(&result.DraftRevision)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, reportEditConflict, http.StatusConflict)
	case err != nil:
		http.Error(w, "无法保存报告编辑，请重试", http.StatusInternalServerError)
	default:
		files.retire(previous)
		if err = tx.Commit(); err != nil {
			http.Error(w, "保存报告编辑失败", 500)
			return
		}
		committed = true
		jsonReply(w, result)
	}
}

func invalidDraftSection(section reportSection) bool {
	return section.Items == nil || slices.ContainsFunc(section.Items, func(item reportItem) bool { return item.Sources == nil })
}
