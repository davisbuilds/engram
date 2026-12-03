package sync

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/davisbuilds/engram/internal/render"
)

func TestConflictReasons(t *testing.T) {
	tests := []struct {
		name   string
		setup  func(*testing.T) Target
		reason ConflictReason
		note   string
	}{
		{
			name: "unmarked memory",
			setup: func(t *testing.T) Target {
				dir := t.TempDir()
				writeAt(t, filepath.Join(dir, "alpha.md"), "hand-authored\n")
				return target(dir, mem("alpha"))
			},
			reason: ReasonUnowned,
			note:   "target exists and is not engram-owned",
		},
		{
			name: "case variant",
			setup: func(t *testing.T) Target {
				dir := t.TempDir()
				writeAt(t, filepath.Join(dir, "ALPHA.md"), "hand-authored\n")
				if _, err := os.Stat(filepath.Join(dir, "alpha.md")); os.IsNotExist(err) {
					t.Skip("requires a case-insensitive filesystem")
				} else if err != nil {
					t.Fatal(err)
				}
				return target(dir, mem("alpha"))
			},
			reason: ReasonCaseVariant,
			note:   "target exists (as a case variant) and is not engram-owned",
		},
		{
			name: "held edit",
			setup: func(t *testing.T) Target {
				tg := stampedTarget(t, mem("alpha"))
				editBody(t, filepath.Join(tg.Dir, "alpha.md"), "edited\n")
				return tg
			},
			reason: ReasonHeldEdit,
			note:   "edited in place since engram rendered it",
		},
		{
			name: "held stale edit",
			setup: func(t *testing.T) Target {
				tg := stampedTarget(t, mem("alpha"))
				editBody(t, filepath.Join(tg.Dir, "alpha.md"), "edited\n")
				tg.Desired = nil
				return tg
			},
			reason: ReasonHeldEdit,
			note:   "edited in place since engram rendered it; it no longer renders here",
		},
		{
			name: "unmarked rules",
			setup: func(t *testing.T) Target {
				tg := sharedTarget(t, mem("alpha"))
				writeAt(t, tg.RulesFile, "hand-authored\n")
				return tg
			},
			reason: ReasonUnowned,
			note:   "target exists and is not engram-owned",
		},
		{
			name: "occupied rules path",
			setup: func(t *testing.T) Target {
				tg := sharedTarget(t, mem("alpha"))
				tg.Names = map[string]bool{"alpha": true}
				if err := os.MkdirAll(filepath.Dir(tg.RulesFile), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("missing", tg.RulesFile); err != nil {
					t.Fatal(err)
				}
				return tg
			},
			reason: ReasonUnowned,
			note:   "rules path is occupied and is not engram-owned",
		},
		{
			name: "unverified instructions",
			setup: func(t *testing.T) Target {
				tg := codexTarget(t.TempDir(), mem("alpha"))
				tg.Names = map[string]bool{"alpha": true}
				writeAt(t, tg.instructionsPath(), "hand-authored\n")
				return tg
			},
			reason: ReasonOwnershipUnknown,
			note:   "existing instructions differ; ownership cannot be established",
		},
		{
			name: "occupied instructions path",
			setup: func(t *testing.T) Target {
				tg := codexTarget(t.TempDir(), mem("alpha"))
				tg.Names = map[string]bool{"alpha": true}
				if err := os.Symlink("missing", tg.instructionsPath()); err != nil {
					t.Fatal(err)
				}
				return tg
			},
			reason: ReasonOwnershipUnknown,
			note:   "instructions path is occupied and ownership cannot be established",
		},
		{
			name: "duplicate notes",
			setup: func(t *testing.T) Target {
				tg := codexTarget(t.TempDir(), mem("alpha"))
				if _, err := tg.Apply(); err != nil {
					t.Fatal(err)
				}
				content := readOr(t, tg.newNotePath("alpha", tg.now()))
				writeAt(t, filepath.Join(tg.notesDir(), "duplicate.md"), content)
				tg.Names = map[string]bool{"alpha": true}
				return tg
			},
			reason: ReasonDuplicateName,
			note:   "multiple engram-owned notes claim this canonical name",
		},
		{
			name: "occupied note path",
			setup: func(t *testing.T) Target {
				tg := codexTarget(t.TempDir(), mem("alpha"))
				tg.Names = map[string]bool{"alpha": true}
				writeAt(t, tg.instructionsPath(), render.CodexInstructions)
				writeAt(t, tg.newNotePath("alpha", tg.now()), "hand-authored\n")
				return tg
			},
			reason: ReasonPathOccupied,
			note:   "new note filename is already occupied",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tg := tt.setup(t)
			check := func(actions []Action) {
				t.Helper()
				conflicts := 0
				for _, a := range actions {
					if a.Kind != Conflict {
						if a.Reason != "" {
							t.Errorf("%s reason = %q, want empty", a.Kind, a.Reason)
						}
						continue
					}
					conflicts++
					if a.Reason != tt.reason {
						t.Errorf("CONFLICT reason = %q, want %q", a.Reason, tt.reason)
					}
					if a.Note != tt.note {
						t.Errorf("CONFLICT note = %q, want %q", a.Note, tt.note)
					}
				}
				if conflicts != 1 {
					t.Errorf("got %d conflicts, want 1: %+v", conflicts, actions)
				}
			}
			plan, err := tg.Plan()
			if err != nil {
				t.Fatal(err)
			}
			check(plan)
			res, err := tg.Apply()
			if err != nil {
				t.Fatal(err)
			}
			check(res.Conflicts)
		})
	}
}

func TestConflictReasonIsInternal(t *testing.T) {
	a := Action{Kind: Conflict, Name: "alpha", Path: "alpha.md", Note: HeldEditNote, Reason: ReasonHeldEdit}
	got, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"kind":"CONFLICT","name":"alpha","path":"alpha.md","note":"edited in place since engram rendered it"}`
	if string(got) != want {
		t.Fatalf("JSON = %s, want %s", got, want)
	}
}

func TestConflictReasonIsInternalInText(t *testing.T) {
	for _, tt := range []struct {
		action Action
		want   string
	}{
		{
			action: Action{Kind: Conflict, Name: "alpha", Path: "alpha.md", Note: HeldEditNote, Reason: ReasonHeldEdit},
			want:   "{CONFLICT alpha alpha.md edited in place since engram rendered it}",
		},
		{
			action: Action{Kind: Create, Name: "alpha", Path: "alpha.md"},
			want:   "{CREATE alpha alpha.md }",
		},
	} {
		if got := fmt.Sprint(tt.action); got != tt.want {
			t.Errorf("text = %q, want %q", got, tt.want)
		}
	}
}
