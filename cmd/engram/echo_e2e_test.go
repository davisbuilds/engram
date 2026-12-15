package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/davisbuilds/engram/internal/slug"
)

type machine struct {
	bin, home, state, cwd, cfg, canon string
}

func cliBinary(t *testing.T) string {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return bin
}

func writeSandboxFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sandboxRoot(t *testing.T) (root, cwd string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cwd = filepath.Join(root, "work", "repo")
	if out, err := exec.Command("git", "init", "-q", cwd).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return root, cwd
}

func newMachine(t *testing.T, root, name, cwd string) machine {
	t.Helper()
	dir := filepath.Join(root, name)
	m := machine{
		bin:   cliBinary(t),
		home:  filepath.Join(dir, "home"),
		state: filepath.Join(dir, "state"),
		cwd:   cwd,
		cfg:   filepath.Join(dir, "config.yaml"),
		canon: filepath.Join(dir, "home", ".engram", "canonical"),
	}
	writeSandboxFile(t, m.cfg, "canonical_root: "+m.canon+
		"\nharnesses:\n  claude-code:\n    home: "+filepath.Join(m.home, ".claude")+
		"\n  codex:\n    home: "+filepath.Join(m.home, ".codex")+"\n")
	return m
}

func (m machine) writeNatives(t *testing.T) {
	t.Helper()
	mem := m.slugDir()
	writeSandboxFile(t, filepath.Join(mem, "feedback_testing.md"),
		"---\nname: Testing feedback\ndescription: run the suite before pushing\nmetadata:\n  type: feedback\n---\nRun the full suite.\n")
	writeSandboxFile(t, filepath.Join(mem, "use-uv.md"),
		"---\nname: use-uv\ndescription: manage Python with uv\nmetadata:\n  type: feedback\n---\nUse uv, not pip.\n")
	writeSandboxFile(t, filepath.Join(mem, "MEMORY.md"),
		"- [Testing feedback](feedback_testing.md) — run the suite before pushing\n- [use-uv](use-uv.md) — manage Python with uv\n")
	writeSandboxFile(t, m.codexMemory(),
		"# Task Group: Testing Conventions\n\napplies_to: none\n\nName tests after behavior.\n")
}

func (m machine) slugDir() string {
	return filepath.Join(m.home, ".claude", "projects", slug.ForCwd(m.cwd), "memory")
}

func (m machine) codexMemory() string {
	return filepath.Join(m.home, ".codex", "memories", "MEMORY.md")
}

func (m machine) notesDir() string {
	return filepath.Join(m.home, ".codex", "memories", "extensions", "engram", "notes")
}

func (m machine) run(t *testing.T, args ...string) (int, map[string]any) {
	t.Helper()
	cmd := exec.Command(m.bin, append(args, "--config", m.cfg, "--cwd", m.cwd, "--json")...)
	cmd.Env = append(os.Environ(), runAsCLI+"=1", "HOME="+m.home,
		"XDG_CONFIG_HOME="+filepath.Join(m.home, ".config"), "XDG_STATE_HOME="+m.state)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	var env map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("%v: decode: %v\n%s", args, err, stdout.String())
	}
	return code, env
}

func (m machine) mustRun(t *testing.T, args ...string) []string {
	t.Helper()
	code, env := m.run(t, args...)
	if code != 0 {
		t.Fatalf("%v exit = %d: %v %v", args, code, renderActions(env), env["error"])
	}
	return renderActions(env)
}

func (m machine) machineID(t *testing.T) string {
	t.Helper()
	_, env := m.run(t, "config")
	data, _ := env["data"].(map[string]any)
	id, _ := data["machine_id"].(string)
	return id
}

func renderActions(env map[string]any) []string {
	data, _ := env["data"].(map[string]any)
	entries, _ := data["harnesses"].([]any)
	if entries == nil {
		entries, _ = data["sync"].([]any)
	}
	var out []string
	for _, e := range entries {
		entry, _ := e.(map[string]any)
		list, _ := entry["actions"].([]any)
		if res, ok := entry["result"].(map[string]any); ok {
			applied, _ := res["applied"].([]any)
			conflicts, _ := res["conflicts"].([]any)
			list = append(applied, conflicts...)
		}
		for _, a := range list {
			act, _ := a.(map[string]any)
			out = append(out, act["kind"].(string)+" "+act["name"].(string))
		}
	}
	sort.Strings(out)
	return out
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}

