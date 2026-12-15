package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/davisbuilds/engram/internal/config"
	"github.com/davisbuilds/engram/internal/discover"
	"github.com/davisbuilds/engram/internal/gitroot"
	"github.com/davisbuilds/engram/internal/harness"
	"github.com/davisbuilds/engram/internal/lock"
	"github.com/davisbuilds/engram/internal/machine"
	"github.com/davisbuilds/engram/internal/marker"
	"github.com/davisbuilds/engram/internal/schema"
	"github.com/davisbuilds/engram/internal/scope"
	"github.com/davisbuilds/engram/internal/slug"
	"github.com/davisbuilds/engram/internal/sync"
)

// canonLock takes the exclusive canonical-root lock shared by every canonical
// mutator (remember, share, import --apply, curate --apply), so no two writers
// interleave — closing the load-then-write race in store.Save between two
// concurrent same-name writes, and keeping a multi-file batch atomic against a
// single write. A held lock yields a retryable "locked" error rather than a
// silent second writer; a lock that cannot be taken at all is "lock".
func canonLock(root string) (func(), *RespError) {
	release, err := lock.Acquire(root)
	if err != nil {
		return nil, lockError(err)
	}
	return release, nil
}

// lockError reports a lock that was not taken: `locked` (retryable) only when
// another holder has it, `lock` when it could not be taken at all.
func lockError(err error) *RespError {
	if errors.Is(err, lock.ErrLocked) {
		return &RespError{Code: "locked", Message: err.Error()}
	}
	return &RespError{Code: "lock", Message: err.Error()}
}

// canonReadLock takes the canonical-root lock shared, for a command that
// writes renders (or a plan) from what it reads of canonical: writers are
// refused until it releases, other readers are not, so every render it writes
// comes from one read that no removal can land inside. A writer holding the
// lock refuses it with the same retryable "locked" error. A missing root is
// not created (it would then read as empty, which prunes, rather than missing,
// which holds): missing reports it, with nothing locked.
func canonReadLock(root string) (release func(), missing bool, rerr *RespError) {
	release, err := lock.AcquireShared(root)
	if errors.Is(err, fs.ErrNotExist) {
		return func() {}, true, nil
	}
	if err != nil {
		return nil, false, lockError(err)
	}
	return release, false, nil
}

// rootAbsent reports whether the canonical root does not exist.
func rootAbsent(root string) bool {
	_, err := os.Stat(root)
	return errors.Is(err, fs.ErrNotExist)
}

// canonView is one read of canonical: its memories, the files withheld from
// them, and whether STALE removals are held because the read may omit a live
// memory. warns carries the parse and hold warnings.
type canonView struct {
	mems      []*schema.CanonicalMemory
	perrs     []discover.ParseError
	keepStale bool
	warns     []string
}

// readCanon reads canonical at root. An absent root is not read: there is
// nothing to read, and a root created since would be read outside the lock
// that found it absent. Its removals are held (see staleHold).
func readCanon(root string, absent bool) (canonView, *RespError) {
	var v canonView
	if !absent {
		mems, perrs, err := discover.Discover(root)
		if err != nil {
			return canonView{warns: warnParseErrors(perrs)}, &RespError{Code: "discover", Message: err.Error()}
		}
		v.mems, v.perrs = mems, perrs
	}
	v.warns = warnParseErrors(v.perrs)
	var hwarns []string
	v.keepStale, hwarns = staleHold(root, absent, v.perrs)
	v.warns = append(v.warns, hwarns...)
	return v, nil
}

// holdAbsent holds v's removals for a root that was absent before an exclusive
// lock created it: it is new and empty, not a store whose renders can go.
func (v *canonView) holdAbsent(root string) {
	if v.keepStale {
		return
	}
	var hwarns []string
	v.keepStale, hwarns = staleHold(root, true, nil)
	v.warns = append(v.warns, hwarns...)
}

