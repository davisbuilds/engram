package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// codexNotesFor lists the canonical names of the engram notes in a Codex home.
func codexNotesFor(t *testing.T, codexHome string) map[string]bool {
	t.Helper()
	dir := filepath.Join(codexHome, "memories", "extensions", "engram", "notes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if _, rest, ok := strings.Cut(string(b), "canonical="); ok {
			got[strings.Fields(rest)[0]] = true
		}
	}
	return got
}

// Codex has one notes directory for every cwd, so propagating from one project
// must not delete the notes another project's run rendered; a retired memory's
// note is still removed by a run that can see it.
func TestCodexNotesSurviveARunFromAnotherProject(t *testing.T) {
	for _, cmd := range []string{"sync", "reconcile"} {
		t.Run(cmd, func(t *testing.T) {
			dir := t.TempDir()
			canon := filepath.Join(dir, "canonical")
			codex := filepath.Join(dir, "codex")
			writeFile(t, filepath.Join(canon, "alpha-lesson.md"),
				"---\nname: alpha-lesson\ndescription: d\ntype: lesson\nscope: project:alpha\n---\nbody\n")
			writeFile(t, filepath.Join(canon, "beta-lesson.md"),
				"---\nname: beta-lesson\ndescription: d\ntype: lesson\nscope: project:beta\n---\nbody\n")
			cfg := filepath.Join(dir, "c.yaml")
			writeFile(t, cfg, "canonical_root: "+canon+"\nharnesses:\n  claude-code:\n    home: "+
				filepath.Join(dir, "claude")+"\n  codex:\n    home: "+codex+"\n")
			defer silenceStdout(t)()
			run := func(cwd string) {
				t.Helper()
				if code := Run([]string{cmd, "--apply", "--config", cfg, "--cwd", cwd, "--json"}); code != exitOK {
					t.Fatalf("%s --apply from %s exit = %d, want %d", cmd, cwd, code, exitOK)
				}
			}

			run(filepath.Join(dir, "w", "alpha"))
			run(filepath.Join(dir, "w", "beta"))
			if got := codexNotesFor(t, codex); !got["alpha-lesson"] || !got["beta-lesson"] {
				t.Fatalf("after runs from alpha then beta, Codex notes = %v; want both", got)
			}

			if err := os.Remove(filepath.Join(canon, "alpha-lesson.md")); err != nil {
				t.Fatal(err)
			}
			run(filepath.Join(dir, "w", "beta"))
			if !codexNotesFor(t, codex)["alpha-lesson"] {
				t.Error("a run from beta removed a note only alpha can see")
			}
			run(filepath.Join(dir, "w", "alpha"))
			if codexNotesFor(t, codex)["alpha-lesson"] {
				t.Error("a run from alpha kept the note of a retired alpha memory")
			}
		})
	}
}

// The agent axis narrows a session the same way cwd does: a note a --agent
// claude run rendered into the shared Codex directory is not stale to a
// --agent codex run from the same cwd.
func TestCodexNotesSurviveARunAsAnotherAgent(t *testing.T) {
	dir := t.TempDir()
	canon := filepath.Join(dir, "canonical")
	codex := filepath.Join(dir, "codex")
	writeFile(t, filepath.Join(canon, "claude-only.md"),
		"---\nname: claude-only\ndescription: d\ntype: lesson\nscope: global\napplies_to:\n  agents: [claude]\n---\nbody\n")
	cfg := filepath.Join(dir, "c.yaml")
	writeFile(t, cfg, "canonical_root: "+canon+"\nharnesses:\n  claude-code:\n    home: "+
		filepath.Join(dir, "claude")+"\n  codex:\n    home: "+codex+"\n")
	defer silenceStdout(t)()
	for _, agent := range []string{"claude", "codex"} {
		if code := Run([]string{"sync", "--apply", "--config", cfg, "--cwd", dir, "--agent", agent, "--json"}); code != exitOK {
			t.Fatalf("sync --agent %s exit = %d, want %d", agent, code, exitOK)
		}
	}
	if !codexNotesFor(t, codex)["claude-only"] {
		t.Error("a --agent codex run removed a note only a claude session can see")
	}
}

