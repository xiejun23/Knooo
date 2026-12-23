//go:build !windows

package studio

func canonicalWindowsPath(raw string) string {
	return raw
}
