package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

type mcpConfigChange struct {
	path          string
	exists        bool
	before, after []byte
}

func readMCPConfig(path string) (mcpConfigChange, error) {
	file := mcpConfigChange{path: path}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return file, nil
	}
	if err != nil {
		return file, err
	}
	if !info.Mode().IsRegular() {
		return file, fmt.Errorf("无法直接修改符号链接或特殊文件：%s", path)
	}
	file.exists = true
	file.before, err = os.ReadFile(path)
	return file, err
}

func (file mcpConfigChange) save() error {
	if bytes.Equal(file.before, file.after) {
		return nil
	}
	if !file.exists {
		if err := os.MkdirAll(filepath.Dir(file.path), 0700); err != nil {
			return err
		}
	}
	current, err := readMCPConfig(file.path)
	if err != nil {
		return err
	}
	if current.exists != file.exists || !bytes.Equal(current.before, file.before) {
		return fmt.Errorf("配置已被其他程序修改，请刷新重试：%s", file.path)
	}
	return writeFileAtomic(file.path, file.after, 0600)
}

func saveMCPConfigs(config, hooks mcpConfigChange) error {
	if err := config.save(); err != nil {
		return err
	}
	if err := hooks.save(); err != nil {
		if bytes.Equal(config.before, config.after) {
			return err
		}
		var rollback error
		if config.exists {
			rollback = (mcpConfigChange{path: config.path, exists: true, before: config.after, after: config.before}).save()
		} else if current, e := readMCPConfig(config.path); e != nil || !bytes.Equal(current.before, config.after) {
			rollback = fmt.Errorf("文件已变化：%s", config.path)
		} else {
			rollback = os.Remove(config.path)
		}
		if rollback != nil {
			return errors.Join(err, fmt.Errorf("回滚 MCP 配置失败：%w", rollback))
		}
		return err
	}
	return nil
}

// Both clients support statusMessage. Only manage handlers bearing our exact marker.
const mcpHookMarker = "Knooo · 项目记忆"

func (spec mcpTargetSpec) hookHandler(exe string, args []string) (map[string]any, error) {
	handler := map[string]any{"type": "command", "statusMessage": mcpHookMarker, "timeout": json.Number("4")}
	params := []any{"hook", "--agent", spec.id}
	if len(args) == 3 && args[1] == "--data" {
		params = append(params, "--data", args[2])
	}
	path := strings.ReplaceAll(spec.hookPath, `\`, "/")
	for _, prefix := range []string{"//wsl.localhost/", "//wsl$/"} {
		if strings.HasPrefix(strings.ToLower(path), prefix) {
			distro, _, _ := strings.Cut(path[len(prefix):], "/")
			params = append(params, "--wsl", distro)
		}
	}
	if spec.id == "claude" {
		handler["command"], handler["args"] = exe, params
		return handler, nil
	}

	command := func(escape string) string {
		quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", escape) + "'" }
		line := quote(exe) + " hook --agent codex"
		for i := 3; i < len(params); i += 2 {
			line += " " + params[i].(string) + " " + quote(params[i+1].(string))
		}
		return line
	}
	handler["command"] = command(`'\''`)
	if isWindowsStylePath(exe) || strings.HasPrefix(exe, `\\`) {
		// Codex may use cmd.exe or PowerShell. Reject expansion in either outer shell.
		win := command("''")
		if strings.ContainsAny(win, "\x00\r\n\"%!$`‘’“”") {
			return nil, errors.New("Codex Windows 钩子路径包含不安全的命令字符")
		}
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		if strings.ContainsAny(root, " \t\r\n\"%!$`‘’“”'&|;<>()^") || !isWindowsStylePath(root) {
			return nil, errors.New("无法安全解析 Windows 系统目录")
		}
		handler["commandWindows"] = root + `\System32\WindowsPowerShell\v1.0\powershell.exe -NoProfile -NonInteractive -Command "& ` + win + `"`
	}
	return handler, nil
}

func (spec mcpTargetSpec) prepareHooks(exe string, args []string, enabled bool) (mcpConfigChange, string, error) {
	if spec.hookPath == "" {
		return mcpConfigChange{}, "", nil
	}
	file, err := readMCPConfig(spec.hookPath)
	if err != nil {
		return file, "", err
	}
	root, err := parseMCPJSON(file.before)
	if err != nil {
		return file, "", err
	}
	hooks, ok := root["hooks"].(map[string]any)
	if _, exists := root["hooks"]; exists && !ok {
		return file, "", errors.New("hooks 必须是 JSON 对象")
	}
	if hooks == nil {
		hooks = map[string]any{}
	}
	want, err := spec.hookHandler(exe, args)
	if err != nil && enabled {
		return file, "", err
	}
	// Removal only needs the marker, even if the current executable has moved.
	err = nil

	found, matched := 0, 0
	for _, event := range []string{"SessionStart", "Stop"} {
		groups, ok := hooks[event].([]any)
		if _, exists := hooks[event]; exists && !ok {
			return file, "", fmt.Errorf("hooks.%s 必须是数组", event)
		}
		kept := groups[:0]
		count := 0
		for _, g := range groups {
			group, _ := g.(map[string]any)
			items, ok := group["hooks"].([]any)
			if !ok {
				return file, "", fmt.Errorf("hooks.%s[].hooks 必须是数组", event)
			}
			others := items[:0]
			for _, item := range items {
				handler, _ := item.(map[string]any)
				if handler["type"] != "command" || handler["statusMessage"] != mcpHookMarker {
					others = append(others, item)
					continue
				}
				count++
				if count == 1 && group["matcher"] == nil && reflect.DeepEqual(handler, want) {
					matched++
				}
			}
			if len(others) > 0 || len(items) == 0 {
				group["hooks"] = others
				kept = append(kept, group)
			}
		}
		found += count
		if enabled {
			kept = append(kept, map[string]any{"hooks": []any{want}})
		}
		if len(kept) > 0 {
			hooks[event] = kept
		} else if count > 0 {
			delete(hooks, event)
		}
	}
	status := "outdated"
	if found == 0 {
		status = "missing"
	} else if found == 2 && matched == 2 {
		status = "configured"
	}
	file.after = file.before
	if (enabled && status != "configured") || (!enabled && found > 0) {
		if len(hooks) == 0 {
			delete(root, "hooks")
		} else {
			root["hooks"] = hooks
		}
		file.after, err = json.MarshalIndent(root, "", "  ")
		file.after = append(file.after, '\n')
	}
	return file, status, err
}