// readCanonFor reads canonical for a command that renders from it. Under
// --apply the read is made holding the canonical lock shared, and release
// frees it: call it after the command's last render write, so no writer lands
// between the read and any write made from it. A dry run takes no lock, since
// it writes nothing (not even the lock file).
func (e *env) readCanonFor(root string) (v canonView, release func(), rerr *RespError) {
	release, absent := func() {}, rootAbsent(root)
	if e.apply {
		if e.beforeApplyLock != nil {
			e.beforeApplyLock()
		}
		if release, absent, rerr = canonReadLock(root); rerr != nil {
			return canonView{}, nil, rerr
		}
	}
	if v, rerr = readCanon(root, absent); rerr != nil {
		release()
		return v, nil, rerr
	}
	return v, release, nil
}

// session resolves the cwd/host context and loads config once, shared by the
// sync/audit/list/discover commands.
type session struct {
	cfg *config.Config
	cwd string
	// claudeRoot is the directory Claude Code keys this cwd's auto memory by:
	// the main repository's root when cwd is inside one (a subdirectory and a
	// linked worktree alike), else cwd itself. The project slug target, and
	// what belongs in it, follow claudeRoot, not cwd.
	claudeRoot    string
	host          string
	agentOverride string
	machine       string
}

func (e *env) newSession() (*session, *RespError) {
	cfg, err := config.Load(e.config)
	if err != nil {
		return nil, &RespError{Code: "config_load", Message: err.Error()}
	}
	cwd := e.cwd
	if cwd == "" {
		wd, werr := os.Getwd()
		if werr != nil {
			return nil, &RespError{Code: "cwd", Message: werr.Error()}
		}
		cwd = wd
	}
	cwd, err = normalizeCwd(cwd)
	if err != nil {
		return nil, &RespError{Code: "cwd", Message: err.Error()}
	}
	claudeRoot := cwd
	if root, ok := gitroot.Main(cwd); ok {
		claudeRoot = root
	}
	id, err := machine.Read()
	if err != nil {
		return nil, &RespError{Code: "machine_id", Message: err.Error()}
	}
	return &session{cfg: cfg, cwd: cwd, claudeRoot: claudeRoot, host: e.resolveHost(cfg), agentOverride: e.agent, machine: id}, nil
}

// agentFor returns the effective agent for scope filtering: an explicit --agent
// override wins, otherwise the harness's own native agent name.
func (s *session) agentFor(native string) string {
	if s.agentOverride != "" {
		return s.agentOverride
	}
	return native
}

