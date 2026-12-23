package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// MCPTarget describes one local AI agent client or profile that Knooo MCP can be installed into or removed from.
type MCPTarget struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Icon        string   `json:"icon,omitempty"`
	Environment string   `json:"environment,omitempty"`
	WSL         string   `json:"wsl,omitempty"`
	Format      string   `json:"format"`
	ConfigPath  string   `json:"configPath"`
	Detected    bool     `json:"detected"`
	Installed   bool     `json:"installed"`
	HookStatus  string   `json:"hookStatus,omitempty"`
	UpToDate    bool     `json:"upToDate"`
	Command     string   `json:"command,omitempty"`
	Args        []string `json:"args,omitempty"`
}

type mcpTargetSpec struct {
	id         string
	name       string
	icon       string
	format     string
	configPath string
	hookPath   string
	detectDirs []string
	withType   bool
}

func resolveMCPHome(home string) string {
	if strings.TrimSpace(home) != "" {
		return home
	}
	dir, _ := os.UserHomeDir()
	return dir
}

func mcpCommandArgs(dataDir string, demo bool) (string, []string) {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		exe = "knooo"
	}
	args := []string{"mcp"}
	if demo {
		args = append(args, "--demo")
	} else if dataDir != "" {
		if defaultDir, err := os.UserConfigDir(); err != nil || filepath.Clean(filepath.Join(defaultDir, "Knooo")) != filepath.Clean(dataDir) {
			args = append(args, "--data", dataDir)
		}
	}
	return exe, args
}

func mcpTargetSpecs(home string) []mcpTargetSpec {
	return mcpTargetSpecsForEnv(home, true)
}

