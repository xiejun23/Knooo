//go:build !windows

package studio

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func canonicalLocalProjectPath(raw, platform, wsl string) string {
	local := platform == "" || platform == runtime.GOOS
	if runtime.GOOS == "linux" && platform == "wsl" {
		localDistro := strings.TrimSpace(os.Getenv("WSL_DISTRO_NAME"))
		local = localDistro != "" && strings.EqualFold(localDistro, strings.TrimSpace(wsl))
	}
	if !local || !filepath.IsAbs(raw) {
		return raw
	}
	if resolved, ok := resolveExistingPath(raw); ok {
		return resolved
	}
	return raw
}
