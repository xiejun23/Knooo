package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
)

func observationExclusion(t distill.Topic) string {
	if t.EvidenceStale || len(t.Evidence) < 2 || len(t.EvidenceVersions) != len(t.Evidence) ||
		slices.ContainsFunc(t.Evidence, func(id string) bool { return id == "" || t.EvidenceVersions[id] == "" }) {
		return "stale"
	}
	if isLowSignalTopic(t) || distill.LowSignalReply(t.Approach) && distill.LowSignalReply(t.Outcome) && distill.LowSignalReply(t.Lesson) {
		return "noise"
	}
	return ""
}

func agedObservation(status, updated string, now time.Time) bool {
	if status != "open" {
		return false
	}
	ts, err := time.Parse(time.RFC3339Nano, updated)
	return err == nil && now.Sub(ts) > 14*24*time.Hour
}

type qualityModel struct {
	Model    string `json:"model"`
	Total    int    `json:"total"`
	Indexed  int    `json:"indexed"`
	Hidden   int    `json:"hidden"`
	Flagged  int    `json:"flagged"`
	Verified int    `json:"verified"`
}

type qualityItem struct {
	observationEntry
	Reason string            `json:"reason"`
	Peer   *observationEntry `json:"peer,omitempty"`
}

type qualityReport struct {
	Total    int             `json:"total"`
	Indexed  int             `json:"indexed"`
	Hidden   int             `json:"hidden"`
	Flagged  int             `json:"flagged"`
	Stale    int             `json:"stale"`
	Conflict int             `json:"conflict"`
	Noise    int             `json:"noise"`
	Aged     int             `json:"aged"`
	Models   []*qualityModel `json:"models"`
	Items    []*qualityItem  `json:"items"`
	Page     int             `json:"page"`
	Matches  int             `json:"matches"`
}

func (a *app) observerQuality(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, ok := parsePositiveInt(q.Get("page"), 1)
	reason, model := q.Get("reason"), q.Get("model")
	if !ok || len(model) > 240 || !slices.Contains([]string{"", "stale", "conflict", "noise", "aged"}, reason) {
		http.Error(w, "请检查页码和质量筛选条件", 400)
		return
	}
	scope, err := observerScope(a.sessionsSnapshot(), q)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	report := qualityReport{Page: page, Models: []*qualityModel{}, Items: []*qualityItem{}}
	if err := report.load(r.Context(), a.db, scope, reason, model); err != nil {
		http.Error(w, "无法读取记忆质量", 500)
		return
	}
	jsonReply(w, report)
}

func (b *qualityReport) load(ctx context.Context, db *sql.DB, scope, reason, model string) error {
	query := `SELECT o.id,o.session,o.model,o.updated,o.hidden,i.id IS NOT NULL,
 COALESCE(m.project,''),COALESCE(m.agent,''),COALESCE(m.repo_key,''),COALESCE(m.root_key,''),
 COALESCE(m.platform,''),COALESCE(m.wsl,''),COALESCE(NULLIF(m.updated,''),o.updated),
 m.session IS NULL OR COALESCE(s.stale,0),CASE WHEN o.hidden=0 THEN o.content END
 FROM observations o LEFT JOIN memory_sessions m ON m.session=o.session
 LEFT JOIN observer_sessions s ON s.session=o.session
 LEFT JOIN memory_items i ON i.id='observer:'||o.id
 WHERE o.session NOT IN (SELECT session FROM archived_sessions)`
	var args []any
	if scope != "" {
		query += " AND o.session IN (SELECT value FROM json_each(?))"
		args = []any{scope}
	}
	rows, err := db.QueryContext(ctx, query+" ORDER BY o.updated DESC,o.id DESC", args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	type issue struct{ repo, root, platform, wsl, problem string }
	textKey := func(s string) string { return strings.TrimRight(normalize(s), "。！？.?!") }
	groups := map[issue][]*qualityItem{}
	models := map[string]*qualityModel{}
	var candidates []*qualityItem
	now := time.Now()
	for rows.Next() {
		var item qualityItem
		var key issue
		var updated string
		var stale bool
		var raw []byte
		if err := rows.Scan(&item.ID, &item.SessionID, &item.Model, &item.Updated, &item.Hidden, &item.Indexed,
			&item.Project, &item.Agent, &key.repo, &key.root, &key.platform, &key.wsl, &updated, &stale, &raw); err != nil {
			return err
		}
		m := models[item.Model]
		if m == nil {
			m = &qualityModel{Model: item.Model}
			models[item.Model] = m
			b.Models = append(b.Models, m)
		}
		m.Total++
		b.Total++
		if item.Hidden {
			m.Hidden++
			b.Hidden++
			continue
		}
		t := &item.Topic
		if json.Unmarshal(raw, t) != nil {
			*t = distill.Topic{Title: "记忆内容无法解析"}
		}
		if t.Evidence == nil {
			t.Evidence = []string{}
		}
		if item.Indexed {
			b.Indexed++
			m.Indexed++
			if t.Status == "verified" {
				m.Verified++
			}
		}

		t.EvidenceStale = stale || t.EvidenceStale
		item.Reason = observationExclusion(*t)
		if item.Reason == "" {
			if agedObservation(t.Status, updated, now) {
				item.Reason = "aged"
			}
			key.problem = textKey(t.Problem)
			if item.Indexed && key.root != "" && key.problem != "" && textKey(t.Approach) != "" {
				groups[key] = append(groups[key], &item)
			} else if item.Reason == "" {
				continue
			}
		}
		candidates = append(candidates, &item)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// Two different solutions give every member of the group a comparison in linear time.
	for _, group := range groups {
		if len(group) < 2 {
			continue
		}
		first := group[0]
		solution := textKey(first.Topic.Approach)
		other := slices.IndexFunc(group, func(item *qualityItem) bool { return textKey(item.Topic.Approach) != solution })
		if other < 0 {
			continue
		}
		for _, item := range group {
			item.Reason = "conflict"
			item.Peer = &first.observationEntry
			if textKey(item.Topic.Approach) == solution {
				item.Peer = &group[other].observationEntry
			}
		}
	}
	for _, item := range candidates {
		switch item.Reason {
		case "stale":
			b.Stale++
		case "noise":
			b.Noise++
		case "conflict":
			b.Conflict++
		case "aged":
			b.Aged++
		default:
			continue
		}
		b.Flagged++
		models[item.Model].Flagged++
		if (reason == "" || reason == item.Reason) && (model == "" || model == item.Model) {
			b.Items = append(b.Items, item)
		}
	}
	slices.SortFunc(b.Models, func(a, b *qualityModel) int { return strings.Compare(a.Model, b.Model) })
	const size = 20
	b.Matches = len(b.Items)
	b.Page = min(b.Page, max(1, (b.Matches+size-1)/size))
	b.Items = b.Items[(b.Page-1)*size : min(b.Page*size, b.Matches)]
	return nil
}
