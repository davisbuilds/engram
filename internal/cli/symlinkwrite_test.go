package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func linkTo(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func assertWrittenThrough(t *testing.T, link, target, want string) {
	t.Helper()
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatalf("%s was replaced (readlink = %q, %v), want a link to %s", link, got, err, target)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), want) {
		t.Errorf("link target was not written:\n%s", got)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("link target mode = %v, want -rw-r--r--", info.Mode().Perm())
	}
}

func TestSyncWritesThroughASymlinkedIndex(t *testing.T) {
	claude, c := sharedFixture(t)
	target := filepath.Join(t.TempDir(), "MEMORY.md")
	writeFile(t, target, "- [Native](native.md) — kept\n")
	index := filepath.Join(claude, "projects", "-work-x", "memory", "MEMORY.md")
	linkTo(t, target, index)
	defer silenceStdout(t)()

	if code := Run(append([]string{"sync", "--apply", "--cwd", "/work/x"}, c...)); code != exitOK {
		t.Fatalf("sync exit = %d, want %d", code, exitOK)
	}
	assertWrittenThrough(t, index, target, "<!-- engram name=p-mem -->")
}

func TestRememberForceWritesThroughASymlinkedMemory(t *testing.T) {
	dir := t.TempDir()
	canon := filepath.Join(dir, "canonical")
	target := filepath.Join(t.TempDir(), "a-mem.md")
	writeFile(t, target, "---\nname: a-mem\ndescription: hand\ntype: lesson\nscope: global\n---\nold\n")
	linkTo(t, target, filepath.Join(canon, "a-mem.md"))
	cfg := filepath.Join(dir, "c.yaml")
	writeFile(t, cfg, "canonical_root: "+canon+"\n")
	defer silenceStdout(t)()

	args := []string{"remember", "--name", "a-mem", "--description", "d", "--type", "lesson", "--scope", "global", "--force", "--config", cfg, "--json"}
	if code := Run(args); code != exitOK {
		t.Fatalf("remember exit = %d, want %d", code, exitOK)
	}
	assertWrittenThrough(t, filepath.Join(canon, "a-mem.md"), target, "description: d\n")
}
