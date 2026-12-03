package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davisbuilds/engram/internal/importer"
	"github.com/davisbuilds/engram/internal/schema"
	"github.com/davisbuilds/engram/internal/store"
)

func claudeImport(cand *schema.CanonicalMemory) []importGather {
	return []importGather{{
		harness: "claude-code",
		result:  importer.Result{Memories: []*schema.CanonicalMemory{cand}, ScopeAuthoritative: true},
	}}
}

// Canonical written before the importer began stamping provenance.source must not
// conflict forever with every later import of an unchanged native. The dry-run
// has to report the same outcome apply will produce (updated, not conflict).
func TestMergeImportsProvenanceBackfillIsNotAConflict(t *testing.T) {
	stored := mem("global", "d", "b")
	stored.Provenance = schema.Provenance{Origin: "import:claude-code"}
	cand := mem("global", "d", "b")
	cand.Provenance = schema.Provenance{Origin: "import:claude-code", Source: "m.md"}

	merged, entries, hadConflict, _, err := mergeImports("", []*schema.CanonicalMemory{stored}, claudeImport(cand), nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	if hadConflict {
		t.Error("a provenance-only difference must not register as a conflict")
	}
	got := entries[0]["results"].([]map[string]string)
	if got[0]["outcome"] != "updated" {
		t.Errorf("outcome = %v, want updated (provenance backfill)", got)
	}
	if _, has := got[0]["differs"]; has {
		t.Errorf("a non-conflict outcome should not carry a differs list: %v", got)
	}
	if merged[0].Provenance.Source != "m.md" {
		t.Errorf("merged provenance.source = %q, want backfilled m.md", merged[0].Provenance.Source)
	}
}

// A real content change must still conflict, and say which fields differ so the
// operator does not have to diff files by hand to find out why.
func TestMergeImportsConflictNamesTheDifferingFields(t *testing.T) {
	stored := mem("global", "d", "old body")
	stored.Provenance = schema.Provenance{Origin: "import:claude-code"}
	cand := mem("global", "d", "new body")
	cand.Provenance = schema.Provenance{Origin: "import:claude-code", Source: "m.md"}

	_, entries, hadConflict, _, err := mergeImports("", []*schema.CanonicalMemory{stored}, claudeImport(cand), nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	if !hadConflict {
		t.Fatal("a body change must conflict")
	}
	got := entries[0]["results"].([]map[string]string)
	if got[0]["outcome"] != "conflict" || got[0]["differs"] != "provenance,body" {
		t.Errorf("result = %v, want conflict differing in provenance,body", got)
	}
}

// End to end against the real filesystem, reproducing the field failure: a
// canonical file stored without provenance.source, then re-imported.
func TestImportApplyBackfillsProvenanceThenSettles(t *testing.T) {
	canon, claudeMem, _, args := setupTwoHarnesses(t)
	defer silenceStdout(t)()
	file := filepath.Join(canon, "claude-lesson.md")

	if code := Run(append([]string{"import", "claude-code", "--apply"}, args...)); code != exitOK {
		t.Fatalf("first import exit = %d, want %d", code, exitOK)
	}
	written, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// WHY: Age the canonical file: strip the source stamp an older importer never wrote.
	var aged []string
	for _, ln := range strings.Split(string(written), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(ln), "source:") {
			aged = append(aged, ln)
		}
	}
	if len(aged) == len(strings.Split(string(written), "\n")) {
		t.Fatalf("fixture invalid: importer wrote no provenance.source to strip:\n%s", written)
	}
	writeFile(t, file, strings.Join(aged, "\n"))

	if code := Run(append([]string{"import", "claude-code", "--apply"}, args...)); code != exitOK {
		t.Fatalf("re-import of an aged canonical exit = %d, want %d (provenance-only diff is not a conflict)", code, exitOK)
	}
	healed, _ := os.ReadFile(file)
	if string(healed) != string(written) {
		t.Errorf("provenance was not backfilled to the importer's shape:\nwant:\n%s\ngot:\n%s", written, healed)
	}
	_ = claudeMem

	if code := Run(append([]string{"import", "claude-code", "--apply"}, args...)); code != exitOK {
		t.Errorf("third import exit = %d, want %d", code, exitOK)
	}
	again, _ := os.ReadFile(file)
	if string(again) != string(healed) {
		t.Error("import is not idempotent after backfill")
	}
}

// A native and its canonical both edited since import are a genuine conflict:
// exit 3, canonical left untouched, and the result names the field so the cause
// is visible.
func TestImportApplyBodyDriftConflictsAndReportsDiffers(t *testing.T) {
	canon, claudeMem, _, args := setupTwoHarnesses(t)
	file := filepath.Join(canon, "claude-lesson.md")

	func() {
		defer silenceStdout(t)()
		if code := Run(append([]string{"import", "claude-code", "--apply"}, args...)); code != exitOK {
			t.Fatalf("first import exit = %d", code)
		}
	}()
	editCanonicalBody(t, file)
	before, _ := os.ReadFile(file)

	writeFile(t, filepath.Join(claudeMem, "lesson-a.md"),
		"---\nname: claude-lesson\ndescription: a claude lesson\nmetadata:\n  type: lesson\n---\nclaude body, edited later\n")

	var code int
	out := captureStdout(t, func() {
		code = Run(append([]string{"import", "claude-code", "--apply"}, args...))
	})
	if code != exitConflicts {
		t.Fatalf("exit = %d, want %d (native drift is a conflict)", code, exitConflicts)
	}
	after, _ := os.ReadFile(file)
	if string(before) != string(after) {
		t.Error("a conflicting import must leave canonical untouched")
	}
	var env struct {
		Data struct {
			Results []map[string]string `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("envelope: %v\n%s", err, out)
	}
	if len(env.Data.Results) != 1 || env.Data.Results[0]["outcome"] != "conflict" || env.Data.Results[0]["differs"] != "body" {
		t.Errorf("results = %v, want one conflict differing in body", env.Data.Results)
	}
}

// The dry-run must say what apply would do with each candidate, not merely list
// them: created for a new name, unchanged once it is imported.
func TestImportDryRunReportsPerMemoryOutcome(t *testing.T) {
	_, _, _, args := setupTwoHarnesses(t)

	outcomeOf := func() string {
		out := captureStdout(t, func() {
			if code := Run(append([]string{"import", "claude-code"}, args...)); code != exitOK {
				t.Fatalf("dry-run exit = %d", code)
			}
		})
		var env struct {
			Data struct {
				Memories []map[string]string `json:"memories"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(out), &env); err != nil || len(env.Data.Memories) != 1 {
			t.Fatalf("envelope: err=%v\n%s", err, out)
		}
		return env.Data.Memories[0]["outcome"]
	}

	if got := outcomeOf(); got != "created" {
		t.Errorf("before import: outcome = %q, want created", got)
	}
	func() {
		defer silenceStdout(t)()
		if code := Run(append([]string{"import", "claude-code", "--apply"}, args...)); code != exitOK {
			t.Fatalf("apply exit = %d", code)
		}
	}()
	if got := outcomeOf(); got != "unchanged" {
		t.Errorf("after import: outcome = %q, want unchanged", got)
	}
}

// twoNatives extends the two-harness fixture with a second Claude native so a
// refresh of one name can be shown not to touch the other.
func twoNatives(t *testing.T) (canon, claudeMem string, args []string) {
	t.Helper()
	canon, claudeMem, _, args = setupTwoHarnesses(t)
	writeFile(t, filepath.Join(claudeMem, "lesson-b.md"),
		"---\nname: other-lesson\ndescription: another lesson\nmetadata:\n  type: lesson\n---\nother body\n")
	return canon, claudeMem, args
}

// editCanonicalBody appends to a canonical memory's body, as a curated edit
// would, so a later native edit makes the two sides diverge.
func editCanonicalBody(t *testing.T, file string) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, string(b)+"curated addition\n")
}