func mcpTargetSpecsForEnv(home string, applyEnvOverrides bool) []mcpTargetSpec {
	home = resolveMCPHome(home)
	if home == "" {
		return nil
	}
	claudeDir := filepath.Join(home, ".claude")
	if applyEnvOverrides {
		if override := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); filepath.IsAbs(override) {
			claudeDir = override
		}
	}
	codexDir := filepath.Join(home, ".codex")
	if applyEnvOverrides {
		if override := strings.TrimSpace(os.Getenv("CODEX_HOME")); filepath.IsAbs(override) {
			codexDir = override
		}
	}
	dshDir := filepath.Join(home, ".dsh")
	if override := strings.TrimSpace(os.Getenv("DSH_HOME")); applyEnvOverrides && filepath.IsAbs(override) {
		dshDir = override
	}
	piDir := filepath.Join(home, ".pi", "agent")
	if applyEnvOverrides {
		if override := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_DIR")); filepath.IsAbs(override) {
			piDir = override
		}
	}
	geminiDir := filepath.Join(home, ".gemini")
	if applyEnvOverrides {
		if override := strings.TrimSpace(os.Getenv("GEMINI_CLI_HOME")); filepath.IsAbs(override) {
			geminiDir = filepath.Join(override, ".gemini")
		}
	}
	copilotDir := filepath.Join(home, ".copilot")
	if applyEnvOverrides {
		if override := strings.TrimSpace(os.Getenv("COPILOT_HOME")); filepath.IsAbs(override) {
			copilotDir = override
		}
	}
	qwenDir := filepath.Join(home, ".qwen")
	if applyEnvOverrides {
		if override := strings.TrimSpace(os.Getenv("QWEN_HOME")); filepath.IsAbs(override) {
			qwenDir = override
		}
	}
	cursorDir := filepath.Join(home, ".cursor")
	windsurfDir := filepath.Join(home, ".codeium", "windsurf")
	sharedMCPDir := filepath.Join(home, ".config", "mcp")
	hermesDir := filepath.Join(home, ".hermes")
	if dir := os.Getenv("HERMES_HOME"); applyEnvOverrides && filepath.IsAbs(dir) {
		hermesDir = dir
	}
	opencodeDir := filepath.Join(home, ".config", "opencode")
	openCodeDB := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if applyEnvOverrides {
		if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
			opencodeDir = filepath.Join(dir, "opencode")
		}
		if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
			openCodeDB = filepath.Join(dir, "opencode", "opencode.db")
		}
		if db := os.Getenv("OPENCODE_DB"); filepath.IsAbs(db) {
			openCodeDB = db
		}
	}
	antigravityDir := filepath.Join(home, ".gemini", "antigravity")
	agyCLI := filepath.Join(home, ".gemini", "antigravity-cli")
	agyConfig := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	if _, err := os.Stat(agyConfig); os.IsNotExist(err) {
		if _, cliErr := os.Stat(agyCLI); os.IsNotExist(cliErr) {
			agyConfig = filepath.Join(antigravityDir, "mcp_config.json")
		}
	}
	workbuddyDir := filepath.Join(home, ".workbuddy")
	if _, err := os.Stat(workbuddyDir); err != nil {
		if _, err2 := os.Stat(filepath.Join(home, ".workbuddy-ai")); err2 == nil {
			workbuddyDir = filepath.Join(home, ".workbuddy-ai")
		}
	}
	if applyEnvOverrides {
		if override := strings.TrimSpace(os.Getenv("WORKBUDDY_CONFIG_DIR")); filepath.IsAbs(override) {
			workbuddyDir = override
		}
	}

	specs := []mcpTargetSpec{
		{
			id:         "claude",
			name:       "Claude Code",
			icon:       "claude",
			format:     "json",
			configPath: filepath.Join(home, ".claude.json"),
			hookPath:   filepath.Join(claudeDir, "settings.json"),
			detectDirs: []string{filepath.Join(home, ".claude.json"), claudeDir},
			withType:   true,
		},
		{
			id:         "codex",
			name:       "Codex CLI",
			icon:       "codex",
			format:     "toml",
			configPath: filepath.Join(codexDir, "config.toml"),
			hookPath:   filepath.Join(codexDir, "hooks.json"),
			detectDirs: []string{codexDir},
		},
		{
			id:         "dsh",
			name:       "DeepSeek Harness",
			icon:       "dsh",
			format:     "dsh-yaml",
			configPath: filepath.Join(dshDir, "cordis.patch.yml"),
			detectDirs: []string{dshDir},
		},
		{
			id:         "pi",
			name:       "Pi",
			icon:       "pi",
			format:     "json",
			configPath: filepath.Join(piDir, "mcp.json"),
			detectDirs: []string{filepath.Join(piDir, "mcp.json"), piDir},
		},
		{
			id:         "antigravity",
			name:       "Antigravity",
			icon:       "antigravity",
			format:     "json",
			configPath: agyConfig,
			detectDirs: []string{antigravityDir, agyCLI, agyConfig},
		},
		{
			id:         "gemini",
			name:       "Gemini CLI",
			icon:       "gemini",
			format:     "json",
			configPath: filepath.Join(geminiDir, "settings.json"),
			detectDirs: []string{filepath.Join(geminiDir, "settings.json"), filepath.Join(geminiDir, "tmp"), filepath.Join(geminiDir, "oauth_creds.json")},
		},
		{
			id:         "copilot",
			name:       "GitHub Copilot CLI",
			icon:       "copilot",
			format:     "json",
			configPath: filepath.Join(copilotDir, "mcp-config.json"),
			detectDirs: []string{copilotDir},
		},
		{
			id:         "qwen",
			name:       "Qwen Code",
			icon:       "qwen",
			format:     "json",
			configPath: filepath.Join(qwenDir, "settings.json"),
			detectDirs: []string{qwenDir},
		},
		{
			id:         "cursor",
			name:       "Cursor",
			icon:       "cursor",
			format:     "json",
			configPath: filepath.Join(cursorDir, "mcp.json"),
			detectDirs: []string{cursorDir},
		},
		{
			id:         "windsurf",
			name:       "Windsurf",
			icon:       "windsurf",
			format:     "json",
			configPath: filepath.Join(windsurfDir, "mcp_config.json"),
			detectDirs: []string{windsurfDir},
		},
		{
			id:         "workbuddy",
			name:       "WorkBuddy",
			icon:       "workbuddy",
			format:     "json",
			configPath: filepath.Join(workbuddyDir, "mcp.json"),
			detectDirs: []string{workbuddyDir},
		},
		{
			id:         "hermes",
			name:       "Hermes Agent",
			icon:       "hermes",
			format:     "yaml",
			configPath: filepath.Join(hermesDir, "config.yaml"),
			detectDirs: []string{hermesDir},
		},
		{
			id:         "opencode",
			name:       "OpenCode",
			icon:       "opencode",
			format:     "opencode-json",
			configPath: filepath.Join(opencodeDir, "opencode.json"),
			detectDirs: []string{opencodeDir, openCodeDB},
		},
		{
			id:         "mcp-shared",
			name:       "共享 MCP (~/.config/mcp)",
			icon:       "mcp-shared",
			format:     "json",
			configPath: filepath.Join(sharedMCPDir, "mcp.json"),
			detectDirs: []string{filepath.Join(sharedMCPDir, "mcp.json"), sharedMCPDir},
		},
	}

	canonicalConfigPath := func(p string) string {
		cleaned := filepath.Clean(p)
		if resolved, err := filepath.EvalSymlinks(cleaned); err == nil && resolved != "" {
			return filepath.Clean(resolved)
		}
		return cleaned
	}
	seenPaths := make(map[string]bool, len(specs))
	for _, spec := range specs {
		seenPaths[canonicalConfigPath(spec.configPath)] = true
	}
	for _, spec := range additionalMCPClients(home, applyEnvOverrides) {
		// WorkBuddy also exports CODEBUDDY_CONFIG_DIR for its embedded client.
		if spec.id == "codebuddy" && canonicalConfigPath(spec.detectDirs[0]) == canonicalConfigPath(workbuddyDir) {
			continue
		}
		canonical := canonicalConfigPath(spec.configPath)
		if !seenPaths[canonical] {
			seenPaths[canonical] = true
			specs = append(specs, spec)
		}
	}
	if entries, err := os.ReadDir(home); err == nil {
		var extraProfiles []mcpTargetSpec
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			switch {
			case strings.HasPrefix(name, ".codex-") && name != ".codex-profiles":
				profileDir := filepath.Join(home, name)
				cfgPath := filepath.Join(profileDir, "config.toml")
				canon := canonicalConfigPath(cfgPath)
				if seenPaths[canon] {
					continue
				}
				if _, err := os.Stat(cfgPath); err != nil {
					if _, sessErr := os.Stat(filepath.Join(profileDir, "sessions")); sessErr != nil {
						continue
					}
				}
				seenPaths[canon] = true
				label := strings.TrimPrefix(name, ".codex-")
				extraProfiles = append(extraProfiles, mcpTargetSpec{
					id:         "codex:" + label,
					name:       "Codex · " + label,
					icon:       "codex",
					format:     "toml",
					configPath: cfgPath,
					detectDirs: []string{profileDir},
				})
			case strings.HasPrefix(name, ".claude-") && name != ".claude-mem":
				profileDir := filepath.Join(home, name)
				cfgPath := filepath.Join(profileDir, ".claude.json")
				canon := canonicalConfigPath(cfgPath)
				if seenPaths[canon] {
					continue
				}
				if _, err := os.Stat(cfgPath); err != nil {
					if _, sessErr := os.Stat(filepath.Join(profileDir, "projects")); sessErr != nil {
						continue
					}
				}
				seenPaths[canon] = true
				label := strings.TrimPrefix(name, ".claude-")
				extraProfiles = append(extraProfiles, mcpTargetSpec{
					id:         "claude:" + label,
					name:       "Claude · " + label,
					icon:       "claude",
					format:     "json",
					configPath: cfgPath,
					detectDirs: []string{profileDir},
					withType:   true,
				})
			}
		}
		slices.SortFunc(extraProfiles, func(a, b mcpTargetSpec) int {
			return strings.Compare(a.id, b.id)
		})
		specs = append(specs, extraProfiles...)
	}

	return specs
}

