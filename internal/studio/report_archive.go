package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// A stored value is either an older inline document or an index entry for a local file.
type reportFile struct {
	File         string `json:"archiveFile"`
	Bytes        int64  `json:"bytes"`
	Title        string `json:"title"`
	MarkdownHash string `json:"markdownHash,omitempty"`
}

type reportStorage struct {
	created []reportFile
	retired []reportFile
}

func (s *reportStorage) finish(committed bool) {
	files := s.created
	if committed {
		files = s.retired
	}
	for _, ref := range files {
		// Preserve Markdown edited outside Knooo and any files the user added.
		md := filepath.Join(ref.File, "报告.md")
		if data, err := os.ReadFile(md); err == nil && fmt.Sprintf("%x", sha256.Sum256(data)) == ref.MarkdownHash {
			_ = os.Remove(md)
		}
		_ = os.Remove(filepath.Join(ref.File, "document.json"))
		_ = os.Remove(ref.File)
	}
}

type reportQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (a *app) reportFolder(ctx context.Context, db reportQuery) (string, error) {
	var dir string
	err := db.QueryRowContext(ctx, "SELECT content FROM settings WHERE name='report-folder'").Scan(&dir)
	if errors.Is(err, sql.ErrNoRows) {
		dir, err = filepath.Abs(filepath.Join(a.data, "reports"))
		if err == nil {
			err = os.MkdirAll(dir, 0700)
		}
	}
	return dir, err
}

func archivedReportFile(value string) reportFile {
	var ref struct {
		reportFile
		Mode string `json:"mode"`
	}
	if json.Unmarshal([]byte(value), &ref) != nil || ref.Mode != "" || !filepath.IsAbs(ref.File) {
		return reportFile{}
	}
	return ref.reportFile
}

func readReportValue(value string) (json.RawMessage, error) {
	if value == "" {
		return nil, nil
	}
	ref := archivedReportFile(value)
	if ref.File == "" {
		if !json.Valid([]byte(value)) {
			return nil, errors.New("报告索引格式无效")
		}
		return json.RawMessage(value), nil
	}
	data, err := os.ReadFile(filepath.Join(ref.File, "document.json"))
	if err == nil && !json.Valid(data) {
		err = errors.New("报告文件格式无效")
	}
	return data, err
}

func (s *reportStorage) retire(value string) {
	if ref := archivedReportFile(value); ref.File != "" {
		s.retired = append(s.retired, ref)
	}
}

func (a *app) stageReport(ctx context.Context, tx *sql.Tx, storage *reportStorage, scope string, report workReport, draft bool) (string, error) {
	q, err := url.ParseQuery(scope)
	if err != nil {
		return "", err
	}
	from, to, err := reviewWindow(q)
	if err != nil {
		return "", err
	}
	markdown := report.Markdown
	if draft {
		markdown = renderWorkReport(report, from, to)
	}
	body, err := json.Marshal(report)
	if err != nil {
		return "", err
	}
	layout, _ := reportLayoutFor(q.Get("kind"), from, to)
	label := layout.name
	if draft {
		label += "-编辑稿"
	}
	return a.stageReportFiles(ctx, tx, storage, from.Format(time.DateOnly)+"-"+label, report.Title, body, markdown)
}

func (a *app) stageReportFiles(ctx context.Context, tx *sql.Tx, storage *reportStorage, label, title string, body []byte, markdown string) (string, error) {
	if a.demo || a.data == "" {
		return string(body), nil
	}
	root, err := a.reportFolder(ctx, tx)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, label+"-")
	if err != nil {
		return "", err
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(dir)
		}
	}()
	entry := reportFile{File: dir, Title: title, Bytes: int64(len(body))}
	files := map[string][]byte{"document.json": body}
	if markdown != "" {
		files["报告.md"] = []byte(markdown)
		entry.MarkdownHash = fmt.Sprintf("%x", sha256.Sum256(files["报告.md"]))
	}
	for name, content := range files {
		file, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return "", err
		}
		_, err = file.Write(content)
		if err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err != nil {
			return "", err
		}
		if closeErr != nil {
			return "", closeErr
		}
	}
	complete = true
	storage.created = append(storage.created, entry)
	ref, err := json.Marshal(entry)
	return string(ref), err
}

func (a *app) reportDirectory(w http.ResponseWriter, r *http.Request) {
	if a.demo || a.data == "" {
		http.Error(w, "此工作区使用临时报告存储", 409)
		return
	}
	if r.Method == http.MethodPost {
		var req struct {
			Path string `json:"path"`
		}
		if !decode(w, r, &req) {
			return
		}
		path, err := localReportPath(r.Context(), req.Path)
		if err != nil || !filepath.IsAbs(path) {
			http.Error(w, "请选择本机文件夹或输入绝对路径", 400)
			return
		}
		dir := filepath.Clean(path)
		// Probe with an exclusive temporary file before committing the new preference.
		probe, err := os.CreateTemp(dir, ".knooo-write-*")
		if err != nil {
			http.Error(w, "文件夹不存在或不可写，请重新选择", 400)
			return
		}
		err = probe.Close()
		removeErr := os.Remove(probe.Name())
		if err != nil || removeErr != nil {
			http.Error(w, "无法在此文件夹保存报告", 400)
			return
		}
		if _, err = a.db.ExecContext(r.Context(), "INSERT INTO settings(name,content) VALUES('report-folder',?) ON CONFLICT(name) DO UPDATE SET content=excluded.content", dir); err != nil {
			http.Error(w, "无法保存报告目录", 500)
			return
		}
	}
	dir, err := a.reportFolder(r.Context(), a.db)
	if err != nil {
		http.Error(w, "无法读取报告目录", 500)
		return
	}
	jsonReply(w, reportDirectoryReply(r.Context(), dir))
}
