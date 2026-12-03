package cli

import (
	"strings"
	"testing"

	"github.com/davisbuilds/engram/internal/importer"
	"github.com/davisbuilds/engram/internal/schema"
	"github.com/davisbuilds/engram/internal/store"
)

// mem builds a single-memory fixture named "m" (these tests each exercise one
// memory, and mergeImports keys on the name to collide candidate with existing).
func mem(scope, desc, body string) *schema.CanonicalMemory {
	return &schema.CanonicalMemory{
		Name:        "m",
		Description: desc,
		Type:        schema.TypeReference,
		Scope:       scope,
		Body:        body,
	}
}

// A brand-new memory (no existing canonical) is seeded with its derived scope,
// authoritative or not.
func TestDecideImportScope_NewSeeds(t *testing.T) {
	for _, auth := range []bool{true, false} {
		cand := mem("project:foo", "d", "b")
		got, force, note := decideImportScope(nil, cand, auth)
		if got != "project:foo" || force || note != "" {
			t.Fatalf("auth=%v: got (%q,%v,%q), want (project:foo,false,\"\")", auth, got, force, note)
		}
	}
}

// A provisional (sweep/codex/reconcile) import must never re-scope an existing
// memory: it preserves the stored scope and, when the import brings a change,
// surfaces a note naming both scopes.
func TestDecideImportScope_ProvisionalPreservesAndNotes(t *testing.T) {
	existing := mem("project:foo", "d", "b")
	cand := mem("global", "d", "b2") // WHY: repo absent on this machine -> derived global
	got, force, note := decideImportScope(existing, cand, false)
	if got != "project:foo" {
		t.Fatalf("scope: got %q, want project:foo (preserved)", got)
	}
	if force {
		t.Fatalf("provisional preserve must not force-save")
	}
	if note == "" || !strings.Contains(note, "project:foo") || !strings.Contains(note, "global") {
		t.Fatalf("note %q should name both the kept and derived scopes", note)
	}
}

// A provisional import that brings no change (same description, type and body)
// keeps the stored scope silently: the scope was settled before (by share, or
// an earlier import), and repeating it on every run is noise.
func TestDecideImportScope_ProvisionalUnchangedContentSilent(t *testing.T) {
	existing := mem("project:foo", "d", "b")
	cand := mem("global", "d", "b")
	got, force, note := decideImportScope(existing, cand, false)
	if got != "project:foo" || force || note != "" {
		t.Fatalf("got (%q,%v,%q), want (project:foo,false,\"\")", got, force, note)
	}
}

// A provisional import whose derived scope already matches the stored scope is a
// clean no-op: no note, no force.
func TestDecideImportScope_ProvisionalMatchingScopeSilent(t *testing.T) {
	existing := mem("project:foo", "d", "b")
	cand := mem("project:foo", "d", "b")
	got, force, note := decideImportScope(existing, cand, false)
	if got != "project:foo" || force || note != "" {
		t.Fatalf("got (%q,%v,%q), want (project:foo,false,\"\")", got, force, note)
	}
}

// An authoritative (live single import) whose ONLY difference from the stored
// memory is scope may revise it — a rename honored — and signals a forced save.
func TestDecideImportScope_AuthoritativeScopeOnlyRevises(t *testing.T) {
	existing := mem("project:oldname", "d", "b")
	cand := mem("project:newname", "d", "b")
	got, force, note := decideImportScope(existing, cand, true)
	if got != "project:newname" {
		t.Fatalf("scope: got %q, want project:newname (revised)", got)
	}
	if !force {
		t.Fatalf("a scope-only authoritative revision must force-save the new scope")
	}
	if note != "" {
		t.Fatalf("a clean revision needs no note, got %q", note)
	}
}

func TestDecideImportScope_AuthoritativeProvenanceDiff(t *testing.T) {
	for _, body := range []string{"b", "curated body"} {
		t.Run(body, func(t *testing.T) {
			existing := mem("project:oldname", "d", body)
			existing.Provenance = schema.Provenance{Origin: "import:claude-code", Author: "curator"}
			cand := mem("project:newname", "d", "b")
			cand.Provenance.Origin = "import:claude-code"
			got, force, note := decideImportScope(existing, cand, true)
			wantForce := body == "b"
			if got != cand.Scope || force != wantForce || note != "" {
				t.Errorf("got (%q,%v,%q), want (%q,%v,\"\")", got, force, note, cand.Scope, wantForce)
			}
			if existing.Provenance.Author != "curator" || cand.Provenance.Author != "" {
				t.Error("scope decision changed provenance")
			}
		})
	}
}