func additionalMCPClients(home string, applyEnvOverrides bool) []mcpTargetSpec {
	path := func(key, fallback string) string {
		if v := strings.TrimSpace(os.Getenv(key)); applyEnvOverrides && filepath.IsAbs(v) {
			return v
		}
		return fallback
	}
	firstExisting := func(paths ...string) string {
		for _, p := range paths {
			if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
				return p
			}
		}
		return paths[0]
	}
	kimi := path("KIMI_CODE_HOME", "")
	if kimi == "" {
		kimi = firstExisting(filepath.Join(home, ".kimi-code"), path("KIMI_SHARE_DIR", filepath.Join(home, ".kimi")))
	}
	buddy := path("CODEBUDDY_CONFIG_DIR", filepath.Join(home, ".codebuddy"))
	buddyPath := firstExisting(filepath.Join(buddy, ".mcp.json"), filepath.Join(buddy, "mcp.json"),
		filepath.Join(path("CODEBUDDY_CONFIG_DIR", home), ".codebuddy.json"))
	cline := path("CLINE_DIR", filepath.Join(home, ".cline"))
	clineData := path("CLINE_DATA_DIR", filepath.Join(cline, "data"))
	clinePath := path("CLINE_MCP_SETTINGS_PATH", filepath.Join(clineData, "settings", "cline_mcp_settings.json"))

	// A custom home or WSL distro has its own desktop settings, independent of the host.
	config := filepath.Join(home, ".config")
	roaming := filepath.Join(home, "AppData", "Roaming")
	support := filepath.Join(home, "Library", "Application Support")
	desktop := config
	zed := filepath.Join(config, "zed")
	switch {
	case !applyEnvOverrides:
		desktop = firstExisting(roaming, support, config)
		if desktop == roaming {
			zed = filepath.Join(roaming, "Zed")
		}
	case runtime.GOOS == "windows":
		desktop = path("APPDATA", roaming)
		zed = filepath.Join(desktop, "Zed")
	case runtime.GOOS == "darwin":
		desktop = support
	default:
		desktop = path("XDG_CONFIG_HOME", config)
		zed = filepath.Join(desktop, "zed")
	}
	code := filepath.Join(desktop, "Code", "User")
	extensions := filepath.Join(code, "globalStorage")
	client := func(id, name, dir, file string) mcpTargetSpec {
		return mcpTargetSpec{id: id, name: name, icon: id, format: "json", configPath: filepath.Join(dir, file), detectDirs: []string{dir}}
	}
	droid := client("droid", "Factory Droid", filepath.Join(path("FACTORY_HOME_OVERRIDE", home), ".factory"), "mcp.json")
	droid.withType = true
	traeCN := client("trae-cn", "TRAE CN", filepath.Join(desktop, "Trae CN", "User"), "mcp.json")
	traeCN.icon = "trae"
	qoderCN := client("qoder-cn", "Qoder CN", path("QODERCN_CONFIG_DIR", filepath.Join(home, ".qoder-cn")), "settings.json")
	qoderCN.icon = "qoder"
	clineVSCode := client("cline-vscode", "Cline (VS Code)", filepath.Join(extensions, "saoudrizwan.claude-dev"), "settings/cline_mcp_settings.json")
	clineVSCode.icon = "cline"
	// VS Code's Local harness uses the profile mcp.json. Copilot uses its own target.
	vscode := client("vscode", "VS Code (Local)", code, "mcp.json")
	vscode.detectDirs = []string{vscode.configPath}
	vscode.withType = true
	return []mcpTargetSpec{
		client("kimi", "Kimi Code", kimi, "mcp.json"),
		client("omp", "oh-my-pi", filepath.Join(home, ".omp", "agent"), "mcp.json"),
		client("openclaw", "OpenClaw", path("OPENCLAW_STATE_DIR", filepath.Join(home, ".openclaw")), "openclaw.json"),
		{id: "codebuddy", name: "CodeBuddy Code", icon: "codebuddy", format: "json", configPath: buddyPath, detectDirs: []string{buddy, buddyPath}, withType: true},
		droid,
		client("kiro", "Kiro", filepath.Join(home, ".kiro", "settings"), "mcp.json"),
		client("qoder", "Qoder", path("QODER_CONFIG_DIR", filepath.Join(home, ".qoder")), "settings.json"),
		qoderCN,
		{id: "cline", name: "Cline CLI", icon: "cline", format: "json", configPath: clinePath, detectDirs: []string{clineData, clinePath}, withType: true},
		client("trae", "TRAE", filepath.Join(desktop, "Trae", "User"), "mcp.json"),
		traeCN,
		client("claude-desktop", "Claude Desktop", filepath.Join(desktop, "Claude"), "claude_desktop_config.json"),
		vscode,
		clineVSCode,
		client("roo", "Roo Code", filepath.Join(extensions, "rooveterinaryinc.roo-cline"), "settings/mcp_settings.json"),
		client("zed", "Zed", zed, "settings.json"),
	}
}