// A config listing only claude-code (a scratch area) must not write the
// unlisted Codex harness at its default, real home.
func TestPartialHarnessConfigLeavesTheUnlistedHarnessAlone(t *testing.T) {
	dir := t.TempDir()
	canon := filepath.Join(dir, "canonical")
	writeFile(t, filepath.Join(canon, "a-mem.md"),
		"---\nname: a-mem\ndescription: d\ntype: lesson\nscope: global\n---\nbody\n")
	cfg := filepath.Join(dir, "c.yaml")
	writeFile(t, cfg, "canonical_root: "+canon+"\nharnesses:\n  claude-code:\n    home: "+filepath.Join(dir, "claude")+"\n")
	defer silenceStdout(t)()
	if code := Run([]string{"sync", "--apply", "--config", cfg, "--cwd", dir, "--json"}); code != exitOK {
		t.Fatalf("sync --apply exit = %d, want %d", code, exitOK)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "memories", "extensions", "engram")); err == nil {
		t.Error("sync wrote the unlisted codex harness at the default home")
	}
}

func TestCodexProjectNotesFollowLinkedWorktree(t *testing.T) {
	for _, test := range []struct {
		cmd      string
		separate bool
	}{
		{cmd: "sync"},
		{cmd: "reconcile"},
		{cmd: "sync", separate: true},
		{cmd: "reconcile", separate: true},
	} {
		name := test.cmd
		if test.separate {
			name += "/separate-git-dir"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			repo := filepath.Join(dir, "alpha")
			worktree := filepath.Join(dir, "alternate")
			other := filepath.Join(repo, "beta")
			git := func(args ...string) {
				t.Helper()
				c := exec.Command("git", args...)
				c.Dir = dir
				if out, err := c.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			if test.separate {
				git("-c", "init.templateDir=", "init", "--separate-git-dir", filepath.Join(dir, "git-storage"), repo)
				git("-C", repo, "config", "extensions.worktreeConfig", "true")
				git("-C", repo, "config", "--worktree", "core.worktree", "../alpha")
			} else {
				git("-c", "init.templateDir=", "init", repo)
			}
			git("-C", repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "--allow-empty", "-m", "Fixture")
			git("-C", repo, "worktree", "add", "--detach", worktree)
			git("-c", "init.templateDir=", "init", other)
			workdir := filepath.Join(worktree, "src")
			writeFile(t, filepath.Join(workdir, "fixture.txt"), "fixture\n")

			canon := filepath.Join(dir, "canonical")
			codex := filepath.Join(dir, "codex")
			cfg := filepath.Join(dir, "config.yaml")
			writeFile(t, cfg, "canonical_root: "+canon+"\nharnesses:\n  codex:\n    home: "+codex+"\n")
			note := func(name, constraint string) string {
				path := filepath.Join(canon, name+".md")
				writeFile(t, path, "---\nname: "+name+"\ndescription: d\ntype: lesson\nscope: project:alpha\n"+constraint+"---\nbody\n")
				return path
			}
			retired := note("retired", "")
			note("checkout-only", "applies_to:\n  cwd: ["+repo+"]\n")
			note("worktree-only", "applies_to:\n  cwd: ["+worktree+"/**]\n")
			run := func(cwd string) {
				t.Helper()
				if code, env := runEnvelope(t, test.cmd, "--apply", "--config", cfg, "--cwd", cwd); code != exitOK {
					t.Fatalf("%s from %s: %v", test.cmd, cwd, env)
				}
			}
			run(repo)
			if got := codexNotesFor(t, codex); !got["retired"] || !got["checkout-only"] || got["worktree-only"] {
				t.Fatalf("main checkout notes = %v", got)
			}
			if err := os.Remove(retired); err != nil {
				t.Fatal(err)
			}
			run(other)
			if got := codexNotesFor(t, codex); !got["retired"] || !got["checkout-only"] || got["worktree-only"] {
				t.Errorf("unrelated nested repository changed notes: %v", got)
			}
			retired = note("retired", "")
			run(repo)
			if err := os.Remove(retired); err != nil {
				t.Fatal(err)
			}
			code, env := runEnvelope(t, "status", "--config", cfg, "--cwd", workdir)
			if code != exitOK {
				t.Fatal(env)
			}
			absent := statusHarness(t, env, "codex")["canonical_absent"].([]any)
			if len(absent) != 1 || absent[0].(map[string]any)["name"] != "worktree-only" ||
				absent[0].(map[string]any)["reason"] != "missing_render" {
				t.Errorf("linked worktree missing render = %v, want worktree-only marked missing_render", absent)
			}
			run(workdir)
			if got := codexNotesFor(t, codex); got["retired"] || !got["checkout-only"] || !got["worktree-only"] {
				t.Errorf("linked worktree notes = %v, want checkout-only and worktree-only", got)
			}
		})
	}
}
