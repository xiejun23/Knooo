package studio

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

const searchPageSize = 20
const searchMatchSize = 6
const searchIndexMaxAge = 15 * time.Second

type hit struct {
	SessionID    string        `json:"sessionId"`
	Agent        string        `json:"agent"`
	AgentVariant string        `json:"agentVariant,omitempty"`
	Project      string        `json:"project"`
	Topic        distill.Topic `json:"topic"`
	Matches      []match       `json:"matches"`
	MoreMatches  []string      `json:"moreMatches,omitempty"`
	rank         int
}

type match struct {
	SessionID       string `json:"sessionId"`
	MessageID       string `json:"messageId"`
	Snippet         string `json:"snippet"`
	EvidenceVersion string `json:"evidenceVersion,omitempty"`
}

type searchPage struct {
	Hits     []hit `json:"hits"`
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
	Total    int   `json:"total"`
}

type searchMatchPage struct {
	Matches []match `json:"matches"`
	HasMore bool    `json:"hasMore"`
	exact   bool
}

func snippetAt(text, folded string, n int) string {
	start := max(0, utf8.RuneCountInString(folded[:n])-24)
	for range start {
		_, size := utf8.DecodeRuneInString(text)
		text = text[size:]
	}
	runes := 0
	for i := range text {
		if runes == 128 {
			text = text[:i]
			break
		}
		runes++
	}
	return strings.Join(strings.Fields(text), " ")
}

func identifierRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == '-'
}

func identifierQuery(query string) bool {
	for _, r := range query {
		if r > unicode.MaxASCII || !identifierRune(r) {
			return false
		}
	}
	return true
}

func exactIdentifier(text, query string, first int) bool {
	for at := first; at >= 0; {
		end := at + len(query)
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if !identifierRune(before) && !identifierRune(after) {
			return true
		}
		next := strings.Index(text[end:], query)
		if next < 0 {
			break
		}
		at = end + next
	}
	return false
}

func searchSessionMatches(ctx context.Context, s sessions.Session, query string, offset int, rankIdentifier bool) (searchMatchPage, error) {
	result := searchMatchPage{Matches: []match{}}
	err := s.MatchMessages(ctx, query, func(m sessions.Message, folded string) bool {
		if offset > 0 {
			offset--
			return true
		}
		return result.add(s.ID, m, folded, query, rankIdentifier)
	})
	return result, err
}

func (p *searchMatchPage) add(id string, m sessions.Message, folded, query string, rankIdentifier bool) bool {
	at := strings.Index(folded, query)
	if rankIdentifier && !p.exact {
		p.exact = exactIdentifier(folded, query, at)
	}
	if len(p.Matches) == searchMatchSize {
		p.HasMore = true
		return rankIdentifier && !p.exact
	}
	p.Matches = append(p.Matches, match{SessionID: id, MessageID: m.ID, Snippet: snippetAt(m.Text, folded, at), EvidenceVersion: messageEvidenceVersion(m)})
	return true
}

func searchQuery(args url.Values) string {
	return strings.ToLower(strings.TrimSpace(args.Get("q")))
}

func searchInScope(s sessions.Session, args url.Values) bool {
	return inProject(s, args.Get("project"), args.Get("location")) && s.MatchesAgent(args["agent"]...)
}