func discoverMCPTargets(home, exe string, args []string) []MCPTarget {
	return discoverMCPTargetsForEnv(home, exe, args, true)
}

func discoverMCPTargetsForEnv(home, exe string, args []string, applyEnvOverrides bool) []MCPTarget {
	specs := mcpTargetSpecsForEnv(home, applyEnvOverrides)
	out := make([]MCPTarget, 0, len(specs))
	for _, spec := range specs {
		if target := inspectMCPTarget(spec, exe, args); target.Detected {
			out = append(out, target)
		}
	}
	return out
}

func windowsPathToWSL(p string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	if len(cleaned) >= 3 && cleaned[1] == ':' && cleaned[2] == '/' {
		drive := cleaned[0]
		if (drive >= 'A' && drive <= 'Z') || (drive >= 'a' && drive <= 'z') {
			return "/mnt/" + strings.ToLower(string(drive)) + cleaned[2:]
		}
	}
	return p
}

func inspectMCPTarget(spec mcpTargetSpec, wantExe string, wantArgs []string) MCPTarget {
	target := MCPTarget{
		ID:         spec.id,
		Name:       spec.name,
		Icon:       spec.icon,
		Format:     spec.format,
		ConfigPath: spec.configPath,
	}
	for _, p := range spec.detectDirs {
		if _, err := os.Stat(p); err == nil {
			target.Detected = true
			break
		}
	}
	if spec.hookPath != "" {
		_, status, err := spec.prepareHooks(wantExe, wantArgs, false)
		if err != nil {
			status = "unavailable"
		}
		target.HookStatus = status
	}
	raw, err := os.ReadFile(spec.configPath)
	if err != nil {
		return target
	}
	var cmd string
	var args []string
	var installed bool
	switch spec.format {
	case "dsh-yaml":
		if patch, err := parseDSHPatch(raw); err == nil && patch.config != nil {
			cmd, args, installed = patch.server.Command, patch.server.Args, true
		}
	case "toml":
		cmd, args, installed = readTOMLMCPServer(string(raw), "knooo")
	case "yaml":
		cmd, args, installed = readYAMLMCPServer(string(raw), "knooo")
	default:
		cmd, args, installed = readJSONMCPServer(raw, "knooo", spec)
	}
	target.Installed = installed
	target.Command = cmd
	target.Args = args
	if installed {
		target.Detected = true
		target.UpToDate = sameMCPCommand(cmd, args, wantExe, wantArgs)
	}
	return target
}

