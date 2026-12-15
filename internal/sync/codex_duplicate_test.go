package sync

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/davisbuilds/engram/internal/marker"
)

func ownedNotes(t *testing.T, extDir, name string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(filepath.Join(extDir, "notes"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		path := filepath.Join(extDir, "notes", e.Name())
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if n, _, ok := marker.CodexNoteName(string(b)); ok && n == name {
			out[e.Name()] = string(b)
		}
	}
	return out
}

func duplicateAlphaNote(t *testing.T, tg CodexTarget) (kept, older string) {
	t.Helper()
	if _, err := tg.Apply(); err != nil {
		t.Fatal(err)
	}
	kept = tg.newNotePath("alpha", tg.now())
	older = filepath.Join(tg.notesDir(), "2000-01-01T00-00-00-alpha.md")
	writeAt(t, older, readOr(t, kept))
	return kept, older
}

func stalePaths(actions []Action) []string {
	var out []string
	for _, a := range actions {
		if a.Kind == Stale {
			out = append(out, a.Path)
		}
	}
	sort.Strings(out)
	return out
}

func TestCodexFullSyncLeavesOneCurrentCopyOfADuplicatedNote(t *testing.T) {
	dir := t.TempDir()
	kept, older := duplicateAlphaNote(t, codexTarget(dir, mem("alpha")))
	edited := mem("alpha")
	edited.Body = "corrected lesson\n"
	tg := codexTarget(dir, edited)

	plan, err := tg.Plan()
	if err != nil {
		t.Fatal(err)
	}
	if got := stalePaths(plan); len(got) != 1 || got[0] != older {
		t.Errorf("STALE = %v, want only the older copy %s", got, older)
	}
	if _, err := tg.Apply(); err != nil {
		t.Fatal(err)
	}
	notes := ownedNotes(t, dir, "alpha")
	if len(notes) != 1 {
		t.Fatalf("owned alpha notes = %d, want 1: %v", len(notes), notes)
	}
	if got := notes[filepath.Base(kept)]; !strings.Contains(got, "corrected lesson") {
		t.Errorf("surviving note is not current:\n%s", got)
	}
	again, err := tg.Plan()
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Errorf("second plan = %v, want none", again)
	}
}

func TestCodexStaleRemovesEveryCopyOfARetiredNote(t *testing.T) {
	dir := t.TempDir()
	kept, older := duplicateAlphaNote(t, codexTarget(dir, mem("alpha")))
	tg := codexTarget(dir)

	plan, err := tg.Plan()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{older, kept}
	sort.Strings(want)
	if got := stalePaths(plan); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("STALE = %v, want %v", got, want)
	}
	if _, err := tg.Apply(); err != nil {
		t.Fatal(err)
	}
	if notes := ownedNotes(t, dir, "alpha"); len(notes) != 0 {
		t.Errorf("owned alpha notes left = %v", notes)
	}
}

func TestCodexKeepStaleHoldsDuplicateRemoval(t *testing.T) {
	dir := t.TempDir()
	duplicateAlphaNote(t, codexTarget(dir, mem("alpha")))
	tg := codexTarget(dir)
	tg.KeepStale = true
	plan, err := tg.Plan()
	if err != nil {
		t.Fatal(err)
	}
	if got := stalePaths(plan); len(got) != 0 {
		t.Errorf("STALE = %v, want none while removals are held", got)
	}
}

func TestPurgeRemovesEveryCodexCopy(t *testing.T) {
	dir := t.TempDir()
	duplicateAlphaNote(t, codexTarget(dir, mem("alpha"), mem("beta")))
	p := Purge{CodexExtDir: dir, Names: []string{"alpha"}}
	plan, err := p.Plan()
	if err != nil {
		t.Fatal(err)
	}
	if got := stalePaths(plan); len(got) != 2 {
		t.Errorf("planned removals = %v, want both alpha copies", got)
	}
	if _, err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	if notes := ownedNotes(t, dir, "alpha"); len(notes) != 0 {
		t.Errorf("forgotten alpha notes left = %v", notes)
	}
	if notes := ownedNotes(t, dir, "beta"); len(notes) != 1 {
		t.Errorf("beta notes = %v, want its one note kept", notes)
	}
}
