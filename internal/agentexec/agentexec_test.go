package agentexec

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestClaudeArgvSeparatorAlwaysBeforePrompt(t *testing.T) {
	cases := [][]string{
		{},
		{"Read"},
		{"Read", "Edit"},
	}
	for _, tools := range cases {
		argv := ClaudeArgv("the prompt", tools...)
		if len(argv) < 4 {
			t.Fatalf("argv too short: %v", argv)
		}
		if argv[0] != "claude" || argv[1] != "-p" {
			t.Errorf("argv should start with claude -p: %v", argv)
		}
		if argv[len(argv)-1] != "the prompt" {
			t.Errorf("prompt must be the last arg: %v", argv)
		}
		if argv[len(argv)-2] != "--" {
			t.Errorf("`--` must immediately precede the prompt: %v", argv)
		}
		for i, a := range argv[:len(argv)-1] {
			if a == "the prompt" {
				t.Errorf("prompt appeared before the separator at index %d: %v", i, argv)
			}
		}
	}
}

func TestClaudeCommandQuotesPromptAfterSeparator(t *testing.T) {
	cmd := ClaudeCommand("compare a and b", "Read")
	if !strings.Contains(cmd, `-- 'compare a and b'`) {
		t.Errorf("command must place a quoted prompt after --: %q", cmd)
	}
}

// The rendered command is documented as runnable, so a shell must read back
// exactly ClaudeArgv, never expanding anything in the prompt.
func TestClaudeCommandRoundTripsThroughAShell(t *testing.T) {
	dir := t.TempDir()
	canary := filepath.Join(dir, "pwned")
	prompt := "a $(touch " + canary + ") `touch " + canary + "` 'q' \"x\" \\ $HOME ~ *"
	cmd := ClaudeCommand(prompt, "Read", "Edit")
	echo := "printf '%s\\n'" + strings.TrimPrefix(cmd, "claude")
	out, err := exec.Command("sh", "-c", echo).Output()
	if err != nil {
		t.Fatalf("sh rejected %q: %v", cmd, err)
	}
	if _, err := os.Stat(canary); err == nil {
		t.Fatalf("shell executed a substitution from the prompt: %q", cmd)
	}
	want := strings.Join(ClaudeArgv(prompt, "Read", "Edit")[1:], "\n") + "\n"
	if string(out) != want {
		t.Errorf("shell read back\n%q\nwant\n%q", out, want)
	}
}

func TestCodexArgv(t *testing.T) {
	argv := CodexArgv("do the thing")
	if len(argv) != 3 || argv[0] != "codex" || argv[1] != "exec" || argv[2] != "do the thing" {
		t.Errorf("unexpected codex argv: %v", argv)
	}
}

func TestClaudeInvocationCarriesModelEffortAndJSON(t *testing.T) {
	argv := ClaudeInvocation("prompt here", Options{Model: "claude-sonnet-5-5", Effort: "high"}).Argv
	joined := strings.Join(argv, " ")
	for _, want := range []string{
		"--output-format json", "--model claude-sonnet-5-5", "--effort high",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("argv missing %q: %v", want, argv)
		}
	}
	// WHY: The proposer must run with all tools explicitly disabled (--tools ""): the
	// corpus is untrusted, and an absent --allowedTools does not disable tools.
	found := false
	for i := 0; i < len(argv)-1; i++ {
		if argv[i] == "--tools" && argv[i+1] == "" {
			found = true
		}
	}
	if !found {
		t.Errorf("curate argv must disable all tools via --tools \"\": %v", argv)
	}
}

func TestCodexInvocationCarriesModelAndEffort(t *testing.T) {
	argv := CodexInvocation("prompt here", Options{Model: "gpt-6.1-terra", Effort: "high"}).Argv
	joined := strings.Join(argv, " ")
	if !strings.Contains(joined, "--model gpt-6.1-terra") {
		t.Errorf("argv missing model: %v", argv)
	}
	if !strings.Contains(joined, "model_reasoning_effort=high") {
		t.Errorf("codex effort must go through -c model_reasoning_effort: %v", argv)
	}
}

// The curate codex run must pin the structured-output and sandbox flags: --json
// (so the proposal is read from an event, not raw stdout), a read-only sandbox
// (untrusted corpus, engram stays the sole mutator), and the run-anywhere /
// no-session-litter flags.
func TestCodexInvocationPinsHardeningFlags(t *testing.T) {
	argv := CodexInvocation("prompt here", Options{}).Argv
	joined := strings.Join(argv, " ")
	for _, want := range []string{
		"--json", "--sandbox read-only", "--skip-git-repo-check", "--ephemeral",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("codex curate argv missing %q: %v", want, argv)
		}
	}
}

