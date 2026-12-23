//go:build windows

package studio

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func canonicalWindowsPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	native := isWindowsStylePath(trimmed) ||
		(strings.HasPrefix(trimmed, `\\`) &&
			!strings.HasPrefix(lower, `\\wsl.localhost\`) &&
			!strings.HasPrefix(lower, `\\wsl$\`))
	if !native {
		return raw
	}
	clean := filepath.Clean(trimmed)
	if resolved, ok := resolveExistingPath(clean); ok {
		return resolved
	}
	source, err := windows.UTF16PtrFromString(clean)
	if err != nil {
		return raw
	}
	buffer := make([]uint16, len(clean)+1)
	n, err := windows.GetLongPathName(source, &buffer[0], uint32(len(buffer)))
	if err != nil || n == 0 || int(n) > len(buffer) {
		return raw
	}
	return windows.UTF16ToString(buffer[:n])
}

func canonicalLocalProjectPath(raw, platform, _ string) string {
	if platform != "" && platform != "windows" {
		return raw
	}
	return canonicalWindowsPath(raw)
}
