package sessions

import (
	"bufio"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func visiblePrompt(text string) bool {
	return !strings.HasPrefix(strings.TrimSpace(text), "<system-reminder>")
}

func parseKimi(line []byte, number int) (record, bool) {
	var event struct {
		utterance
		Type        string
		Time, Input json.RawMessage
		Origin      struct{ Kind string }
		Event       struct {
			Type string
			Part struct{ Type, Text string }
		}
		Message utterance
	}
	if json.Unmarshal(line, &event) != nil {
		return record{}, false
	}
	r := record{kind: "message", at: parseTime(event.Time)}
	var role, text string
	switch event.Type {
	case "turn.prompt", "turn.steer":
		if event.Origin.Kind == "user" {
			role, text = "user", contentText(event.Input)
		}
	case "context.append_loop_event":
		if event.Event.Type == "content.part" && event.Event.Part.Type == "text" {
			role, text = "assistant", event.Event.Part.Text
		}
	case "context.append_message":
		// Timed records repeat the prompt and loop events. Migrated turns have no time.
		if r.at.IsZero() {
			role, text = event.Message.Role, filteredContentText(event.Message.Content, visiblePrompt)
		}
	case "":
		// Python Kimi CLI keeps one message per line in context.jsonl.
		role, text, r.at = event.Role, filteredContentText(event.Content, visiblePrompt), parseTime(event.Timestamp)
	default:
		return record{}, true
	}
	r.setMessage(role, text, "", number)
	return r, true
}

func kimiSessionDir(path string) string {
	dir := filepath.Dir(path)
	if filepath.Base(path) == "wire.jsonl" {
		return filepath.Dir(filepath.Dir(dir))
	}
	return dir
}

type kimiState struct {
	Cwd, WorkDir, Title, CustomTitle, ForkedFrom string
	CreatedAt, UpdatedAt                         json.RawMessage
}

func readKimiState(path string) kimiState {
	file, err := os.Open(filepath.Join(kimiSessionDir(path), "state.json"))
	if err != nil {
		return kimiState{}
	}
	defer file.Close()
	var state kimiState
	if json.NewDecoder(io.LimitReader(file, 1<<20)).Decode(&state) != nil {
		return kimiState{}
	}
	return state
}

func (c *candidate) loadKimiState() {
	s := &c.session
	state := readKimiState(s.Path)
	s.Title = firstNonEmpty(state.Title, state.CustomTitle, s.Title)
	s.Cwd = firstNonEmpty(state.Cwd, state.WorkDir, s.Cwd)
	if state.ForkedFrom != "" {
		s.ParentID = "kimi:" + state.ForkedFrom
	}
	if at := parseTime(state.CreatedAt); !at.IsZero() {
		s.Start = formatTime(at)
	}
	if at := parseTime(state.UpdatedAt); at.After(c.updated) {
		c.updated, s.Updated = at, formatTime(at)
	}
}

// Kimi Code indexes session IDs, while the Python CLI names project folders by MD5.
func kimiProjectPaths(root string) map[string]string {
	home := filepath.Dir(root)
	paths := make(map[string]string)
	if file, err := os.Open(filepath.Join(home, "session_index.jsonl")); err == nil {
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			var row struct{ SessionID, WorkDir string }
			if json.Unmarshal(scanner.Bytes(), &row) == nil && row.SessionID != "" && row.WorkDir != "" {
				paths[row.SessionID] = row.WorkDir
			}
		}
	}
	if file, err := os.Open(filepath.Join(home, "kimi.json")); err == nil {
		defer file.Close()
		var metadata struct {
			Dirs []struct{ Path string } `json:"work_dirs"`
		}
		if json.NewDecoder(io.LimitReader(file, 4<<20)).Decode(&metadata) == nil {
			for _, dir := range metadata.Dirs {
				paths[fmt.Sprintf("%x", md5.Sum([]byte(dir.Path)))] = dir.Path
			}
		}
	}
	return paths
}
