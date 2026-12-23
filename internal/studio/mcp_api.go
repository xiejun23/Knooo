package studio

import (
	"net/http"
	"strconv"
	"strings"
)

func (a *app) mcpInfo(w http.ResponseWriter, r *http.Request) {
	if !a.demo {
		_ = a.syncMemoryIndex(r.Context())
	}
	home := strings.TrimSpace(r.URL.Query().Get("home"))
	info, err := a.Memory().InfoForHome(r.Context(), home)
	if err != nil {
		status := http.StatusInternalServerError
		if home != "" {
			status = http.StatusBadRequest
		}
		http.Error(w, err.Error(), status)
		return
	}
	jsonReply(w, info)
}

func (a *app) mcpSync(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Home string `json:"home"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		_ = decode(w, r, &body)
	}
	if !a.demo {
		a.ensureSessionIndex()
		if err := a.syncMemoryIndex(r.Context()); err != nil {
			http.Error(w, "无法重建 MCP 记忆索引", http.StatusInternalServerError)
			return
		}
	}
	home := strings.TrimSpace(body.Home)
	info, err := a.Memory().InfoForHome(r.Context(), home)
	if err != nil {
		status := http.StatusInternalServerError
		if home != "" {
			status = http.StatusBadRequest
		}
		http.Error(w, err.Error(), status)
		return
	}
	jsonReply(w, info)
}

func (a *app) mcpInstall(w http.ResponseWriter, r *http.Request) {
	if a.demo {
		http.Error(w, "演示工作区不修改本机 Agent 配置", http.StatusConflict)
		return
	}
	var body struct {
		Target  string `json:"target"`
		Enabled *bool  `json:"enabled"`
		Home    string `json:"home"`
	}
	if !decode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Target) == "" || body.Enabled == nil {
		http.Error(w, "请指定目标 Agent 与开关状态", http.StatusBadRequest)
		return
	}
	home := strings.TrimSpace(body.Home)
	if _, err := a.Memory().InstallTargetForHome(r.Context(), home, body.Target, *body.Enabled); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	info, err := a.Memory().InfoForHome(r.Context(), home)
	if err != nil {
		http.Error(w, "无法读取 MCP 记忆索引状态", http.StatusInternalServerError)
		return
	}
	jsonReply(w, info)
}

func (a *app) mcpPreview(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	cwd := strings.TrimSpace(query.Get("cwd"))
	q := strings.TrimSpace(query.Get("q"))
	scope := strings.ToLower(strings.TrimSpace(query.Get("scope")))
	if scope != "" && scope != "project" && scope != "all" || cwd == "" && scope != "all" {
		http.Error(w, "请提供项目路径，或明确指定 scope=all", http.StatusBadRequest)
		return
	}
	limit := 12
	if raw := query.Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	mem := a.Memory()
	if q != "" || scope == "all" {
		items, err := mem.SearchMemory(r.Context(), SearchMemoryParams{
			Query:   q,
			Cwd:     cwd,
			Scope:   scope,
			Kind:    query.Get("kind"),
			File:    query.Get("file"),
			Agent:   query.Get("agent"),
			Limit:   limit,
			explain: query.Get("explain") == "true",
		})
		if err != nil {
			http.Error(w, "无法检索 MCP 记忆", http.StatusInternalServerError)
			return
		}
		jsonReply(w, map[string]any{"items": items})
		return
	}
	ctxResult, err := mem.GetProjectContext(r.Context(), cwd, limit)
	if err != nil {
		http.Error(w, "无法读取项目 MCP 记忆", http.StatusInternalServerError)
		return
	}
	jsonReply(w, ctxResult)
}