func sameMCPCommand(cmd string, args []string, wantExe string, wantArgs []string) bool {
	if filepath.Clean(cmd) != filepath.Clean(wantExe) && cmd != wantExe {
		return false
	}
	return slices.Equal(args, wantArgs)
}

func setMCPTargetEnabled(home, targetID, exe string, args []string, enabled bool) (MCPTarget, error) {
	return setMCPTargetEnabledForEnv(home, targetID, exe, args, enabled, true)
}

func setMCPTargetEnabledForEnv(home, targetID, exe string, args []string, enabled, applyEnvOverrides bool) (MCPTarget, error) {
	specs := mcpTargetSpecsForEnv(home, applyEnvOverrides)
	var chosen *mcpTargetSpec
	for i := range specs {
		if specs[i].id == targetID {
			chosen = &specs[i]
			break
		}
	}
	if chosen == nil {
		return MCPTarget{}, fmt.Errorf("未知的 Agent 客户端 %q", targetID)
	}

	config, err := readMCPConfig(chosen.configPath)
	if err != nil {
		return MCPTarget{}, err
	}
	current := inspectMCPTarget(*chosen, exe, args)
	if enabled && !config.exists && !current.Detected {
		return MCPTarget{}, fmt.Errorf("未检测到 %s，请刷新客户端列表", chosen.name)
	}
	hooks, _, err := chosen.prepareHooks(exe, args, enabled)
	if err != nil {
		return MCPTarget{}, fmt.Errorf("%s：%w", chosen.hookPath, err)
	}

	raw := config.before
	switch {
	case !enabled && (!config.exists || chosen.hookPath != "" && !current.Installed):
		// A user may already have removed the server, leaving only the hooks.
		config.after = raw
	case chosen.hookPath != "" && enabled && current.UpToDate:
		// A hook-only upgrade must preserve existing MCP options and comments.
		config.after = raw
	case chosen.format == "dsh-yaml":
		config.after, err = writeDSHMCPServer(raw, exe, args, enabled)
	case chosen.format == "toml":
		config.after = writeTOMLMCPServer(string(raw), "knooo", exe, args, enabled)
	case chosen.format == "yaml":
		config.after = writeYAMLMCPServer(string(raw), "knooo", exe, args, enabled)
	default:
		config.after, err = writeJSONMCPServer(raw, "knooo", exe, args, *chosen, enabled)
	}
	if err != nil {
		return MCPTarget{}, err
	}
	if err := saveMCPConfigs(config, hooks); err != nil {
		return MCPTarget{}, err
	}
	return inspectMCPTarget(*chosen, exe, args), nil
}

