package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/davisbuilds/engram/internal/slug"
)

type sandbox struct {
	bin, home, cwd, cfg string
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

func newSandbox(t *testing.T) sandbox {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := sandbox{
		bin:  cliBinary(t),
		home: filepath.Join(root, "home"),
		cwd:  filepath.Join(root, "work", "repo"),
		cfg:  filepath.Join(root, "config.yaml"),
	}
	if out, err := exec.Command("git", "init", "-q", s.cwd).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	claude := filepath.Join(s.home, ".claude")
	codex := filepath.Join(s.home, ".codex")
	writeSandboxFile(t, s.cfg, "canonical_root: "+filepath.Join(s.home, ".engram", "canonical")+
		"\nharnesses:\n  claude-code:\n    home: "+claude+"\n  codex:\n    home: "+codex+"\n")
	mem := s.slugDir()
	writeSandboxFile(t, filepath.Join(mem, "feedback_testing.md"),
		"---\nname: Testing feedback\ndescription: run the suite before pushing\nmetadata:\n  type: feedback\n---\nRun the full suite.\n")
	writeSandboxFile(t, filepath.Join(mem, "use-uv.md"),
		"---\nname: use-uv\ndescription: manage Python with uv\nmetadata:\n  type: feedback\n---\nUse uv, not pip.\n")
	writeSandboxFile(t, filepath.Join(mem, "MEMORY.md"),
		"- [Testing feedback](feedback_testing.md) — run the suite before pushing\n- [use-uv](use-uv.md) — manage Python with uv\n")
	writeSandboxFile(t, filepath.Join(codex, "memories", "MEMORY.md"),
		"# Task Group: Testing Conventions\n\napplies_to: none\n\nName tests after behavior.\n")
	return s
}

func (s sandbox) slugDir() string {
	return filepath.Join(s.home, ".claude", "projects", slug.ForCwd(s.cwd), "memory")
}

func (s sandbox) notesDir() string {
	return filepath.Join(s.home, ".codex", "memories", "extensions", "engram", "notes")
}

func (s sandbox) run(t *testing.T, args ...string) (int, map[string]any) {
	t.Helper()
	cmd := exec.Command(s.bin, append(args, "--config", s.cfg, "--cwd", s.cwd, "--json")...)
	cmd.Env = append(os.Environ(), runAsCLI+"=1", "HOME="+s.home, "XDG_CONFIG_HOME="+filepath.Join(s.home, ".config"))
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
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

func TestSyncAndReconcileReachAFixedPointOnTheOriginMachine(t *testing.T) {
	s := newSandbox(t)
	if code, env := s.run(t, "reconcile", "--apply"); code != 0 {
		t.Fatalf("seeding reconcile exit = %d: %v", code, env["error"])
	}

	steps := []string{"sync", "reconcile", "sync"}
	for i, step := range steps {
		code, env := s.run(t, step, "--apply")
		if code != 0 {
			t.Errorf("step %d %s --apply exit = %d, actions %v", i+1, step, code, renderActions(env))
		}
		if i > 0 {
			if got := renderActions(env); len(got) != 0 {
				t.Errorf("step %d %s --apply changed renders after the first sync: %v", i+1, step, got)
			}
		}
	}
	for _, step := range []string{"sync", "reconcile"} {
		code, env := s.run(t, step)
		if got := renderActions(env); code != 0 || len(got) != 0 {
			t.Errorf("%s dry run at the fixed point: exit %d, actions %v", step, code, got)
		}
	}

	slugFiles := strings.Join(listDir(t, s.slugDir()), ",")
	if slugFiles != "MEMORY.md,feedback_testing.md,use-uv.md" {
		t.Errorf("project slug holds %s, want only the native files", slugFiles)
	}
	index, err := os.ReadFile(filepath.Join(s.slugDir(), "MEMORY.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(index), "engram name=testing-feedback") || strings.Contains(string(index), "engram name=use-uv") {
		t.Errorf("index lists an engram copy of a native memory:\n%s", index)
	}
	var notes []string
	for _, n := range listDir(t, s.notesDir()) {
		notes = append(notes, n[len("2006-01-02T15-04-05-"):])
	}
	sort.Strings(notes)
	if got := strings.Join(notes, ","); got != "testing-feedback.md,use-uv.md" {
		t.Errorf("Codex notes = %s, want the two Claude lessons and no copy of the Codex group", got)
	}
}
