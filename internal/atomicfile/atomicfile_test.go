package atomicfile

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func writeTestFile(t *testing.T, path, content string, perm fs.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
}

func assertFile(t *testing.T, path string, perm fs.FileMode) {
	const want = "new\n"
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", path, got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != perm {
		t.Errorf("%s mode = %v, want %v", path, info.Mode().Perm(), perm)
	}
}

func assertLink(t *testing.T, link, want string) {
	t.Helper()
	got, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("%s is no longer a symlink: %v", link, err)
	}
	if got != want {
		t.Errorf("%s points at %q, want %q", link, got, want)
	}
}

func TestWriteKeepsTheExistingMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.md")
	writeTestFile(t, path, "old\n", 0o644)
	if err := Write(path, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, 0o644)
}

func TestWriteCreatesANewFileOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "m.md")
	if err := Write(path, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, 0o600)
}

func TestWriteGoesThroughASymlink(t *testing.T) {
	target := filepath.Join(t.TempDir(), "MEMORY.md")
	writeTestFile(t, target, "old\n", 0o644)
	link := filepath.Join(t.TempDir(), "MEMORY.md")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Write(link, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	assertLink(t, link, target)
	assertFile(t, target, 0o644)
}

func TestWriteFollowsARelativeSymlinkChain(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "store", "m.md")
	writeTestFile(t, target, "old\n", 0o640)
	middle := filepath.Join(dir, "middle.md")
	if err := os.Symlink(filepath.Join("store", "m.md"), middle); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink("middle.md", link); err != nil {
		t.Fatal(err)
	}
	if err := Write(link, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	assertLink(t, link, "middle.md")
	assertLink(t, middle, filepath.Join("store", "m.md"))
	assertFile(t, target, 0o640)
}

func TestWriteCreatesTheTargetOfADanglingSymlink(t *testing.T) {
	target := filepath.Join(t.TempDir(), "m.md")
	link := filepath.Join(t.TempDir(), "m.md")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Write(link, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	assertLink(t, link, target)
	assertFile(t, target, 0o600)
}

func TestWriteLeavesNoTemporaryBehind(t *testing.T) {
	dir := t.TempDir()
	if err := Write(filepath.Join(dir, "m.md"), []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("dir holds %d entries, want only m.md", len(entries))
	}
}

func TestWriteResolvesADanglingLinkThroughADirectoryLinkPhysically(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "real", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("real", "nested"), filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(dir, "notes.md")
	writeTestFile(t, unrelated, "unrelated\n", 0o644)
	link := filepath.Join(dir, "MEMORY.md")
	if err := os.Symlink("alias/../notes.md", link); err != nil {
		t.Fatal(err)
	}
	if err := Write(link, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(unrelated); string(got) != "unrelated\n" {
		t.Errorf("wrote an unrelated file: %q", got)
	}
	assertFile(t, filepath.Join(dir, "real", "notes.md"), 0o600)
}
