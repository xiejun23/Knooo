package sessions

import (
	"encoding/json"
	"regexp"
	"strings"
)

var cursorQueries = regexp.MustCompile("(?s)<user_query>(.*?)</user_query>")

func parseCursor(line []byte, number int) (record, bool) {
	var event struct {
		ID, Cwd, Role string
		Timestamp     json.RawMessage
		Message       utterance
	}
	if json.Unmarshal(line, &event) != nil {
		return record{}, false
	}
	r := record{kind: "message", at: parseTime(event.Timestamp), cwd: event.Cwd}
	if r.at.IsZero() {
		r.at = parseTime(event.Message.Timestamp)
	}
	text := contentText(event.Message.Content)
	if event.Role == "user" {
		if _, info, ok := strings.Cut(text, "<user_info>"); ok {
			info, _, _ = strings.Cut(info, "</user_info>")
			if _, path, ok := strings.Cut(info, "Workspace Path:"); ok {
				path, _, _ = strings.Cut(path, "\n")
				r.cwd = firstNonEmpty(r.cwd, strings.TrimSpace(path))
			}
		}
		if queries := cursorQueries.FindAllStringSubmatch(text, -1); len(queries) != 0 {
			var parts []string
			for _, query := range queries {
				parts = append(parts, strings.TrimSpace(query[1]))
			}
			text = strings.Join(parts, "\n")
		} else if strings.HasPrefix(strings.TrimSpace(text), "<") {
			return record{kind: "context", cwd: r.cwd}, true
		}
	}
	r.setMessage(event.Role, text, event.ID, number)
	return r, true
}