// harnessFailure is the top-level error for a multi-harness command when any
// harness failed: its code is harness_failed and its message names each failed
// harness, so a consumer branching on error.code sees the failure without
// walking data (each entry keeps its own error too). nil when none failed.
func harnessFailure(entries []map[string]any) *RespError {
	var msgs []string
	for _, en := range entries {
		if err, ok := en["error"].(string); ok {
			msgs = append(msgs, fmt.Sprintf("%v: %s", en["harness"], err))
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	return &RespError{Code: "harness_failed", Message: strings.Join(msgs, "; ")}
}

// skippedNote is the warning for a disabled harness a command skipped, naming
// the reason when the config's harnesses: section simply left it out.
func (s *session) skippedNote(harnessName string) string {
	if s.cfg.Harnesses[harnessName].Unlisted {
		return harnessName + " disabled (not listed under harnesses: in the config); skipped"
	}
	return harnessName + " disabled; skipped"
}

// targets reads canonical, unlocked, and builds the targets for a command
// that only plans (audit, diff).
func (s *session) targets() ([]sync.Target, []string, *RespError) {
	v, rerr := readCanon(s.cfg.CanonicalRoot, rootAbsent(s.cfg.CanonicalRoot))
	if rerr != nil {
		return nil, v.warns, rerr
	}
	targets, warns := s.targetsFrom(v)
	return targets, warns, nil
}

// targetsFrom builds a reconcilable target for every enabled harness from one
// read of canonical, filtering its memories per harness (the agent axis
// differs by harness).
func (s *session) targetsFrom(v canonView) ([]sync.Target, []string) {
	return s.targetsFor(v, "")
}

// targetsFor keeps the complete canonical view while optionally limiting the
// destination harness. --agent changes relevance, not destination selection.
func (s *session) targetsFor(v canonView, only string) ([]sync.Target, []string) {
	targets, warns := s.renderTargets(v.mems, v.keepStale, only)
	return targets, append(append([]string(nil), v.warns...), warns...)
}

// renderTargets builds a render target per enabled harness (or only the named
// one) whose desired set leaves out the memories whose native originals that
// target already holds, so no render echoes a memory back onto its source.
// sync, audit, diff and reconcile all render through it, so a sync and a
// reconcile never undo each other. The Codex destination excludes all Codex
// imports across profiles. Claude keeps one store per project slug, so a
// Claude-imported memory is left out of only the slug it came from: it still
// reaches the shared target and other projects' slugs.
func (s *session) renderTargets(mems []*schema.CanonicalMemory, keepStale bool, only string) ([]sync.Target, []string) {
	var targets []sync.Target
	var warns []string
	if h := s.cfg.Harnesses[config.HarnessClaude]; h.Enabled() && (only == "" || only == config.HarnessClaude) {
		agent := s.agentFor("claude")
		dir := claudeMemoryDir(h.Home, s.claudeRoot)
		rel, shared := s.claudeSplit(h, mems, agent, keepStale)
		rel = s.excludeSourceSlug(rel, filepath.Base(filepath.Dir(dir)))
		targets = append(targets, sync.ClaudeTarget{MemoryDir: dir, Desired: rel, KeepStale: keepStale}, shared)
		warns = append(warns, harnessWarnings(harness.CheckClaude(h.Home, true))...)
	} else if only == "" || only == config.HarnessClaude {
		warns = append(warns, s.skippedNote(config.HarnessClaude))
	}
	if h := s.cfg.Harnesses[config.HarnessCodex]; h.Enabled() && (only == "" || only == config.HarnessCodex) {
		view := scope.RepositoryView(s.cwd, s.agentFor("codex"), s.host)
		rel := s.excludeOrigin(view.RelevantFor(mems), config.HarnessCodex)
		targets = append(targets, sync.CodexTarget{
			CodexHome: h.Home, ExtensionDir: codexExtDir(h.Home), Desired: rel, Now: time.Now, KeepStale: keepStale,
			InView: codexInView(mems, view),
		})
		warns = append(warns, harnessWarnings(harness.CheckCodex(h.Home, true))...)
	} else if only == "" || only == config.HarnessCodex {
		warns = append(warns, s.skippedNote(config.HarnessCodex))
	}
	return targets, warns
}

// codexInView reports, for an owned Codex note, whether it belongs to the session
// at cwd run by agent on host. Codex keeps one notes directory for every session,
// so only a note this session can see (its recorded scope, and its canonical
// memory's cwd, agent and host axes) may be removed as stale; notes other
// sessions rendered are left for them.
func codexInView(mems []*schema.CanonicalMemory, view scope.View) func(name, scope string) bool {
	byName := make(map[string]*schema.CanonicalMemory, len(mems))
	for _, m := range mems {
		byName[m.Name] = m
	}
	return func(name, renderScope string) bool {
		return view.InView(renderScope, byName[name])
	}
}

func cmdSync(e *env, name string, args []string) int {
	sel, rerr := parseSyncSelection(args)
	if rerr != nil {
		e.emit(name, false, nil, nil, rerr, nil)
		return exitUsage
	}
	s, rerr := e.newSession()
	if rerr != nil {
		e.emit(name, false, nil, nil, rerr, nil)
		return exitError
	}
	if sel.harness != "" && !s.cfg.Harnesses[sel.harness].Enabled() {
		e.emit(name, false, nil, nil, &RespError{Code: "harness_disabled", Message: sel.harness + " is disabled; nothing was delivered"}, nil)
		return exitUsage
	}
	// WHY: Under --apply every render is written from this one read, all of it
	// holding the canonical lock shared, so a forget or curate removal either
	// lands before the read or is refused until the last render is written:
	// none can have its render re-created from an older read.
	v, release, rerr := e.readCanonFor(s.cfg.CanonicalRoot)
	if rerr != nil {
		e.emit(name, false, nil, v.warns, rerr, nil)
		return exitError
	}
	defer release()
	targets, warns := s.targetsFor(v, sel.harness)
	if sel.harness != "" {
		targets, rerr = sel.targets(v, targets)
		if rerr != nil {
			e.emit(name, false, nil, warns, rerr, nil)
			return exitUsage
		}
	}
	if len(targets) == 0 {
		e.emit(name, false, nil, warns, &RespError{Code: "no_harness", Message: "no enabled harness to sync"}, nil)
		return exitUsage
	}
	e.at(hookSnapshot)

	exit := exitOK
	var next []NextStep
	entries := make([]map[string]any, 0, len(targets))
	for _, tg := range targets {
		entry := map[string]any{"harness": tg.Harness()}
		if !e.apply {
			actions, err := tg.Plan()
			if err != nil {
				entry["error"] = err.Error()
				exit = worseExit(exit, exitError)
			} else {
				entry["actions"] = orEmpty(actions)
				exit = worseExit(exit, exitForActions(actions))
				next = append(next, conflictNextSteps(actions)...)
			}
		} else {
			res, err := tg.Apply()
			if err != nil {
				entry["error"] = err.Error()
				exit = worseExit(exit, exitError)
			} else {
				entry["result"] = res
				if len(res.Conflicts) > 0 {
					exit = worseExit(exit, exitConflicts)
					next = append(next, conflictNextSteps(res.Conflicts)...)
				}
			}
		}
		entries = append(entries, entry)
	}
	data := map[string]any{
		"cwd": s.cwd, "host": s.host, "apply": e.apply, "harnesses": entries,
	}
	if sel.harness != "" {
		data["names"], data["harness"] = sel.names, sel.harness
	}
	e.emit(name, exit == exitOK, data, warns, harnessFailure(entries), next)
	return exit
}

func cmdAudit(e *env, name string, _ []string) int {
	s, rerr := e.newSession()
	if rerr != nil {
		e.emit(name, false, nil, nil, rerr, nil)
		return exitError
	}
	targets, warns, rerr := s.targets()
	if rerr != nil {
		e.emit(name, false, nil, warns, rerr, nil)
		return exitError
	}

	exit := exitOK
	var next []NextStep
	entries := make([]map[string]any, 0, len(targets))
	for _, tg := range targets {
		entry := map[string]any{"harness": tg.Harness()}
		actions, err := tg.Plan()
		if err != nil {
			entry["error"] = err.Error()
			exit = worseExit(exit, exitError)
		} else {
			entry["actions"] = orEmpty(actions)
			exit = worseExit(exit, exitForActions(actions))
			next = append(next, conflictNextSteps(actions)...)
		}
		entries = append(entries, entry)
	}
	e.emit(name, exit == exitOK, map[string]any{
		"cwd": s.cwd, "host": s.host, "harnesses": entries,
	}, warns, harnessFailure(entries), next)
	return exit
}

func cmdList(e *env, name string, _ []string) int {
	s, rerr := e.newSession()
	if rerr != nil {
		e.emit(name, false, nil, nil, rerr, nil)
		return exitError
	}
	mems, perrs, err := discover.Discover(s.cfg.CanonicalRoot)
	if err != nil {
		e.emit(name, false, nil, warnParseErrors(perrs), &RespError{Code: "discover", Message: err.Error()}, nil)
		return exitError
	}
	relevant := scope.RelevantFor(mems, s.claudeRoot, s.agentFor("claude"), s.host)
	e.emit(name, true, map[string]any{
		"cwd": s.cwd, "host": s.host, "memories": memoryItems(relevant),
	}, warnParseErrors(perrs), nil, nil)
	return exitOK
}

func cmdDiscover(e *env, name string, _ []string) int {
	cfg, err := config.Load(e.config)
	if err != nil {
		e.emit(name, false, nil, nil, &RespError{Code: "config_load", Message: err.Error()}, nil)
		return exitError
	}
	mems, perrs, derr := discover.Discover(cfg.CanonicalRoot)
	if derr != nil {
		e.emit(name, false, nil, warnParseErrors(perrs), &RespError{Code: "discover", Message: derr.Error()}, nil)
		return exitError
	}
	e.emit(name, true, map[string]any{
		"canonical_root": cfg.CanonicalRoot, "count": len(mems), "memories": memoryItems(mems),
	}, warnParseErrors(perrs), nil, nil)
	return exitOK
}

// cmdDiff shows the full per-memory reconciliation status for each harness,
// including the memories already in sync — a superset of audit's pending actions.
func cmdDiff(e *env, name string, args []string) int {
	pa, rerr := parseArgs(args, *diffArgs)
	if rerr != nil {
		e.emit(name, false, nil, nil, rerr, nil)
		return exitUsage
	}
	if len(pa.vals) > 0 || len(pa.bools) > 0 {
		return cmdNativeDiff(e, name, pa)
	}
	s, rerr := e.newSession()
	if rerr != nil {
		e.emit(name, false, nil, nil, rerr, nil)
		return exitError
	}
	targets, warns, rerr := s.targets()
	if rerr != nil {
		e.emit(name, false, nil, warns, rerr, nil)
		return exitError
	}
	exit := exitOK
	entries := make([]map[string]any, 0, len(targets))
	for _, tg := range targets {
		entry := map[string]any{"harness": tg.Harness()}
		actions, err := tg.Plan()
		if err != nil {
			entry["error"] = err.Error()
			exit = worseExit(exit, exitError)
			entries = append(entries, entry)
			continue
		}
		byName := map[string]sync.ActionKind{}
		for _, a := range actions {
			byName[a.Name] = a.Kind
		}
		items := []map[string]string{}
		for _, m := range tg.DesiredMemories() {
			status := "in-sync"
			if k, ok := byName[m.Name]; ok {
				status = string(k)
				delete(byName, m.Name)
			}
			items = append(items, map[string]string{"name": m.Name, "status": status})
		}
		for nm, k := range byName {
			items = append(items, map[string]string{"name": nm, "status": string(k)})
		}
		sort.Slice(items, func(i, j int) bool { return items[i]["name"] < items[j]["name"] })
		entry["memories"] = items
		exit = worseExit(exit, exitForActions(actions))
		entries = append(entries, entry)
	}
	e.emit(name, exit == exitOK, map[string]any{"cwd": s.cwd, "host": s.host, "harnesses": entries}, warns, harnessFailure(entries), nil)
	return exit
}

// cmdShow dumps a harness's engram-rendered memories. Reading a disabled harness
// is permissive: it proceeds with a warning (contrast import, which is strict).
func cmdShow(e *env, name string, args []string) int {
	pa, rerr := parseArgs(args, *harnessArg)
	if rerr != nil {
		e.emit(name, false, nil, nil, rerr, nil)
		return exitUsage
	}
	var harness string
	if len(pa.pos) == 1 {
		harness = pa.pos[0]
	}
	if harness == "" {
		e.emit(name, false, nil, nil, &RespError{Code: "usage", Message: "usage: engram show <claude-code|codex>"}, nil)
		return exitUsage
	}
	s, rerr := e.newSession()
	if rerr != nil {
		e.emit(name, false, nil, nil, rerr, nil)
		return exitError
	}

	var (
		warns []string
		items []map[string]string
	)
	switch harness {
	case config.HarnessClaude:
		h := s.cfg.Harnesses[config.HarnessClaude]
		if !h.Enabled() {
			warns = append(warns, "claude-code is disabled; showing anyway (read is permissive)")
		}
		items = append(showClaude(claudeMemoryDir(h.Home, s.claudeRoot), "project"),
			showClaude(sharedTarget(h.Home, nil, false).Dir, "shared")...)
	case config.HarnessCodex:
		h := s.cfg.Harnesses[config.HarnessCodex]
		if !h.Enabled() {
			warns = append(warns, "codex is disabled; showing anyway (read is permissive)")
		}
		items = showCodex(filepath.Join(codexExtDir(h.Home), "notes"))
	default:
		e.emit(name, false, nil, nil, &RespError{Code: "unknown_harness", Message: "harness must be claude-code or codex"}, nil)
		return exitUsage
	}
	sort.Slice(items, func(i, j int) bool { return items[i]["name"] < items[j]["name"] })
	e.emit(name, true, map[string]any{"harness": harness, "count": len(items), "memories": items}, warns, nil, nil)
	return exitOK
}

// showClaude lists the engram-owned memory files in dir, each tagged with the
// target that holds it ("project" for the cwd's slug, "shared" for the dir
// every project loads).
func showClaude(dir, target string) []map[string]string {
	items := []map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return items
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == "MEMORY.md" || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if sync.IsEngramOwned(data) {
			items = append(items, map[string]string{"name": strings.TrimSuffix(e.Name(), ".md"), "path": path, "target": target})
		}
	}
	return items
}

func showCodex(notesDir string) []map[string]string {
	items := []map[string]string{}
	entries, err := os.ReadDir(notesDir)
	if err != nil {
		return items
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		path := filepath.Join(notesDir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if n, scp, ok := marker.CodexNoteName(string(data)); ok {
			items = append(items, map[string]string{"name": n, "scope": scp, "path": path})
		}
	}
	return items
}

// resolveHost maps the current machine to its configured host label. An explicit
// --host wins; an unmapped hostname yields "" so host-scoped memories fail closed.
func (e *env) resolveHost(cfg *config.Config) string {
	if e.host != "" {
		return e.host
	}
	h, _ := os.Hostname()
	if i := strings.IndexByte(h, '.'); i >= 0 {
		h = h[:i]
	}
	label, _ := cfg.HostLabel(h)
	return label
}

func claudeMemoryDir(claudeHome, cwd string) string {
	return filepath.Join(claudeHome, "projects", slug.ForCwd(cwd), "memory")
}

// sharedTarget is the one Claude memory dir every project shares, loaded into
// each session through an engram-owned rules file that imports its index.
func sharedTarget(claudeHome string, shared []*schema.CanonicalMemory, keepStale bool) sync.ClaudeSharedTarget {
	return sync.ClaudeSharedTarget{
		Dir:       filepath.Join(claudeHome, "engram", "memory"),
		RulesFile: filepath.Join(claudeHome, "rules", "engram-memory.md"),
		Desired:   shared,
		KeepStale: keepStale,
	}
}

// claudeSplit divides the Claude memories for this session between the project
// slug and the shared target. With the shared index on, a shared memory renders
// only into the shared target; with it off, everything relevant renders into
// the slug and the shared target is left wanting nothing, so its old renders and
// rules file are cleaned up. Either way the shared target knows the canonical
// memories it does not render, so an edit canonical already holds is settled.
func (s *session) claudeSplit(h config.Harness, mems []*schema.CanonicalMemory, agent string, keepStale bool) ([]*schema.CanonicalMemory, sync.ClaudeSharedTarget) {
	rel := scope.RelevantFor(mems, s.claudeRoot, agent, s.host)
	var shared []*schema.CanonicalMemory
	if h.SharesIndex() {
		rel = withoutShared(rel, agent, s.host)
		shared = scope.Shared(mems, agent, s.host)
	}
	tg := sharedTarget(h.Home, shared, keepStale)
	tg.Known = map[string]*schema.CanonicalMemory{}
	inShared := map[string]bool{}
	for _, m := range shared {
		inShared[m.Name] = true
	}
	for _, m := range mems {
		if !inShared[m.Name] {
			tg.Known[m.Name] = m
		}
	}
	return rel, tg
}

// withoutShared drops the memories the shared target renders, so a project
// slug holds only what is not shared with every project.
func withoutShared(mems []*schema.CanonicalMemory, agent, host string) []*schema.CanonicalMemory {
	out := mems[:0:0]
	for _, m := range mems {
		if !scope.IsShared(m, agent, host) {
			out = append(out, m)
		}
	}
	return out
}

func codexExtDir(codexHome string) string {
	return filepath.Join(codexHome, "memories", "extensions", marker.Extension)
}

func memoryItems(mems []*schema.CanonicalMemory) []map[string]string {
	items := make([]map[string]string, 0, len(mems))
	for _, m := range mems {
		items = append(items, map[string]string{"name": m.Name, "scope": m.Scope, "type": string(m.Type)})
	}
	return items
}

func warnParseErrors(perrs []discover.ParseError) []string {
	if len(perrs) == 0 {
		return nil
	}
	w := make([]string, 0, len(perrs))
	for _, p := range perrs {
		w = append(w, "unparseable canonical file "+p.Path+": "+p.Err.Error())
	}
	return w
}

func exitForActions(actions []sync.Action) int {
	for _, a := range actions {
		if a.Kind == sync.Conflict {
			return exitConflicts
		}
	}
	return exitOK
}

// orEmpty coerces a nil slice to an empty one so JSON consumers always see a
// list to iterate, never null. Agent-first: the envelope's iterated arrays are
// stable types.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// worseExit returns the more significant of two exit codes: a hard error
// outranks conflicts, which outrank success.
func worseExit(a, b int) int {
	prio := map[int]int{exitOK: 0, exitConflicts: 1, exitError: 2, exitUsage: 2}
	if prio[b] > prio[a] {
		return b
	}
	return a
}

// conflictNextSteps turns each CONFLICT into an agent-consumable lead.
func conflictNextSteps(actions []sync.Action) []NextStep {
	var steps []NextStep
	for _, a := range actions {
		if a.Kind == sync.Conflict && a.Reason == sync.ReasonHeldEdit {
			steps = append(steps, NextStep{
				Reason:  "the shared render of " + a.Name + " was edited in place; import --shared takes it when canonical has not moved, else lists how to settle it",
				Command: "engram import claude-code --shared --apply",
			})
			continue
		}
		if a.Kind == sync.Conflict {
			steps = append(steps, NextStep{
				Reason:  "unmarked file at " + a.Path + " blocks rendering " + a.Name,
				Command: "remove or rename the hand-authored file, then re-run engram sync",
			})
		}
	}
	return steps
}

// staleHold reports whether STALE removals must be held back this run. A missing
// canonical root (absent) or an unparseable canonical file means the desired set
// may omit memories that still exist, so pruning their renders would delete live
// lessons.
func staleHold(root string, absent bool, perrs []discover.ParseError) (bool, []string) {
	reason := ""
	if absent {
		reason = "canonical root " + root + " does not exist"
	} else if len(perrs) > 0 {
		reason = fmt.Sprintf("%d canonical file(s) failed to parse or validate", len(perrs))
	}
	if reason == "" {
		return false, nil
	}
	return true, []string{"stale renders kept, not removed: " + reason}
}

// normalizeCwd turns any spelling of a directory into the one absolute, clean
// path the Claude project slug is derived from: ~ is expanded, a relative path
// is resolved against the process cwd, and trailing slashes and dot segments are
// removed. Symlinks are left as given.
func normalizeCwd(cwd string) (string, error) {
	if cwd == "~" || strings.HasPrefix(cwd, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		cwd = filepath.Join(home, strings.TrimPrefix(cwd, "~"))
	}
	return filepath.Abs(cwd)
}