func editNative(t *testing.T, claudeMem, file, name, body string) {
	t.Helper()
	writeFile(t, filepath.Join(claudeMem, file),
		"---\nname: "+name+"\ndescription: edited desc\nmetadata:\n  type: lesson\n---\n"+body+"\n")
}

// --refresh <name> is the explicit, per-name way to take an edited native's
// content into canonical when both sides moved. It overwrites only the named
// conflict; another
// conflicting memory is left alone (and still reported), and the dry-run shows
// what would be overwritten first.
func TestImportRefreshOverwritesOnlyTheNamedConflict(t *testing.T) {
	canon, claudeMem, args := twoNatives(t)
	func() {
		defer silenceStdout(t)()
		if code := Run(append([]string{"import", "claude-code", "--apply"}, args...)); code != exitOK {
			t.Fatalf("seed import exit = %d", code)
		}
	}()
	editCanonicalBody(t, filepath.Join(canon, "claude-lesson.md"))
	editCanonicalBody(t, filepath.Join(canon, "other-lesson.md"))
	otherBefore, _ := os.ReadFile(filepath.Join(canon, "other-lesson.md"))
	editNative(t, claudeMem, "lesson-a.md", "claude-lesson", "claude body v2")
	editNative(t, claudeMem, "lesson-b.md", "other-lesson", "other body v2")

	rows := func(extra ...string) (int, map[string]map[string]string) {
		var code int
		out := captureStdout(t, func() {
			code = Run(append(append([]string{"import", "claude-code"}, extra...), args...))
		})
		var env struct {
			Data struct {
				Memories []map[string]string `json:"memories"`
				Results  []map[string]string `json:"results"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(out), &env); err != nil {
			t.Fatalf("envelope: %v\n%s", err, out)
		}
		by := map[string]map[string]string{}
		for _, r := range append(env.Data.Memories, env.Data.Results...) {
			by[r["name"]] = r
		}
		return code, by
	}

	_, dry := rows("--refresh", "claude-lesson")
	if dry["claude-lesson"]["outcome"] != "updated" || !strings.Contains(dry["claude-lesson"]["differs"], "body") {
		t.Errorf("dry-run refreshed row = %v, want updated with differs naming body", dry["claude-lesson"])
	}
	if dry["other-lesson"]["outcome"] != "conflict" {
		t.Errorf("dry-run other row = %v, want conflict", dry["other-lesson"])
	}
	if got, _ := os.ReadFile(filepath.Join(canon, "claude-lesson.md")); strings.Contains(string(got), "v2") {
		t.Fatal("dry-run must not write")
	}

	code, applied := rows("--apply", "--refresh", "claude-lesson")
	if code != exitConflicts {
		t.Errorf("exit = %d, want %d (the un-refreshed conflict still stands)", code, exitConflicts)
	}
	if applied["claude-lesson"]["outcome"] != "updated" || !strings.Contains(applied["claude-lesson"]["differs"], "body") {
		t.Errorf("applied row = %v, want updated, recording what was overwritten", applied["claude-lesson"])
	}
	got, _ := os.ReadFile(filepath.Join(canon, "claude-lesson.md"))
	if !strings.Contains(string(got), "claude body v2") {
		t.Errorf("named memory was not refreshed:\n%s", got)
	}
	otherAfter, _ := os.ReadFile(filepath.Join(canon, "other-lesson.md"))
	if string(otherBefore) != string(otherAfter) {
		t.Error("a memory not named in --refresh must be left untouched")
	}
}

// A typo'd or non-candidate name must fail loudly instead of silently refreshing
// nothing, and must write nothing.
func TestImportRefreshRejectsUnknownName(t *testing.T) {
	canon, claudeMem, args := twoNatives(t)
	func() {
		defer silenceStdout(t)()
		if code := Run(append([]string{"import", "claude-code", "--apply"}, args...)); code != exitOK {
			t.Fatalf("seed import exit = %d", code)
		}
	}()
	editNative(t, claudeMem, "lesson-a.md", "claude-lesson", "claude body v2")
	before, _ := os.ReadFile(filepath.Join(canon, "claude-lesson.md"))

	defer silenceStdout(t)()
	if code := Run(append([]string{"import", "claude-code", "--apply", "--refresh", "claude-lessno"}, args...)); code != exitUsage {
		t.Errorf("exit = %d, want %d (unknown --refresh name)", code, exitUsage)
	}
	after, _ := os.ReadFile(filepath.Join(canon, "claude-lesson.md"))
	if string(before) != string(after) {
		t.Error("a rejected --refresh must not write anything")
	}
}

func setCanonicalScope(t *testing.T, file, from, to string) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\nscope: "+from+"\n") {
		t.Fatalf("fixture: %s has no `scope: %s`:\n%s", file, from, b)
	}
	writeFile(t, file, strings.Replace(string(b), "\nscope: "+from+"\n", "\nscope: "+to+"\n", 1))
}

func importRows(t *testing.T, args ...string) (int, map[string]map[string]string) {
	t.Helper()
	var code int
	out := captureStdout(t, func() { code = Run(args) })
	var env struct {
		Data struct {
			Memories []map[string]string `json:"memories"`
			Results  []map[string]string `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("envelope: %v\n%s", err, out)
	}
	rows := map[string]map[string]string{}
	for _, r := range append(env.Data.Memories, env.Data.Results...) {
		rows[r["name"]] = r
	}
	return code, rows
}

// A provisional import (--all) keeps a stored project scope rather than the scope
// it derives on a machine that cannot see the repo. The dry-run row must show the
// scope apply will land on, not the pre-resolution derived one.
func TestImportDryRunRowShowsThePreservedScope(t *testing.T) {
	canon, _, _, args := setupTwoHarnesses(t)
	func() {
		defer silenceStdout(t)()
		if code := Run(append([]string{"import", "claude-code", "--apply"}, args...)); code != exitOK {
			t.Fatalf("seed import exit = %d", code)
		}
	}()
	setCanonicalScope(t, filepath.Join(canon, "claude-lesson.md"), "global", "project:x")

	_, rows := importRows(t, append([]string{"import", "claude-code", "--all"}, args...)...)
	if got := rows["claude-lesson"]["scope"]; got != "project:x" {
		t.Errorf("dry-run row scope = %q, want project:x (the scope apply preserves)", got)
	}
	if got := rows["claude-lesson"]["outcome"]; got != "unchanged" {
		t.Errorf("dry-run outcome = %q, want unchanged", got)
	}
}

func scopeImportFixture(t *testing.T) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	repo := filepath.Join(dir, "newname")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	canon, claude := filepath.Join(dir, "canonical"), filepath.Join(dir, "claude")
	writeFile(t, filepath.Join(claudeMemoryDir(claude, repo), "lesson-a.md"),
		"---\nname: renamed-lesson\ndescription: a lesson\nmetadata:\n  type: lesson\n---\nbody\n")
	cfg := filepath.Join(dir, "c.yaml")
	writeFile(t, cfg, "canonical_root: "+canon+"\nharnesses:\n  claude-code:\n    home: "+claude+"\n  codex:\n    home: "+filepath.Join(dir, "codex")+"\n")
	args := []string{"--config", cfg, "--cwd", repo, "--json"}

	func() {
		defer silenceStdout(t)()
		if code := Run(append([]string{"import", "claude-code", "--apply"}, args...)); code != exitOK {
			t.Fatalf("seed import exit = %d", code)
		}
	}()
	return canon, args
}

func TestImportDryRunPredictsAForcedScopeRevision(t *testing.T) {
	canon, args := scopeImportFixture(t)
	file := filepath.Join(canon, "renamed-lesson.md")
	setCanonicalScope(t, file, "project:newname", "project:oldname")
	stored, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, strings.Replace(string(stored), "provenance:\n", "provenance:\n    author: curator\n", 1))

	_, dry := importRows(t, append([]string{"import", "claude-code"}, args...)...)
	if got := dry["renamed-lesson"]["outcome"]; got != "updated" {
		t.Errorf("dry-run outcome = %q, want updated (apply forces a scope-only revision)", got)
	}

	code, applied := importRows(t, append([]string{"import", "claude-code", "--apply"}, args...)...)
	if code != exitOK || applied["renamed-lesson"]["outcome"] != "updated" {
		t.Errorf("apply: exit=%d row=%v, want exit 0 and updated", code, applied["renamed-lesson"])
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), "\nscope: project:newname\n") {
		t.Errorf("apply did not revise the scope:\n%s", b)
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), "author: curator\n") {
		t.Errorf("apply stripped stored provenance:\n%s", b)
	}
}

