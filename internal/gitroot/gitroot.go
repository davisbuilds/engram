// Package gitroot finds the main repository a path belongs to. A linked
// worktree (`git worktree add`) belongs to the repository it was added from,
// so its root is that repository's, not the worktree directory's: Claude Code
// keys a project's auto memory by that root, and a project scope names it.
package gitroot

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Main returns the root of the main repository containing path, and whether
// path is inside a repository at all. It walks up to the nearest .git: a
// directory marks a repository root. A linked worktree's gitdir and commondir
// identify the main repository when Git metadata supplies its path. Otherwise
// a .git file marks its own root, including for submodules.
func Main(path string) (string, bool) {
	d := filepath.Clean(path)
	for {
		dotgit := filepath.Join(d, ".git")
		if fi, err := os.Stat(dotgit); err == nil {
			if fi.IsDir() {
				return d, true
			}
			if main, ok := worktreeMain(d, dotgit); ok {
				return main, true
			}
			return d, true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", false
		}
		d = parent
	}
}

// worktreeMain resolves a linked worktree's .git file to its main repository:
// the file names the worktree's gitdir, whose commondir locates the shared
// metadata for the main repository.
func worktreeMain(dir, dotgit string) (string, bool) {
	gitdir, ok := readGitdir(dir, dotgit)
	if !ok {
		return "", false
	}
	common, err := os.ReadFile(filepath.Join(gitdir, "commondir"))
	if err != nil {
		return "", false
	}
	commonDir := resolve(gitdir, strings.TrimSpace(string(common)))
	if filepath.Base(commonDir) == ".git" {
		return filepath.Dir(commonDir), true
	}
	return configuredWorktree(commonDir)
}

func configuredWorktree(commonDir string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "--git-dir=.", "rev-parse", "--show-toplevel")
	cmd.Dir = commonDir
	cmd.WaitDelay = 100 * time.Millisecond
	cmd.Env = slices.DeleteFunc(cmd.Environ(), func(value string) bool {
		return strings.HasPrefix(value, "GIT_")
	})
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	output, err := cmd.Output()
	if err != nil {
		return "", false
	}
	root := strings.TrimSuffix(string(output), "\n")
	if !filepath.IsAbs(root) {
		return "", false
	}
	commonInfo, err := os.Stat(commonDir)
	if err != nil {
		return "", false
	}
	rootInfo, err := os.Stat(root)
	if err != nil || os.SameFile(rootInfo, commonInfo) {
		return "", false
	}
	gitdir, ok := readGitdir(root, filepath.Join(root, ".git"))
	if !ok {
		return "", false
	}
	gitdirInfo, err := os.Stat(gitdir)
	if err != nil || !os.SameFile(commonInfo, gitdirInfo) {
		return "", false
	}
	return root, true
}

func readGitdir(dir, dotgit string) (string, bool) {
	info, err := os.Stat(dotgit)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	data, err := os.ReadFile(dotgit)
	if err != nil {
		return "", false
	}
	value, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return "", false
	}
	gitdir := strings.TrimSpace(value)
	if gitdir == "" {
		return "", false
	}
	return resolve(dir, gitdir), true
}

func resolve(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(base, p)
}