func TestMergeImportsScopeRevisionPreservesProvenance(t *testing.T) {
	for _, apply := range []bool{false, true} {
		t.Run(map[bool]string{false: "preview", true: "apply"}[apply], func(t *testing.T) {
			root := ""
			stored := mem("project:oldname", "d", "b")
			stored.Provenance = schema.Provenance{Origin: "import:claude-code", Author: "curator"}
			if apply {
				root = t.TempDir()
				release, err := canonLock(root)
				if err != nil {
					t.Fatal(err)
				}
				defer release()
				if _, _, err := store.Save(root, stored, false); err != nil {
					t.Fatal(err)
				}
			}
			cand := mem("project:newname", "d", "b")
			cand.Provenance.Origin = "import:claude-code"
			merged, entries, hadConflict, _, err := mergeImports(root, []*schema.CanonicalMemory{stored}, claudeImport(cand), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if outcome := entries[0]["results"].([]map[string]string)[0]["outcome"]; hadConflict || outcome != "updated" {
				t.Errorf("conflict = %t, outcome = %q; want false, updated", hadConflict, outcome)
			}
			if len(merged) != 1 || merged[0].Scope != cand.Scope || merged[0].Provenance != stored.Provenance {
				t.Errorf("merged = %+v; want new scope and stored provenance", merged)
			}
			if apply {
				got, _, found, err := store.Load(root, cand.Name)
				if err != nil || !found {
					t.Fatalf("load: found=%t, err=%v", found, err)
				}
				if got.Scope != cand.Scope || got.Provenance != stored.Provenance {
					t.Errorf("saved scope = %q, author = %q; want %q, curator", got.Scope, got.Provenance.Author, cand.Scope)
				}
			}
		})
	}
}

// An authoritative import whose body ALSO diverges (canonical was curated) is a
// real content conflict, not a scope revision: keep the derived scope but do NOT
// force — the save path reports the conflict for a human/curate to resolve.
func TestDecideImportScope_AuthoritativeBodyDiffDoesNotForce(t *testing.T) {
	existing := mem("project:oldname", "curated desc", "curated body")
	cand := mem("project:newname", "d", "b")
	got, force, _ := decideImportScope(existing, cand, true)
	if got != "project:newname" {
		t.Fatalf("scope: got %q, want project:newname", got)
	}
	if force {
		t.Fatalf("a body divergence must not be force-overwritten as if it were a scope revision")
	}
}

func TestMergeImportsApplyHonorsAuthoritativeScopeRevision(t *testing.T) {
	root := t.TempDir()
	release, rerr := canonLock(root)
	if rerr != nil {
		t.Fatal(rerr)
	}
	defer release()
	stored := mem("project:oldname", "d", "b")
	if _, _, err := store.Save(root, stored, false); err != nil {
		t.Fatal(err)
	}
	cand := mem("project:newname", "d", "b")
	_, entries, hadConflict, _, err := mergeImports(root, []*schema.CanonicalMemory{stored}, claudeImport(cand), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := entries[0]["results"].([]map[string]string)[0]["outcome"]; hadConflict || got != "updated" {
		t.Errorf("conflict = %t, outcome = %q; want false, updated", hadConflict, got)
	}
	got, _, found, err := store.Load(root, cand.Name)
	if err != nil || !found || got.Scope != "project:newname" {
		t.Errorf("saved memory = %+v, error = %v; want project:newname", got, err)
	}
}

// mergeImports is the shared preview/apply seam for reconcile. A provisional
// import (ScopeAuthoritative=false) that derives a different scope for an existing
// memory must preserve the stored scope — so the simulated outcome is Unchanged,
// not Conflict. This guards the reconcile path against the same silent
// re-scoping the single-import path avoids. With the body identical the import
// brings no change, so it raises no note either (it would repeat every run).
func TestMergeImportsProvisionalPreservesScope(t *testing.T) {
	existing := []*schema.CanonicalMemory{mem("project:foo", "d", "b")}
	// WHY: Reconstructed sweep on a machine lacking the repo derives global for the same
	// memory (identical body, only scope differs).
	cand := mem("global", "d", "b")
	imports := []importGather{{
		harness: "claude-code",
		result:  importer.Result{Memories: []*schema.CanonicalMemory{cand}, ScopeAuthoritative: false},
	}}

	merged, entries, hadConflict, notes, err := mergeImports("", existing, imports, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	if hadConflict {
		t.Errorf("preserving scope should not register a conflict")
	}
	if len(notes) != 0 {
		t.Errorf("an import that changes nothing should raise no note, got %v", notes)
	}
	if cand.Scope != "project:foo" {
		t.Errorf("candidate scope = %q, want project:foo (preserved for apply)", cand.Scope)
	}
	if len(merged) != 1 || merged[0].Scope != "project:foo" {
		t.Errorf("merged memory scope = %v, want project:foo kept", merged)
	}
	got := entries[0]["results"].([]map[string]string)
	if len(got) != 1 || got[0]["outcome"] != "unchanged" {
		t.Errorf("outcome = %v, want unchanged (scope preserved, body identical)", got)
	}
}
