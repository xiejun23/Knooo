package studio

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type reportHistoryItem struct {
	Scope   string `json:"scope"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	From    string `json:"from"`
	To      string `json:"to"`
	Project string `json:"project"`
	Resume  bool   `json:"resume"`
}

func (a *app) reportHistory(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), `
		WITH scopes AS (SELECT scope FROM report_documents UNION SELECT scope FROM report_checkpoints)
		SELECT s.scope,coalesce(json_extract(d.draft,'$.title'),json_extract(d.report,'$.title'),
		json_extract(c.content,'$.title'),json_extract(c.content,'$.report.title'),''), c.scope IS NOT NULL
		FROM scopes s LEFT JOIN report_documents d ON s.scope=d.scope LEFT JOIN report_checkpoints c ON s.scope=c.scope
		ORDER BY s.scope`)
	if err != nil {
		http.Error(w, "无法查询报告历史", 500)
		return
	}
	defer rows.Close()
	list := []reportHistoryItem{}
	for rows.Next() {
		var item reportHistoryItem
		if err = rows.Scan(&item.Scope, &item.Title, &item.Resume); err != nil {
			break
		}
		q, _ := url.ParseQuery(item.Scope)
		from, to, e := reviewWindow(q)
		if e != nil {
			continue
		}
		item.Kind, item.Project = reportPeriodKind(q.Get("kind"), from, to), q.Get("project")
		item.From, item.To = from.Format(time.DateOnly), to.Add(-time.Nanosecond).Format(time.DateOnly)
		list = append(list, item)
	}
	if err != nil || rows.Err() != nil {
		http.Error(w, "无法读取报告历史", 500)
		return
	}
	slices.SortStableFunc(list, func(a, b reportHistoryItem) int {
		if c := strings.Compare(b.To, a.To); c != 0 {
			return c
		}
		return strings.Compare(b.From, a.From)
	})
	jsonReply(w, list)
}