func (spec mcpTargetSpec) serverKey() string {
	switch spec.id {
	case "vscode", "openclaw":
		return "servers"
	case "opencode":
		return "mcp"
	case "zed":
		return "context_servers"
	default:
		return "mcpServers"
	}
}

func readJSONMCPServer(raw []byte, name string, spec mcpTargetSpec) (string, []string, bool) {
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return "", nil, false
	}
	if spec.id == "openclaw" {
		root, _ = root["mcp"].(map[string]any)
	}
	servers, _ := root[spec.serverKey()].(map[string]any)
	entry, _ := servers[name].(map[string]any)
	if entry["disabled"] == true || entry["enabled"] == false {
		return "", nil, false
	}
	if transport, ok := entry["transport"].(map[string]any); spec.id == "cline" && ok {
		entry = transport
	}
	if spec.id == "opencode" {
		parts, _ := entry["command"].([]any)
		var command []string
		for _, part := range parts {
			word, ok := part.(string)
			if !ok {
				return "", nil, false
			}
			command = append(command, word)
		}
		if len(command) == 0 {
			return "", nil, false
		}
		return command[0], command[1:], command[0] != ""
	}
	cmd, _ := entry["command"].(string)
	var args []string
	if rawArgs, ok := entry["args"].([]any); ok {
		for _, item := range rawArgs {
			if s, ok := item.(string); ok {
				args = append(args, s)
			}
		}
	}
	return cmd, args, cmd != ""
}

func parseMCPJSON(raw []byte) (map[string]any, error) {
	root := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if !json.Valid(raw) || decoder.Decode(&root) != nil || root == nil {
			return nil, errors.New("配置文件必须是有效的 JSON 对象")
		}
	}
	return root, nil
}