func noteNames(t *testing.T, dir string) string {
	t.Helper()
	var names []string
	for _, n := range listDir(t, dir) {
		names = append(names, n[len("2006-01-02T15-04-05-"):])
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-R", src, dst).CombinedOutput(); err != nil {
		t.Fatalf("copy %s: %v\n%s", src, err, out)
	}
}

func TestSyncAndReconcileReachAFixedPointOnTheOriginMachine(t *testing.T) {
	root, cwd := sandboxRoot(t)
	a := newMachine(t, root, "origin", cwd)
	a.writeNatives(t)
	a.mustRun(t, "reconcile", "--apply")

	for i, step := range []string{"sync", "reconcile", "sync"} {
		got := a.mustRun(t, step, "--apply")
		if i > 0 && len(got) != 0 {
			t.Errorf("step %d %s --apply changed renders after the first sync: %v", i+1, step, got)
		}
	}
	for _, step := range []string{"sync", "reconcile"} {
		if got := a.mustRun(t, step); len(got) != 0 {
			t.Errorf("%s dry run at the fixed point: %v", step, got)
		}
	}

	if got := strings.Join(listDir(t, a.slugDir()), ","); got != "MEMORY.md,feedback_testing.md,use-uv.md" {
		t.Errorf("project slug holds %s, want only the native files", got)
	}
	index, err := os.ReadFile(filepath.Join(a.slugDir(), "MEMORY.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(index), "engram name=") {
		t.Errorf("index lists an engram copy of a native memory:\n%s", index)
	}
	if got := noteNames(t, a.notesDir()); got != "testing-feedback.md,use-uv.md" {
		t.Errorf("Codex notes = %s, want the two Claude lessons and no copy of the Codex group", got)
	}
}

func TestASecondMachineRendersEveryImportIntoItsOwnHarnesses(t *testing.T) {
	root, cwd := sandboxRoot(t)
	a := newMachine(t, root, "origin", cwd)
	a.writeNatives(t)
	a.mustRun(t, "reconcile", "--apply")
	b := newMachine(t, root, "consumer", cwd)
	copyTree(t, a.canon, b.canon)

	b.mustRun(t, "sync", "--apply")
	if idA, idB := a.machineID(t), b.machineID(t); idA == "" || idB != "" {
		t.Errorf("machine IDs: origin %q, consumer %q; want the origin assigned and the render-only consumer unassigned", idA, idB)
	}
	if got := b.mustRun(t, "sync", "--apply"); len(got) != 0 {
		t.Errorf("second consumer sync changed renders: %v", got)
	}
	if got := strings.Join(listDir(t, b.slugDir()), ","); got != "MEMORY.md,testing-feedback.md,use-uv.md" {
		t.Errorf("consumer project slug holds %s, want both Claude project memories", got)
	}
	if got := noteNames(t, b.notesDir()); got != "testing-conventions.md,testing-feedback.md,use-uv.md" {
		t.Errorf("consumer Codex notes = %s, want the Codex group and both Claude lessons", got)
	}
}

func TestARetiredOriginalIsNotRecreatedOnTheOriginMachine(t *testing.T) {
	root, cwd := sandboxRoot(t)
	a := newMachine(t, root, "origin", cwd)
	a.writeNatives(t)
	a.mustRun(t, "reconcile", "--apply")
	a.mustRun(t, "sync", "--apply")

	if err := os.Remove(filepath.Join(a.slugDir(), "feedback_testing.md")); err != nil {
		t.Fatal(err)
	}
	writeSandboxFile(t, filepath.Join(a.slugDir(), "MEMORY.md"), "- [use-uv](use-uv.md) — manage Python with uv\n")
	writeSandboxFile(t, a.codexMemory(),
		"# Task Group: Test Naming Conventions\n\napplies_to: none\n\nName tests after behavior.\n")

	for _, step := range []string{"sync", "reconcile", "sync", "reconcile"} {
		for _, act := range a.mustRun(t, step, "--apply") {
			if act == "CREATE testing-feedback" || act == "CREATE testing-conventions" {
				t.Errorf("%s recreated a retired original: %s", step, act)
			}
		}
	}
	if got := strings.Join(listDir(t, a.slugDir()), ","); got != "MEMORY.md,use-uv.md" {
		t.Errorf("project slug holds %s, want the remaining native only", got)
	}
	notes := noteNames(t, a.notesDir())
	if strings.Contains(notes, "conventions") {
		t.Errorf("Codex notes = %s, want no note for the renamed group under either name", notes)
	}
}
