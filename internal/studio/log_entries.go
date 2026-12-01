package studio

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xiejun23/Knooo/internal/distill"
)

type logAttempt struct {
	Number  int    `json:"number"`
	Time    string `json:"time"`
	Message string `json:"message"`
	RetryAt string `json:"retryAt,omitempty"`
}

// This suffix is part of the persisted log format, including pre-upgrade workspaces.
var reviewAttemptSuffix = regexp.MustCompile(`（已处理 ([0-9]+) 条消息，当前批次第 ([1-9][0-9]*) 次失败）$`)
var reviewLogWording = strings.NewReplacer(
	" 个问题：", " 个回顾事项：",
	"缺少用户消息依据", "模型没有引用用户发言，无法核对这个问题来自哪条消息",
	"缺少支持做法或结果的 Agent 回复依据", "模型写了做法或结果，却没有引用对应的 Agent 回复",
)

func (event *platformEvent) describe() (consumed string, attempt int) {
	first, _, multiline := strings.Cut(event.Message, "\n")
	if event.Area == "review" && event.Action == "回顾内容校验失败" {
		reason := strings.TrimPrefix(first, distill.ErrReviewResponse.Error()+"：")
		event.Title = "本批回顾未通过校验"
		if suffix := reviewAttemptSuffix.FindStringSubmatch(reason); suffix != nil {
			consumed = suffix[1]
			attempt, _ = strconv.Atoi(suffix[2])
			reason = strings.TrimSuffix(reason, suffix[0])
			if event.RetryAt == "" {
				event.Title = fmt.Sprintf("本批回顾尝试 %d 次后已停止自动重试", attempt)
			}
		}
		if event.RetryAt != "" {
			event.Level, event.Title = "warning", "本批回顾未通过，已安排自动重试"
		}
		event.Summary = reviewLogWording.Replace(reason)
		return consumed, attempt
	}
	if multiline {
		event.Summary = first
		if event.Area == "model" {
			for _, line := range strings.Split(event.Message, "\n") {
				if strings.HasPrefix(line, "原因：") || strings.HasPrefix(line, "结果：") {
					event.Summary = line
					break
				}
			}
		}
	}
	return "", 0
}

// Read the retained 1,000 rows once so a retry sequence has one position in every facet and page.
func (a *app) groupedPlatformLogs(ctx context.Context) ([]platformEvent, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT id,time,area,level,action,session,message,retry_at
 FROM platform_logs ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type retryGroup struct {
		index, previousAttempt int
		consumed               string
	}
	groups := make(map[string]retryGroup)
	events := []platformEvent{}
	for rows.Next() {
		var event platformEvent
		if err := rows.Scan(&event.ID, &event.Time, &event.Area, &event.Level, &event.Action, &event.SessionID, &event.Message, &event.RetryAt); err != nil {
			return nil, err
		}
		consumed, number := event.describe()
		if event.Area != "review" || event.SessionID == "" {
			events = append(events, event)
			continue
		}
		group, found := groups[event.SessionID]
		delete(groups, event.SessionID)
		index := len(events)
		if found && number == group.previousAttempt && consumed == group.consumed && event.RetryAt != "" {
			index = group.index
		} else {
			events = append(events, event)
		}
		if number > 0 {
			events[index].Attempts = append(events[index].Attempts, logAttempt{number, event.Time, event.Message, event.RetryAt})
			if number > 1 {
				groups[event.SessionID] = retryGroup{index, number - 1, consumed}
			}
		}
	}
	for i := range events {
		slices.Reverse(events[i].Attempts)
	}
	return events, rows.Err()
}

func (event platformEvent) matchesKeyword(keyword string) bool {
	if keyword == "" {
		return true
	}
	for _, text := range []string{event.Action, event.Title, event.Summary, event.Message, event.SessionID} {
		if strings.Contains(strings.ToLower(text), keyword) {
			return true
		}
	}
	for _, attempt := range event.Attempts {
		if strings.Contains(strings.ToLower(attempt.Message), keyword) {
			return true
		}
	}
	return false
}