func writeJSONMCPServer(raw []byte, name, exe string, args []string, spec mcpTargetSpec, enabled bool) ([]byte, error) {
	root, err := parseMCPJSON(raw)
	if err != nil {
		return nil, err
	}
	doc := root
	if spec.id == "openclaw" {
		if _, ok := root["mcp"]; !ok {
			root["mcp"] = map[string]any{}
		}
		nested, ok := root["mcp"].(map[string]any)
		if !ok {
			return nil, errors.New("mcp 必须是 JSON 对象")
		}
		root = nested
	}
	key := spec.serverKey()
	servers, ok := root[key].(map[string]any)
	if _, exists := root[key]; exists && !ok {
		return nil, fmt.Errorf("%s 必须是 JSON 对象", key)
	}
	entry, ok := servers[name].(map[string]any)
	if _, exists := servers[name]; exists && !ok {
		return nil, fmt.Errorf("%s.%s 必须是 JSON 对象", key, name)
	}
	if entry == nil {
		if !enabled {
			return raw, nil
		}
		entry = map[string]any{}
	}
	local := entry
	if spec.id == "cline" {
		if nested, exists := entry["transport"]; exists {
			local, ok = nested.(map[string]any)
			if !ok {
				return nil, errors.New("Cline transport 必须是 JSON 对象")
			}
		} else if len(entry) == 0 {
			local = map[string]any{}
			entry["transport"] = local
		}
	}
	if local["url"] != nil || local["httpUrl"] != nil {
		return nil, fmt.Errorf("%s.%s 已由远程服务占用", key, name)
	}
	if enabled {
		if servers == nil {
			servers = map[string]any{}
		}
		if spec.id == "opencode" {
			local["type"], local["command"], local["enabled"] = "local", append([]string{exe}, args...), true
		} else {
			local["command"], local["args"] = exe, args
		}
		if spec.withType {
			local["type"] = "stdio"
		}
		if entry["disabled"] == true {
			entry["disabled"] = false
		}
		if entry["enabled"] == false {
			entry["enabled"] = true
		}
		servers[name] = entry
		root[key] = servers
	} else {
		delete(servers, name)
		if len(servers) == 0 {
			delete(root, key)
		}
	}
	if spec.id == "openclaw" && len(root) == 0 {
		delete(doc, "mcp")
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func readTOMLMCPServer(content, name string) (string, []string, bool) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	inSection := false
	var cmd string
	var args []string
	disabled := false
	found := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inSection = isTOMLMCPHeader(trimmed, name)
			if inSection {
				found = true
			}
			continue
		}
		if !inSection || trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		switch key {
		case "command":
			if unq, err := strconv.Unquote(val); err == nil {
				cmd = unq
			}
		case "args":
			_ = json.Unmarshal([]byte(val), &args)
		case "enabled":
			if val == "false" {
				disabled = true
			}
		}
	}
	return cmd, args, found && !disabled && cmd != ""
}

func writeTOMLMCPServer(content, name, exe string, args []string, enabled bool) []byte {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var out []string
	skipping := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if isTOMLMCPHeader(trimmed, name) || isTOMLMCPSubHeader(trimmed, name) {
				skipping = true
				continue
			}
			skipping = false
		}
		if skipping {
			continue
		}
		out = append(out, line)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}

	if enabled {
		var quotedArgs []string
		for _, a := range args {
			quotedArgs = append(quotedArgs, strconv.Quote(a))
		}
		block := []string{
			fmt.Sprintf("[mcp_servers.%s]", name),
			fmt.Sprintf("command = %s", strconv.Quote(exe)),
			fmt.Sprintf("args = [%s]", strings.Join(quotedArgs, ", ")),
		}
		// Insert before [projects.*] if present, otherwise append at end.
		insertAt := len(out)
		for i, line := range out {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "[projects.") {
				insertAt = i
				break
			}
		}
		var merged []string
		merged = append(merged, out[:insertAt]...)
		if len(merged) > 0 && strings.TrimSpace(merged[len(merged)-1]) != "" {
			merged = append(merged, "")
		}
		merged = append(merged, block...)
		if insertAt < len(out) {
			merged = append(merged, "")
			merged = append(merged, out[insertAt:]...)
		}
		out = merged
	}
	if len(out) == 0 {
		return []byte{}
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

func isTOMLMCPHeader(trimmed, name string) bool {
	return trimmed == fmt.Sprintf("[mcp_servers.%s]", name) ||
		trimmed == fmt.Sprintf(`[mcp_servers."%s"]`, name)
}

func isTOMLMCPSubHeader(trimmed, name string) bool {
	return strings.HasPrefix(trimmed, fmt.Sprintf("[mcp_servers.%s.", name)) ||
		strings.HasPrefix(trimmed, fmt.Sprintf(`[mcp_servers."%s".`, name))
}

func readYAMLMCPServer(content, name string) (string, []string, bool) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	inServers := false
	inTarget := false
	inArgs := false
	targetIndent := -1
	var cmd string
	var args []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			if strings.HasPrefix(trimmed, "mcp_servers:") {
				inServers = true
				inTarget = false
				inArgs = false
				continue
			}
			inServers = false
			inTarget = false
			inArgs = false
			continue
		}
		if !inServers {
			continue
		}
		if targetIndent >= 0 && indent <= targetIndent {
			inTarget = false
			inArgs = false
		}
		if !inTarget {
			if trimmed == name+":" || trimmed == `"`+name+`":` || trimmed == `'`+name+`':` {
				inTarget = true
				targetIndent = indent
				inArgs = false
			}
			continue
		}
		if inArgs && strings.HasPrefix(trimmed, "- ") {
			args = append(args, unquoteYAMLValue(strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))))
			continue
		}
		inArgs = false
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		switch key {
		case "command":
			cmd = unquoteYAMLValue(val)
		case "args":
			if val == "" {
				inArgs = true
			} else if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
				_ = json.Unmarshal([]byte(val), &args)
			}
		}
	}
	return cmd, args, cmd != ""
}

