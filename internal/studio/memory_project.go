package studio

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/xiejun23/Knooo/internal/sessions"
)

// ProjectIdentity uniquely identifies a codebase across agents, worktrees, and Windows/WSL paths.
type ProjectIdentity struct {
	RepoKey     string
	RootKey     string
	DisplayPath string
	ProjectName string
	Explicit    bool
}

func resolveSessionProject(s sessions.Session) ProjectIdentity {
	rawPath := strings.TrimSpace(s.ProjectDisplayPath)
	if rawPath == "" {
		rawPath = strings.TrimSpace(s.ProjectPath)
	}
	if rawPath == "" {
		rawPath = strings.TrimSpace(s.Cwd)
	}
	id := ProjectIdentity{
		DisplayPath: rawPath,
		ProjectName: strings.TrimSpace(s.Project),
	}
	if id.ProjectName == "" && rawPath != "" {
		id.ProjectName = pathBaseAny(rawPath)
	}
	// Check git metadata on whichever local filesystem path is readable.
	for _, candidate := range []string{s.ProjectPath, s.ProjectDisplayPath, s.Cwd} {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if _, repoKey := inspectGitRepo(candidate); repoKey != "" {
			id.RepoKey = repoKey
			break
		}
	}
	id.RootKey = normalizeProjectRootKey(rawPath, s.Platform, s.WSL)
	if id.RootKey == "" && s.ProjectPath != "" {
		id.RootKey = normalizeProjectRootKey(s.ProjectPath, s.Platform, s.WSL)
	}
	return id
}