// The curate prompt carries the whole corpus, so it travels on stdin: an argv is
// capped by the OS and a large store would fail at exec. Claude reads stdin when
// no prompt argument is given; Codex reads it for the argument "-".
func TestInvocationsPassThePromptOnStdin(t *testing.T) {
	const prompt = "corpus-marker prompt"
	for name, inv := range map[string]Invocation{
		"claude": ClaudeInvocation(prompt, Options{Model: "m", Effort: "high"}),
		"codex":  CodexInvocation(prompt, Options{Model: "m", Effort: "high"}),
	} {
		if inv.Stdin != prompt {
			t.Errorf("%s: stdin = %q, want the prompt", name, inv.Stdin)
		}
		for _, a := range inv.Argv {
			if strings.Contains(a, "corpus-marker") {
				t.Errorf("%s: the prompt is in argv: %v", name, inv.Argv)
			}
		}
	}
	if argv := ClaudeInvocation(prompt, Options{}).Argv; argv[len(argv)-1] == "--" {
		t.Errorf("claude argv ends in a bare --: %v", argv)
	}
	if argv := CodexInvocation(prompt, Options{}).Argv; argv[len(argv)-2] != "--" || argv[len(argv)-1] != "-" {
		t.Errorf("codex argv must end with -- - to read the prompt from stdin: %v", argv)
	}
}