func searchRank(s sessions.Session, q string) int {
	if strings.EqualFold(s.Title, q) || strings.EqualFold(s.ID, q) {
		return 3
	}
	pathQuery := strings.ReplaceAll(q, `\`, "/")
	for _, path := range []string{s.ProjectPath, s.ProjectDisplayPath, s.Cwd, s.Path, s.SourceRoot} {
		if strings.EqualFold(strings.ReplaceAll(path, `\`, "/"), pathQuery) {
			return 3
		}
	}
	if matchesSessionMetadata(s, q) {
		return 1
	}
	return 0
}

func (a *app) search(w http.ResponseWriter, r *http.Request) {
	args := r.URL.Query()
	q := searchQuery(args)
	result := []hit{}
	page := 0
	if args.Has("page") {
		var err error
		page, err = strconv.Atoi(args.Get("page"))
		if err != nil || page < 1 {
			http.Error(w, "页码无效", http.StatusBadRequest)
			return
		}
	}
	if q == "" {
		if page > 0 {
			jsonReply(w, searchPage{Hits: result, Page: 1, PageSize: searchPageSize})
		} else {
			jsonReply(w, result)
		}
		return
	}
	a.ensureSessionIndexAge(searchIndexMaxAge)
	ctx := r.Context()
	archived, err := a.archivedSessions(ctx)
	if err != nil {
		http.Error(w, "无法读取会话归档", 500)
		return
	}
	saved, err := a.allTopics(ctx)
	if err != nil {
		http.Error(w, "无法读取提炼结果", 500)
		return
	}
	groups := map[[7]string]int{}
	rankIdentifier := identifierQuery(q)
	shortPage := page > 0 && !rankIdentifier && utf8.RuneCountInString(q) <= 2
	var deferred map[string]sessions.Session
	if shortPage {
		deferred = make(map[string]sessions.Session)
	}
	var eligible []sessions.Session
	ranks := map[string]int{}
	for _, s := range a.sessionsSnapshot() {
		if archived[s.ID] || !searchInScope(s, args) {
			continue
		}
		eligible = append(eligible, s)
		ranks[s.ID] = searchRank(s, q)
	}
	pages := map[string]searchMatchPage{}
	limit := 0
	if shortPage {
		limit = 1
	} else if !rankIdentifier {
		limit = searchMatchSize + 1
	}
	err = sessions.MatchSessions(ctx, eligible, q, limit, func(s sessions.Session, m sessions.Message, folded string) bool {
		if shortPage {
			pages[s.ID] = searchMatchPage{Matches: []match{{SessionID: s.ID, MessageID: m.ID}}}
			return false
		}
		page := pages[s.ID]
		more := page.add(s.ID, m, folded, q, rankIdentifier && ranks[s.ID] < 3)
		pages[s.ID] = page
		return more
	})
	if err != nil {
		if ctx.Err() == nil {
			http.Error(w, "无法搜索会话正文", http.StatusInternalServerError)
		}
		return
	}
	for _, s := range eligible {
		if ctx.Err() != nil {
			return
		}
		metadata, matchPage := ranks[s.ID], pages[s.ID]
		var topics []distill.Topic
		if content := saved[s.ID]; content != nil && json.Unmarshal(content, &topics) != nil {
			topics = nil
		}
		if shortPage && len(matchPage.Matches) > 0 {
			if len(topics) == 0 {
				deferred[s.ID] = s
			} else {
				matchPage, err = searchSessionMatches(ctx, s, q, 0, false)
				if err != nil {
					if ctx.Err() == nil {
						http.Error(w, "无法搜索会话正文", http.StatusInternalServerError)
					}
					return
				}
			}
		}
		matches := matchPage.Matches
		if len(matches) == 0 {
			if metadata == 0 {
				continue
			}
			matches = append(matches, match{SessionID: s.ID})
		}
		t := distill.Topic{Title: s.Title, Problem: matches[0].Snippet, Status: "observed"}
		best := 0
		if len(topics) > 0 {
			var ok bool
			s, ok = readSessionMessages(w, r, s)
			if !ok {
				return
			}
		}
		for _, candidate := range checkTopicEvidence(topics, s.Messages) {
			if candidate.EvidenceStale {
				continue
			}
			score := 0
			for _, m := range matches {
				if m.MessageID != "" && slices.Contains(candidate.Evidence, m.MessageID) {
					score++
				}
			}
			if score > best {
				t, best = candidate, score
			}
		}
		item := hit{SessionID: s.ID, Agent: s.Agent, AgentVariant: s.AgentVariant, Project: s.Project, Topic: t, Matches: matches, rank: metadata}
		if matchPage.exact {
			item.rank = 2
		}
		if matchPage.HasMore {
			item.MoreMatches = []string{s.ID}
		}
		// shortcut: compare complete issue text exactly until we have a reliable semantic matcher.
		key := [7]string{projectPath(s), s.Agent, normalize(t.Title), normalize(t.Problem), normalize(t.Outcome), t.Status, sessionLocation(s)}
		if best > 0 && key[2] != "" && key[3] != "" && key[0] != "" {
			if index, ok := groups[key]; ok {
				existing := &result[index]
				existing.rank = max(existing.rank, item.rank)
				existing.Matches = append(existing.Matches, item.Matches...)
				existing.MoreMatches = append(existing.MoreMatches, item.MoreMatches...)
				continue
			}
			groups[key] = len(result)
		}
		result = append(result, item)
	}
	if ctx.Err() != nil {
		return
	}
	slices.SortStableFunc(result, func(a, b hit) int { return cmp.Compare(b.rank, a.rank) })
	if page == 0 {
		jsonReply(w, result[:min(100, len(result))])
		return
	}
	total := len(result)
	page = min(page, max(1, (total+searchPageSize-1)/searchPageSize))
	start := (page - 1) * searchPageSize
	visible := result[start:min(start+searchPageSize, total)]
	if len(deferred) > 0 {
		if err := populateSearchPage(ctx, visible, deferred, q); err != nil {
			if ctx.Err() == nil {
				http.Error(w, "无法搜索会话正文", http.StatusInternalServerError)
			}
			return
		}
	}
	jsonReply(w, searchPage{Hits: visible, Page: page, PageSize: searchPageSize, Total: total})
}

func populateSearchPage(ctx context.Context, hits []hit, deferred map[string]sessions.Session, query string) error {
	var items []sessions.Session
	for _, item := range hits {
		if session, ok := deferred[item.SessionID]; ok {
			items = append(items, session)
		}
	}
	pages := make(map[string]searchMatchPage, len(items))
	if err := sessions.MatchSessions(ctx, items, query, searchMatchSize+1, func(s sessions.Session, m sessions.Message, folded string) bool {
		page := pages[s.ID]
		more := page.add(s.ID, m, folded, query, false)
		pages[s.ID] = page
		return more
	}); err != nil {
		return err
	}
	for i := range hits {
		item := &hits[i]
		if page, ok := pages[item.SessionID]; ok {
			item.Matches = page.Matches
			item.Topic.Problem = page.Matches[0].Snippet
			if page.HasMore {
				item.MoreMatches = []string{item.SessionID}
			}
		}
	}
	return nil
}

func (a *app) searchMatches(w http.ResponseWriter, r *http.Request) {
	args := r.URL.Query()
	q := searchQuery(args)
	offset, err := strconv.Atoi(args.Get("offset"))
	if err != nil || offset < 0 || q == "" {
		http.Error(w, "检索位置无效", 400)
		return
	}
	s, ok := a.session(args.Get("session"))
	if !ok || !searchInScope(s, args) {
		http.Error(w, "会话暂不可用", 404)
		return
	}
	archived, err := a.archivedSessions(r.Context())
	if err != nil {
		http.Error(w, "无法读取会话归档", 500)
		return
	}
	if archived[s.ID] {
		http.Error(w, "会话暂不可用", 404)
		return
	}
	result, err := searchSessionMatches(r.Context(), s, q, offset, false)
	if err != nil && r.Context().Err() == nil {
		http.Error(w, "无法搜索会话正文", http.StatusInternalServerError)
		return
	}
	if r.Context().Err() == nil {
		jsonReply(w, result)
	}
}

func normalize(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
