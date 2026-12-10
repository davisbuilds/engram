package scope

import (
	"testing"

	"github.com/davisbuilds/engram/internal/schema"
)

func mem(name, scope string, at schema.AppliesTo) *schema.CanonicalMemory {
	return &schema.CanonicalMemory{
		Name: name, Description: "d", Type: schema.TypeLesson, Scope: scope, AppliesTo: at,
	}
}

func names(ms []*schema.CanonicalMemory) map[string]bool {
	s := map[string]bool{}
	for _, m := range ms {
		s[m.Name] = true
	}
	return s
}

func TestGlobalMatchesAnyCwd(t *testing.T) {
	got := RelevantFor([]*schema.CanonicalMemory{mem("g", "global", schema.AppliesTo{})},
		"/anywhere/at/all", "claude", "host-a")
	if !names(got)["g"] {
		t.Error("global memory should match any cwd")
	}
}

func TestProjectScopedMatchesOnlyInRepoTree(t *testing.T) {
	m := mem("p", "project:acme-web", schema.AppliesTo{})
	in := RelevantFor([]*schema.CanonicalMemory{m}, "/home/u/acme-web/src", "claude", "host-a")
	if !names(in)["p"] {
		t.Error("project memory should match inside its repo tree")
	}
	out := RelevantFor([]*schema.CanonicalMemory{m}, "/home/u/other-repo", "claude", "host-a")
	if names(out)["p"] {
		t.Error("project memory should not match outside its repo tree")
	}
}

func TestHostAxisFailsClosedForUnknownHost(t *testing.T) {
	hostScoped := mem("h", "global", schema.AppliesTo{Hosts: []string{"host-a"}})
	agnostic := mem("a", "global", schema.AppliesTo{})
	all := []*schema.CanonicalMemory{hostScoped, agnostic}

	known := names(RelevantFor(all, "/x", "claude", "host-a"))
	if !known["h"] || !known["a"] {
		t.Errorf("known host should get both; got %v", known)
	}
	other := names(RelevantFor(all, "/x", "claude", "host-b"))
	if other["h"] || !other["a"] {
		t.Errorf("non-matching host should exclude host-scoped; got %v", other)
	}
	unknown := names(RelevantFor(all, "/x", "claude", ""))
	if unknown["h"] {
		t.Error("unknown host must not receive a host-scoped memory (fail-closed)")
	}
	if !unknown["a"] {
		t.Error("unknown host should still receive host-agnostic memories")
	}
}

func TestAgentFilter(t *testing.T) {
	m := mem("only-codex", "global", schema.AppliesTo{Agents: []string{"codex"}})
	if names(RelevantFor([]*schema.CanonicalMemory{m}, "/x", "claude", "host-a"))["only-codex"] {
		t.Error("agent-filtered memory should not match a different agent")
	}
	if !names(RelevantFor([]*schema.CanonicalMemory{m}, "/x", "codex", "host-a"))["only-codex"] {
		t.Error("agent-filtered memory should match its agent")
	}
}

func TestCwdGlobPrefixMatch(t *testing.T) {
	m := mem("w", "global", schema.AppliesTo{Cwd: []string{"/work/**"}})
	if !names(RelevantFor([]*schema.CanonicalMemory{m}, "/work/proj/x", "claude", "host-a"))["w"] {
		t.Error("cwd under /work/** should match")
	}
	if names(RelevantFor([]*schema.CanonicalMemory{m}, "/elsewhere", "claude", "host-a"))["w"] {
		t.Error("cwd outside /work/** should not match")
	}
}

// Every absolute path splits to a leading empty segment, so an empty repo name
// must never count as a match.
func TestEmptySegmentNeverMatches(t *testing.T) {
	if pathHasSegment("/any/where", "") {
		t.Error("empty segment matched an absolute path")
	}
}

func TestInViewGatesOnRecordedTier(t *testing.T) {
	if (View{Cwd: "/w/beta", Agent: "codex"}).InView("project:alpha", nil) {
		t.Error("a project:alpha render is not in view from beta")
	}
	if !(View{Cwd: "/w/alpha/sub", Agent: "codex"}).InView("project:alpha", nil) {
		t.Error("a project:alpha render is in view from within alpha")
	}
	if !(View{Cwd: "/w/beta", Agent: "codex"}).InView("global", nil) {
		t.Error("a global render whose canonical is gone is in view anywhere")
	}
}