func writeYAMLMCPServer(content, name, exe string, args []string, enabled bool) []byte {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	sectionStart, sectionEnd := -1, -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			if sectionStart >= 0 {
				sectionEnd = i
				break
			}
			if strings.HasPrefix(trimmed, "mcp_servers:") {
				sectionStart = i
			}
		}
	}
	if sectionStart >= 0 && sectionEnd < 0 {
		sectionEnd = len(lines)
	}

	buildEntry := func() []string {
		out := []string{
			"  " + name + ":",
			"    command: " + quoteYAMLValue(exe),
			"    args:",
		}
		for _, a := range args {
			out = append(out, "    - "+quoteYAMLValue(a))
		}
		return out
	}

	if sectionStart < 0 {
		if !enabled {
			return []byte(normalized)
		}
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
		lines = append(lines, "mcp_servers:")
		lines = append(lines, buildEntry()...)
		return []byte(strings.Join(lines, "\n") + "\n")
	}

	// Filter existing `name:` block inside mcp_servers section.
	var body []string
	skipIndent := -1
	for i := sectionStart + 1; i < sectionEnd; i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			if skipIndent < 0 {
				body = append(body, line)
			}
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if skipIndent >= 0 {
			if indent > skipIndent {
				continue
			}
			skipIndent = -1
		}
		if trimmed == name+":" || trimmed == `"`+name+`":` || trimmed == `'`+name+`':` {
			skipIndent = indent
			continue
		}
		body = append(body, line)
	}
	for len(body) > 0 && strings.TrimSpace(body[len(body)-1]) == "" {
		body = body[:len(body)-1]
	}

	var sectionLines []string
	if enabled {
		sectionLines = append(sectionLines, "mcp_servers:")
		sectionLines = append(sectionLines, buildEntry()...)
		sectionLines = append(sectionLines, body...)
	} else if len(body) == 0 {
		sectionLines = []string{"mcp_servers: {}"}
	} else {
		sectionLines = append([]string{"mcp_servers:"}, body...)
	}

	var result []string
	result = append(result, lines[:sectionStart]...)
	result = append(result, sectionLines...)
	result = append(result, lines[sectionEnd:]...)
	for len(result) > 0 && strings.TrimSpace(result[len(result)-1]) == "" {
		result = result[:len(result)-1]
	}
	return []byte(strings.Join(result, "\n") + "\n")
}

func quoteYAMLValue(v string) string {
	return strconv.Quote(v)
}

func unquoteYAMLValue(v string) string {
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			if unq, err := strconv.Unquote(v); err == nil {
				return unq
			}
			return v[1 : len(v)-1]
		}
	}
	return v
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	mode := perm
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".knooo-mcp-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
