// Package cli implements engram's command dispatch and the agent-first response
// envelope shared by every subcommand. See docs/cli.md for the interface
// contract this package realizes.
package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/davisbuilds/engram/internal/agentexec"
	"github.com/davisbuilds/engram/internal/version"
)

// schemaVersion is the version of the response contract: the envelope below and
// the exit-code semantics. Bump it on a breaking change to either, never for
// additive command-specific payloads.
const schemaVersion = 3

// Exit codes are a stable contract: an agent operator branches on these before
// parsing any output. Keep them in sync with docs/cli.md.
const (
	exitOK        = 0 // success, including "no actions needed"
	exitError     = 1 // runtime/unexpected error (I/O, parse, internal)
	exitUsage     = 2 // usage/validation error, or a write to a disabled harness
	exitConflicts = 3 // CONFLICT actions present and unresolved
)

// Response is the stable envelope every command emits under --json. One shape
// lets an agent parse any command's result uniformly.
type Response struct {
	SchemaVersion int        `json:"schema_version"`
	Command       string     `json:"command"`
	OK            bool       `json:"ok"`
	Data          any        `json:"data,omitempty"`
	Warnings      []string   `json:"warnings,omitempty"`
	Error         *RespError `json:"error"`
	NextSteps     []NextStep `json:"next_steps,omitempty"`
}

// RespError is a machine-branchable error: a stable code plus a human message.
type RespError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// NextStep is an agent-consumable lead: why to act, and the exact invocation.
type NextStep struct {
	Reason  string `json:"reason"`
	Command string `json:"command"`
}

// env carries per-invocation flags resolved from the command line. engram holds
// no other process state.
type env struct {
	jsonMode bool
	quiet    bool
	apply    bool
	config   string
	cwd      string
	agent    string
	host     string
	// runnerFor returns the runner for a headless agent argv, given the run's
	// deadline. It defaults to the real subprocess runner in Run and is swapped
	// for a fake in tests so the curate loop is exercised without spawning a
	// paid model.
	runnerFor func(timeout time.Duration) agentexec.Runner
	// beforeApplyLock, when set, runs just before an apply takes the canonical
	// lock; tests use it to land a concurrent write in that window.
	beforeApplyLock func()
	// canonHook, when set, runs at a named point (hookSnapshot and the rest)
	// inside a command that acts on what it read from canonical; tests use it
	// to attempt a concurrent write there.
	canonHook func(point string)
}

// Points at which env.canonHook runs.
const (
	// hookSnapshot: the canonical state a render apply, or a curate capture,
	// works from has been read, and nothing has been written from it yet.
	hookSnapshot = "snapshot"
	// hookCaptureLock: a curate capture has tried its shared lock (which a
	// missing root leaves untaken) and not yet read canonical.
	hookCaptureLock = "capture-lock"
	// hookFingerprint: a curate capture has fingerprinted canonical but not
	// yet read the corpus it shows the agent.
	hookFingerprint = "fingerprint"
	// hookPurge: forget has tombstoned its memories but not yet removed their
	// renders.
	hookPurge = "purge"
)

// at runs the canonHook for point, if one is set.
func (e *env) at(point string) {
	if e.canonHook != nil {
		e.canonHook(point)
	}
}

// command is one entry in engram's subcommand table.
type command struct {
	name    string
	summary string
	// args declares the command's own arguments; Run rejects anything else
	// before the command runs. nil means the command validates its own.
	args *argSpec
	run  func(e *env, name string, args []string) int
}

var (
	noArgs        = &argSpec{}
	syncArgs      = &argSpec{values: []string{"--name", "--harness"}}
	harnessArg    = &argSpec{positionals: 1}
	shareArgs     = &argSpec{positionals: 1, values: []string{"--to", "--applies-cwd"}, bools: []string{"--any-cwd"}}
	importArgs    = &argSpec{positionals: 1, values: []string{"--refresh", "--keep"}, bools: []string{"--all", "--shared"}}
	curateArgs    = &argSpec{values: []string{"--harness", "--model", "--effort", "--timeout", "--save-plan", "--plan", "--proposal"}}
	detachArgs    = &argSpec{positionals: anyPositionals}
	migrateArgs   = &argSpec{positionals: 1, bools: []string{"--shared"}}
	forgetArgs    = &argSpec{positionals: anyPositionals, values: []string{"--reason", "--successor"}, bools: []string{"--restore"}}
	statusArgs    = &argSpec{bools: []string{"--all-projects", "--stats"}}
	reconcileArgs = &argSpec{bools: []string{"--claim-legacy-imports"}}
	diffArgs      = &argSpec{values: []string{"--native", "--name", "--source-name"}, bools: []string{"--shared"}}
)