// ResolveProjectScope converts an agent's cwd or project name into normalized project keys.
func ResolveProjectScope(cwdOrProject string) ProjectIdentity {
	raw := strings.TrimSpace(cwdOrProject)
	if raw == "" {
		return ProjectIdentity{}
	}
	// Pure project name (no path separators and no drive prefix).
	if !strings.ContainsAny(raw, `/\`) && !(len(raw) >= 2 && raw[1] == ':') {
		return ProjectIdentity{
			DisplayPath: raw,
			ProjectName: raw,
			Explicit:    true,
		}
	}
	abs := raw
	if filepath.IsAbs(raw) || strings.HasPrefix(raw, "/") || isWindowsStylePath(raw) || strings.HasPrefix(raw, `\\`) {
		abs = raw
	} else if resolved, err := filepath.Abs(raw); err == nil {
		abs = resolved
	}
	id := ProjectIdentity{
		DisplayPath: abs,
		ProjectName: pathBaseAny(abs),
	}
	rootDir, repoKey := inspectGitRepo(abs)
	if repoKey != "" {
		id.RepoKey = repoKey
	}
	effective := abs
	if rootDir != "" {
		effective = rootDir
		id.DisplayPath = rootDir
		if name := pathBaseAny(rootDir); name != "" {
			id.ProjectName = name
		}
	}
	platform, wsl := runtime.GOOS, ""
	if runtime.GOOS == "linux" {
		if distro := os.Getenv("WSL_DISTRO_NAME"); distro != "" {
			platform, wsl = "wsl", distro
		}
	}
	id.RootKey = normalizeProjectRootKey(effective, platform, wsl)
	return id
}

func matchesProjectScope(scope ProjectIdentity, itemRepoKey, itemRootKey, itemProjectName string, allowBasenameFallback bool) int {
	if scope.RepoKey != "" && itemRepoKey != "" {
		if scope.RepoKey == itemRepoKey {
			return 4
		}
		return 0
	}
	if scope.RootKey != "" && itemRootKey != "" {
		if scope.RootKey == itemRootKey {
			return 3
		}
		if match := matchRootContainment(scope.RootKey, itemRootKey, scope.RepoKey != "", allowBasenameFallback); match > 0 {
			return match
		}
	}
	if (scope.Explicit || allowBasenameFallback) && scope.ProjectName != "" && itemProjectName != "" &&
		strings.EqualFold(scope.ProjectName, itemProjectName) {
		return 1
	}
	return 0
}

func matchRootContainment(scopeKey, itemKey string, scopeIsGitRepo, allowCrossEnv bool) int {
	scopeNS, scopePath := splitRootKey(scopeKey)
	itemNS, itemPath := splitRootKey(itemKey)
	if scopePath == "" || itemPath == "" {
		return 0
	}
	sameEnv := scopeNS == itemNS
	localWSL := ""
	if runtime.GOOS == "linux" {
		if d := strings.ToLower(strings.TrimSpace(os.Getenv("WSL_DISTRO_NAME"))); d != "" {
			localWSL = "wsl:" + d
		}
	}
	crossEnv := (allowCrossEnv || runtime.GOOS == "windows") &&
		((scopeNS == "path" && strings.HasPrefix(itemNS, "wsl:")) ||
			(itemNS == "path" && strings.HasPrefix(scopeNS, "wsl:")))
	sameLocalWSL := localWSL != "" &&
		((scopeNS == localWSL && itemNS == "path") || (itemNS == localWSL && scopeNS == "path"))
	if !sameEnv && !crossEnv && !sameLocalWSL {
		return 0
	}
	if scopePath == itemPath {
		return 3
	}
	// Item is inside scope (e.g. session ran in a subdirectory of the project root).
	if pathSegmentDepth(scopePath) >= 2 && !isGenericContainerPath(scopePath) && strings.HasPrefix(itemPath+"/", scopePath+"/") {
		return 2
	}
	// Scope is inside item (e.g. agent opened a subdirectory of a non-git project).
	// Never pull sessions from strict ancestors above a Git repo root or from generic home directories.
	if !scopeIsGitRepo && pathSegmentDepth(itemPath) >= 2 && !isGenericContainerPath(itemPath) && strings.HasPrefix(scopePath+"/", itemPath+"/") {
		return 2
	}
	return 0
}

func isGenericContainerPath(cleanPath string) bool {
	lower := strings.ToLower(strings.TrimRight(cleanPath, "/"))
	if lower == "" || lower == "/" {
		return true
	}
	// /home/<user>, /Users/<user>, /root, /tmp, /var, /opt, /mnt/<drive>
	parts := strings.Split(strings.TrimPrefix(lower, "/"), "/")
	if len(parts) == 1 {
		return true
	}
	if len(parts) == 2 {
		switch parts[0] {
		case "home", "users", "mnt":
			return true
		}
	}
	// Windows C:/Users/<user>
	if len(parts) == 3 && len(parts[0]) == 2 && parts[0][1] == ':' && parts[1] == "users" {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		normHome := strings.ToLower(strings.TrimRight(strings.ReplaceAll(home, `\`, "/"), "/"))
		if lower == normHome {
			return true
		}
	}
	return false
}

func splitRootKey(key string) (ns, cleanPath string) {
	if strings.HasPrefix(key, "win:") {
		return "win", strings.TrimPrefix(key, "win:")
	}
	if strings.HasPrefix(key, "wsl:") {
		rest := strings.TrimPrefix(key, "wsl:")
		distro, p, ok := strings.Cut(rest, ":")
		if ok {
			return "wsl:" + distro, p
		}
	}
	if strings.HasPrefix(key, "path:") {
		return "path", strings.TrimPrefix(key, "path:")
	}
	return "", key
}

func pathSegmentDepth(p string) int {
	trimmed := strings.Trim(p, "/")
	if trimmed == "" {
		return 0
	}
	return strings.Count(trimmed, "/") + 1
}

func normalizeProjectRootKey(raw, platform, wsl string) string {
	s := strings.TrimSpace(raw)
	if runtime.GOOS == "windows" && (platform == "" || platform == "windows") {
		s = canonicalWindowsPath(s)
	}
	s = strings.ReplaceAll(s, `\`, "/")
	if s == "" {
		return ""
	}
	// Handle UNC WSL paths: //wsl.localhost/<distro>/... or //wsl$/<distro>/...
	lower := strings.ToLower(s)
	for _, prefix := range []string{"//wsl.localhost/", "//wsl$/"} {
		if strings.HasPrefix(lower, prefix) {
			rest := s[len(prefix):]
			distro, linuxPath, _ := strings.Cut(rest, "/")
			if distro != "" {
				return normalizeWSLOrMountPath(distro, "/"+linuxPath)
			}
		}
	}
	// Handle /mnt/<drive>/... on WSL or Linux mounts of Windows drives.
	if strings.HasPrefix(lower, "/mnt/") && len(s) >= 6 {
		drive := lower[5]
		if drive >= 'a' && drive <= 'z' && (len(s) == 6 || s[6] == '/') {
			winPath := string(drive) + ":" + path.Clean("/"+s[6:])
			return "win:" + strings.ToLower(winPath)
		}
	}
	// Handle Windows drive paths C:/...
	if isWindowsStylePath(s) {
		drive := strings.ToLower(s[:1])
		clean := path.Clean("/" + s[2:])
		return "win:" + drive + ":" + strings.ToLower(clean)
	}
	// Handle UNC network shares //server/share/...
	if strings.HasPrefix(s, "//") {
		return "win:" + strings.ToLower(path.Clean(s))
	}
	clean := path.Clean(s)
	if wsl != "" {
		return normalizeWSLOrMountPath(wsl, clean)
	}
	if platform == "windows" && strings.HasPrefix(clean, "/") {
		return "path:" + clean
	}
	return "path:" + clean
}

func normalizeWSLOrMountPath(distro, linuxPath string) string {
	clean := path.Clean(linuxPath)
	lower := strings.ToLower(clean)
	if strings.HasPrefix(lower, "/mnt/") && len(clean) >= 6 {
		drive := lower[5]
		if drive >= 'a' && drive <= 'z' && (len(clean) == 6 || clean[6] == '/') {
			winPath := string(drive) + ":" + path.Clean("/"+clean[6:])
			return "win:" + strings.ToLower(winPath)
		}
	}
	return "wsl:" + strings.ToLower(strings.TrimSpace(distro)) + ":" + clean
}

func isWindowsStylePath(s string) bool {
	if len(s) < 2 || s[1] != ':' {
		return false
	}
	d := s[0] | 0x20
	return d >= 'a' && d <= 'z' && (len(s) == 2 || s[2] == '/' || s[2] == '\\')
}

func pathBaseAny(p string) string {
	clean := strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
	if clean == "" {
		return ""
	}
	return path.Base(clean)
}

func inspectGitRepo(startDir string) (workRoot string, repoKey string) {
	clean := filepath.Clean(startDir)
	if !filepath.IsAbs(clean) {
		return "", ""
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = resolved
	}
	info, err := os.Stat(clean)
	if err != nil {
		return "", ""
	}
	if !info.IsDir() {
		clean = filepath.Dir(clean)
	}
	for dir, steps := clean, 0; steps < 64; dir, steps = filepath.Dir(dir), steps+1 {
		dotGit := filepath.Join(dir, ".git")
		marker, err := os.Stat(dotGit)
		if err == nil {
			gitDir := ""
			if marker.IsDir() {
				gitDir = dotGit
			} else if marker.Mode().IsRegular() {
				if raw, readErr := os.ReadFile(dotGit); readErr == nil {
					gitDir = parseGitDirPointer(dir, string(raw))
				}
			}
			if gitDir != "" {
				commonDir := resolveGitCommonDir(gitDir)
				repoKey = readGitRemoteKey(filepath.Join(commonDir, "config"))
				if repoKey == "" && commonDir != gitDir {
					// Worktrees without remote still share a stable local common-git-dir identity.
					repoKey = "localgit:" + normalizeProjectRootKey(filepath.Dir(commonDir), runtime.GOOS, os.Getenv("WSL_DISTRO_NAME"))
				}
				return dir, repoKey
			}
			return dir, ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	return "", ""
}

func parseGitDirPointer(baseDir, raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(trimmed), "gitdir:") {
			target := strings.TrimSpace(trimmed[len("gitdir:"):])
			if target == "" {
				return ""
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(baseDir, target)
			}
			return filepath.Clean(target)
		}
	}
	return ""
}

func resolveGitCommonDir(gitDir string) string {
	commonPath := filepath.Join(gitDir, "commondir")
	raw, err := os.ReadFile(commonPath)
	if err != nil {
		return gitDir
	}
	rel := strings.TrimSpace(string(raw))
	if rel == "" {
		return gitDir
	}
	if !filepath.IsAbs(rel) {
		rel = filepath.Join(gitDir, rel)
	}
	return filepath.Clean(rel)
}

func readGitRemoteKey(configPath string) string {
	info, err := os.Stat(configPath)
	if err != nil || info.Size() > 512<<10 {
		return ""
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return ""
	}
	var currentSection, originURL, fallbackURL string
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			currentSection = strings.ToLower(strings.TrimSpace(trimmed[1 : len(trimmed)-1]))
			continue
		}
		if !strings.HasPrefix(currentSection, "remote ") {
			continue
		}
		key, val, ok := strings.Cut(trimmed, "=")
		if !ok || strings.ToLower(strings.TrimSpace(key)) != "url" {
			continue
		}
		remoteURL := strings.TrimSpace(val)
		if remoteURL == "" {
			continue
		}
		if strings.Contains(currentSection, `"origin"`) {
			originURL = remoteURL
			break
		}
		if fallbackURL == "" {
			fallbackURL = remoteURL
		}
	}
	chosen := originURL
	if chosen == "" {
		chosen = fallbackURL
	}
	return normalizeGitRemoteURL(chosen)
}

func normalizeGitRemoteURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.TrimSuffix(s, "/")
	s = strings.TrimSuffix(s, ".git")
	// Handle SCP-like syntax: git@github.com:org/repo
	if !strings.Contains(s, "://") {
		if at := strings.IndexByte(s, '@'); at >= 0 {
			s = s[at+1:]
		}
		if colon := strings.IndexByte(s, ':'); colon >= 0 {
			host := s[:colon]
			repoPath := strings.TrimPrefix(s[colon+1:], "/")
			if host != "" && repoPath != "" {
				return strings.ToLower(host + "/" + repoPath)
			}
		}
		return ""
	}
	// Standard URL: https://user@github.com:443/org/repo or ssh://git@github.com/org/repo
	_, rest, _ := strings.Cut(s, "://")
	if at := strings.IndexByte(rest, '@'); at >= 0 {
		slash := strings.IndexByte(rest, '/')
		if slash < 0 || at < slash {
			rest = rest[at+1:]
		}
	}
	host, repoPath, ok := strings.Cut(rest, "/")
	if !ok || host == "" || repoPath == "" {
		return ""
	}
	if h, _, hasPort := strings.Cut(host, ":"); hasPort && h != "" {
		host = h
	}
	return strings.ToLower(host + "/" + strings.Trim(repoPath, "/"))
}
