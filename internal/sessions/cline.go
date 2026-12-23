package sessions

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func addClineRoots(home string, config func(string) string, add func(string, string, bool)) {
	dir := filepath.Join(home, ".cline")
	if custom := config("CLINE_DIR"); filepath.IsAbs(custom) {
		dir = custom
	}
	data := filepath.Join(dir, "data")
	if custom := config("CLINE_DATA_DIR"); filepath.IsAbs(custom) {
		data = custom
	}
	add("cline", filepath.Join(data, "sessions"), false)
	if custom := config("CLINE_SESSION_DATA_DIR"); filepath.IsAbs(custom) {
		add("cline", custom, false)
	}
	for _, base := range []string{".config/Code/User", "AppData/Roaming/Code/User", "Library/Application Support/Code/User", ".vscode-server/data/User"} {
		storage := filepath.Join(home, filepath.FromSlash(base), "globalStorage")
		if _, err := os.Stat(storage); os.IsNotExist(err) {
			continue
		}
		add("cline-vscode", filepath.Join(storage, "saoudrizwan.claude-dev", "tasks"), false)
		add("roo", filepath.Join(storage, "rooveterinaryinc.roo-cline", "tasks"), false)
	}
}

// The CLI saves a message envelope. Extensions save a UI event list that also includes tool output.
func (src source) readTask(file *os.File) ([]record, error) {
	type event struct {
		Role, Type, Say, Ask, Text string
		Content, TS                json.RawMessage
	}
	var doc struct{ Messages []event }
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > 2*maxLineBytes {
		return nil, fmt.Errorf("task exceeds %d bytes", 2*maxLineBytes)
	}
	data, err := io.ReadAll(io.LimitReader(file, info.Size()))
	if err != nil {
		return nil, err
	}
	id := filepath.Base(filepath.Dir(src.path))
	header := record{kind: "session", id: id}
	if src.agent == "cline" {
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		if child := strings.TrimSuffix(filepath.Base(src.path), ".messages.json"); child != id {
			header.id, header.parent = id+"/"+child, id
		}
	} else if err := json.Unmarshal(data, &doc.Messages); err != nil {
		return nil, err
	}
	rows := []record{header}
	for i, event := range doc.Messages {
		var role, text string
		switch {
		case src.agent == "cline":
			role, text = event.Role, contentText(event.Content)
		case event.Type == "say" && (event.Say == "user_feedback" || i == 0 && event.Say == "text"):
			role, text = "user", event.Text
		case event.Type == "say" && (event.Say == "text" || event.Say == "completion_result"),
			event.Type == "ask" && event.Ask == "followup":
			role, text = "assistant", event.Text
		}
		row := record{kind: "message", at: parseTime(event.TS)}
		row.setMessage(role, text, "", i+1)
		if row.message.Line != 0 {
			rows = append(rows, row)
		}
	}
	if len(rows) == 1 {
		return nil, nil
	}
	return rows, nil
}

func (c *candidate) loadTaskMetadata() {
	s := &c.session
	dir := filepath.Dir(s.Path)
	name := "task_metadata.json"
	if s.Agent == "cline" {
		name = filepath.Base(dir) + ".json"
	}
	file, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return
	}
	defer file.Close()
	var meta struct {
		Cwd, Workspace string
		Metadata       struct{ Title string }
	}
	if json.NewDecoder(io.LimitReader(file, 1<<20)).Decode(&meta) == nil {
		s.Cwd = firstNonEmpty(meta.Cwd, meta.Workspace)
		if s.ParentID == "" {
			s.Title = firstNonEmpty(meta.Metadata.Title, s.Title)
		}
	}
}
