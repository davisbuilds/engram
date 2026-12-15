package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davisbuilds/engram/internal/machine"
)

func legacyCodexRecord(t *testing.T, canon, name, body string) {
	t.Helper()
	writeFile(t, filepath.Join(canon, name+".md"), "---\nname: "+name+"\ndescription: "+name+"\ntype: lesson\nscope: global\nprovenance:\n    origin: import:codex\n---\n"+body)
}

func TestReconcileStampsLegacyRecordsWhoseOriginalStillAgrees(t *testing.T) {
	canon, _, codexNotes, args := setupTwoHarnesses(t)
	defer silenceStdout(t)()
	if code := Run(append([]string{"reconcile", "--apply"}, args...)); code != exitOK {
		t.Fatalf("seed reconcile exit = %d", code)
	}
	raw, err := os.ReadFile(filepath.Join(canon, "codex-lesson.md"))
	if err != nil {
		t.Fatal(err)
	}
	id, err := machine.Read()
	if err != nil || id == "" {
		t.Fatalf("machine ID = %q, %v; want one assigned by the apply", id, err)
	}
	if !strings.Contains(string(raw), "import_machine: "+id) {
		t.Errorf("import did not record this machine:\n%s", raw)
	}

	legacy := strings.Replace(string(raw), "    import_machine: "+id+"\n", "", 1)
	writeFile(t, filepath.Join(canon, "codex-lesson.md"), legacy)
	legacyCodexRecord(t, canon, "retired-group", "gone from Codex\n")
	if code := Run(append([]string{"reconcile", "--apply"}, args...)); code != exitOK {
		t.Fatalf("reconcile exit = %d", code)
	}
	raw, _ = os.ReadFile(filepath.Join(canon, "codex-lesson.md"))
	if !strings.Contains(string(raw), "import_machine: "+id) {
		t.Errorf("a legacy record whose original agrees was not stamped:\n%s", raw)
	}
	raw, _ = os.ReadFile(filepath.Join(canon, "retired-group.md"))
	if strings.Contains(string(raw), "import_machine") {
		t.Errorf("a legacy record with no original was stamped:\n%s", raw)
	}
	entries, _ := os.ReadDir(codexNotes)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), "-retired-group.md") || strings.HasSuffix(e.Name(), "-codex-lesson.md") {
			t.Errorf("Codex received a copy of its own import: %s", e.Name())
		}
	}
}

func TestLegacyRecordsStayOffTheirSourceHarnessOnEveryMachine(t *testing.T) {
	dir := t.TempDir()
	canon := filepath.Join(dir, "canonical")
	codex := filepath.Join(dir, "codex")
	legacyCodexRecord(t, canon, "old-group", "legacy\n")
	writeFile(t, filepath.Join(canon, "other-machine.md"), "---\nname: other-machine\ndescription: d\ntype: lesson\nscope: global\nprovenance:\n    origin: import:codex\n    import_machine: 0123456789abcdef0123456789abcdef\n---\nfrom elsewhere\n")
	cfg := filepath.Join(dir, "c.yaml")
	writeFile(t, cfg, "canonical_root: "+canon+"\nharnesses:\n  codex:\n    home: "+codex+"\n")
	code, env := runEnvelope(t, "sync", "--config", cfg, "--cwd", "/work/x")
	if code != exitOK {
		t.Fatalf("sync exit = %d: %v", code, env)
	}
	got := strings.Join(actionNames(env), ",")
	if got != "instructions.md,other-machine" {
		t.Errorf("planned renders = %s, want the other machine's import only", got)
	}
}

func actionNames(env map[string]any) []string {
	var out []string
	data, _ := env["data"].(map[string]any)
	hs, _ := data["harnesses"].([]any)
	for _, h := range hs {
		acts, _ := h.(map[string]any)["actions"].([]any)
		for _, a := range acts {
			out = append(out, a.(map[string]any)["name"].(string))
		}
	}
	return out
}

func TestMigrateAdoptsAnotherMachinesImportOfThisSlug(t *testing.T) {
	dir := t.TempDir()
	canon := filepath.Join(dir, "canonical")
	claude := filepath.Join(dir, "claude")
	slugMem := filepath.Join(claude, "projects", "-work-x", "memory")
	writeFile(t, filepath.Join(slugMem, "obsidian_vault.md"),
		"---\nname: Obsidian vault location\ndescription: where\nmetadata:\n  type: reference\n---\nvault body\n")
	writeFile(t, filepath.Join(canon, "obsidian-vault-location.md"),
		"---\nname: obsidian-vault-location\ndescription: where\ntype: reference\nscope: global\napplies_to:\n    cwd:\n        - /work/x\nprovenance:\n    origin: import:claude-code\n    source: obsidian_vault.md\n    import_source: -work-x/obsidian_vault.md\n    import_machine: 0123456789abcdef0123456789abcdef\n---\nvault body\n")
	cfg := filepath.Join(dir, "c.yaml")
	writeFile(t, cfg, "canonical_root: "+canon+"\nharnesses:\n  claude-code:\n    home: "+claude+"\n")
	defer silenceStdout(t)()
	out := captureStdout(t, func() {
		if code := Run([]string{"migrate", "claude-code", "--config", cfg, "--cwd", "/work/x", "--json"}); code != exitOK {
			t.Fatalf("migrate exit = %d", code)
		}
	})
	if !strings.Contains(out, `"ADOPT"`) {
		t.Errorf("migrate on a machine that did not import the memory should adopt the copy here:\n%s", out)
	}
}
