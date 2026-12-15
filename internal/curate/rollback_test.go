package curate

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davisbuilds/engram/internal/lock"
	"github.com/davisbuilds/engram/internal/schema"
	"github.com/davisbuilds/engram/internal/store"
)

// tree returns every regular file under root but the apply lock (which Apply
// creates) as path -> mode and content.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || d.Name() == lock.Name {
			return err
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		rel, _ := filepath.Rel(root, p)
		out[rel] = info.Mode().Perm().String() + " " + string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, before, after map[string]string) {
	t.Helper()
	for p, v := range before {
		if got, ok := after[p]; !ok {
			t.Errorf("%s was not restored", p)
		} else if got != v {
			t.Errorf("%s = %q, want %q", p, got, v)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("%s was left behind", p)
		}
	}
}

func edited(name, body string) *schema.CanonicalMemory {
	m := mem(name)
	m.Body = body
	return m
}

// A write that fails midway rolls the whole batch back: the update already made
// is undone, the merged memory already written is removed, and each file keeps
// its mode.
func TestApplyRollsBackAFailedBatch(t *testing.T) {
	root := t.TempDir()
	seed(t, root, corpus("a", "b", "c")...)
	if err := os.Chmod(filepath.Join(root, "a.md"), 0o644); err != nil {
		t.Fatal(err)
	}
	// WHY: A file where the tombstone directory belongs makes the merge's forget fail
	// after the merged memory is written.
	if err := os.WriteFile(filepath.Join(root, ".forgotten"), []byte("in the way\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	ops := []Operation{
		{Op: OpUpdate, Name: "a", Memory: edited("a", "new\n")},
		{Op: OpMerge, Sources: []string{"b", "c"}, Memory: mem("bc")},
	}
	applied, err := Apply(root, ops)
	if err == nil {
		t.Fatal("Apply succeeded; want the forget to fail")
	}
	if !strings.Contains(err.Error(), "rolled back") {
		t.Errorf("err = %v, want it to say the batch was rolled back", err)
	}
	if len(applied) != 0 {
		t.Errorf("applied = %+v, want nothing after a rollback", applied)
	}
	sameTree(t, before, tree(t, root))
}

// Save reports a path occupied by something discovery did not index as a
// conflict, not an error. Apply must treat it as a failure: the add did not
// happen, and the remove before it, tombstone included, is undone.
func TestApplyFailsAnAddBlockedOnDisk(t *testing.T) {
	root := t.TempDir()
	seed(t, root, corpus("a", "b")...)
	if err := os.Mkdir(filepath.Join(root, "x.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	ops := []Operation{
		{Op: OpRemove, Name: "b", Reason: "old"},
		{Op: OpAdd, Memory: mem("x")},
	}
	if _, err := Apply(root, ops); err == nil {
		t.Fatal("Apply succeeded although x.md is a directory")
	}
	sameTree(t, before, tree(t, root))
	if _, _, found, _ := store.Load(root, "b"); !found {
		t.Error("the removed memory was not restored")
	}
}

// When the rollback itself cannot finish, Apply says so and reports what is
// still changed on disk, not which operations ran: here the update to b is
// undone, and only a.md, which the failing operation left blocked, differs.
func TestApplyReportsARollbackThatFails(t *testing.T) {
	root := t.TempDir()
	seed(t, root, corpus("a", "b")...)
	defer func(orig func(string, Operation) (Applied, error)) { applyStep = orig }(applyStep)
	applyStep = func(root string, op Operation) (Applied, error) {
		if op.Op == OpUpdate {
			return applyOne(root, op)
		}
		// WHY: Leave a.md where no file can be written back.
		if err := os.Remove(filepath.Join(root, "a.md")); err != nil {
			return Applied{}, err
		}
		if err := os.MkdirAll(filepath.Join(root, "a.md", "blocker"), 0o755); err != nil {
			return Applied{}, err
		}
		return Applied{}, errors.New("disk full")
	}
	ops := []Operation{
		{Op: OpUpdate, Name: "b", Memory: edited("b", "new\n")},
		{Op: OpRemove, Name: "a", Reason: "old"},
	}
	applied, err := Apply(root, ops)
	var partial *PartialApplyError
	if !errors.As(err, &partial) {
		t.Fatalf("err = %v, want a PartialApplyError", err)
	}
	if !strings.Contains(partial.Rollback.Error(), "a.md") {
		t.Errorf("rollback error = %v, want it to name a.md", partial.Rollback)
	}
	if !strings.Contains(err.Error(), "disk full") {
		t.Errorf("err = %v, want the original failure", err)
	}
	if len(applied) != 0 {
		t.Errorf("applied = %+v, want none: the update was rolled back", applied)
	}
	if strings.Join(partial.Unrestored, ",") != "a.md" {
		t.Errorf("unrestored = %v, want [a.md]", partial.Unrestored)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "b.md")); strings.Contains(string(b), "new") {
		t.Error("the update to b was not rolled back")
	}
}

// A memory file that is a symlink (discovery follows it) is restored as the same
// link: a save writes through the link, and rollback must put the target's
// content and mode back too.
func TestApplyRollbackRestoresASymlinkedMemory(t *testing.T) {
	root := t.TempDir()
	seed(t, root, corpus("b")...)
	target := filepath.Join(t.TempDir(), "a.md")
	original := "---\nname: a\ndescription: d\ntype: lesson\nscope: global\n---\nb\n"
	writeTestFile(t, target, original)
	link := filepath.Join(root, "a.md")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, ".forgotten"), "in the way\n")
	ops := []Operation{
		{Op: OpUpdate, Name: "a", Memory: edited("a", "new\n")},
		{Op: OpRemove, Name: "b", Reason: "old"},
	}
	if _, err := Apply(root, ops); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("err = %v, want a rolled-back failure", err)
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatalf("a.md is not the original symlink (readlink = %q, %v)", got, err)
	}
	if b, _ := os.ReadFile(target); string(b) != original {
		t.Errorf("the link's target was not restored:\n%s", b)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("the link's target mode was not kept (%v, %v)", info, err)
	}
}

