package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeCodexV2Fixture(t *testing.T, home string) string {
	t.Helper()
	root := filepath.Join(home, "memories_v2")
	file := "2026-10-01-example-synthesis.md"
	threadID := "019ffc76-3cb2-7420-8af3-95fbe1a4a753"
	writeFile(t, filepath.Join(root, "memory_summary.md"), "v1\n\n## User Profile\n\n## User preferences\n\n## General Tips\n\n## What's in Memory\n\n### Example\n\n#### 2026-10-01\n\n- rollout_summaries/"+file+" — Example; thread_id="+threadID+"\n")
	writeFile(t, filepath.Join(root, "rollout_summaries", file), "thread_id: "+threadID+"\nupdated_at: 2026-10-01T12:00:00+00:00\nrollout_path: /tmp/codex/sessions/example.jsonl\ncwd: /tmp/example\n\n# Example\n\nold body\n")
	writeFile(t, filepath.Join(root, "extensions", "ad_hoc", "notes", file), "# Example\n\nold body\n")
	return root
}

func TestCodexV2OnlyReportsUnavailableNativeCoverage(t *testing.T) {
	canon, codex, args, _ := comparisonFixture(t)
	if err := os.Remove(filepath.Join(codex, "memories", "MEMORY.md")); err != nil {
		t.Fatal(err)
	}
	root := writeCodexV2Fixture(t, codex)
	before := inventorySnapshot(t, filepath.Dir(canon))
	code, env := runEnvelope(t, append([]string{"import", "codex", "--apply"}, args...)...)
	if code != exitError || !strings.Contains(fmt.Sprint(env["error"]), "Codex v2") {
		t.Fatalf("import treated the v2 store as empty or importable: %v", env)
	}
	code, env = runEnvelope(t, append([]string{"diff", "--native", "codex", "--name", "example", "--apply"}, args...)...)
	data := env["data"].(map[string]any)
	if code != exitError || data["complete"] != false || len(data["native"].([]any)) != 0 || !strings.Contains(fmt.Sprint(data["diagnostics"]), root) {
		t.Fatalf("comparison claimed coverage of the v2 store: %v", env)
	}
	code, env = runEnvelope(t, append([]string{"status", "--stats", "--apply"}, args...)...)
	h := statusHarness(t, env, "codex")
	if code != exitError || h["complete"] != false || !strings.Contains(fmt.Sprint(h["locations"]), root) {
		t.Fatalf("inventory did not distinguish the v2 store from missing storage: %v", env)
	}
	assertInventoryCounts(t, h, map[string]float64{"native_entries": 0, "native_names": 0})
	if sources := statusStats(t, env)["sources"]; strings.Contains(fmt.Sprint(sources), root) {
		t.Fatalf("statistics counted unparsed v2 artifacts: %v", sources)
	}
	if !reflect.DeepEqual(before, inventorySnapshot(t, filepath.Dir(canon))) {
		t.Fatal("v2-only import, diff or status changed fixture files")
	}
}

