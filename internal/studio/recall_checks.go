package studio

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/xiejun23/Knooo/internal/distill"
)

// Only explicitly saved test questions live here. No transcript or search history.
const recallCheckSchema = `
CREATE TABLE IF NOT EXISTS recall_checks (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 root_key TEXT NOT NULL, repo_key TEXT NOT NULL,
 question TEXT NOT NULL, target TEXT NOT NULL, version TEXT NOT NULL, baseline INTEGER NOT NULL,
 UNIQUE(root_key,repo_key,question,target,version)
);`

type recallCheck struct {
	ID              int64  `json:"id"`
	Question        string `json:"question"`
	Title           string `json:"title"`
	Baseline        int    `json:"baseline"`
	Rank            int    `json:"rank"`
	target, version string
}

func (m *MemoryStore) evaluateCheck(ctx context.Context, c *recallCheck, scoped []memoryRow, strengths map[string]int) error {
	idx := slices.IndexFunc(scoped, func(row memoryRow) bool { return row.ID == c.target })
	if idx < 0 {
		return nil
	}
	row := scoped[idx]
	// Appending unrelated messages changes the session timestamp, not the expected answer.
	row.Updated = ""
	version := hashMemoryRow(row)
	if c.version != "" && c.version != version {
		return nil
	}
	c.Title, c.version = row.Title, version
	hits, err := m.rankMemory(ctx, SearchMemoryParams{Query: c.Question, Limit: 5}, slices.Clone(scoped), strengths)
	if err != nil {
		return err
	}
	c.Rank = 1 + slices.IndexFunc(hits, func(hit MemoryIndexItem) bool { return hit.ID == c.target })
	return nil
}

func (a *app) recallChecks(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Cwd      string `json:"cwd"`
		Question string `json:"question"`
		Target   string `json:"target"`
		Remove   int64  `json:"remove"`
	}
	if r.Method == http.MethodPost {
		if !decode(w, r, &input) {
			return
		}
	} else {
		input.Cwd = r.URL.Query().Get("cwd")
	}
	ctx := r.Context()
	scope := ResolveProjectScope(input.Cwd)
	if scope.RootKey == "" {
		http.Error(w, "请选择项目目录", 400)
		return
	}
	if input.Remove != 0 {
		res, err := a.db.ExecContext(ctx, `DELETE FROM recall_checks WHERE root_key=? AND repo_key=? AND id=?`, scope.RootKey, scope.RepoKey, input.Remove)
		if err != nil {
			http.Error(w, "无法移除测试问题", 500)
			return
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			http.Error(w, "未找到该项目的测试问题", 404)
			return
		}
		jsonReply(w, true)
		return
	}
	mem := a.Memory()
	if r.Method == http.MethodPost {
		q := strings.TrimSpace(input.Question)
		var privacy distill.TranscriptPrivacy
		if q == "" || utf8.RuneCountInString(q) > 160 || input.Target == "" || strings.ContainsAny(q, "\r\n") || privacy.Skip(q) || distill.RedactSecrets(q) != q {
			http.Error(w, "请填写 160 字以内、不含凭据或私密标记的单行问题", 400)
			return
		}
		_, scoped, strengths, err := mem.loadProjectMatchedRows(ctx, input.Cwd, "project", "")
		c := recallCheck{Question: q, target: input.Target}
		if err != nil || mem.evaluateCheck(ctx, &c, scoped, strengths) != nil {
			http.Error(w, "无法测试召回", 500)
			return
		}
		if c.Title == "" {
			http.Error(w, "该记忆已不可用或不属于当前项目", 409)
			return
		}
		res, err := a.db.ExecContext(ctx, `INSERT INTO recall_checks(root_key,repo_key,question,target,version,baseline)
			SELECT ?1,?2,?3,?4,?5,?6 WHERE (SELECT count(*) FROM recall_checks WHERE root_key=?1 AND repo_key=?2)<30
			ON CONFLICT DO NOTHING`, scope.RootKey, scope.RepoKey, q, c.target, c.version, c.Rank)
		if err != nil {
			http.Error(w, "无法保存测试问题", 500)
			return
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			http.Error(w, "已保存相同测试，或当前项目已满 30 条", 409)
			return
		}
		jsonReply(w, true)
		return
	}
	rows, err := a.db.QueryContext(ctx, `SELECT id,question,target,version,baseline FROM recall_checks WHERE root_key=? AND repo_key=? ORDER BY id DESC`, scope.RootKey, scope.RepoKey)
	if err != nil {
		http.Error(w, "无法读取测试集", 500)
		return
	}
	defer rows.Close()
	cases := []recallCheck{}
	for rows.Next() {
		var c recallCheck
		if err := rows.Scan(&c.ID, &c.Question, &c.target, &c.version, &c.Baseline); err != nil {
			http.Error(w, "无法读取测试问题", 500)
			return
		}
		cases = append(cases, c)
	}
	if rows.Err() != nil {
		http.Error(w, "无法读取测试集", 500)
		return
	}
	if len(cases) > 0 {
		_, scoped, strengths, err := mem.loadProjectMatchedRows(ctx, input.Cwd, "project", "")
		if err != nil {
			http.Error(w, "无法读取项目记忆", 500)
			return
		}
		for i := range cases {
			c := &cases[i]
			if err := mem.evaluateCheck(ctx, c, scoped, strengths); err != nil {
				http.Error(w, "无法复测问题", 500)
				return
			}
			if c.Title == "" {
				*c = recallCheck{ID: c.ID}
			}
		}
	}
	jsonReply(w, cases)
}