// A saved plan applies over a store holding a symlink to a directory, and a
// plan batch that fails rolls back around it: the link stays the same link and
// nothing behind it is touched.
func TestApplyPlanKeepsADirectoryLink(t *testing.T) {
	root, shelf := dirLinkStore(t, "a", "b", "c")
	behind := tree(t, shelf)
	if _, err := ApplyPlan(root, testPlan(t, root, Operation{Op: OpRemove, Name: "b", Reason: "old"})); err != nil {
		t.Fatalf("ApplyPlan: %v", err)
	}

	if err := os.Mkdir(filepath.Join(root, "x.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	p := testPlan(
		t, root,
		Operation{Op: OpUpdate, Name: "a", Memory: edited("a", "new\n")},
		Operation{Op: OpRemove, Name: "c", Reason: "old"},
		Operation{Op: OpAdd, Memory: mem("x")},
	)
	if _, err := ApplyPlan(root, p); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("err = %v, want a rolled-back failure", err)
	}
	sameTree(t, before, tree(t, root))
	if got, err := os.Readlink(filepath.Join(root, "shelf")); err != nil || got != shelf {
		t.Errorf("shelf is not the original symlink (readlink = %q, %v)", got, err)
	}
	sameTree(t, behind, tree(t, shelf))
}

// A batch applied through a root that is a symlink to the store rolls back
// beneath the link: the store's files, a memory linked beneath it included, are
// restored, and the root stays the same link.
func TestApplyRollsBackBeneathALinkedRoot(t *testing.T) {
	link, real := linkedRoot(t, "a", "b", "c")
	target := filepath.Join(t.TempDir(), "l.md")
	writeTestFile(t, target, "---\nname: l\ndescription: d\ntype: lesson\nscope: global\n---\nb\n")
	if err := os.Symlink(target, filepath.Join(real, "l.md")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(real, ".forgotten"), "in the way\n")
	before := tree(t, real)
	ops := []Operation{
		{Op: OpUpdate, Name: "a", Memory: edited("a", "new\n")},
		{Op: OpUpdate, Name: "l", Memory: edited("l", "new\n")},
		{Op: OpMerge, Sources: []string{"b", "c"}, Memory: mem("bc")},
	}
	if _, err := Apply(link, ops); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("err = %v, want a rolled-back failure", err)
	}
	sameTree(t, before, tree(t, real))
	if got, err := os.Readlink(filepath.Join(real, "l.md")); err != nil || got != target {
		t.Errorf("l.md is not the original symlink (readlink = %q, %v)", got, err)
	}
	if got, err := os.Readlink(link); err != nil || got != real {
		t.Errorf("the root is not the original link (readlink = %q, %v)", got, err)
	}
}

// historyLinkStore returns a store holding names whose .forgotten is a symlink
// to hist, a directory outside it already holding a tombstone for b.
func historyLinkStore(t *testing.T, names ...string) (root, hist string) {
	t.Helper()
	root = t.TempDir()
	seed(t, root, corpus(names...)...)
	hist = t.TempDir()
	writeTestFile(t, filepath.Join(hist, "b.yaml"), "name: b\nforgotten_at: \"2026-01-01T00:00:00Z\"\npath: b.md\nmemory: earlier\n")
	if err := os.Symlink(hist, filepath.Join(root, ".forgotten")); err != nil {
		t.Fatal(err)
	}
	return root, hist
}

