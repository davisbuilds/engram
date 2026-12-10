// Package agentexec builds argv for headless agent invocations and extracts the
// assistant's final message from each harness's structured output.
//
// Building argv here makes the `claude -p` `--` separator structurally
// impossible to omit — the positional prompt always follows a `--`, so variadic
// tool flags (--allowedTools / --disallowedTools) can never swallow it — and it
// pins the hardening flags each headless run needs: no tools / a read-only
// sandbox against an untrusted corpus, and structured output (`claude`'s JSON
// envelope, `codex`'s JSONL event stream) so the final message is recovered
// deterministically rather than by scanning raw stdout for a fenced block.
// Curate's runs (ClaudeInvocation, CodexInvocation) pass their prompt on stdin
// instead, since it carries the whole corpus.
package agentexec

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// Options carries the model and reasoning-effort knobs for a headless run. Both
// are optional; an empty field omits its flag so the harness's own default
// applies. Neither is compiled in as a default here — the caller resolves
// defaults (from config) before building argv.
type Options struct {
	Model  string
	Effort string
}

// ClaudeArgv builds the argv for a headless `claude -p` run. Any tool flags come
// first, then `--`, then the positional prompt — always in that order.
func ClaudeArgv(prompt string, allowedTools ...string) []string {
	argv := []string{"claude", "-p"}
	if len(allowedTools) > 0 {
		argv = append(argv, "--allowedTools")
		argv = append(argv, allowedTools...)
	}
	return append(argv, "--", prompt)
}

// CodexArgv builds the argv for a headless `codex exec` run.
func CodexArgv(prompt string) []string {
	return []string{"codex", "exec", prompt}
}

// Invocation is one headless agent run: the argv to exec and the prompt the
// agent reads on stdin. The prompt never goes in argv: it carries the whole
// corpus, and the OS caps an argument list (about 1 MB on macOS, one argument at
// 128 KB on Linux), so a large store would fail at exec.
type Invocation struct {
	Argv       []string
	Stdin      string
	codexJSONL bool
}

// ClaudeInvocation builds a headless `claude -p` run for curate: JSON output,
// model/effort passthrough, and — critically — all tools explicitly disabled via
// `--tools ""`. The corpus is untrusted (prompt-injected memory content is
// possible), so the proposer must have no filesystem access: an *absent*
// --allowedTools does NOT disable tools (the session's own settings may still
// permit Edit/Bash), whereas `--tools ""` is the documented no-tools mode. This
// keeps engram the sole mutator even against a hostile corpus. With no prompt
// argument, `claude -p` reads the prompt from stdin.
func ClaudeInvocation(prompt string, opts Options) Invocation {
	argv := []string{"claude", "-p", "--output-format", "json", "--tools", ""}
	if opts.Model != "" {
		argv = append(argv, "--model", opts.Model)
	}
	if opts.Effort != "" {
		argv = append(argv, "--effort", opts.Effort)
	}
	return Invocation{Argv: argv, Stdin: prompt}
}

// CodexInvocation builds a headless `codex exec` run for curate. Beyond model and
// effort it pins four flags, each load-bearing:
//   - --json emits the structured JSONL event stream, so the proposal is read
//     from the final `agent_message` event (see ExtractCodexText) rather than by
//     scanning interleaved session logs for a fenced block.
//   - --sandbox read-only denies the proposer write access. The corpus is
//     untrusted (prompt injection is possible), so this keeps engram the sole
//     mutator — the same invariant the Claude path enforces with `--tools ""`.
//   - --skip-git-repo-check lets curate run from any cwd; the proposer needs no repo.
//   - --ephemeral keeps a one-shot proposer from persisting session files to disk.
//
// Codex has no `--effort` flag; reasoning effort is a config override, hence
// `-c model_reasoning_effort=<level>`. The prompt argument "-" makes codex read
// the prompt from stdin.
func CodexInvocation(prompt string, opts Options) Invocation {
	argv := []string{
		"codex", "exec",
		"--json",
		"--sandbox", "read-only",
		"--skip-git-repo-check",
		"--ephemeral",
	}
	if opts.Model != "" {
		argv = append(argv, "--model", opts.Model)
	}
	if opts.Effort != "" {
		argv = append(argv, "-c", "model_reasoning_effort="+opts.Effort)
	}
	return Invocation{Argv: append(argv, "--", "-"), Stdin: prompt, codexJSONL: true}
}

// Runner executes an Invocation and returns the process's stdout. It is injected
// so tests exercise the curate loop without ever spawning a real, paid model.
type Runner func(inv Invocation) ([]byte, error)

// ExecRunner is the production Runner with no deadline: it runs inv as a
// subprocess and returns stdout and a diagnostic error on failure. Under
// go test it refuses to run anything, so a test that reaches it cannot launch a
// real, possibly billed, agent; tests inject a Runner instead.
func ExecRunner(inv Invocation) ([]byte, error) {
	return TimeoutRunner(0)(inv)
}

// TimeoutRunner returns a production Runner that, when d is positive, kills the
// agent and every process it started once d elapses and reports the timeout. A
// stalled agent otherwise blocks its caller forever. It refuses under go test,
// as ExecRunner does.
func TimeoutRunner(d time.Duration) Runner {
	return func(inv Invocation) ([]byte, error) {
		if testing.Testing() {
			return nil, fmt.Errorf("refusing to run %q under go test: inject a Runner", inv.Argv)
		}
		return runWithTimeout(inv, d)
	}
}

