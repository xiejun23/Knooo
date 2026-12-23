package studio

import (
	"path/filepath"
)

func resolveExistingPath(raw string) (string, bool) {
	clean := filepath.Clean(raw)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved, true
	}
	parent := filepath.Dir(clean)
	if parent == clean {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", false
	}
	return filepath.Join(resolved, filepath.Base(clean)), true
}
