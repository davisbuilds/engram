# engram Backlog

Future-only gaps and opportunities worth revisiting. Capture recurring friction,
meaningful risk or cost, unresolved decisions, or concrete revisit triggers.
Fix simple, quick, or blocking issues inline when within the active task's scope.

## Conventions

- **Entry:** state **What** and **Why or evidence**. Add **Next** (a useful first
  action) or **Revisit when** (a concrete gate) where helpful; no fixed template
  is required.
- **Evidence:** date and source volatile claims. Support causal or performance
  claims with measurements, or label them **hypothesis, unmeasured**.
- **Delegation:** agents can execute entries directly. Recording a candidate does
  not expand the active task or select a roadmap priority. Use an issue when
  persistent discussion or coordination helps; no mandatory graduation step.
- **Ownership:** keep cross-repository work with the capability-owning repository.
  If an issue owns the details, retain only a useful linked summary here; avoid
  parallel checklists. Keep private evidence out of public entries and issues.
- **Closure:** reconcile affected entries as work lands. Remove resolved concerns,
  retain unresolved remainders, and preserve durable rationale in its owning
  reference. Roadmap records selected direction; Git and PRs hold routine shipped
  history. Revisit the broader list during prioritization or when stale entries
  impede work.

## Correctness / robustness

- **Preserve structured Codex curation failures.** Codex documents
  [failure events in JSONL](https://learn.chatgpt.com/docs/non-interactive-mode#make-output-machine-readable).
  In [Codex v0.175.0](https://github.com/openai/codex/blob/rust-v0.175.0/codex-rs/exec/src/lib.rs#L1561-L1656),
  a failed primary turn takes a nonzero exit path. Engram reports stderr or
  the exit status as `agent_run` and leaves the structured stdout unused.
  Qualify a failed run against the supported CLI, then surface the terminal
  failure message when present and keep the stderr and exit-status fallbacks.
- **Check reaping after curation times out.** The timeout sends `SIGKILL` to
  the process group. The existing test verifies that helpers stop running
  and treats a zombie as stopped. Check for retained zombies under a
  non-reaping Linux PID 1 before choosing a reaping strategy.
- **Resolve linked worktrees with a separate Git directory.** In a real Git
  fixture created with `git init --separate-git-dir` and a common directory
  named `git-storage`, Codex sync selected a project note from the main
  checkout and omitted it from a differently named linked worktree. The
  same preview selected the note from both checkouts with standard `.git`
  metadata. Done when linked worktrees resolve the main checkout's project
  identity with either metadata layout.

## Implicit state machines

- **Align three-way comparison across import and diff.** `store.Plan`,
  `planSharedEdits` and `comparisonBase` each compare native and canonical
  content against recorded hashes. Share the comparison while preserving
  each caller's base and eligibility rules. Include shared edits that parse
  but fail validation, which `diff --native --shared` reports as scan errors and shared import
  reports as `invalid`.
- **Carry canonical-root state through rendering writers.** A read-only
  discovery can treat a missing root as empty. A render must hold stale
  removals when a root was missing before its writer acquired the lock.
  Revisit when adding a rendering writer. Capture the distinction in
  `canonView` so callers can reuse it alongside the incomplete-read state.

## Import quality

- **Find a shorter, stable identity for Codex Task Groups.** `Slugify` caps
  names at 60 characters. Trimming to the preceding token boundary can
  introduce collisions between groups that differ within the final token.
  The importer already reports collisions when multiple titles normalize to
  the same name. Deferred on 2026-11-25. Revisit when a shorter naming signal
  can preserve distinctions between titles and existing canonical identities.
- **Qualify Codex v2 memory storage.** Engram's native reads target
  `memories/MEMORY.md`, and its owned extension lives under
  `memories/extensions/engram`. The [Codex memory docs](https://learn.chatgpt.com/docs/customization/memories#local-memory-storage)
  describe `memories_v2` for fresh profiles and a dual-write transition
  (checked 2026-12-09). Verify native import, diff and inventory on v1,
  v2-only and dual-store profiles, including duplicate lessons. Separately
  verify where Codex discovers Engram's extension before changing its path.

## Modelling

- **Scope derivation depends on the live filesystem.** Provisional
  re-imports preserve the stored scope. A first import can still seed a
  project memory as `global` if its source path points to a repository
  unavailable on the importing machine. Distinguish an unresolved project
  path from a path that is genuinely outside a repository before assigning
  an initial scope.
- **Set provenance timestamps on authored memories.** `remember` defaults
  the origin and can accept supplied provenance through `--from-json`.
  Define automatic creation and modification timestamps that preserve the
  original creation date and leave repeated identical writes idempotent.

## Surface not yet built

- **Maintained references in curation evidence.** The built-in proposer
  sees canonical memories and name-similarity findings. Operators can use
  external evidence when preparing a proposal for `--proposal`. Explore
  optional, operator-selected reference input for the built-in proposer with
  explicit scope and provenance. Deferred on 2026-11-25 until a design can
  handle conflicts and preservation independently of workspace layout.
- **Observe session loading for specific memory artifacts.** Inventory
  reports consumption as unknown under the [CLI contract](../cli.md#operations).
  Claude Code exposes an [instruction-load hook](https://code.claude.com/docs/en/hooks#instructionsloaded)
  for rules, and Codex reports [memory eligibility and citation metrics](https://learn.chatgpt.com/docs/config-file/config-advanced#metrics-catalog).
  Qualify whether either surface can identify a specific rendered artifact
  in a session. Record loading and evidence of use separately.
- **Publish the capture and review skills for use outside this repo.** The
  skills are available through project-scoped symlinks. Deferred on
  2026-11-25. Revisit when both skills are ready for use outside the
  repository and their discovery can be verified in each supported harness.

## CLI contract

- **Verify Claude slugs for symlinked working directories.** Engram expands,
  absolutizes and cleans `--cwd`, and targets the main repository slug
  for Claude runs from subdirectories or linked worktrees. Normalization
  leaves symlinks intact, and the default `os.Getwd` can return the logical
  path. Observe a real Claude session started through a symlink before
  deciding whether to resolve it.