func TestImportScopeRevisionExplicitChoices(t *testing.T) {
	for _, choice := range []string{"automatic", "--keep", "--refresh"} {
		t.Run(choice, func(t *testing.T) {
			canon, args := scopeImportFixture(t)
			stored, file, found, err := store.Load(canon, "renamed-lesson")
			if err != nil || !found {
				t.Fatalf("load: found=%t, err=%v", found, err)
			}
			stored.Scope = "project:oldname"
			stored.Provenance = schema.Provenance{Origin: "import:codex", Author: "curator"}
			before, err := stored.Render()
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, file, string(before))
			cmd := []string{"import", "claude-code"}
			wantOutcome, wantCode := "updated", exitOK
			if choice != "automatic" {
				cmd = append(cmd, choice, stored.Name)
			}
			if choice == "--keep" {
				wantOutcome, wantCode = "conflict", exitConflicts
			}
			if code, dry := importRows(t, append(cmd, args...)...); code != exitOK || dry[stored.Name]["outcome"] != wantOutcome {
				t.Errorf("preview: exit=%d row=%v; want exit 0, %s", code, dry[stored.Name], wantOutcome)
			}
			if after, err := os.ReadFile(file); err != nil || string(after) != string(before) {
				t.Fatal("preview changed canonical")
			}
			if code, applied := importRows(t, append(append(cmd, "--apply"), args...)...); code != wantCode || applied[stored.Name]["outcome"] != wantOutcome {
				t.Errorf("apply: exit=%d row=%v; want exit %d, %s", code, applied[stored.Name], wantCode, wantOutcome)
			}
			got, _, found, err := store.Load(canon, stored.Name)
			if err != nil || !found {
				t.Fatalf("load: found=%t, err=%v", found, err)
			}
			wantScope, wantOrigin, wantAuthor := "project:newname", stored.Provenance.Origin, "curator"
			switch choice {
			case "--keep":
				wantScope = stored.Scope
			case "--refresh":
				wantOrigin, wantAuthor = "import:claude-code", ""
			}
			if got.Scope != wantScope || got.Provenance.Origin != wantOrigin || got.Provenance.Author != wantAuthor {
				t.Errorf("saved scope=%q, origin=%q, author=%q; want %q, %q, %q", got.Scope, got.Provenance.Origin, got.Provenance.Author, wantScope, wantOrigin, wantAuthor)
			}
		})
	}
}
