package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRunMigrateRoundTrip: a project holds a hand-authored copy of a lesson
// canonical imported from another project's slug, under a free-text name. Sync
// would render a duplicate beside it; migrate adopts the identical original in
// place (renamed to the canonical name), so a later sync into the slug
// reports no CONFLICT and no duplicate.
func TestRunMigrateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	canon := filepath.Join(dir, "canonical")
	claude := filepath.Join(dir, "claude")
	slugMem := filepath.Join(claude, "projects", "-work-x", "memory")
	writeFile(t, filepath.Join(slugMem, "obsidian_vault.md"),
		"---\nname: Obsidian vault location\ndescription: where\nmetadata:\n  type: reference\n---\nvault body\n")
	writeFile(t, filepath.Join(slugMem, "MEMORY.md"),
		"- [Obsidian vault location](obsidian_vault.md) — where\n")
	writeFile(t, filepath.Join(canon, "obsidian-vault-location.md"),
		"---\nname: obsidian-vault-location\ndescription: where\ntype: reference\nscope: project:x\nprovenance:\n    origin: import:claude-code\n    source: obsidian_vault.md\n    import_source: -work-y/obsidian_vault.md\n---\nvault body\n")
	cfg := filepath.Join(dir, "c.yaml")
	writeFile(t, cfg, "canonical_root: "+canon+"\nharnesses:\n  claude-code:\n    home: "+claude+"\n")
	defer silenceStdout(t)()
	c := []string{"--config", cfg, "--cwd", "/work/x", "--json"}

	out := captureStdout(t, func() {
		if code := Run(append([]string{"migrate", "claude-code"}, c...)); code != exitOK {
			t.Fatalf("migrate dry-run exit = %d", code)
		}
	})
	if !strings.Contains(out, "\"ADOPT\"") || !strings.Contains(out, "obsidian_vault") {
		t.Fatalf("migrate dry-run should classify obsidian_vault as ADOPT; got:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(slugMem, "obsidian_vault.md")); err != nil {
		t.Fatalf("dry-run must not modify the slug: %v", err)
	}

	if code := Run(append([]string{"migrate", "claude-code", "--apply"}, c...)); code != exitOK {
		t.Fatalf("migrate --apply exit = %d", code)
	}
	if _, err := os.Stat(filepath.Join(slugMem, "obsidian_vault.md")); !os.IsNotExist(err) {
		t.Errorf("original obsidian_vault.md should be gone after adopt")
	}
	adopted := filepath.Join(slugMem, "obsidian-vault-location.md")
	got, err := os.ReadFile(adopted)
	if err != nil {
		t.Fatalf("adopted file missing: %v", err)
	}
	if !strings.Contains(string(got), "origin: engram-sync") {
		t.Errorf("adopted file is not engram-owned:\n%s", got)
	}

	out = captureStdout(t, func() {
		if code := Run(append([]string{"sync"}, c...)); code != exitOK {
			t.Fatalf("post-migrate sync exit = %d", code)
		}
	})
	if strings.Contains(out, "CONFLICT") || strings.Contains(out, "CREATE") || strings.Contains(out, "STALE") {
		t.Errorf("post-migrate sync is not settled:\n%s", out)
	}
}

// A memory imported from this slug is not rendered back into it, so its
// original stays native: sync neither duplicates nor conflicts on it, and
// migrate skips it rather than adopt a file sync would then remove.
func TestRunMigrateLeavesTheSlugsOwnImportNative(t *testing.T) {
	dir := t.TempDir()
	canon := filepath.Join(dir, "canonical")
	claude := filepath.Join(dir, "claude")
	slugMem := filepath.Join(claude, "projects", "-work-x", "memory")
	original := "---\nname: Obsidian vault location\ndescription: where\nmetadata:\n  type: reference\n---\nvault body\n"
	writeFile(t, filepath.Join(slugMem, "obsidian_vault.md"), original)
	cfg := filepath.Join(dir, "c.yaml")
	writeFile(t, cfg, "canonical_root: "+canon+"\nharnesses:\n  claude-code:\n    home: "+claude+"\n")
	defer silenceStdout(t)()
	c := []string{"--config", cfg, "--cwd", "/work/x", "--json"}

	if code := Run(append([]string{"import", "claude-code", "--apply"}, c...)); code != exitOK {
		t.Fatalf("import exit = %d", code)
	}
	out := captureStdout(t, func() {
		if code := Run(append([]string{"sync"}, c...)); code != exitOK {
			t.Fatalf("sync exit = %d", code)
		}
	})
	if strings.Contains(out, filepath.Join(slugMem, "obsidian-vault-location.md")) {
		t.Errorf("sync renders the slug's own import back into it:\n%s", out)
	}
	out = captureStdout(t, func() {
		if code := Run(append([]string{"migrate", "claude-code", "--apply"}, c...)); code != exitOK {
			t.Fatalf("migrate --apply exit = %d", code)
		}
	})
	if !strings.Contains(out, "was imported from this slug") {
		t.Errorf("migrate did not explain why it skipped the slug's own original:\n%s", out)
	}
	if got, err := os.ReadFile(filepath.Join(slugMem, "obsidian_vault.md")); err != nil || string(got) != original {
		t.Errorf("the native original changed (%v):\n%s", err, got)
	}
}

// TestRunMigrateCodexUnsupported pins that migrate refuses codex (single
// consolidated source) with a usage error rather than acting.
func TestRunMigrateCodexUnsupported(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "c.yaml")
	writeFile(t, cfg, "canonical_root: "+filepath.Join(dir, "canonical")+"\nharnesses:\n  codex:\n    home: "+dir+"\n")
	defer silenceStdout(t)()
	if code := Run([]string{"migrate", "codex", "--config", cfg, "--json"}); code != exitUsage {
		t.Errorf("migrate codex exit = %d, want %d", code, exitUsage)
	}
}
