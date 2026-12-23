package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"path"
	"runtime"
	"strings"
	"time"

	"github.com/xiejun23/Knooo/internal/sessions"
	"github.com/xiejun23/Knooo/internal/studio"
)

// Hook failures must never block a client turn or send database errors to the model.
func runHook(args []string, in io.Reader, out io.Writer) {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	agent := fs.String("agent", "", "Client")
	data := fs.String("data", "", "Application data directory")
	wsl := fs.String("wsl", "", "WSL distribution")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return
	}
	var event studio.MemoryHook
	if json.NewDecoder(io.LimitReader(in, 1<<20)).Decode(&event) != nil {
		return
	}
	if *wsl != "" {
		if runtime.GOOS != "windows" || !path.IsAbs(event.Cwd) || strings.ContainsAny(event.Cwd, `\:`) || strings.ContainsAny(*wsl, `/\:`) || *wsl == "." || *wsl == ".." {
			return
		}
		event.Cwd = sessions.WSLProjectPath(`\\wsl.localhost\`+*wsl, path.Clean(event.Cwd))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	result, err := studio.RunMemoryHook(ctx, *data, *agent, event, time.Now())
	if err != nil || event.Event != "SessionStart" {
		return
	}
	text := result.AdditionalContext()
	if text == "" {
		return
	}
	_ = json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName": "SessionStart", "additionalContext": text,
	}})
}
