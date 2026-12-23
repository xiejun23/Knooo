package studio

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestProjectRootKeyCanonicalizesLocalPathPrefixes(t *testing.T) {
	realRoot := t.TempDir()
	linkParent := t.TempDir()
	link := filepath.Join(linkParent, "project-link")
	if err := os.Symlink(realRoot, link); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	linkedChild := filepath.Join(link, "missing", "child")
	realChild := filepath.Join(realRoot, "missing", "child")
	got := normalizeProjectRootKey(linkedChild, runtime.GOOS, "")
	want := normalizeProjectRootKey(realChild, runtime.GOOS, "")
	if got != want {
		t.Fatalf("linked path normalized to %q, want %q", got, want)
	}
}
