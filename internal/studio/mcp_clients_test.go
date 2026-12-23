package studio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiejun23/Knooo/internal/sessions"
)

func TestMCPTargetInstallAndTogglePreservesExistingConfigs(t *testing.T) {
	isolateSessionEnvironment(t)
	home := t.TempDir()
	data := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	// 1. Seed existing Claude Code config (~/.claude.json) with another MCP server & unrelated fields.
	claudeCfg := `{
  "oauthAccount": {"email": "dev@example.com"},
  "mcpServers": {
    "dbx": {"type": "stdio", "command": "/usr/local/bin/dbx", "args": []}
  }
}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(claudeCfg), 0600); err != nil {
		t.Fatal(err)
	}

	// 2. Seed existing Codex config (~/.codex/config.toml) with comments, other servers, and [projects.*].
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0700); err != nil {
		t.Fatal(err)
	}
	codexCfg := `# user codex config
model = "gpt-5"

[mcp_servers.yaak]
url = "http://127.0.0.1:64343/mcp"

[mcp_servers.knooo]
command = "/old/path/knooo"
args = ["mcp"]

[projects."/home/dev/app"]
trust_level = "trusted"
`
	if err := os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte(codexCfg), 0600); err != nil {
		t.Fatal(err)
	}

	// 3. Seed Antigravity directory, Pi mcp.json, extra Codex/Claude profiles, Hermes YAML, and OpenCode JSON.
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "antigravity"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".pi", "agent"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".pi", "agent", "mcp.json"), []byte(`{"mcpServers":{"other":{"command":"foo"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex-work"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex-work", "config.toml"), []byte("model = \"gpt-5\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude-work"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude-work", ".claude.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".hermes"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".hermes", "config.yaml"), []byte("model: gpt-5\nmcp_servers: {}\nwebapp:\n  enabled: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".config", "opencode"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "opencode", "opencode.json"), []byte(`{"provider":{"custom":{}}}`), 0600); err != nil {
		t.Fatal(err)
	}

	app, err := New(sessions.New(home), data, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	handler := app.routes(http.NotFoundHandler(), "", "")
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s %s -> %d (want %d): %s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.Bytes()
	}

	var info MCPInfoPayload
	if err := json.Unmarshal(call(http.MethodGet, "/api/mcp", "", http.StatusOK), &info); err != nil {
		t.Fatal(err)
	}
	targetMap := map[string]MCPTarget{}
	for _, tgt := range info.Targets {
		targetMap[tgt.ID] = tgt
	}
	if !targetMap["claude"].Detected || targetMap["claude"].Installed {
		t.Fatalf("unexpected initial claude target: %+v", targetMap["claude"])
	}
	if !targetMap["codex"].Installed || targetMap["codex"].UpToDate {
		t.Fatalf("expected outdated codex target, got %+v", targetMap["codex"])
	}
	if !targetMap["antigravity"].Detected || targetMap["antigravity"].Installed {
		t.Fatalf("unexpected initial antigravity target: %+v", targetMap["antigravity"])
	}
	if !targetMap["pi"].Detected || targetMap["pi"].Installed {
		t.Fatalf("expected detected pi target, got %+v", targetMap["pi"])
	}
	if !targetMap["codex:work"].Detected || targetMap["codex:work"].Icon != "codex" {
		t.Fatalf("expected dynamic codex:work profile target, got %+v", targetMap["codex:work"])
	}
	if !targetMap["claude:work"].Detected || targetMap["claude:work"].Icon != "claude" {
		t.Fatalf("expected dynamic claude:work profile target, got %+v", targetMap["claude:work"])
	}
	if !targetMap["hermes"].Detected || !targetMap["opencode"].Detected {
		t.Fatalf("expected hermes and opencode to be detected: hermes=%+v opencode=%+v", targetMap["hermes"], targetMap["opencode"])
	}

	// Install into Claude, update Codex, install into Antigravity, Pi, dynamic profiles, Hermes, and OpenCode.
	for _, id := range []string{"claude", "codex", "antigravity", "pi", "codex:work", "claude:work", "hermes", "opencode"} {
		raw := call(http.MethodPost, "/api/mcp/install", `{"target":"`+id+`","enabled":true}`, http.StatusOK)
		if err := json.Unmarshal(raw, &info); err != nil {
			t.Fatal(err)
		}
	}
	for _, tgt := range info.Targets {
		if tgt.ID == "claude" || tgt.ID == "codex" || tgt.ID == "antigravity" || tgt.ID == "hermes" || tgt.ID == "opencode" {
			if !tgt.Installed || !tgt.UpToDate {
				t.Fatalf("expected %s to be installed and up-to-date, got %+v", tgt.ID, tgt)
			}
		}
	}

	// Verify Hermes YAML preserved webapp and added mcp_servers.knooo, and uninstall restores mcp_servers: {}.
	hermesAfter, err := os.ReadFile(filepath.Join(home, ".hermes", "config.yaml"))
	if err != nil || !strings.Contains(string(hermesAfter), "knooo:") || !strings.Contains(string(hermesAfter), "webapp:") {
		t.Fatalf("unexpected hermes config.yaml:\n%s (%v)", hermesAfter, err)
	}
	call(http.MethodPost, "/api/mcp/install", `{"target":"hermes","enabled":false}`, http.StatusOK)
	hermesRemoved, _ := os.ReadFile(filepath.Join(home, ".hermes", "config.yaml"))
	if !strings.Contains(string(hermesRemoved), "mcp_servers: {}") || strings.Contains(string(hermesRemoved), "knooo:") {
		t.Fatalf("unexpected hermes config.yaml after uninstall:\n%s", hermesRemoved)
	}

	// Verify OpenCode preserved provider and added mcp.knooo.
	opencodeAfter, err := os.ReadFile(filepath.Join(home, ".config", "opencode", "opencode.json"))
	if err != nil || !strings.Contains(string(opencodeAfter), `"custom"`) || !strings.Contains(string(opencodeAfter), `"knooo"`) {
		t.Fatalf("unexpected opencode.json:\n%s (%v)", opencodeAfter, err)
	}

	// Verify Claude preserved existing fields & servers.
	claudeAfter, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(claudeAfter), `"dbx"`) || !strings.Contains(string(claudeAfter), `"dev@example.com"`) || !strings.Contains(string(claudeAfter), `"knooo"`) {
		t.Fatalf("claude.json lost existing fields or missing knooo:\n%s", claudeAfter)
	}

	// Verify Codex preserved comments, yaak, [projects.*], and updated knooo command.
	codexAfter, err := os.ReadFile(filepath.Join(codexDir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(codexAfter), `# user codex config`) ||
		!strings.Contains(string(codexAfter), `[mcp_servers.yaak]`) ||
		!strings.Contains(string(codexAfter), `[projects."/home/dev/app"]`) ||
		strings.Contains(string(codexAfter), `/old/path/knooo`) {
		t.Fatalf("unexpected codex config.toml:\n%s", codexAfter)
	}

	// Toggle off Claude and Codex; verify clean removal while keeping existing content.
	call(http.MethodPost, "/api/mcp/install", `{"target":"claude","enabled":false}`, http.StatusOK)
	raw := call(http.MethodPost, "/api/mcp/install", `{"target":"codex","enabled":false}`, http.StatusOK)
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatal(err)
	}
	for _, tgt := range info.Targets {
		if (tgt.ID == "claude" || tgt.ID == "codex") && tgt.Installed {
			t.Fatalf("expected %s to be uninstalled, got %+v", tgt.ID, tgt)
		}
	}
	claudeRemoved, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
	if strings.Contains(string(claudeRemoved), `"knooo"`) || !strings.Contains(string(claudeRemoved), `"dbx"`) {
		t.Fatalf("unexpected claude.json after uninstall:\n%s", claudeRemoved)
	}
	codexRemoved, _ := os.ReadFile(filepath.Join(codexDir, "config.toml"))
	if strings.Contains(string(codexRemoved), `[mcp_servers.knooo]`) || !strings.Contains(string(codexRemoved), `[mcp_servers.yaak]`) {
		t.Fatalf("unexpected config.toml after uninstall:\n%s", codexRemoved)
	}

	// Reject unknown target.
	call(http.MethodPost, "/api/mcp/install", `{"target":"unknown-agent","enabled":true}`, http.StatusBadRequest)
}

func TestMCPInstallRejectedInDemoMode(t *testing.T) {
	a, err := New(nil, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	w := httptest.NewRecorder()
	a.routes(http.NotFoundHandler(), "", "").ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/mcp/install", strings.NewReader(`{"target":"claude","enabled":true}`)))
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409 in demo mode, got %d: %s", w.Code, w.Body.String())
	}
}

func TestMCPEnvironmentPartitioningWindowsVsDarwin(t *testing.T) {
	if got := windowsPathToWSL(`C:\Program Files\Knooo\knooo.exe`); got != "/mnt/c/Program Files/Knooo/knooo.exe" {
		t.Fatalf("unexpected windowsPathToWSL: %q", got)
	}

	winHome := t.TempDir()
	wslHome := t.TempDir()
	if err := os.MkdirAll(filepath.Join(winHome, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wslHome, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}

	store, err := OpenMemoryStore(winHome, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	store.environments = []sessions.Environment{
		{Platform: "windows", Home: winHome, State: "scanned"},
		{Platform: "wsl", WSL: "Ubuntu", Home: wslHome, State: "scanned"},
		{Platform: "wsl", WSL: "Debian", State: "stopped"},
	}

	// Windows host partitions local + WSL distros and supports installing into WSL targets.
	store.platform = "windows"
	winInfo, err := store.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if winInfo.Platform != "windows" || len(winInfo.Environments) != 3 {
		t.Fatalf("expected 3 environments on windows, got platform=%q envs=%+v", winInfo.Platform, winInfo.Environments)
	}
	var foundWSL bool
	for _, target := range winInfo.Targets {
		if target.ID == "wsl:Ubuntu:codex" {
			foundWSL = true
			if !target.Detected || target.Environment != "wsl" || target.WSL != "Ubuntu" {
				t.Fatalf("unexpected wsl target metadata: %+v", target)
			}
		}
	}
	if !foundWSL {
		t.Fatalf("expected wsl:Ubuntu:codex target on windows")
	}

	installed, err := store.InstallTarget(t.Context(), "wsl:Ubuntu:codex", true)
	if err != nil {
		t.Fatal(err)
	}
	if !installed.Installed || installed.ID != "wsl:Ubuntu:codex" || installed.WSL != "Ubuntu" {
		t.Fatalf("unexpected installed wsl target: %+v", installed)
	}
	if _, err := os.Stat(filepath.Join(wslHome, ".codex", "config.toml")); err != nil {
		t.Fatalf("expected wsl codex config written: %v", err)
	}

	// macOS host ignores WSL environments and never exposes WSL targets.
	store.platform = "darwin"
	macInfo, err := store.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if macInfo.Platform != "darwin" || len(macInfo.Environments) != 1 || macInfo.Environments[0].Platform != "darwin" {
		t.Fatalf("expected single darwin environment, got platform=%q envs=%+v", macInfo.Platform, macInfo.Environments)
	}
	for _, target := range macInfo.Targets {
		if target.Environment == "wsl" || strings.HasPrefix(target.ID, "wsl:") {
			t.Fatalf("unexpected wsl target on darwin: %+v", target)
		}
	}
}

func TestMCPDeepSeekHarness(t *testing.T) {
	home, override := t.TempDir(), t.TempDir()
	t.Setenv("DSH_HOME", override)
	local := filepath.Join(home, ".dsh")
	if err := os.Mkdir(local, 0700); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		applyEnv bool
		dir      string
	}{{true, override}, {false, local}} {
		path := filepath.Join(test.dir, "cordis.patch.yml")
		const original = "# user settings\n- id: existing\n  config:\n    key: !!js process.env.KEY\n- insert:\n    - id: other\n      name: other-plugin\n"
		if err := os.WriteFile(path, []byte(original), 0600); err != nil {
			t.Fatal(err)
		}
		const exe = `C:\Program Files\Knooo\knooo.exe`
		args := []string{"mcp", "--data", "D:\\My Data"}
		var dsh MCPTarget
		for _, target := range discoverMCPTargetsForEnv(home, exe, args, test.applyEnv) {
			if target.ID == "dsh" {
				dsh = target
			}
		}
		if !dsh.Detected || dsh.Installed || dsh.ConfigPath != path || dsh.Icon != "dsh" {
			t.Fatalf("unexpected DeepSeek Harness detection: %+v", dsh)
		}
		for _, cmd := range []string{"old", exe} {
			target, err := setMCPTargetEnabledForEnv(home, "dsh", cmd, args, true, test.applyEnv)
			if err != nil || !target.Installed || !target.UpToDate {
				t.Fatalf("install: %+v, %v", target, err)
			}
		}
		data, err := os.ReadFile(path)
		if err != nil || strings.Count(string(data), "@deepseek-ai/dsh-mcp-client") != 1 || !strings.Contains(string(data), "transport: stdio") {
			t.Fatalf("unexpected patch: %s, %v", data, err)
		}
		target, err := setMCPTargetEnabledForEnv(home, "dsh", exe, args, false, test.applyEnv)
		if err != nil || target.Installed {
			t.Fatalf("remove: %+v, %v", target, err)
		}
		data, err = os.ReadFile(path)
		if err != nil || string(data) != original {
			t.Fatalf("changed unrelated settings: %s, %v", data, err)
		}
	}
}

func TestMCPDeepSeekRejectsInvalidOrConflictingPatches(t *testing.T) {
	for _, raw := range []string{
		"- insert: [",
		"[]\n---\n[]",
		"- insert: [{id: mcp-knooo, name: unrelated}]",
		"- insert: [{name: '@deepseek-ai/dsh-mcp-client', config: {serverName: knooo, transport: streamable-http}}]",
	} {
		if _, err := writeDSHMCPServer([]byte(raw), "knooo", []string{"mcp"}, true); err == nil {
			t.Fatalf("accepted unsafe patch %q", raw)
		}
	}
}

func TestMCPAdditionalClients(t *testing.T) {
	const mcp = "mcpServers"
	for _, tc := range []struct{ id, path, key, kind string }{
		{"kimi", ".kimi-code/mcp.json", mcp, ""},
		{"kimi", ".kimi/mcp.json", mcp, ""},
		{"codebuddy", ".codebuddy/.mcp.json", mcp, "stdio"},
		{"codebuddy", ".codebuddy/mcp.json", mcp, "stdio"},
		{"codebuddy", ".codebuddy.json", mcp, "stdio"},
		{"droid", ".factory/mcp.json", mcp, "stdio"},
		{"omp", ".omp/agent/mcp.json", mcp, ""},
		{"antigravity", ".gemini/config/mcp_config.json", mcp, ""},
		{"kiro", ".kiro/settings/mcp.json", mcp, ""},
		{"qoder", ".qoder/settings.json", mcp, ""},
		{"qoder-cn", ".qoder-cn/settings.json", mcp, ""},
		{"cline", ".cline/data/settings/cline_mcp_settings.json", mcp, "stdio"},
		{"trae", ".config/Trae/User/mcp.json", mcp, ""},
		{"trae-cn", "AppData/Roaming/Trae CN/User/mcp.json", mcp, ""},
		{"claude-desktop", "Library/Application Support/Claude/claude_desktop_config.json", mcp, ""},
		{"vscode", ".config/Code/User/mcp.json", "servers", "stdio"},
		{"cline-vscode", ".config/Code/User/globalStorage/saoudrizwan.claude-dev/settings/cline_mcp_settings.json", mcp, ""},
		{"roo", ".config/Code/User/globalStorage/rooveterinaryinc.roo-cline/settings/mcp_settings.json", mcp, ""},
		{"zed", ".config/zed/settings.json", "context_servers", ""},
		{"zed", "AppData/Roaming/Zed/settings.json", "context_servers", ""},
	} {
		t.Run(tc.id, func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, filepath.FromSlash(tc.path))
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			raw := `{"custom":9007199254740993,"` + tc.key + `":{"other":{"command":"keep"}}}`
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			const exe = "C:\\My Apps\\Knooo.exe"
			args := []string{"mcp", "--data", "D:\\My Data"}
			var found MCPTarget
			for _, target := range discoverMCPTargetsForEnv(home, exe, args, false) {
				if target.ID == tc.id {
					found = target
				}
			}
			if !found.Detected || found.Installed || found.ConfigPath != path {
				t.Fatalf("detection: %+v, want %s", found, path)
			}
			for _, cmd := range []string{"old", exe} {
				target, err := setMCPTargetEnabledForEnv(home, tc.id, cmd, args, true, false)
				if err != nil || !target.UpToDate || target.ConfigPath != path {
					t.Fatalf("install: %+v %v", target, err)
				}
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var root map[string]any
			if err := json.Unmarshal(data, &root); err != nil {
				t.Fatal(err)
			}
			entry := root[tc.key].(map[string]any)["knooo"].(map[string]any)
			if tc.id == "cline" {
				entry = entry["transport"].(map[string]any)
			}
			kind, _ := entry["type"].(string)
			if kind != tc.kind || entry["command"] != exe {
				t.Fatalf("unexpected entry: %s", data)
			}
			target, err := setMCPTargetEnabledForEnv(home, tc.id, exe, args, false, false)
			if err != nil || target.Installed {
				t.Fatalf("uninstall: %+v %v", target, err)
			}
			data, err = os.ReadFile(path)
			if err != nil || !strings.Contains(string(data), "9007199254740993") || !strings.Contains(string(data), `"keep"`) || strings.Contains(string(data), `"knooo"`) {
				t.Fatalf("unexpected config after uninstall: %s, %v", data, err)
			}
		})
	}
}

func TestMCPSharedDirsDoNotImplyOtherClients(t *testing.T) {
	home := t.TempDir()
	for _, dir := range []string{".gemini/antigravity", ".config/Code/User/globalStorage", ".kiro/crew"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	targets := discoverMCPTargetsForEnv(home, "knooo", nil, false)
	if len(targets) != 1 || targets[0].ID != "antigravity" {
		t.Fatalf("unexpected detection: %+v", targets)
	}
	if _, err := setMCPTargetEnabledForEnv(home, "gemini", "knooo", []string{"mcp"}, true, false); err == nil {
		t.Fatal("created config for missing client")
	}
}

func TestMCPJSONRefusesConflictingSettings(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".kimi-code", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"unfinished":`, `{"mcpServers":[]}`, `{"mcpServers":{"knooo":{"url":"https://other"}}}`, `null`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		for _, enabled := range []bool{true, false} {
			if _, err := setMCPTargetEnabledForEnv(home, "kimi", "knooo", []string{"mcp"}, enabled, false); err == nil {
				t.Fatalf("accepted %q", raw)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != raw {
				t.Fatalf("overwrote %q: %s, %v", raw, data, err)
			}
		}
	}
}

func TestMCPKimiHomePrecedenceAndIsolation(t *testing.T) {
	home, override := t.TempDir(), t.TempDir()
	t.Setenv("KIMI_CODE_HOME", override)
	for _, dir := range []string{".kimi-code", ".kimi"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		apply bool
		dir   string
	}{{true, override}, {false, filepath.Join(home, ".kimi-code")}} {
		target, err := setMCPTargetEnabledForEnv(home, "kimi", "knooo", []string{"mcp"}, true, tc.apply)
		if err != nil || !target.UpToDate || target.ConfigPath != filepath.Join(tc.dir, "mcp.json") {
			t.Fatalf("wrong Kimi home: %+v, %v", target, err)
		}
	}
}

func TestMCPUpdatePreservesServerOptions(t *testing.T) {
	raw := []byte(`{"mcpServers":{"knooo":{"command":"old","disabled":true,"env":{"KEEP":"value"}}}}`)
	spec := mcpTargetSpec{id: "kiro"}
	updated, err := writeJSONMCPServer(raw, "knooo", "new", []string{"mcp"}, spec, true)
	cmd, _, installed := readJSONMCPServer(updated, "knooo", spec)
	if err != nil || !installed || cmd != "new" || !strings.Contains(string(updated), `"KEEP": "value"`) {
		t.Fatalf("invalid update: %s, %v", updated, err)
	}
}

func TestMCPSharedBuddyAndOpenClaw(t *testing.T) {
	isolateSessionEnvironment(t)
	home := t.TempDir()
	dir := filepath.Join(home, ".workbuddy")
	t.Setenv("CODEBUDDY_CONFIG_DIR", dir)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range discoverMCPTargets(home, "knooo", nil) {
		if target.ID == "codebuddy" {
			t.Fatal("duplicate target for WorkBuddy")
		}
	}
	path := filepath.Join(home, ".openclaw", "openclaw.json")
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"mcp":{"servers":{"other":{}}},"agents":{"default":"keep"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{true, false} {
		target, err := setMCPTargetEnabledForEnv(home, "openclaw", "knooo", []string{"mcp"}, enabled, false)
		if err != nil || target.UpToDate != enabled {
			t.Fatalf("OpenClaw toggle: %+v %v", target, err)
		}
		b, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(b), "keep") || !strings.Contains(string(b), "other") || strings.Contains(string(b), "mcpServers") {
			t.Fatalf("lost settings: %s %v", b, err)
		}
	}
}