// commands returns the full subcommand table. The table is the single source of
// truth for dispatch, `help`, and `help --json`.
func commands() []command {
	return []command{
		{"remember", "Author a canonical memory (flags, or --from-json - on stdin).", nil, cmdRemember},
		{"share", "Change where a memory applies: scope tier (--to) and/or cwd globs (--applies-cwd, --any-cwd). Writes canonical.", shareArgs, cmdShare},
		{"sync", "Render canonical memories, never back onto a memory's own native source on the machine that imported it (dry-run; --apply). Select delivery with --name NAME (repeatable) and --harness claude-code|codex; selected delivery never removes renders.", syncArgs, cmdSync},
		{"import", "Reverse-sync a harness's native memory into canonical (one-shot; --apply).", importArgs, cmdImport},
		{"detach", "Stop tracking an imported memory's source, so a kept orphan is no longer reported (dry-run; --apply).", detachArgs, cmdDetach},
		{"forget", "Retire canonical memories: tombstone them so import never re-creates them, and remove their renders (dry-run; --apply; --restore undoes).", forgetArgs, cmdForget},
		{"migrate", "Adopt hand-authored native memory canonical supersedes, in place (dry-run; --apply). Claude Code only.", migrateArgs, cmdMigrate},
		{"reconcile", "Cross-harness one-shot: import every harness → review leads → sync back (dry-run; --apply). Enricher flow in one command. --claim-legacy-imports records this machine on imports that predate import_machine (writer only).", reconcileArgs, cmdReconcile},
		{"discover", "Parse and list every canonical memory, with parse errors.", noArgs, cmdDiscover},
		{"status", "Inventory canonical, native memories and owned renders without writing; --stats adds stored text volume, timestamps and reference checks.", statusArgs, cmdStatus},
		{"list", "List memories relevant to a given cwd / agent / host.", noArgs, cmdList},
		{"audit", "Report pending render actions for a harness without writing.", noArgs, cmdAudit},
		{"diff", "Show render status, or compare a named canonical memory with a native source (--native, --name).", diffArgs, cmdDiff},
		{"show", "Dump a harness's engram-rendered memories.", harnessArg, cmdShow},
		{"review", "Health report: flags near-duplicate memory names, emitted as agent next_steps.", noArgs, cmdReview},
		{"curate", "Curate through a headless agent or validate --proposal <file|-> without one; --save-plan keeps a bound plan for review, --plan <file> --apply applies it without the agent.", curateArgs, cmdCurate},
		{"hook", "Print harness lifecycle wiring for session-boundary sync.", harnessArg, cmdHook},
		{"config", "Show config + per-harness readiness (is each harness set up to read what engram writes?).", noArgs, cmdConfig},
		{"schema", "Emit engram's JSON schemas (self-describing).", noArgs, cmdSchema},
		{"version", "Print the engram version.", noArgs, cmdVersion},
	}
}

// Run dispatches a single stateless invocation and returns its exit code.
func Run(args []string) int {
	e := &env{jsonMode: !isTTY(os.Stdout), runnerFor: agentexec.TimeoutRunner}

	var sub string
	help := false
	var flagErr *RespError
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		flagName, _, _ := strings.Cut(a, "=")
		switch {
		case slices.Contains(globalArgs.bools, a):
			switch a {
			case "--json":
				e.jsonMode = true
			case "--plain":
				e.jsonMode = false
			case "-q", "--quiet":
				e.quiet = true
			case "--apply":
				e.apply = true
			case "--version":
				return cmdVersion(e, "version", nil)
			case "-h", "--help":
				// WHY: Help wins wherever it appears; it never runs the command.
				help = true
			}
		case slices.Contains(globalArgs.values, flagName):
			v, next, rerr := requireValue(args, i)
			if rerr != nil {
				flagErr = rerr
				break
			}
			i = next
			switch name, _, _ := strings.Cut(a, "="); name {
			case "--config":
				e.config = v
			case "--cwd":
				e.cwd = v
			case "--agent":
				e.agent = v
			default:
				e.host = v
			}
		case sub == "" && !strings.HasPrefix(a, "-"):
			sub = a
		default:
			rest = append(rest, a)
		}
	}

	if help || sub == "" || sub == "help" {
		return e.usage(exitOK)
	}
	for _, c := range commands() {
		if c.name != sub {
			continue
		}
		if flagErr == nil && c.args != nil {
			_, flagErr = parseArgs(rest, *c.args)
		}
		if flagErr != nil {
			e.emit(c.name, false, nil, nil, flagErr, nil)
			return exitUsage
		}
		return c.run(e, c.name, rest)
	}
	e.emit(sub, false, nil, nil, &RespError{
		Code:    "unknown_command",
		Message: "unknown command: " + sub + " (try `engram help`)",
	}, nil)
	return exitUsage
}

