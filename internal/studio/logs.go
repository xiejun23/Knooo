package studio

import (
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

const (
	defaultLogPageSize = 20
	maxLogPageSize     = 200
)

type platformEvent struct {
	Title     string       `json:"title,omitempty"`
	Summary   string       `json:"summary,omitempty"`
	Attempts  []logAttempt `json:"attempts,omitempty"`
	ID        int64        `json:"id"`
	Time      string       `json:"time"`
	Area      string       `json:"area"`
	Level     string       `json:"level"`
	Action    string       `json:"action"`
	SessionID string       `json:"sessionId,omitempty"`
	Message   string       `json:"message,omitempty"`
	RetryAt   string       `json:"retryAt,omitempty"`
}

type platformLogCounts struct {
	All    int            `json:"all"`
	Levels map[string]int `json:"levels"`
	Areas  map[string]int `json:"areas"`
}

type platformLogsResponse struct {
	Events   []platformEvent   `json:"events"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"pageSize"`
	Counts   platformLogCounts `json:"counts"`
}

func (a *app) recordEvent(event platformEvent) {
	a.recordEventAt(time.Now(), event)
}

func (a *app) recordEventAt(at time.Time, event platformEvent) {
	_, err := a.db.Exec(`INSERT INTO platform_logs (time,area,level,action,session,message,retry_at)
 VALUES (?,?,?,?,?,?,?)`, at.UTC().Format("2006-01-02T15:04:05.000000000Z"), event.Area,
		event.Level, event.Action, event.SessionID, event.Message, event.RetryAt)
	if err != nil {
		log.Print("Knooo 无法保存平台日志")
	}
}

func parseLogBound(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, strings.TrimSpace(raw))
}

func parsePositiveInt(raw string, fallback int) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return 0, false
	}
	return value, true
}

func (a *app) platformLogs(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	area, level := query.Get("area"), query.Get("level")
	switch area {
	case "", "scan", "review", "model", "observer":
	default:
		http.Error(w, "无效的日志模块", http.StatusBadRequest)
		return
	}
	switch level {
	case "", "info", "warning", "error":
	default:
		http.Error(w, "无效的日志级别", http.StatusBadRequest)
		return
	}
	fromBound, err := parseLogBound(query.Get("from"))
	if err != nil {
		http.Error(w, "无效的开始时间", http.StatusBadRequest)
		return
	}
	toBound, err := parseLogBound(query.Get("to"))
	if err != nil {
		http.Error(w, "无效的结束时间", http.StatusBadRequest)
		return
	}
	page, ok := parsePositiveInt(query.Get("page"), 1)
	if !ok {
		http.Error(w, "无效的页码", http.StatusBadRequest)
		return
	}
	pageSize, ok := parsePositiveInt(query.Get("pageSize"), defaultLogPageSize)
	if !ok || pageSize > maxLogPageSize {
		http.Error(w, "无效的每页条数", http.StatusBadRequest)
		return
	}
	keyword := strings.ToLower(strings.TrimSpace(query.Get("q")))

	events, err := a.groupedPlatformLogs(r.Context())
	if err != nil {
		http.Error(w, "无法读取平台日志", http.StatusInternalServerError)
		return
	}
	counts := platformLogCounts{
		Levels: map[string]int{"error": 0, "warning": 0, "info": 0},
		Areas:  map[string]int{"review": 0, "scan": 0, "model": 0, "observer": 0},
	}
	matched := events[:0]
	for _, event := range events {
		if !fromBound.IsZero() || !toBound.IsZero() {
			at, err := time.Parse(time.RFC3339Nano, event.Time)
			if err != nil || at.Before(fromBound) || (!toBound.IsZero() && !at.Before(toBound)) {
				continue
			}
		}
		if !event.matchesKeyword(keyword) {
			continue
		}
		counts.All++
		areaMatch := area == "" || area == event.Area
		levelMatch := level == "" || level == event.Level
		if areaMatch {
			counts.Levels[event.Level]++
		}
		if levelMatch {
			counts.Areas[event.Area]++
		}
		if areaMatch && levelMatch {
			matched = append(matched, event)
		}
	}
	total := len(matched)
	page = min(page, max(1, (total+pageSize-1)/pageSize))
	offset := (page - 1) * pageSize
	events = matched[offset:min(offset+pageSize, total)]

	jsonReply(w, platformLogsResponse{
		Events:   events,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Counts:   counts,
	})
}

func safeLogURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return ""
	}
	clean := url.URL{
		Scheme: parsed.Scheme,
		Host:   parsed.Host,
	}
	return clean.String()
}

func modelPresetLabel(preset string) string {
	for _, item := range connectionPresets {
		if item.ID == preset {
			return item.Name
		}
	}
	return preset
}

func modelProtocolLabel(profile modelConnection, config distill.Config) string {
	switch config.Provider {
	case "gateway":
		return "本地网关 · Chat Completions"
	case "gateway-responses":
		return "本地网关 · Responses"
	case "gateway-anthropic":
		return "本地网关 · Anthropic Messages"
	case "gateway-gemini":
		return "本地网关 · Gemini API"
	case "openai":
		return "OpenAI Chat Completions"
	case "responses":
		return "OpenAI Responses"
	case "anthropic":
		return "Anthropic Messages"
	case "gemini":
		return "Google Gemini"
	case "compatible":
		return "OpenAI 兼容 Chat Completions"
	}
	if profile.Preset == "gateway" {
		if profile.GatewayAPI != "" && profile.GatewayAPI != "chat" {
			return "本地网关 · " + profile.GatewayAPI
		}
		return "本地网关 · Chat Completions"
	}
	return profile.APIProtocol
}

func formatDurationBrief(d time.Duration) string {
	if d < time.Millisecond {
		return "<1ms"
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

func formatModelIdentity(profile modelConnection, config distill.Config) string {
	name := strings.TrimSpace(profile.Name)
	preset := modelPresetLabel(profile.Preset)
	if name == "" {
		name = preset
	} else if preset != "" && preset != name {
		name = fmt.Sprintf("%s（%s）", name, preset)
	}
	parts := []string{}
	if name != "" {
		parts = append(parts, "连接："+name)
	}
	if proto := modelProtocolLabel(profile, config); proto != "" {
		parts = append(parts, "协议："+proto)
	}
	model := strings.TrimSpace(config.Model)
	if model == "" {
		model = strings.TrimSpace(profile.Model)
	}
	if model != "" {
		parts = append(parts, "模型："+model)
	}
	return strings.Join(parts, " · ")
}

func formatModelConnectionDetail(profile modelConnection, config distill.Config, hasKey bool, extras ...string) string {
	lines := []string{}
	if head := formatModelIdentity(profile, config); head != "" {
		lines = append(lines, head)
	}
	meta := []string{}
	base := safeLogURL(config.BaseURL)
	if base == "" {
		base = safeLogURL(profile.BaseURL)
	}
	if base != "" {
		meta = append(meta, "地址："+base)
	}
	if hasKey {
		meta = append(meta, "密钥：已配置")
	} else if profile.Preset == "gateway" || config.IsGateway() {
		meta = append(meta, "密钥：未配置（网关可选）")
	} else {
		meta = append(meta, "密钥：未配置")
	}
	if config.InputBudget > 0 || config.OutputBudget > 0 {
		meta = append(meta, fmt.Sprintf("预算：输入 %d / 输出 %d", config.InputBudget, config.OutputBudget))
	}
	if profile.Disabled {
		meta = append(meta, "状态：已停用")
	}
	if len(meta) > 0 {
		lines = append(lines, strings.Join(meta, " · "))
	}
	for _, extra := range extras {
		if strings.TrimSpace(extra) != "" {
			lines = append(lines, extra)
		}
	}
	return strings.Join(lines, "\n")
}

func formatModelConnectionChanges(previous, current modelConnection, keyUpdated, keyCleared bool) string {
	changes := []string{}
	if previous.Name != current.Name {
		changes = append(changes, fmt.Sprintf("名称（%s → %s）", previous.Name, current.Name))
	}
	if previous.Preset != current.Preset {
		changes = append(changes, fmt.Sprintf("服务商（%s → %s）", modelPresetLabel(previous.Preset), modelPresetLabel(current.Preset)))
	}
	if previous.APIProtocol != current.APIProtocol || previous.GatewayAPI != current.GatewayAPI {
		changes = append(changes, "接口协议")
	}
	if !maps.Equal(previous.OtherEndpoints, current.OtherEndpoints) {
		changes = append(changes, "其他 API 端点")
	}
	if previous.BaseURL != current.BaseURL {
		changes = append(changes, fmt.Sprintf("地址（%s → %s）", safeLogURL(previous.BaseURL), safeLogURL(current.BaseURL)))
	}
	if previous.Model != current.Model {
		oldModel := previous.Model
		if oldModel == "" {
			oldModel = "未设置"
		}
		newModel := current.Model
		if newModel == "" {
			newModel = "未设置"
		}
		changes = append(changes, fmt.Sprintf("默认模型（%s → %s）", oldModel, newModel))
	}
	if !slices.Equal(previous.SelectedModels, current.SelectedModels) {
		changes = append(changes, "已选模型")
	}
	if previous.InputBudget != current.InputBudget || previous.OutputBudget != current.OutputBudget {
		changes = append(changes, fmt.Sprintf("预算（%d/%d → %d/%d）", previous.InputBudget, previous.OutputBudget, current.InputBudget, current.OutputBudget))
	}
	if previous.Disabled != current.Disabled {
		if current.Disabled {
			changes = append(changes, "状态（启用 → 停用）")
		} else {
			changes = append(changes, "状态（停用 → 启用）")
		}
	}
	if keyCleared {
		changes = append(changes, "清除 API 密钥")
	} else if keyUpdated {
		changes = append(changes, "更新 API 密钥")
	}
	if len(changes) == 0 {
		return "操作：重新保存配置（参数未变化）"
	}
	return "变更项：" + strings.Join(changes, "、")
}

func formatAgentDisplayName(agent, variant string) string {
	if agent == "antigravity" {
		switch variant {
		case "cli":
			return "Antigravity CLI"
		case "app":
			return "Antigravity App"
		default:
			return "Antigravity"
		}
	}
	switch agent {
	case "codex":
		return "Codex"
	case "claude":
		return "Claude Code"
	case "pi":
		return "Pi"
	case "cursor":
		return "Cursor"
	case "kimi":
		return "Kimi Code"
	case "codebuddy":
		return "CodeBuddy"
	case "openclaw":
		return "OpenClaw"
	case "omp":
		return "oh-my-pi"
	case "droid":
		return "Factory Droid"
	case "qoder":
		return "Qoder"
	case "qoder-cn":
		return "Qoder CN"
	case "hermes":
		return "Hermes Agent"
	case "opencode":
		return "OpenCode"
	case "cline":
		return "Cline CLI"
	case "cline-vscode":
		return "Cline"
	case "roo":
		return "Roo Code"
	case "workbuddy":
		return "WorkBuddy"
	case "dsh":
		return "DeepSeek Harness"
	case "gemini":
		return "Gemini CLI"
	case "copilot":
		return "GitHub Copilot CLI"
	case "qwen":
		return "Qwen Code"
	default:
		return agent
	}
}

func formatScanEnvironment(env sessions.Environment) string {
	location := env.Platform
	switch env.Platform {
	case "windows":
		location = "Windows"
	case "linux":
		location = "Linux"
	case "darwin":
		location = "macOS"
	case "wsl":
		if env.WSL != "" {
			location = "WSL " + env.WSL
		} else {
			location = "WSL"
		}
	}
	state := env.State
	switch env.State {
	case "scanned":
		state = "已扫描"
	case "stopped":
		state = "已停止"
	case "unavailable":
		state = "不可访问"
	}
	if state != "" {
		return fmt.Sprintf("%s（%s）", location, state)
	}
	return location
}

func formatScanSummary(trigger string, records []sessions.Session, warnings []string, coverage sessions.ScanReport, added, updated, removed, customDirCount int, elapsed time.Duration) (string, string) {
	action := "扫描会话来源"
	switch trigger {
	case "startup":
		action = "初次扫描会话来源"
	case "manual":
		action = "手动刷新会话来源"
	case "sources":
		action = "更新扫描来源并重新扫描"
	case "auto":
		action = "增量扫描发现会话变更"
	}

	diffParts := []string{}
	if added > 0 {
		diffParts = append(diffParts, fmt.Sprintf("新增 %d 条", added))
	}
	if updated > 0 {
		diffParts = append(diffParts, fmt.Sprintf("更新 %d 条", updated))
	}
	if removed > 0 {
		diffParts = append(diffParts, fmt.Sprintf("移除 %d 条", removed))
	}
	summary := fmt.Sprintf("共发现 %d 条会话", len(records))
	if trigger != "startup" {
		if len(diffParts) > 0 {
			summary += "（" + strings.Join(diffParts, "，") + "）"
		} else {
			summary += "（无会话变更）"
		}
	}
	summary += fmt.Sprintf(" · 耗时 %s", formatDurationBrief(elapsed))
	if len(warnings) > 0 {
		summary += fmt.Sprintf(" · %d 条扫描提示", len(warnings))
	}

	lines := []string{summary}
	if coverage.DiscoveryTime > 0 {
		phases := []string{
			"发现来源 " + formatDurationBrief(coverage.DiscoveryTime),
			"刷新文件 " + formatDurationBrief(coverage.FileRefreshTime),
		}
		if coverage.CacheWriteTime > 0 {
			phases = append(phases, "写入缓存 "+formatDurationBrief(coverage.CacheWriteTime))
		}
		if coverage.MessageRevisionTime > 0 {
			phases = append(phases, "计算消息校验值 "+formatDurationBrief(coverage.MessageRevisionTime))
		}
		lines = append(lines, strings.Join(phases, " · "))
	}
	if trigger == "sources" {
		lines = append(lines, fmt.Sprintf("来源配置：已保存 %d 个自定义扫描目录", customDirCount))
	}

	if len(records) > 0 {
		agentCounts := map[string]int{}
		for _, item := range records {
			name := formatAgentDisplayName(item.Agent, item.AgentVariant)
			agentCounts[name]++
		}
		names := make([]string, 0, len(agentCounts))
		for name := range agentCounts {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool {
			if agentCounts[names[i]] != agentCounts[names[j]] {
				return agentCounts[names[i]] > agentCounts[names[j]]
			}
			return names[i] < names[j]
		})
		agentParts := make([]string, 0, len(names))
		for _, name := range names {
			agentParts = append(agentParts, fmt.Sprintf("%s %d 条", name, agentCounts[name]))
		}
		lines = append(lines, "Agent 分布："+strings.Join(agentParts, " · "))
	}

	if len(coverage.Environments) > 0 || len(coverage.Roots) > 0 {
		envParts := make([]string, 0, len(coverage.Environments))
		for _, env := range coverage.Environments {
			envParts = append(envParts, formatScanEnvironment(env))
		}
		envLine := ""
		if len(envParts) > 0 {
			envLine = "扫描环境：" + strings.Join(envParts, "、")
		}
		if len(coverage.Roots) > 0 {
			activeRoots := 0
			for _, root := range coverage.Roots {
				if root.Sessions > 0 {
					activeRoots++
				}
			}
			rootText := fmt.Sprintf("检查 %d 个来源目录（%d 个有会话）", len(coverage.Roots), activeRoots)
			if envLine != "" {
				envLine += " · " + rootText
			} else {
				envLine = "扫描范围：" + rootText
			}
		}
		if envLine != "" {
			lines = append(lines, envLine)
		}
	}

	if len(warnings) > 0 {
		limit := min(len(warnings), 5)
		warnLines := make([]string, 0, limit+2)
		warnLines = append(warnLines, fmt.Sprintf("扫描提示（%d 条）：", len(warnings)))
		for i := range limit {
			warnLines = append(warnLines, "- "+warnings[i])
		}
		if len(warnings) > limit {
			warnLines = append(warnLines, fmt.Sprintf("- 其余 %d 条提示请前往「会话」页查看扫描覆盖详情", len(warnings)-limit))
		}
		lines = append(lines, strings.Join(warnLines, "\n"))
	}

	return action, strings.Join(lines, "\n")
}