func TestCodexDualStoreRetainsV1CandidatesAndScopesAbsence(t *testing.T) {
	canon, codex, args, _ := comparisonFixture(t)
	root := writeCodexV2Fixture(t, codex)
	canonFile(t, canon, "old-lesson", "import:codex", "", "old\n")
	code, env := runEnvelope(t, append([]string{"import", "codex", "--all"}, args...)...)
	data := env["data"].(map[string]any)
	if code != exitOK || data["would_import"] != float64(1) || len(data["collisions"].([]any)) != 0 || !strings.Contains(fmt.Sprint(env["warnings"]), "Codex v2") {
		t.Fatalf("dual-store import lost the v1 candidate or treated evidence as a duplicate: %v", env)
	}
	for _, argv := range [][]string{{"import", "codex"}, {"reconcile"}} {
		code, env := runEnvelope(t, append(argv, args...)...)
		orphans, _ := orphanRows(env)
		if code != exitOK || len(orphans) != 0 || !strings.Contains(fmt.Sprint(env["warnings"]), "orphan detection skipped") {
			t.Fatalf("%v inferred orphans from partial coverage: %v", argv, env)
		}
	}
	code, env = runEnvelope(t, append([]string{"diff", "--native", "codex", "--name", "example"}, args...)...)
	data = env["data"].(map[string]any)
	if code != exitOK || len(data["native"].([]any)) != 1 || data["ambiguous"] != false || !strings.Contains(fmt.Sprint(env["warnings"]), "Codex v2") {
		t.Fatalf("dual-store comparison did not preserve the v1 result: %v", env)
	}
	code, env = runEnvelope(t, append([]string{"diff", "--native", "codex", "--name", "old-lesson"}, args...)...)
	if code != exitError || !strings.Contains(fmt.Sprint(env["data"].(map[string]any)["diagnostics"]), root) {
		t.Fatalf("dual-store comparison inferred absence: %v", env)
	}
	code, env = runEnvelope(t, append([]string{"status", "--stats"}, args...)...)
	h := statusHarness(t, env, "codex")
	if code != exitOK || !strings.Contains(fmt.Sprint(h["locations"]), root) || !strings.Contains(fmt.Sprint(env["warnings"]), "Codex v2") {
		t.Fatalf("dual-store inventory failed or did not report limited coverage: %v", env)
	}
	assertInventoryCounts(t, h, map[string]float64{"native_entries": 1, "native_names": 1})
	for _, absent := range h["canonical_absent"].([]any) {
		if absent.(map[string]any)["reason"] != "unknown_incomplete_scan" {
			t.Fatalf("dual-store inventory inferred absence: %v", absent)
		}
	}
	code, env = runEnvelope(t, append([]string{"forget", "old-lesson"}, args...)...)
	if code != exitOK || !strings.Contains(fmt.Sprint(env["warnings"]), "Codex v2") {
		t.Fatalf("forget did not disclose incomplete native inspection: %v", env)
	}
	writeFile(t, filepath.Join(codex, "memories", "MEMORY.md"), "# Task Group: Example\n\none\n# Task Group: Example!\n\ntwo\n")
	code, env = runEnvelope(t, append([]string{"diff", "--native", "codex", "--name", "example"}, args...)...)
	data = env["data"].(map[string]any)
	if code != exitConflicts || data["ambiguous"] != true || len(data["native"].([]any)) != 2 {
		t.Fatalf("dual-store comparison lost a real v1 normalization collision: %v", env)
	}
	for _, row := range data["native"].([]any) {
		if row.(map[string]any)["merge_base"].(map[string]any)["reason"] != "ambiguous_source" {
			t.Fatalf("dual-store collision bound a merge base: %v", row)
		}
	}
	canonFile(t, canon, "portable-lesson", "manual", "", "portable\n")
	before := inventorySnapshot(t, root)
	code, env = runEnvelope(t, append([]string{"sync", "--name", "portable-lesson", "--harness", "codex", "--apply"}, args...)...)
	notes := filepath.Join(codex, "memories", "extensions", "engram", "notes")
	if files, err := os.ReadDir(notes); code != exitOK || err != nil || len(files) != 1 {
		t.Fatalf("dual-store sync did not preserve v1 delivery: %v, %v, %v", env, files, err)
	}
	if !reflect.DeepEqual(before, inventorySnapshot(t, root)) {
		t.Fatal("dual-store sync changed the v2 store")
	}
}

func TestCodexV2OnlyDoesNotCreateAV1Store(t *testing.T) {
	canon, codex, args, _ := comparisonFixture(t)
	legacy := filepath.Join(codex, "memories")
	if err := os.Remove(filepath.Join(legacy, "MEMORY.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(legacy); err != nil {
		t.Fatal(err)
	}
	writeCodexV2Fixture(t, codex)
	canonFile(t, canon, "portable-lesson", "manual", "", "portable\n")
	before := inventorySnapshot(t, codex)
	for _, argv := range [][]string{
		{"sync"},
		{"sync", "--apply"},
		{"sync", "--name", "portable-lesson", "--harness", "codex", "--apply"},
		{"reconcile", "--apply"},
	} {
		code, env := runEnvelope(t, append(argv, args...)...)
		if code != exitError || !strings.Contains(fmt.Sprint(env["data"]), "can change Codex's default memory version") {
			t.Fatalf("%v did not report that rendering was held: %v", argv, env)
		}
		if _, err := os.Stat(legacy); !os.IsNotExist(err) {
			t.Fatalf("%v created or touched the v1 root: %v", argv, err)
		}
	}
	if !reflect.DeepEqual(before, inventorySnapshot(t, codex)) {
		t.Fatal("sync or reconcile changed the v2 store")
	}
	code, env := runEnvelope(t, append([]string{"config"}, args...)...)
	if code != exitOK || env["ok"] != false || statusHarness(t, env, "codex")["ready"] != false {
		t.Fatalf("readiness reported a held render path ready: %v", env)
	}
}