// codexLine builds one `codex exec --json` item.completed event line with the
// given item type, matching the real stream shape captured from codex 0.148.0.
func codexItemLine(t *testing.T, itemType, text string) string {
	t.Helper()
	line, err := json.Marshal(map[string]any{
		"type": "item.completed",
		"item": map[string]any{"id": "item_x", "type": itemType, "text": text},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(line)
}

func TestExtractCodexTextReturnsFinalAgentMessage(t *testing.T) {
	proposal := "```json\n{\"operations\":[{\"op\":\"remove\",\"name\":\"x\"}]}\n```"
	stream := strings.Join([]string{
		`{"type":"thread.started","thread_id":"t1"}`,
		`{"type":"turn.started"}`,
		codexItemLine(t, "agent_message", proposal),
		`{"type":"turn.completed","usage":{"output_tokens":5}}`,
	}, "\n")
	got, err := ExtractCodexText([]byte(stream))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != proposal {
		t.Errorf("got %q, want the agent_message text %q", got, proposal)
	}
}

// The regression that motivated parsing the event stream: a ```json block inside
// a non-agent_message item (reasoning, a command log) must never be mistaken for
// the proposal. The old raw-stdout path would have surfaced this decoy.
func TestExtractCodexTextExcludesDecoyOutsideAgentMessage(t *testing.T) {
	decoy := "here is my thinking ```json\n{\"operations\":[{\"op\":\"remove\",\"name\":\"WRONG\"}]}\n``` end"
	real := "```json\n{\"operations\":[{\"op\":\"remove\",\"name\":\"RIGHT\"}]}\n```"
	stream := strings.Join([]string{
		`{"type":"thread.started","thread_id":"t1"}`,
		codexItemLine(t, "reasoning", decoy),
		codexItemLine(t, "agent_message", real),
		`{"type":"turn.completed"}`,
	}, "\n")
	got, err := ExtractCodexText([]byte(stream))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(got, "WRONG") {
		t.Errorf("decoy from a non-agent_message item leaked into the result: %q", got)
	}
	if got != real {
		t.Errorf("got %q, want the agent_message text %q", got, real)
	}
}

func TestExtractCodexTextTakesLastAgentMessage(t *testing.T) {
	stream := strings.Join([]string{
		codexItemLine(t, "agent_message", "first"),
		codexItemLine(t, "agent_message", "final"),
	}, "\n")
	got, err := ExtractCodexText([]byte(stream))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "final" {
		t.Errorf("got %q, want the last agent_message %q", got, "final")
	}
}

func TestExtractCodexTextErrorsWithoutAgentMessage(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"thread.started","thread_id":"t1"}`,
		`{"type":"turn.started"}`,
		codexItemLine(t, "reasoning", "thinking but never answered"),
		`{"type":"turn.completed"}`,
	}, "\n")
	if _, err := ExtractCodexText([]byte(stream)); err == nil {
		t.Error("expected an error when no agent_message is present")
	}
}

// A JSON-looking line that fails to parse is corruption and must fail closed:
// otherwise a valid *earlier* agent_message would survive as the result and
// curate --apply could execute a superseded proposal (Codex PR #2 P1).
func TestExtractCodexTextFailsClosedOnMalformedEvent(t *testing.T) {
	stream := strings.Join([]string{
		codexItemLine(t, "agent_message", "superseded proposal"),
		`{"type":"item.completed","item":{"id":"item_1","type":"agent_mess`,
	}, "\n")
	if _, err := ExtractCodexText([]byte(stream)); err == nil {
		t.Error("a malformed JSON event after a valid message must fail closed, not return the earlier message")
	}
}

// Genuinely non-JSON lines (a blank line, a banner) are not events and cannot be
// the final message, so they are skipped rather than treated as corruption.
func TestExtractCodexTextSkipsNonJSONNoise(t *testing.T) {
	stream := strings.Join([]string{
		"",
		"some non-json banner line",
		codexItemLine(t, "agent_message", "answer"),
		"",
	}, "\n")
	got, err := ExtractCodexText([]byte(stream))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "answer" {
		t.Errorf("got %q, want %q", got, "answer")
	}
}

// A proposal over the full corpus can exceed bufio.Scanner's 64KB default line
// cap; the raised buffer must carry it intact.
func TestExtractCodexTextHandlesLargeMessage(t *testing.T) {
	big := strings.Repeat("x", 200*1024)
	stream := codexItemLine(t, "agent_message", big)
	got, err := ExtractCodexText([]byte(stream))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != big {
		t.Errorf("large agent_message was truncated: got %d bytes, want %d", len(got), len(big))
	}
}

func TestExtractClaudeTextReturnsResult(t *testing.T) {
	stdout := []byte(`{"type":"result","is_error":false,"result":"the answer","total_cost_usd":0.01}`)
	got, err := ExtractClaudeText(stdout)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "the answer" {
		t.Errorf("got %q, want %q", got, "the answer")
	}
}

func TestExtractClaudeTextSurfacesError(t *testing.T) {
	stdout := []byte(`{"type":"result","is_error":true,"result":"model refused"}`)
	if _, err := ExtractClaudeText(stdout); err == nil {
		t.Error("expected an error when is_error is true")
	}
}

func TestExtractClaudeTextRejectsGarbage(t *testing.T) {
	if _, err := ExtractClaudeText([]byte("not json at all")); err == nil {
		t.Error("expected an error on non-JSON stdout")
	}
}

// A test that reaches the production runner (e.g. Run([]string{"curate"})) must
// fail instead of launching a real, possibly billed, claude or codex.
func TestExecRunnerRefusesUnderGoTest(t *testing.T) {
	if _, err := ExecRunner(Invocation{Argv: []string{"true"}}); err == nil {
		t.Fatal("ExecRunner spawned a process under go test; want a refusal")
	}
}

func TestRunWithTimeoutReportsCodexTerminalFailure(t *testing.T) {
	const failed = `{"type":"turn.failed","error":{"message":"provider capacity exceeded"}}`
	const started = `{"type":"thread.started","thread_id":"synthetic"}` + "\n" + `{"type":"turn.started"}` + "\n"
	const warning = "stderr diagnostic"
	cases := []struct {
		name, stdout, stderr, want string
	}{
		{"terminal failure over stderr", started + failed + "\n", warning, "provider capacity exceeded"},
		{"earlier item then failure", codexItemLine(t, "agent_message", "private proposal") + "\n" + failed, "", "provider capacity exceeded"},
		{"large previous item", codexItemLine(t, "agent_message", strings.Repeat("x", 80*1024)) + "\n" + failed, "", "provider capacity exceeded"},
		{"standalone error", `{"type":"error","message":"transient" }`, warning, warning},
		{"embedded failure", codexItemLine(t, "agent_message", failed), warning, warning},
		{"nonterminal failure", failed + "\n" + `{"type":"turn.completed"}`, warning, warning},
		{"malformed failure", `{"type":"turn.failed","error":`, warning, warning},
		{"empty message", `{"type":"turn.failed","error":{"message":"  "}}`, "", "exit status 17"},
		{"oversized event", `{"type":"turn.failed","error":{"message":"` + strings.Repeat("x", 80*1024) + `"}}`, warning, warning},
		{"control characters", `{"type":"turn.failed","error":{"message":" service\n\u001b[31m unavailable\u202e "}}`, "", "service [31m unavailable"},
		{"long message", `{"type":"turn.failed","error":{"message":"` + strings.Repeat("é", 400) + `"}}`, "", strings.Repeat("é", 254) + "…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inv := CodexInvocation("synthetic corpus", Options{})
			inv.Argv = []string{"sh", "-c", `printf '%s' "$1"; printf '%s' "$2" >&2; exit 17`, "sh", tc.stdout, tc.stderr}
			out, err := runWithTimeout(inv, 0)
			if err == nil || err.Error() != "sh failed: "+tc.want {
				t.Fatalf("failure = %v, want %q", err, tc.want)
			}
			if string(out) != tc.stdout {
				t.Fatal("runner did not preserve subprocess stdout")
			}
		})
	}
}

