//go:build windows

package studio

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestCanonicalWindowsPathExpandsShortNames(t *testing.T) {
	long := canonicalWindowsPath(t.TempDir())
	if long == "" {
		t.Fatal("empty temp path")
	}
	source, err := windows.UTF16PtrFromString(long)
	if err != nil {
		t.Fatal(err)
	}
	buffer := make([]uint16, len(long)+1)
	n, err := windows.GetShortPathName(source, &buffer[0], uint32(len(buffer)))
	if err != nil || n == 0 || int(n) > len(buffer) {
		t.Skip("8.3 short paths are unavailable")
	}
	short := windows.UTF16ToString(buffer[:n])
	if !strings.Contains(short, "~") {
		t.Skip("path has no 8.3 short name")
	}
	if got := canonicalWindowsPath(short); !strings.EqualFold(got, long) {
		t.Fatalf("short path normalized to %q, want %q", got, long)
	}
}
