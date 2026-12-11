package gitroot

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// layout builds a main repo with a subdirectory, a linked worktree (as `git
// worktree add` lays it out), a submodule-style checkout, and a plain dir.
func layout(t *testing.T) (root string) {
	t.Helper()
	root = t.TempDir()
	write(t, filepath.Join(root, "main", ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(root, "main", "sub", "deep", "f"), "")
	write(t, filepath.Join(root, "main", ".git", "worktrees", "wt", "commondir"), "../..\n")
	write(t, filepath.Join(root, "wt", ".git"), "gitdir: "+filepath.Join(root, "main", ".git", "worktrees", "wt")+"\n")
	write(t, filepath.Join(root, "wt", "pkg", "f"), "")
	write(t, filepath.Join(root, "main", ".git", "modules", "lib", "HEAD"), "")
	write(t, filepath.Join(root, "main", "lib", ".git"), "gitdir: ../.git/modules/lib\n")
	write(t, filepath.Join(root, "plain", "f"), "")
	return root
}

func TestMainResolvesRepositories(t *testing.T) {
	root := layout(t)
	main := filepath.Join(root, "main")
	cases := []struct {
		name, path, want string
		ok               bool
	}{
		{"repo root", main, main, true},
		{"repo subdirectory", filepath.Join(main, "sub", "deep"), main, true},
		{"linked worktree", filepath.Join(root, "wt"), main, true},
		{"worktree subdirectory", filepath.Join(root, "wt", "pkg"), main, true},
		{"submodule is its own repo", filepath.Join(main, "lib"), filepath.Join(main, "lib"), true},
		{"not a repo", filepath.Join(root, "plain"), "", false},
	}
	for _, c := range cases {
		got, ok := Main(c.path)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: Main(%s) = (%q, %v), want (%q, %v)", c.name, c.path, got, ok, c.want, c.ok)
		}
	}
}

// A relative gitdir in a worktree's .git file resolves against the worktree.
func TestMainRelativeWorktreeGitdir(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "main", ".git", "worktrees", "wt", "commondir"), "../..\n")
	write(t, filepath.Join(root, "wt", ".git"), "gitdir: ../main/.git/worktrees/wt\n")
	if got, ok := Main(filepath.Join(root, "wt")); !ok || got != filepath.Join(root, "main") {
		t.Errorf("Main = (%q, %v), want the main repo", got, ok)
	}
}

func TestMainSeparateGitDir(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(root, "main checkout")
	linked := filepath.Join(root, "linked checkout")
	storage := filepath.Join(root, "git storage")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	check := func(t *testing.T, path, want string) {
		t.Helper()
		if got, ok := Main(path); !ok || got != want {
			t.Errorf("Main(%q) = (%q, %v), want (%q, true)", path, got, ok, want)
		}
	}
	git("-c", "init.templateDir=", "init", "--separate-git-dir", storage, main)
	git("-C", main, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "--allow-empty", "-m", "Fixture")
	git("-C", main, "worktree", "add", "--detach", linked)

	t.Run("missing backlink", func(t *testing.T) {
		check(t, linked, linked)
		check(t, main, main)
	})
	git("-C", main, "config", "extensions.worktreeConfig", "true")
	unrelated := filepath.Join(root, "other checkout")
	git("-c", "init.templateDir=", "init", unrelated)
	t.Run("wrong backlink", func(t *testing.T) {
		git("-C", main, "config", "--worktree", "core.worktree", unrelated)
		check(t, linked, linked)
	})
	git("-C", main, "config", "--worktree", "core.worktree", main)
	t.Run("configured primary checkout", func(t *testing.T) {
		check(t, linked, main)
		check(t, main, main)
	})
	t.Run("ignores invoking Git environment", func(t *testing.T) {
		t.Setenv("GIT_DIR", filepath.Join(unrelated, ".git"))
		t.Setenv("GIT_COMMON_DIR", filepath.Join(unrelated, ".git"))
		t.Setenv("GIT_WORK_TREE", unrelated)
		t.Setenv("GIT_CONFIG_COUNT", "1")
		t.Setenv("GIT_CONFIG_KEY_0", "core.worktree")
		t.Setenv("GIT_CONFIG_VALUE_0", unrelated)
		check(t, linked, main)
	})
	t.Run("Git unavailable", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		check(t, linked, linked)
	})
	t.Run("Git timeout", func(t *testing.T) {
		path := t.TempDir()
		git := filepath.Join(path, "git")
		write(t, git, "#!/bin/sh\nexec /bin/sleep 10\n")
		if err := os.Chmod(git, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", path)
		start := time.Now()
		check(t, linked, linked)
		if elapsed := time.Since(start); elapsed >= 8*time.Second {
			t.Errorf("Main waited %v for Git to return", elapsed)
		}
	})
}
