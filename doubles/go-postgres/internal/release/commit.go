// Package release resolves the running release without invoking a git binary.
package release

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var sha = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
var Variables = []string{"RAILWAY_GIT_COMMIT_SHA", "RENDER_GIT_COMMIT", "VERCEL_GIT_COMMIT_SHA", "SOURCE_VERSION", "DEPLOY_COMMIT"}

func normalize(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if sha.MatchString(value) {
		return value
	}
	return ""
}

func read(path string) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) > 1024*1024 {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func Resolve(root string) string {
	for _, name := range Variables {
		if value := normalize(os.Getenv(name)); value != "" {
			return value
		}
	}
	if value := normalize(read(filepath.Join(root, "REVISION"))); value != "" {
		return value
	}
	dir := filepath.Join(root, ".git")
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		pointer := read(dir)
		if !strings.HasPrefix(pointer, "gitdir:") {
			return ""
		}
		dir = strings.TrimSpace(strings.TrimPrefix(pointer, "gitdir:"))
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
	}
	head := read(filepath.Join(dir, "HEAD"))
	if !strings.HasPrefix(head, "ref:") {
		return normalize(head)
	}
	ref := strings.TrimSpace(strings.TrimPrefix(head, "ref:"))
	if !strings.HasPrefix(ref, "refs/") || strings.Contains(ref, "..") {
		return ""
	}
	// Linked worktrees keep shared refs in their common directory.
	common := dir
	if path := read(filepath.Join(dir, "commondir")); path != "" {
		common = path
		if !filepath.IsAbs(path) {
			common = filepath.Join(dir, path)
		}
	}
	if value := normalize(read(filepath.Join(common, ref))); value != "" {
		return value
	}
	for _, line := range strings.Split(read(filepath.Join(common, "packed-refs")), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == ref {
			return normalize(fields[0])
		}
	}
	return ""
}

func Failure(value, mode, commit string) bool {
	parts := strings.Split(value, "@")
	if mode != "boot" && mode != "500" && mode != "slow-boot" {
		return false
	}
	return commit != "" && len(parts) == 2 && parts[0] == mode && parts[1] == commit
}