func TestInViewHonorsCanonicalCwdGlobs(t *testing.T) {
	m := mem("pinned", "global", schema.AppliesTo{Cwd: []string{"/w/alpha/**"}})
	if (View{Cwd: "/w/beta", Agent: "codex"}).InView("global", m) {
		t.Error("a render whose canonical is pinned to alpha is not in view from beta")
	}
	if !(View{Cwd: "/w/alpha/sub", Agent: "codex"}).InView("global", m) {
		t.Error("a render whose canonical is pinned to alpha is in view from alpha")
	}
}

func TestInViewHonorsCanonicalAgentAndHostAxes(t *testing.T) {
	forClaude := mem("for-claude", "global", schema.AppliesTo{Agents: []string{"claude"}})
	if (View{Cwd: "/w", Agent: "codex"}).InView("global", forClaude) {
		t.Error("a render whose canonical is for claude only is not in view from a codex session")
	}
	if !(View{Cwd: "/w", Agent: "claude"}).InView("global", forClaude) {
		t.Error("a render whose canonical is for claude is in view from a claude session")
	}
	onA := mem("on-a", "global", schema.AppliesTo{Hosts: []string{"host-a"}})
	if (View{Cwd: "/w", Agent: "codex", Host: "host-b"}).InView("global", onA) {
		t.Error("a render whose canonical is pinned to host-a is not in view from host-b")
	}
	if !(View{Cwd: "/w", Agent: "codex", Host: "host-a"}).InView("global", onA) {
		t.Error("a render whose canonical is pinned to host-a is in view from host-a")
	}
}

// TestInViewHonorsCanonicalTier pins a narrowed memory: a note rendered while
// its canonical was global still records "global", but once the canonical is
// re-tiered to project:alpha the note belongs to alpha's sessions. A run from
// beta must leave it alone rather than remove it as stale.
func TestInViewHonorsCanonicalTier(t *testing.T) {
	m := mem("narrowed", "project:alpha", schema.AppliesTo{})
	if (View{Cwd: "/w/beta", Agent: "codex"}).InView("global", m) {
		t.Error("a global-recorded render whose canonical is now project:alpha is not in view from beta")
	}
	if !(View{Cwd: "/w/alpha/sub", Agent: "codex"}).InView("global", m) {
		t.Error("a global-recorded render whose canonical is now project:alpha is in view from alpha")
	}
}

// TestShared pins who joins the index every Claude project shares: a global
// memory with no cwd narrowing, admitted on the agent and host axes. A cwd glob
// keeps a memory per-project, since one shared file cannot honor it.
func TestShared(t *testing.T) {
	cases := []struct {
		m    *schema.CanonicalMemory
		host string
		want bool
	}{
		{mem("plain-global", "global", schema.AppliesTo{}), "", true},
		{mem("project-tier", "project:alpha", schema.AppliesTo{}), "", false},
		{mem("cwd-narrowed", "global", schema.AppliesTo{Cwd: []string{"/w/alpha"}}), "", false},
		{mem("for-claude", "global", schema.AppliesTo{Agents: []string{"claude"}}), "", true},
		{mem("for-codex", "global", schema.AppliesTo{Agents: []string{"codex"}}), "", false},
		{mem("on-a-unknown-host", "global", schema.AppliesTo{Hosts: []string{"host-a"}}), "", false},
		{mem("on-a-from-a", "global", schema.AppliesTo{Hosts: []string{"host-a"}}), "host-a", true},
	}
	for _, c := range cases {
		if got := IsShared(c.m, "claude", c.host); got != c.want {
			t.Errorf("IsShared(%s, host=%q) = %v, want %v", c.m.Name, c.host, got, c.want)
		}
	}
	got := names(Shared([]*schema.CanonicalMemory{cases[0].m, cases[1].m, cases[2].m}, "claude", ""))
	if len(got) != 1 || !got["plain-global"] {
		t.Errorf("Shared = %v, want only plain-global", got)
	}
}