// Rollback restores a .forgotten symlink, not the history it points at, so a
// batch that tombstoned through it and then failed would report a rollback
// while the records outside the store stayed changed. Apply refuses the store
// before it writes anything: canonical, the link and the history behind it are
// left exactly as they were.
func TestApplyRefusesLinkedHistory(t *testing.T) {
	root, hist := historyLinkStore(t, "a", "b", "c")
	if err := os.Mkdir(filepath.Join(root, "x.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	before, behind := tree(t, root), tree(t, hist)
	ops := []Operation{
		{Op: OpUpdate, Name: "a", Memory: edited("a", "new\n")},
		{Op: OpRemove, Name: "b", Reason: "old"},
		{Op: OpAdd, Memory: mem("x")},
	}
	_, err := Apply(root, ops)
	if !errors.Is(err, ErrLinkedHistory) {
		t.Errorf("err = %v, want ErrLinkedHistory", err)
	}
	if err != nil && strings.Contains(err.Error(), "rolled back") {
		t.Errorf("err = %v claims a rollback", err)
	}
	sameTree(t, before, tree(t, root))
	sameTree(t, behind, tree(t, hist))
	if got, err := os.Readlink(filepath.Join(root, ".forgotten")); err != nil || got != hist {
		t.Errorf(".forgotten is not the original link (readlink = %q, %v)", got, err)
	}
}

// A .forgotten link is refused whatever it points at: a directory, a file, or
// nothing. Discovery and the batch would each read or write through it.
func TestApplyRefusesAnyHistoryLink(t *testing.T) {
	for name, target := range map[string]func(t *testing.T) string{
		"directory": func(t *testing.T) string { return t.TempDir() },
		"file": func(t *testing.T) string {
			p := filepath.Join(t.TempDir(), "history")
			writeTestFile(t, p, "not a directory\n")
			return p
		},
		"dangling": func(t *testing.T) string { return filepath.Join(t.TempDir(), "gone") },
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			seed(t, root, corpus("a", "b")...)
			if err := os.Symlink(target(t), filepath.Join(root, ".forgotten")); err != nil {
				t.Fatal(err)
			}
			before := tree(t, root)
			if _, err := Apply(root, []Operation{{Op: OpRemove, Name: "b", Reason: "old"}}); !errors.Is(err, ErrLinkedHistory) {
				t.Errorf("Apply: err = %v, want ErrLinkedHistory", err)
			}
			if _, err := Fingerprint(root); !errors.Is(err, ErrLinkedHistory) {
				t.Errorf("Fingerprint: err = %v, want ErrLinkedHistory", err)
			}
			sameTree(t, before, tree(t, root))
		})
	}
}

// A tombstone that is itself a symlink to a file stays supported: forgetting
// its name again moves the link aside as the earlier record, and a failed batch
// puts the link back without touching the file it points at.
func TestApplyRollbackRestoresALinkedTombstone(t *testing.T) {
	root := t.TempDir()
	seed(t, root, corpus("a", "b")...)
	target := filepath.Join(t.TempDir(), "b.yaml")
	writeTestFile(t, target, "name: b\nforgotten_at: \"2026-01-01T00:00:00Z\"\npath: b.md\nmemory: earlier\n")
	link := filepath.Join(root, ".forgotten", "b.yaml")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "x.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	ops := []Operation{{Op: OpRemove, Name: "b", Reason: "old"}, {Op: OpAdd, Memory: mem("x")}}
	if _, err := Apply(root, ops); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("err = %v, want a rolled-back failure", err)
	}
	sameTree(t, before, tree(t, root))
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Errorf("b.yaml is not the original link (readlink = %q, %v)", got, err)
	}
	if _, err := os.Lstat(filepath.Join(root, ".forgotten", "b.1.yaml")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the archived record was left behind: %v", err)
	}
	if b, _ := os.ReadFile(target); !strings.Contains(string(b), "earlier") {
		t.Errorf("the linked tombstone's target changed: %q", b)
	}
}

// The snapshot covers canonical's own files, not Git's or the lock's: a restore
// leaves them as they are.
func TestRestoreLeavesGitAndRuntimeFilesAlone(t *testing.T) {
	root := t.TempDir()
	seed(t, root, corpus("a")...)
	for _, p := range []string{".git/HEAD", ".engram.lock", ".engram-1.tmp"} {
		writeTestFile(t, filepath.Join(root, p), "before\n")
	}
	snap, err := takeSnapshot(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".git/HEAD", ".engram.lock", ".engram-1.tmp"} {
		writeTestFile(t, filepath.Join(root, p), "after\n")
	}
	writeTestFile(t, filepath.Join(root, ".git", "ORIG_HEAD"), "new\n")
	writeTestFile(t, filepath.Join(root, "a.md"), "changed\n")
	if err := snap.restore(root); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".git/HEAD", ".engram.lock", ".engram-1.tmp", ".git/ORIG_HEAD"} {
		if b, _ := os.ReadFile(filepath.Join(root, p)); string(b) == "before\n" || len(b) == 0 {
			t.Errorf("restore touched %s (now %q)", p, b)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.md")); string(b) == "changed\n" {
		t.Error("restore did not put a.md back")
	}
}

func writeTestFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