// emit writes the response in the resolved output mode. JSON and all primary
// data go to stdout; human diagnostics go to stderr. warnings is part of the
// stable response-envelope contract; it is threaded through now and populated
// once the sync/audit commands that surface non-fatal notes land.
//
//nolint:unparam // warnings is a deliberate envelope field, not dead yet
func (e *env) emit(cmd string, ok bool, data any, warnings []string, respErr *RespError, next []NextStep) {
	if e.jsonMode {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(Response{
			SchemaVersion: schemaVersion,
			Command:       cmd,
			OK:            ok,
			Data:          data,
			Warnings:      warnings,
			Error:         respErr,
			NextSteps:     next,
		})
		return
	}
	for _, w := range warnings {
		fmt.Fprintf(os.Stderr, "warning: %s\n", w)
	}
	if respErr != nil {
		fmt.Fprintf(os.Stderr, "engram %s: %s\n", cmd, respErr.Message)
		return
	}
	if e.quiet {
		return
	}
	if data != nil {
		fmt.Printf("%v\n", data)
		return
	}
	if ok {
		fmt.Printf("engram %s: ok\n", cmd)
	}
}

func cmdVersion(e *env, _ string, _ []string) int {
	e.emit("version", true, map[string]string{"version": version.Version}, nil, nil, nil)
	return exitOK
}

// cmdSchema makes the surface self-describing: an agent reads the envelope and
// canonical-memory schemas rather than inferring them from prose.
func cmdSchema(e *env, _ string, _ []string) int {
	data := map[string]any{
		"commands":     commandMetadata(),
		"global_flags": argumentMetadata(globalArgs),
		"capabilities": capabilities(),
		"response_envelope": map[string]any{
			"schema_version": schemaVersion,
			"fields": []string{
				"schema_version:int", "command:string", "ok:bool",
				"data:object?", "warnings:string[]?", "error:{code,message}|null",
				"next_steps:[{reason,command}]?",
			},
		},
		"exit_codes": map[string]string{
			"0": "success (including no actions needed)",
			"1": "runtime/unexpected error",
			"2": "usage/validation error, or write to a disabled harness",
			"3": "CONFLICT actions present and unresolved",
		},
		"canonical_memory": map[string]any{
			"required": []string{"name", "description", "type", "scope"},
			"types":    []string{"user", "feedback", "project", "reference", "lesson", "preference"},
			"scopes":   []string{"global", "project:<repo>"},
			"applies_to": []string{
				"cwd:glob[]", "agents:[claude|codex]", "hosts:string[]",
			},
		},
		"curate_operation": map[string]any{
			"note": "operations proposed by a headless agent or supplied with --proposal; engram validates the whole batch and is the sole mutator (fail closed)",
			"ops": map[string]string{
				"add":     "{op, memory, reason} — memory.name must not already exist",
				"update":  "{op, name, memory, reason} — memory.name must equal name (no rename)",
				"merge":   "{op, sources[>=2], memory, reason} — sources replaced by memory; a source reusing memory.name is kept",
				"remove":  "{op, name, reason} — name must exist",
				"rescope": "{op, name, to_scope, reason} — to_scope is 'global' or 'project:<repo>'",
			},
		},
		"curate_proposal": map[string]any{
			"note":   "strict JSON read by curate --proposal <file|->; required operations array, no prose/fences, unknown fields, repeated keys or trailing data; validation/save only, apply a reviewed --plan separately",
			"fields": []string{"operations:curate_operation[]"},
		},
		"curate_plan": map[string]any{
			"note": "the file `engram curate --save-plan <file>` writes and `engram curate --plan <file> [--apply]` reads; strict JSON: unknown fields, repeated keys and trailing data are refused",
			"fields": []string{
				"kind:\"engram-curate-plan\"", "version:1", "canonical_root:string(absolute)",
				"corpus:{files:{<path relative to canonical_root>:\"sha256:<hex>\"}}",
				"proposer:{harness,model?,effort?}?", "operations:curate_operation[]",
			},
		},
	}
	e.emit("schema", true, data, nil, nil, nil)
	return exitOK
}

// usage prints help. Under --json it emits the command table so an agent can
// discover the surface machine-readably.
func (e *env) usage(code int) int {
	cs := commands()
	sort.Slice(cs, func(i, j int) bool { return cs[i].name < cs[j].name })

	if e.jsonMode {
		e.emit("help", code == exitOK, map[string]any{
			"usage":        "engram [global flags] <command> [args]",
			"commands":     commandMetadata(),
			"global_flags": argumentMetadata(globalArgs),
			"capabilities": capabilities(),
		}, nil, nil, nil)
		return code
	}

	w := os.Stderr
	fmt.Fprintln(w, "engram — cross-harness agent memory bridge")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "USAGE:")
	fmt.Fprintln(w, "  engram [global flags] <command> [args]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "COMMANDS:")
	for _, c := range cs {
		fmt.Fprintf(w, "  %-9s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "GLOBAL FLAGS:")
	fmt.Fprintln(w, "  --json        structured output (auto when stdout is not a TTY)")
	fmt.Fprintln(w, "  --plain       force human output")
	fmt.Fprintln(w, "  -q, --quiet   suppress non-essential output")
	fmt.Fprintln(w, "  -h, --help    show this help")
	fmt.Fprintln(w, "  --version     print version")
	return code
}

// isTTY reports whether f is a character device (an interactive terminal).
func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