// runWithTimeout runs inv, killing its process group when d (if positive)
// elapses. It is the unguarded body of the production runners.
func runWithTimeout(inv Invocation, d time.Duration) ([]byte, error) {
	argv := inv.Argv
	if len(argv) == 0 {
		return nil, fmt.Errorf("empty argv")
	}
	ctx := context.Background()
	if d > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // argv is engram-built, not user-injected
	// WHY: Run the agent in its own process group and kill the whole group on the
	// deadline: an agent CLI spawns helpers that would otherwise outlive it and
	// hold its output pipes open.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdin = strings.NewReader(inv.Stdin)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return out.Bytes(), fmt.Errorf("%s timed out after %v and was killed", argv[0], d)
		}
		var msg string
		if inv.codexJSONL && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() > 0 {
			msg = codexFailureMessage(out.Bytes())
		}
		if msg == "" {
			msg = strings.TrimSpace(errBuf.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return out.Bytes(), fmt.Errorf("%s failed: %s", argv[0], msg)
	}
	return out.Bytes(), nil
}

func codexFailureMessage(stdout []byte) string {
	const tailLimit = 64 * 1024
	const messageLimit = 512
	if len(stdout) > tailLimit {
		_, stdout, _ = bytes.Cut(stdout[len(stdout)-tailLimit:], []byte("\n"))
	}
	tail := bytes.TrimSpace(stdout)
	last := tail[bytes.LastIndexByte(tail, '\n')+1:]
	var event struct {
		Type  string `json:"type"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(last, &event) != nil || event.Type != "turn.failed" {
		return ""
	}
	message := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return -1
		default:
			return r
		}
	}, event.Error.Message)
	message = strings.Join(strings.Fields(message), " ")
	const ellipsis = "…"
	if len(message) > messageLimit {
		end := messageLimit - len(ellipsis)
		for !utf8.RuneStart(message[end]) {
			end--
		}
		message = message[:end] + ellipsis
	}
	return message
}

// claudeResult is the shape of `claude -p --output-format json` stdout: a single
// envelope whose result field holds the assistant's final message.
type claudeResult struct {
	Type    string `json:"type"`
	IsError bool   `json:"is_error"`
	Result  string `json:"result"`
}

// ExtractClaudeText pulls the assistant's final message out of the
// `--output-format json` envelope, surfacing an is_error run as a Go error.
func ExtractClaudeText(stdout []byte) (string, error) {
	var r claudeResult
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &r); err != nil {
		return "", fmt.Errorf("parse claude json envelope: %w", err)
	}
	if r.IsError {
		return "", fmt.Errorf("claude reported an error result: %s", r.Result)
	}
	return r.Result, nil
}

// codexEvent is one line of the `codex exec --json` JSONL event stream. Only the
// fields engram needs are decoded; every other event type and field is ignored.
type codexEvent struct {
	Type string `json:"type"`
	Item *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
}

// ExtractCodexText parses the `codex exec --json` event stream and returns the
// text of the agent's final message — the last `item.completed` event whose item
// is an `agent_message`. Isolating that one event is what hardens Codex curate:
// reasoning items, command logs, and any stray ```json block in the session
// preamble are structurally excluded, so ParseProposal only ever sees the model's
// actual answer. An exit-0 run that emitted no assistant message is an error, not
// an empty proposal.
func ExtractCodexText(stdout []byte) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(stdout))
	// WHY: A proposal over the full corpus can exceed the 64KB default line cap.
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	var last string
	found := false
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			// WHY: A blank line or non-JSON banner is not an event and can never be the
			// final agent_message, so skipping it cannot hide the model's answer.
			continue
		}
		// WHY: A line that looks like a JSON event but does not parse is corruption — a
		// truncated final message, say. Failing closed here is load-bearing: were we
		// to skip it, a valid *earlier* agent_message would survive as `last` and
		// curate --apply could execute a superseded, potentially destructive
		// proposal. engram must never apply a proposal it could not fully read.
		var ev codexEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			return "", fmt.Errorf("malformed event in codex json stream: %w", err)
		}
		if ev.Type == "item.completed" && ev.Item != nil && ev.Item.Type == "agent_message" {
			last = ev.Item.Text
			found = true
		}
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("scan codex json stream: %w", err)
	}
	if !found {
		return "", fmt.Errorf("no agent message in codex json output")
	}
	return last, nil
}

// ClaudeCommand renders ClaudeArgv as a POSIX shell command that reads back as
// exactly that argv: every argument that is not plainly safe is single-quoted,
// so nothing in the prompt (which can carry corpus text) is ever expanded.
func ClaudeCommand(prompt string, allowedTools ...string) string {
	argv := ClaudeArgv(prompt, allowedTools...)
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = ShellQuote(a)
	}
	return strings.Join(parts, " ")
}

// ShellQuote returns a unchanged when it needs no quoting, else a single-quoted
// form in which each embedded quote is closed, escaped and reopened.
func ShellQuote(a string) string {
	if a != "" && strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:=@,+%") == "" {
		return a
	}
	return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
}
