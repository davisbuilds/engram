package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

var importMachineLine = regexp.MustCompile(`(?m)^    import_machine: .*\n`)

func (m machine) canonicalFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(m.canon, name+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (m machine) makeLegacy(t *testing.T, name string) {
	t.Helper()
	raw := m.canonicalFile(t, name)
	if !importMachineLine.MatchString(raw) {
		t.Fatalf("%s has no import machine to strip:\n%s", name, raw)
	}
	writeSandboxFile(t, filepath.Join(m.canon, name+".md"), importMachineLine.ReplaceAllString(raw, ""))
}

func (m machine) curate(t *testing.T, name string) {
	t.Helper()
	writeSandboxFile(t, filepath.Join(m.canon, name+".md"), m.canonicalFile(t, name)+"Curated in canonical.\n")
}

func (m machine) pullFrom(t *testing.T, writer machine) {
	t.Helper()
	if err := os.RemoveAll(m.canon); err != nil {
		t.Fatal(err)
	}
	copyTree(t, writer.canon, m.canon)
}

func importOutcomes(env map[string]any) map[string]string {
	out := map[string]string{}
	data, _ := env["data"].(map[string]any)
	groups, _ := data["import"].([]any)
	for _, g := range groups {
		results, _ := g.(map[string]any)["results"].([]any)
		for _, r := range results {
			row, _ := r.(map[string]any)
			name, _ := row["name"].(string)
			outcome, _ := row["outcome"].(string)
			out[name] = outcome
		}
	}
	return out
}

func claimed(t *testing.T, env map[string]any) []string {
	t.Helper()
	data, _ := env["data"].(map[string]any)
	rows, ok := data["claimed_imports"].([]any)
	if !ok {
		t.Fatalf("no data.claimed_imports array: %v", data["claimed_imports"])
	}
	out := []string{}
	for _, r := range rows {
		row, _ := r.(map[string]any)
		out = append(out, row["harness"].(string)+" "+row["name"].(string))
	}
	sort.Strings(out)
	return out
}

func (m machine) assertFixedPoint(t *testing.T, retired ...string) {
	t.Helper()
	for _, step := range []string{"sync", "reconcile", "sync"} {
		for _, act := range m.mustRun(t, step, "--apply") {
			for _, n := range retired {
				if act == "CREATE "+n {
					t.Errorf("%s --apply on the origin recreated %s", step, n)
				}
			}
		}
	}
	for _, step := range []string{"sync", "reconcile"} {
		if got := m.mustRun(t, step); len(got) != 0 {
			t.Errorf("%s dry run on the origin is not at a fixed point: %v", step, got)
		}
	}
}

func TestACuratedLegacyRecordIsStampedAndReachesASecondMachine(t *testing.T) {
	root, cwd := sandboxRoot(t)
	a := newMachine(t, root, "origin", cwd)
	a.writeNatives(t)
	a.mustRun(t, "reconcile", "--apply")
	for _, n := range []string{"use-uv", "testing-conventions"} {
		a.makeLegacy(t, n)
		a.curate(t, n)
	}
	if _, env := a.run(t, "reconcile", "--claim-legacy-imports"); len(claimed(t, env)) != 0 {
		t.Errorf("claim dry run lists %v, which the import itself stamps", claimed(t, env))
	}

	code, env := a.run(t, "reconcile", "--apply")
	if code != 0 {
		t.Fatalf("reconcile exit = %d: %v", code, env["error"])
	}
	outcomes := importOutcomes(env)
	id := a.machineID(t)
	for _, n := range []string{"use-uv", "testing-conventions"} {
		if outcomes[n] != "canonical_ahead" {
			t.Errorf("%s import outcome = %q, want canonical_ahead", n, outcomes[n])
		}
		raw := a.canonicalFile(t, n)
		if !strings.Contains(raw, "import_machine: "+id) || !strings.Contains(raw, "Curated in canonical.") {
			t.Errorf("%s: a curated record whose native is here must be stamped and keep its curation:\n%s", n, raw)
		}
	}

	b := newMachine(t, root, "consumer", cwd)
	b.pullFrom(t, a)
	b.mustRun(t, "sync", "--apply")
	if got := strings.Join(listDir(t, b.slugDir()), ","); got != "MEMORY.md,testing-feedback.md,use-uv.md" {
		t.Errorf("consumer project slug holds %s, want the curated use-uv too", got)
	}
	if got := noteNames(t, b.notesDir()); got != "testing-conventions.md,testing-feedback.md,use-uv.md" {
		t.Errorf("consumer Codex notes = %s, want the curated Codex group too", got)
	}

	a.assertFixedPoint(t)
	if got := strings.Join(listDir(t, a.slugDir()), ","); got != "MEMORY.md,feedback_testing.md,use-uv.md" {
		t.Errorf("origin project slug holds %s, want only the native files", got)
	}
}

func TestClaimingLegacyImportsDeliversRetiredOriginalsToASecondMachine(t *testing.T) {
	root, cwd := sandboxRoot(t)
	a := newMachine(t, root, "origin", cwd)
	a.writeNatives(t)
	a.mustRun(t, "reconcile", "--apply")
	a.mustRun(t, "remember", "--name", "authored-lesson", "--description", "authored here",
		"--type", "lesson", "--body", "Authored, not imported.\n")

	if err := os.Remove(filepath.Join(a.slugDir(), "feedback_testing.md")); err != nil {
		t.Fatal(err)
	}
	writeSandboxFile(t, filepath.Join(a.slugDir(), "MEMORY.md"), "- [use-uv](use-uv.md) — manage Python with uv\n")
	writeSandboxFile(t, a.codexMemory(),
		"# Task Group: Test Naming Conventions\n\napplies_to: none\n\nName tests after behavior.\n")
	a.makeLegacy(t, "testing-feedback")
	a.makeLegacy(t, "testing-conventions")
	a.mustRun(t, "reconcile", "--apply")
	for _, n := range []string{"testing-feedback", "testing-conventions"} {
		if raw := a.canonicalFile(t, n); strings.Contains(raw, "import_machine") {
			t.Fatalf("%s was stamped by an ordinary reconcile although its original is gone:\n%s", n, raw)
		}
	}

	b := newMachine(t, root, "consumer", cwd)
	b.pullFrom(t, a)
	b.mustRun(t, "sync", "--apply")
	if slices.Contains(listDir(t, b.slugDir()), "testing-feedback.md") {
		t.Errorf("before the claim, the consumer rendered an unstamped Claude import into its source slug")
	}
	if strings.Contains(noteNames(t, b.notesDir()), "testing-conventions.md") {
		t.Errorf("before the claim, the consumer rendered an unstamped Codex import into Codex")
	}

	before := a.canonicalFile(t, "testing-feedback")
	code, env := a.run(t, "reconcile", "--claim-legacy-imports")
	if code != 0 {
		t.Fatalf("claim dry run exit = %d: %v", code, env["error"])
	}
	want := "claude-code testing-feedback,codex testing-conventions"
	if got := strings.Join(claimed(t, env), ","); got != want {
		t.Errorf("claim dry run reports %s, want %s", got, want)
	}
	if a.canonicalFile(t, "testing-feedback") != before {
		t.Errorf("the claim dry run wrote canonical")
	}

	code, env = a.run(t, "reconcile", "--claim-legacy-imports", "--apply")
	if code != 0 {
		t.Fatalf("claim apply exit = %d: %v", code, env["error"])
	}
	if got := strings.Join(claimed(t, env), ","); got != want {
		t.Errorf("claim apply reports %s, want %s", got, want)
	}
	id := a.machineID(t)
	for _, n := range []string{"testing-feedback", "testing-conventions"} {
		if raw := a.canonicalFile(t, n); !strings.Contains(raw, "import_machine: "+id) {
			t.Errorf("%s was not claimed:\n%s", n, raw)
		}
	}
	if raw := a.canonicalFile(t, "authored-lesson"); strings.Contains(raw, "import_machine") {
		t.Errorf("the claim stamped an authored memory:\n%s", raw)
	}
	_, env = a.run(t, "reconcile", "--claim-legacy-imports")
	if got := claimed(t, env); len(got) != 0 {
		t.Errorf("a second claim would stamp %v, want nothing", got)
	}

	b.pullFrom(t, a)
	got := b.mustRun(t, "sync", "--apply")
	for _, act := range []string{"CREATE testing-feedback", "CREATE testing-conventions"} {
		if !slices.Contains(got, act) {
			t.Errorf("after the claim, consumer sync did not %s: %v", act, got)
		}
	}
	if !slices.Contains(listDir(t, b.slugDir()), "testing-feedback.md") {
		t.Errorf("after the claim, the consumer slug lacks testing-feedback")
	}

	a.assertFixedPoint(t, "testing-feedback", "testing-conventions")
	if got := strings.Join(listDir(t, a.slugDir()), ","); got != "MEMORY.md,use-uv.md" {
		t.Errorf("origin project slug holds %s, want the remaining native only", got)
	}
	if notes := noteNames(t, a.notesDir()); strings.Contains(notes, "conventions") {
		t.Errorf("origin Codex notes = %s, want no note for the retired group", notes)
	}
}

func TestClaimingLegacyImportsIsRefusedOffTheSoleWriter(t *testing.T) {
	root, cwd := sandboxRoot(t)
	a := newMachine(t, root, "origin", cwd)
	a.writeNatives(t)
	a.mustRun(t, "reconcile", "--apply")
	a.makeLegacy(t, "testing-conventions")

	b := newMachine(t, root, "consumer", cwd)
	b.pullFrom(t, a)
	for _, args := range [][]string{
		{"reconcile", "--claim-legacy-imports"},
		{"reconcile", "--claim-legacy-imports", "--apply"},
	} {
		code, env := b.run(t, args...)
		errObj, _ := env["error"].(map[string]any)
		if code != 2 || errObj["code"] != "claim_refused" {
			t.Errorf("%v on a machine that never imported: exit %d, error %v; want exit 2 claim_refused", args, code, env["error"])
		}
	}
	if b.machineID(t) != "" {
		t.Errorf("a refused claim assigned a machine ID")
	}
	if raw := b.canonicalFile(t, "testing-conventions"); strings.Contains(raw, "import_machine") {
		t.Errorf("a refused claim wrote canonical:\n%s", raw)
	}

	writeSandboxFile(t, b.codexMemory(), "# Task Group: Consumer Lesson\n\napplies_to: none\n\nLearned on the consumer.\n")
	b.mustRun(t, "import", "codex", "--apply")
	code, env := b.run(t, "reconcile", "--claim-legacy-imports")
	errObj, _ := env["error"].(map[string]any)
	if code != 2 || errObj["code"] != "claim_refused" {
		t.Errorf("claim with another machine's imports in canonical: exit %d, error %v; want exit 2 claim_refused", code, env["error"])
	}
}
