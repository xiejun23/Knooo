package studio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMCPHookLifecycle(t *testing.T) {
	for _, tc := range []struct{ id, env, file string }{
		{"codex", "CODEX_HOME", "hooks.json"},
		{"claude", "CLAUDE_CONFIG_DIR", "settings.json"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			home, dir := t.TempDir(), t.TempDir()
			t.Setenv(tc.env, dir)
			path := filepath.Join(dir, tc.file)
			args := []string{"mcp", "--data", "/path with $HOME/'data'"}
			original := `{"disableAllHooks":true,"n":9007199254740993,"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo knooo hook --agent codex"}]}],"PreToolUse":[]}}`
			write := func(s string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(s), 0600); err != nil {
					t.Fatal(err)
				}
			}
			read := func() string {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			write(original)
			var spec mcpTargetSpec
			for _, s := range mcpTargetSpecs(home) {
				if s.id == tc.id {
					spec = s
				}
			}
			check := func(status string, installed bool) {
				t.Helper()
				target := inspectMCPTarget(spec, "/bin/knooo", args)
				if target.HookStatus != status || target.Installed != installed || target.UpToDate != installed {
					t.Fatalf("unexpected status %+v", target)
				}
			}
			toggle := func(enabled bool) {
				t.Helper()
				if _, err := setMCPTargetEnabled(home, tc.id, "/bin/knooo", args, enabled); err != nil {
					t.Fatal(err)
				}
			}
			check("missing", false)
			if read() != original {
				t.Fatal("inspection mutated config")
			}
			toggle(true)
			check("configured", true)
			installed := read()
			if strings.Count(installed, mcpHookMarker) != 2 || !strings.Contains(installed, "9007199254740993") {
				t.Fatal(installed)
			}
			toggle(true)
			if read() != installed {
				t.Fatal("duplicate installation")
			}
			write(strings.Replace(installed, "/bin/knooo", "/old/knooo", 1))
			check("outdated", true)
			toggle(true)
			if read() != installed {
				t.Fatal("stale path not repaired")
			}
			write(original)
			check("missing", true)
			toggle(true)
			if read() != installed {
				t.Fatal("hook-only update failed")
			}
			toggle(false)
			check("missing", false)
			got, _ := parseMCPJSON([]byte(read()))
			want, _ := parseMCPJSON([]byte(original))
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("lost other settings: %s", read())
			}
			write(`{"hooks":{"Stop":"invalid"}}`)
			before, err := os.ReadFile(spec.configPath)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := setMCPTargetEnabled(home, tc.id, "/bin/knooo", args, true); err == nil {
				t.Fatal("accepted malformed hooks")
			}
			after, err := os.ReadFile(spec.configPath)
			if err != nil || string(before) != string(after) {
				t.Fatal("MCP written before hooks validated")
			}
		})
	}
}

func TestMCPHookCommands(t *testing.T) {
	spec := mcpTargetSpec{id: "codex", hookPath: `\\wsl.localhost\Ubuntu\home\user\.codex\hooks.json`}
	exe := `/mnt/c/User's path/knooo.exe`
	args := []string{"mcp", "--data", `D:\Data dir\$(echo private)`}
	got, err := spec.hookHandler(exe, args)
	if err != nil || got["command"] != `'/mnt/c/User'\''s path/knooo.exe' hook --agent codex --data 'D:\Data dir\$(echo private)' --wsl 'Ubuntu'` || got["timeout"] != json.Number("4") || got["commandWindows"] != nil {
		t.Fatalf("WSL: %v %v", got, err)
	}
	spec.id = "claude"
	got, err = spec.hookHandler(exe, args)
	if err != nil || got["command"] != exe || !reflect.DeepEqual(got["args"], []any{"hook", "--agent", "claude", "--data", args[2], "--wsl", "Ubuntu"}) {
		t.Fatalf("Claude: %v %v", got, err)
	}
	spec = mcpTargetSpec{id: "codex"}
	win := `C:\Program Files\User's path\Knooo.exe`
	if _, err := spec.hookHandler(win, args); err == nil {
		t.Fatal("unsafe nested shell expansion")
	}
	got, err = spec.hookHandler(win, []string{"mcp"})
	if err != nil || !strings.Contains(got["commandWindows"].(string), `'C:\Program Files\User''s path\Knooo.exe' hook --agent codex`) {
		t.Fatalf("Windows: %v %v", got, err)
	}
}

func TestMCPHookFailureRollsBackServer(t *testing.T) {
	dir := t.TempDir()
	hooks := mcpConfigChange{path: filepath.Join(dir, "hooks.json"), after: []byte("{}")}
	if err := os.WriteFile(hooks.path, []byte("concurrent edit"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := mcpConfigChange{path: filepath.Join(dir, "config.toml"), after: []byte("new")}
	if err := saveMCPConfigs(cfg, hooks); err == nil {
		t.Fatal("overwrote concurrent edit")
	}
	if _, err := os.Stat(cfg.path); !os.IsNotExist(err) {
		t.Fatal("config left behind")
	}
	cfg.exists = true
	cfg.before = []byte("old")
	if err := os.WriteFile(cfg.path, cfg.before, 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveMCPConfigs(cfg, hooks); err == nil {
		t.Fatal("overwrote concurrent edit")
	}
	if b, err := os.ReadFile(cfg.path); err != nil || string(b) != "old" {
		t.Fatal("config not restored")
	}
}

func TestMCPHookCleanupWithoutServer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	target, err := setMCPTargetEnabled(home, "codex", "/bin/knooo", []string{"mcp"}, true)
	if err != nil {
		t.Fatal(err)
	}
	const unrelated = "# unrelated, no final newline"
	if err := os.WriteFile(target.ConfigPath, []byte(unrelated), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := setMCPTargetEnabled(home, "codex", "/bin/knooo", []string{"mcp"}, false)
	if err != nil || result.Installed || result.HookStatus != "missing" {
		t.Fatalf("%+v %v", result, err)
	}
	if raw, err := os.ReadFile(target.ConfigPath); err != nil || string(raw) != unrelated {
		t.Fatalf("unrelated config changed: %q %v", raw, err)
	}
}
