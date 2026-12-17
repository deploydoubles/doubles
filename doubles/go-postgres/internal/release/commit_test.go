package release

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0644); err != nil {
		t.Fatal(err)
	}
}
func clearEnv(t *testing.T) {
	for _, name := range Variables {
		t.Setenv(name, "")
	}
}

func TestCommitSources(t *testing.T) {
	clearEnv(t)
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 64)
	root := t.TempDir()
	if Resolve(root) != "" {
		t.Fatal("unresolved commit must stay empty")
	}
	write(t, filepath.Join(root, ".git", "HEAD"), a)
	if Resolve(root) != a {
		t.Fatal("detached head")
	}
	write(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main")
	write(t, filepath.Join(root, ".git", "refs", "heads", "main"), a)
	if Resolve(root) != a {
		t.Fatal("loose ref")
	}
	os.Remove(filepath.Join(root, ".git", "refs", "heads", "main"))
	write(t, filepath.Join(root, ".git", "packed-refs"), "# packed\n"+b+" refs/heads/main\n")
	if Resolve(root) != b {
		t.Fatal("packed ref")
	}
	write(t, filepath.Join(root, "REVISION"), strings.ToUpper(a)+"\n")
	if Resolve(root) != a {
		t.Fatal("revision precedence and normalization")
	}
	t.Setenv("DEPLOY_COMMIT", b)
	t.Setenv("RAILWAY_GIT_COMMIT_SHA", "malformed")
	if Resolve(root) != b {
		t.Fatal("invalid platform value should fall through")
	}
	t.Setenv("RAILWAY_GIT_COMMIT_SHA", a)
	if Resolve(root) != a {
		t.Fatal("platform precedence")
	}
}

func TestLinkedWorktreeAndUnsafeRef(t *testing.T) {
	clearEnv(t)
	root := t.TempDir()
	commit := strings.Repeat("c", 40)
	write(t, filepath.Join(root, ".git"), "gitdir: meta/worktrees/app")
	write(t, filepath.Join(root, "meta/worktrees/app/commondir"), "../..")
	write(t, filepath.Join(root, "meta/worktrees/app/HEAD"), "ref: refs/heads/main")
	write(t, filepath.Join(root, "meta/packed-refs"), commit+" refs/heads/main\n")
	if Resolve(root) != commit {
		t.Fatal("worktree shared refs")
	}
	write(t, filepath.Join(root, "meta/worktrees/app/HEAD"), "ref: refs/../../outside")
	if Resolve(root) != "" {
		t.Fatal("unsafe ref accepted")
	}
}

func TestFailureIsExactAndCommitScoped(t *testing.T) {
	commit := strings.Repeat("a", 40)
	for _, value := range []string{"", "boot", "boot@", "@" + commit, "unknown@" + commit, "boot@" + strings.Repeat("b", 40), "boot@" + commit + "@x", "boot@" + strings.ToUpper(commit)} {
		if Failure(value, "boot", commit) {
			t.Fatalf("fired for %q", value)
		}
	}
	for _, mode := range []string{"boot", "500", "slow-boot"} {
		if !Failure(mode+"@"+commit, mode, commit) || Failure(mode+"@"+commit, mode, "") {
			t.Fatal(mode)
		}
	}
}