func TestRunWithTimeoutDoesNotReplaceTimeoutWithCodexMessage(t *testing.T) {
	inv := CodexInvocation("synthetic corpus", Options{})
	inv.Argv = []string{"sh", "-c", `printf '%s\n' '{"type":"turn.failed","error":{"message":"earlier error"}}'; sleep 30`}
	out, err := runWithTimeout(inv, 300*time.Millisecond)
	if !strings.Contains(string(out), "earlier error") {
		t.Fatalf("failed to exercise timeout after a failure event: %q", out)
	}
	if err == nil || !strings.Contains(err.Error(), "timed out") || strings.Contains(err.Error(), "earlier error") {
		t.Fatalf("failure = %v, want timeout", err)
	}
}

// A stalled agent is killed at the deadline together with any process it
// started, and the error says it timed out.
func TestRunWithTimeoutKillsTheProcessGroup(t *testing.T) {
	start := time.Now()
	out, err := runWithTimeout(Invocation{Argv: []string{"sh", "-c", "sleep 30 & echo $!; wait"}}, 300*time.Millisecond)
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("runWithTimeout returned after %v; the deadline was not enforced", elapsed)
	}
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want a timeout error", err)
	}
	pid, perr := strconv.Atoi(strings.TrimSpace(string(out)))
	if perr != nil {
		t.Fatalf("child pid not captured from %q: %v", out, perr)
	}
	deadline := time.Now().Add(5 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("child %d outlived the timeout; the process group was not killed", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// processAlive reports whether pid is running. A zombie is dead: once the group
// leader is killed its children are reparented to init, and an init that does
// not reap (a bare container's PID 1) leaves them as zombies kill(pid, 0) still
// finds.
func processAlive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return false // WHY: ps exits non-zero once the pid is gone
	}
	return !strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

// The known-positive control for processAlive: a killed child this test has not
// yet reaped is a zombie, and must not read as alive.
func TestProcessAliveTreatsZombiesAsDead(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	defer func() { _ = cmd.Wait() }()
	if !processAlive(pid) {
		t.Fatalf("running child %d reads as dead", pid)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("killed, unreaped child %d (a zombie) still reads as alive", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// No deadline (d <= 0) runs to completion.
func TestRunWithTimeoutZeroMeansNoDeadline(t *testing.T) {
	out, err := runWithTimeout(Invocation{Argv: []string{"sh", "-c", "sleep 0.2; echo done"}}, 0)
	if err != nil || strings.TrimSpace(string(out)) != "done" {
		t.Fatalf("out, err = %q, %v; want done, nil", out, err)
	}
}

// A prompt larger than any argv the OS allows reaches the agent whole on stdin.
// The control shows the same prompt failing as an argument, which is the bug
// stdin avoids (macOS caps the argument list near 1 MB, Linux one argument at
// 128 KB).
func TestRunWithTimeoutFeedsAPromptPastArgMaxOnStdin(t *testing.T) {
	big := strings.Repeat("x", 2<<20)
	if _, err := runWithTimeout(Invocation{Argv: []string{"true", big}}, 0); err == nil {
		t.Fatal("control: a 2 MiB argument exec'd; the OS limit this test relies on is absent")
	}
	out, err := runWithTimeout(Invocation{Argv: []string{"wc", "-c"}, Stdin: big}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != strconv.Itoa(len(big)) {
		t.Errorf("the agent read %s bytes on stdin, want %d", got, len(big))
	}
}
