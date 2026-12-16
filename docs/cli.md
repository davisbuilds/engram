# engram CLI Design

`engram` is a cross-harness agent-memory bridge. Its operator is a **frontier
coding agent**, not a human at a TTY — so the surface is designed for machine
consumption first, with human-readable output as a courtesy fallback.

This document is the **interface contract** (syntax + behavior). It is
mechanism-free about implementation. The behavioral contract it serves lives in
the (local) design spec.

## Design principles (agent-first)

1. **One stable response envelope.** Every command, under `--json`, returns the
   same top-level object shape. An agent parses one schema, not N.
2. **Structured output by default for non-humans.** Output mode auto-selects:
   JSON when stdout is not a TTY (an agent, a pipe, a hook), human text when it
   is. `--json` / `--plain` force the choice.
3. **Documented exit codes are the fast path.** An agent branches on the exit
   code before parsing a byte. Codes are a stable contract.
4. **Preview bulk changes; writes are explicit.** Sync, import, reconcile,
   migrate, forget, detach, and curate preview by default and change memories
   only with `--apply`. `remember` and `share` are immediate write primitives.
   Default dry-run `curate` still invokes an agent; `--proposal` and `--plan`
   run none. `--save-plan` writes a bound plan without applying it to canonical.
5. **Never block on a prompt.** No command waits on interactive input. Safety
   comes from the explicit `--apply` gate and from separate write commands, not
   from confirmation prompts an agent cannot answer.
6. **Self-describing.** `engram schema` emits the machine-readable schemas
   (response envelope, canonical memory, proposals and plans). Both it and
   `engram help --json` describe command flags and versioned capabilities.
   An agent discovers the surface without scraping prose.
7. **Leads, not actions, for judgment.** Read commands that find something worth
   acting on (`review`, `audit`) emit `next_steps[]` — the exact follow-up
   invocation — rather than acting. The CLI is plumbing; the agent decides.
8. **Idempotent + stateless.** Every invocation stands alone; re-running a
   command with unchanged inputs is safe and (for `sync --apply`) a no-op.

## Response envelope

Every `--json` result:

```json
{
  "schema_version": 3,
  "command": "sync",
  "ok": true,
  "data": { "...": "command-specific payload" },
  "warnings": ["human-readable non-fatal notes"],
  "error": null,
  "next_steps": [
    { "reason": "why", "command": "engram share foo --to global" }
  ]
}
```

- `ok` — boolean success, redundant with the exit code but present so a captured
  payload is self-contained.
- `data` — command-specific; documented per command.
- `error` — `null` on success, else `{ "code": "stable_slug", "message": "…" }`.
  `code` is a stable branch key; `message` is for humans. A command that works
  on several harnesses (`sync`, `audit`, `diff`, `reconcile`) sets `error` to
  `harness_failed` (exit `1`) when any harness fails, naming each one in
  `message`; the failed harness's entry in `data` still carries its own `error`.
- Lists in `data` are always JSON arrays, `[]` when empty, never `null`.
- `next_steps` — agent-consumable leads; may be empty/absent.
- `schema_version` changes only when the envelope's shape or the exit-code
  semantics do. Version 2 made empty lists `[]` (they were `null`, e.g. a sync
  result's `applied` and `conflicts`) and added the top-level `harness_failed`
  error (a harness failure used to appear only inside `data`). Version 3 made
  `import --apply` exit `3` when a candidate is `invalid` (it exited `0`, while
  `reconcile` already exited `3`) and split the canonical lock's `error.code`:
  `locked` only when another holder has it, `lock` when it cannot be taken.

Primary data (and all JSON) goes to **stdout**; diagnostics, warnings, and human
notes go to **stderr**.

## Exit codes

| Code | Meaning | Agent action |
| ---- | ------- | ------------ |
| `0` | success, including "no actions needed" | proceed |
| `1` | runtime/unexpected error (I/O, parse, internal) | inspect `error.code`, retry or surface |
| `2` | usage/validation error, **or** a write to a disabled harness (strict toggle) | fix the invocation/config |
| `3` | `CONFLICT` actions present and unresolved | resolve the named conflicts, then re-run |

Code `3` is distinct so an agent detects "I must resolve conflicts" from the exit
status alone. `sync --apply` applies all non-conflicting actions and exits `3`
when any `CONFLICT` remains — partial success is observable, not silent.

## Command tree

```
engram [global flags] <command> [args]

  Authoring & propagation (write canonical or render):
    remember     Author a canonical memory (flags, or --from-json - on stdin).
    share        Change where a memory applies: its scope tier (--to) and/or
                 its cwd globs (--applies-cwd, --any-cwd). Writes canonical.
    sync         Render canonical → harnesses, never back onto a memory's own
                 source on the machine that imported it. Dry-run; --apply to
                 write.
    import       Reverse-sync a harness's native memory into canonical
                 (explicit, one-shot; dry-run, --apply to write; --all to
                 sweep every Claude project slug, not just the cwd's;
                 --refresh <name> to overwrite a conflicting canonical;
                 --keep <name> to keep canonical and settle the conflict;
                 claude-code --shared for edits made to Claude's shared
                 renders).
    migrate      Adopt hand-authored native memory canonical supersedes,
                 converting it to engram-owned in place so a later sync
                 neither duplicates nor conflicts (dry-run; --apply to write;
                 Claude Code only; --shared retires the originals of shared
                 memories instead). The one command allowed to rewrite or
                 remove an unmarked file.
    reconcile    Cross-harness one-shot: import every enabled harness into
                 canonical, surface review leads, and propagate canonical into
                 the harnesses, never back onto a memory's own source
                 (dry-run; --apply to write). The enricher
                 flow in one command; curate stays a separate, explicit step.
                 --claim-legacy-imports records the writer as the import
                 machine of imports that predate the field.
    curate       Run a headless agent over the corpus, or validate supplied
                 operations with --proposal <file|-> without running an agent;
                 the default headless mode proposes
                 add/merge/remove/rescope, engram validates and applies
                 (dry-run; --apply to write; --save-plan <file> keeps the
                 dry run's plan for review, --plan <file> --apply applies
                 exactly that plan without running the agent). The one
                 command that can run an agent.
    forget       Retire canonical memories: tombstone them so import never
                 re-creates them, and remove their engram-owned renders
                 (dry-run; --apply to write; --restore undoes).
    detach       Stop tracking an imported memory's native source, so a kept
                 orphan is no longer reported (dry-run; --apply to write).

  Introspection (read-only, --json everywhere):
    discover     Parse and list every canonical memory, with parse errors
                 (schema violations and duplicate names included).
    status       Inventory canonical, native memories and owned renders
                 without writing (--all-projects scans every Claude slug;
                 --stats measures stored volume, timestamps and references).
    list         List memories relevant to a given cwd / agent / host.
    audit        Report pending render Actions for a harness without writing.
    diff         Render status, or focused native/canonical comparison
                 (--native <harness> --name <name>, optional --source-name).
    show         Dump a harness's engram-rendered memories.
    review       Health report: flags near-duplicate memory names —
                 emitted as next_steps leads (merge judgment left to the agent).

  Wiring & meta:
    hook         Print harness lifecycle wiring (SessionStart/Stop sync).
    config       Show or validate the resolved configuration.
    schema       Emit engram's JSON schemas (self-describing).
    version      Print the engram version.
    help         Show help (help --json lists commands machine-readably).
```

Verb-first throughout (matches the authoring vocabulary: *remember*, *share*,
*sync*). No abbreviations, no catch-all command.

## Global flags

| Flag | Purpose |
| ---- | ------- |
| `--json` | force structured output (auto when stdout is not a TTY) |
| `--plain` | force stable line-based human output |
| `-q, --quiet` | suppress non-essential stdout (for hooks) |
| `--config <path>` | config file (else XDG default; a missing file uses built-in defaults) |
| `--cwd <path>` | operate as if invoked from this directory — sets the scope/slug target; `~` is expanded, a relative path is resolved against the process cwd, and the path is cleaned, so `dir/` and `dir` map to one slug. As in Claude Code, the Claude project slug (and which memories belong in it) follows the main repository's root when the path is inside one, so a subdirectory or a linked worktree targets the repository's slug |
| `--agent <claude\|codex>` | caller harness for scope filtering (else inferred) |
| `--host <label>` | override the host label (else `hostname -s` mapped via config) |
| `-h, --help` | help, anywhere in argv; the command is never run |
| `--version` | print version |

For linked worktrees, Engram treats the parent of a shared `.git` directory as
the primary checkout. When the shared directory has another name, project
scope and the Claude render slug follow the primary checkout when Git is
available and its [`core.worktree`](https://git-scm.com/docs/git-config#Documentation/git-config.txt-coreworktree)
points to a checkout whose `.git` file points back to the shared directory.
Engram otherwise uses the linked checkout's own root. Git's default
`git init --separate-git-dir` layout does not record this primary checkout path.

Arguments are strict. An unknown flag (including a misspelled or extended one,
such as `--cdw` or `--harnessX`), a value flag given no value or followed by
another flag, and a positional a command does not take are all usage errors
(exit `2`, `error.code = "usage"`) reported before the command runs, so a typo
never runs the command as if the argument were absent.

`--cwd`, `--agent`, and `--host` are the load-bearing agent affordances: a hook
or headless agent runs `engram` on behalf of *another* session whose directory,
harness, and machine differ from engram's own process — these make the target
explicit rather than ambient.

## Command semantics (selected)

### Machine discovery

`help --json` retains `usage` and each command's `name`/`summary`, adding
`commands[].arguments`, `global_flags` and `capabilities`. `schema` exposes the
same discovery fields alongside its existing schemas and `curate_proposal`.
Discovery reads no configuration, corpus or harness and writes nothing.

Argument metadata contains sorted `value_flags` and `boolean_flags`, plus
`positionals_max` (`-1` means unbounded). It describes accepted names and arity,
not every required field, repeatability rule or mutually exclusive combination;
command validation and this reference define those constraints. Command flags
come from the dispatch parser's declarations; `remember` uses its actual Go
FlagSet registrations. Global flags use the same declaration as dispatch.

`capabilities` maps stable names to integer contract versions. This build
advertises version `1` for `argument_discovery`, `memory_inventory`,
`native_comparison`, `delivery_evidence`, `curate_saved_plans` and
`curate_supplied_proposals`, plus `memory_statistics` for optional inventory
measurements and `selected_sync` for named delivery to one harness. Absence means
unadvertised, not an inferred negative from an unfamiliar version number. These describe this executable's interfaces,
not harness support, readiness, installation elsewhere or consumption.

### Operations

- **`remember`** — writes one canonical memory. Accepts fields as flags
  (`--name`, `--description`, `--type`, `--scope`, `--applies-cwd`,
  `--applies-agent`, `--applies-host`, …) **or** a complete `CanonicalMemory`
  as JSON on stdin via `--from-json -` (the agent path: construct once, pipe in).
  Refuses to overwrite a differing canonical of the same name → canonical-side
  `CONFLICT` (exit `3`), never silent data loss; `--force` overwrites
  intentionally (to refresh a canonical memory from an edited native, prefer
  `import --refresh`). A difference confined to `provenance`
  (where a memory came from, not what it says) is never a conflict: empty stored
  provenance fields are backfilled from the incoming memory (only when the two
  agree on origin, so `origin` and `source` never come from different harnesses), a
  populated field keeps its stored value (except import's merge base,
  `import_hash`, which moves forward on agreement), and incoming memory can never
  strip provenance. Writing a name that still has a tombstone emits one warning
  and keeps the tombstone. Matching native imports remain blocked. Every
  canonical writer
  (`remember`, `share`, `import --apply`, `curate --apply`, `forget --apply`,
  `detach --apply`, `reconcile --apply`, `migrate --shared --apply`) takes the
  canonical-root lock exclusively, so no two writers interleave. Every command
  that writes renders from canonical (`sync --apply`, `migrate --apply`) takes
  it shared, from its read of canonical through its last render write; a
  writer that also renders (`reconcile --apply`, `import --shared --apply`,
  `forget --apply`, `migrate --shared --apply`) holds its exclusive lock through
  its renders. So a removal (`forget`, a `curate` `remove` or `merge`) lands
  wholly before a render apply's read, or is refused until its last render is
  written: no render apply re-creates the render of a memory removed after it
  read canonical. Readers share the lock with each other; the canonical lock
  is always taken before any render directory's. A held lock, either way, is a
  retryable error (exit `1`, `error.code = "locked"`) and the refused command
  writes nothing, never a silent second write. A lock that cannot be taken at
  all (the root cannot be created or opened) is `error.code = "lock"` (exit `1`),
  which retrying does not fix. A dry run takes no lock and
  writes nothing, not even the lock file.
  An `applies_to.cwd` glob must be `**` or an absolute, clean path, since it is
  matched against an absolute, cleaned cwd. `remember` and `share` spell input
  that way: a leading `~` is expanded to the home directory (as for the global
  `--cwd`) and an absolute glob is cleaned (`/work/` → `/work`). Any other
  relative glob, or an unclean one in a canonical file, fails validation.
- **`share <name> [--to <scope>] [--applies-cwd <glob>]... [--any-cwd]`** —
  changes where one memory applies, keeping everything else, including its
  import provenance and merge base (unlike `remember --force`, which drops the
  merge base). `--to` sets the scope tier, wider or narrower. `--applies-cwd`
  (repeatable) replaces `applies_to.cwd`, and `--any-cwd` clears it; the two are
  mutually exclusive, and at least one change is required. `data` reports
  `from_scope`/`to_scope` and `from_applies_cwd`/`to_applies_cwd`.
- **`sync`** — computes render `Action`s (`CREATE` / `UPDATE` / `STALE` /
  `CONFLICT`) for the relevant memories against the current cwd/agent/host and,
  with `--apply`, executes them under each target's exclusive lock (idempotent;
  a second concurrent `--apply` on a target fails rather than interleaving),
  rendering every target from one read of canonical made holding the canonical
  lock shared until the last target is written. A canonical writer holding the
  lock refuses `sync --apply` (exit `1`, `locked`) before it writes anything;
  a missing canonical root is not created. Without `--apply`: reports and
  writes nothing. When it writes entries into a Claude `MEMORY.md`, it keeps a
  one-line self-documenting header at the top explaining what the per-line `<!--
  engram name=… -->` markers mean and where those memories are authored, so an
  agent reading the index in a later session has that context inline. The header
  is added lazily (only when an entry is written) and removed once no engram
  entries remain, and it never triggers a re-sync on its own.
  Like `reconcile`, sync **never renders a memory onto its own source** on the
  machine that imported it: a memory imported from Codex is not rendered to
  that machine's Codex, and a memory imported from a Claude project slug is not
  rendered into that slug there (its `provenance.import_source`; a
  Claude-imported memory with none is kept out of every project slug). This
  holds whether or not the native original still exists, so a renamed or
  deleted original stays retired instead of returning as a render. The memory
  still reaches Claude's shared memory, other projects' slugs and the other
  harness. Both commands build their render sets the same way, so a `sync`
  never re-creates a render that a `reconcile` removed, or the reverse. Every
  other machine renders the memory normally into all of its harnesses.
  Import records the importing machine as `provenance.import_machine`, a random
  ID engram assigns on the first applying import and keeps outside the
  canonical store (see `config`). A record without one predates the field and
  is treated as this machine's, as before; the next import on the origin
  machine records it while the native is still there and agrees with
  canonical's merge base (`unchanged`, `updated` or `canonical_ahead`). A
  record whose native is gone, or that conflicts, keeps none until
  `reconcile --claim-legacy-imports` claims it. An earlier
  render left in its own source is removed as `STALE`. `audit` and `diff`
  report the same sets.
  `STALE` removal is held back (with a warning) whenever the canonical view may
  be incomplete: the canonical root is missing, or any canonical file fails to
  parse or validate, or two files claim one name (every copy of that name is
  withheld). A render whose canonical merely failed to load is kept until it
  loads again. Codex matches `project:<repo>` against the Git checkout's
  directory name, following the repository root rules under [global flags](#global-flags).
  Outside Git repositories, Codex matches a directory segment of the cwd. Explicit
  `applies_to.cwd` globs always match the session cwd. Codex keeps one notes
  directory for every cwd, so a Codex note is `STALE` only when its recorded
  tier is visible in this session and, while its canonical memory exists,
  that memory's current tier and `applies_to` axes also admit the session. The current tier matters because a marker records the tier at render
  time: a memory narrowed from `global` to `project:<repo>` keeps a `global`
  note until that project's run updates it, and runs elsewhere leave it alone
  rather than remove it. A note another project's run rendered is
  left for that project, so the note of a retired project memory is removed by
  the next run from within that project (`forget` removes it at once). When
  several engram-owned notes claim one canonical name (a restored backup or a
  file-sync copy, say), the one with the latest filename is the note: sync
  updates it and removes every other copy as `STALE`, even while other removals
  are held, and a retired name loses every copy in view. Selected delivery
  reports such duplicates as a `CONFLICT` instead. A target path that already exists as a hand-authored file (on a
  case-insensitive filesystem, including a case variant of the name) is a
  `CONFLICT`, never an overwrite. Only a `MEMORY.md` line that *ends* with the
  `<!-- engram name=… -->` marker is engram's; a line quoting it mid-text is not.
- **`sync --name <name>... --harness <claude-code|codex>`** — deliver selected
  canonical memories to one enabled harness, without imports or unrelated render
  changes. Repeat `--name` for multiple memories; names are deduplicated. Both
  flags are required together, and `--harness` must appear exactly once. It
  chooses the destination; `--agent` still controls relevance. Preview without
  `--apply`, inspect the actions, then use the same configuration, cwd and flags
  with `--apply`. The apply recomputes against current state; it is not a saved
  plan. `data.names` and `data.harness` identify the requested selection.

  Selection permits `CREATE` and `UPDATE`, never `STALE`. Canonical files,
  provenance, native originals, unselected renders and other harnesses remain
  untouched. Existing scope, cwd, agent and host restrictions, and the rule
  against rendering a memory onto its own source on its import machine, still
  apply. All
  names are checked before any render writes: missing or retired names return
  `unknown_memory`, malformed/duplicate canonical identities return
  `withheld_memory`, excluded names return `out_of_scope`, and a disabled
  destination returns `harness_disabled` (all exit `2`). Unrelated canonical
  parse failures remain warnings. The canonical read lock and target write locks
  are the same as ordinary sync.

  A selected Claude memory may update its marked index line and the managed
  index header; unrelated index entries are preserved. Required missing shared
  rules or Codex instructions may be created, and Engram-owned shared rules may
  be repaired. Foreign shared rules or a differing existing Codex instructions
  file block dependent writes with `CONFLICT`; Codex instructions have no
  ownership marker, so selected delivery does not overwrite them. Duplicate
  selected Codex note identities also conflict. Held shared edits and unmarked
  memory collisions retain their existing conflict behavior (exit `3`).

  This delivers content corrections and missing renders, not retirement or scope
  migration cleanup. Old copies in former scopes are retained; review a full
  sync plan for that cleanup. Native consolidated memory and runtime consumption
  remain separate: selected sync neither runs consolidation nor proves loading.
- **`audit`** — ordinary `sync`'s read-only projection: the `Action` list as data, always
  zero side effects.
- **`import <harness>`** — reverse-sync, explicit and one-shot. Dry-run lists every
  candidate memory with the `outcome` `--apply` would produce for it (`created` /
  `updated` / `unchanged` / `canonical_ahead` / `conflict` / `forgotten` /
  `invalid`); `--apply` writes them. Every import source and surface (`import`
  dry-run and `--apply`, `reconcile`, shared edits below) applies the same gates
  in the same order before planning a save: a tombstone (`forgotten`), a
  withheld canonical file (`conflict` with `withheld`), then validation of the
  candidate as scope resolution leaves it (`invalid`).
  `forgotten` means a tombstone holds the name (see `forget`): the memory was
  deliberately retired, so it is not written, even with `--force` or `--refresh`,
  and it is not a conflict. `invalid` means the candidate fails validation; its
  row carries `error`, nothing is written, and, as for a conflict, `--apply`
  exits `3` so the native gets fixed. When engram can compare both memories, a
  `conflict` result carries `differs`, a comma-separated list of the fields that differ
  (`description`, `type`, `scope`, `applies_to`, `related`, `provenance`, `body`),
  so the cause is visible without diffing files. A `conflict` carrying `withheld`
  instead means a canonical file claims the name but discovery withheld it (it
  fails to parse or validate, or another file shares the name): that memory is
  never written, even with `--force` or `--refresh`, until the file is fixed, and
  the rest of the batch proceeds. `reconcile` reports the same rows.
  A live single import may revise an existing memory's scope when all other
  content and metadata agree, ignoring provenance differences. This automatic
  scope revision preserves populated stored provenance and backfills empty fields
  using the same rules as an import whose content agrees with canonical.
  **Import knows which side moved.** Each candidate records
  `provenance.import_hash`, a hash of what the native authors (description, type,
  body), and canonical keeps it as the *merge base* whenever the two agree. When
  they differ: a native edited since, with canonical untouched, **fast-forwards**
  — `updated`, with `differs` naming the fields taken; canonical keeps its own
  scope, `applies_to` and `related`. A canonical edited since (a curated merge,
  a hand edit) with the native untouched is `canonical_ahead`: canonical's
  content is kept and it is not a conflict. The only write is
  `provenance.import_machine`, recorded when it is missing or names another
  machine, because the native that agrees with the base is on this machine. Only an edit on both sides, or a memory with no base
  yet, is a `conflict`. The base belongs to one native source (the same origin
  and source file, recorded with its project as `provenance.import_source`): a same-named native from another file or harness, or a name
  two natives in one import both claim, gets no merge-base treatment and
  conflicts as before. A memory imported before merge bases existed gets one
  the first time canonical and native agree (a one-time `updated` with no
  `differs`, as is any provenance-only backfill). **`--refresh <name>`**
  (repeatable, or comma-separated) is the explicit, per-name way to take a
  native's content into canonical over a `conflict` or `canonical_ahead`: the
  named memory is overwritten (reported as `updated`, with `differs` recording
  what was replaced), everything else behaves as without the flag, and a name
  matching no candidate exits `2` (`unknown_refresh`) before any write.
  **`--keep <name>`** is its opposite, for a conflict decided in canonical's
  favor: canonical's content stays, and the native's current hash becomes the
  base, so the memory reads as `canonical_ahead` until the native moves again
  (then it conflicts again, as it should). Across two sources it declines with
  a warning and the conflict stands. An unknown name exits `2`
  (`unknown_keep`), and one name cannot be given to both flags. For Codex,
  import skips the whole Task Group when it contains a standalone rendered note
  marker (`<!-- engram-sync canonical=<name> scope=<scope> extension=engram -->`)
  outside a code fence. In other groups, import removes lines containing an
  `extensions/engram/` citation and bullets with the full
  `Curated Engram update (YYYY-MM-DD):` label requested by engram. For both
  kinds of list item, import removes indented continuations across blank lines.
  Fenced examples and the group's other content survive. If removing echoes
  leaves only headings and blank lines, import reports the group as skipped.
  The first import after upgrading to dated
  label filtering can report a `3` conflict for a memory earlier settled with
  `--keep` whose Codex group carries such a bullet. `--keep` settles it again.
  `import` against a disabled harness exits `2`.
  **Scope is derived, not defaulted:** a memory's scope resolves to
  `project:<repo>` when its source cwd (Claude: the import cwd;
  Codex: the Task Group's `applies_to: cwd=`) is a real git repository, else
  `global`. Only the repo's base name enters the scope. A workspace container
  (a non-repo parent of many projects) correctly stays `global`.
  **A re-import never silently re-scopes an existing memory.** Because that repo
  probe reads the live filesystem, an `import --all` or Codex import run on a
  machine that lacks the repo would derive `global` for a memory that is really
  `project:<repo>`. Such a *provisional* import preserves the memory's stored
  scope rather than widening it, and emits a warning naming both scopes when it
  brings a change to the memory's content; one that changes nothing keeps the
  scope silently, since a scope set by `share` would otherwise warn on every
  run. Only a
  *live single* `import <harness>` (whose cwd is the real session directory) may
  revise scope — an intentional project rename honored — and only when scope is
  the sole change; if the body also diverges it is reported as a `3` conflict for
  a human or `curate` to resolve, never force-overwritten.
  **Native names are normalized to kebab-case** on the way in (a free-text or
  snake_case native name becomes a valid canonical name, matching what the Codex
  path already does). **Nothing is lost silently:** every candidate source lands
  in exactly one of `data.memories`, `data.skipped` (loop guard), or
  `data.dropped` (with a reason) — a file with no frontmatter is recovered from
  its filename and first heading, and one whose frontmatter will not parse is
  reported in `data.dropped` and warned about, never dropped unreported.
  **Name collisions are reported, never resolved.** When two or more sources in
  one batch normalize to the same name, every one stays a candidate in
  `data.memories` (none is renamed, dropped or merged), and `data.collisions`
  lists each shared `name` with its `sources` (a Claude file as `<slug>/<file>`,
  a Codex Task Group by title) in batch order, sorted by name, with a warning.
  Apply saves them in that order, so a later one meets what an earlier one wrote
  (usually a `conflict`). An `--all` sweep judges collisions across every slug.
  **`--all` (Claude) sweeps every project slug**, not just the cwd's: each slug is
  reconstructed to its real path (resolving the lossy `-`-for-`/` encoding against
  the filesystem) so scope is derived per project; an orphaned slug whose project
  is gone falls back to `global`. Codex import scans v1 consolidated Task
  Groups with or without `--all`. With a v2 store and a recognized v1 source,
  import returns the v1 candidates with a coverage warning. With v2 and a
  missing or empty v1 source, import exits `1` before writing. The v2 retrieval
  index, per-thread summaries, and extension inputs are outside the Task Group
  import format. They contribute no candidates or collisions.
  **Orphans are reported, never retired.** `import codex` and
  `import claude-code --all` (the scans that see the whole native source) list
  under `data.orphaned` each canonical memory imported from that harness whose
  source is gone: a Codex name matching no current Task Group, or a Claude
  `provenance.source` file present in no slug. Each row carries `successors`:
  current Task Groups citing a session (`thread_id=`) the orphan cites. This
  compatibility field is a candidate list, not proof of semantic replacement.
  `candidate_successors` adds `{name, match_basis: "shared_session",
  shared_sessions: [...], coverage: "unassessed"}` for each match, with names and
  deduplicated session IDs sorted. Each orphan gets read-only `diff --native
  <harness> --name <orphan> --source-name <candidate> --json` leads to compare each
  candidate's content before choosing a disposition. With no candidate, the lead
  omits `--source-name` to inspect retained content and native absence. Absence and shared provenance alone do not
  recommend retirement or detachment. Explicit `forget` and `detach` remain
  available. An empty or missing source skips detection with a warning, since it would
  make every memory look orphaned. A v2 store also suppresses Codex orphan
  detection in import and reconcile. Reconcile continues with supported
  sources and reports the coverage limit. A single-slug Claude import omits the field.
- **`migrate <harness>`** — the steady-state bridge for a slug that already
  holds a hand-authored copy of a canonical memory that did not come from that
  slug (authored with `remember`, or imported from another project or harness).
  Plain `sync` refuses to touch an unmarked file, so a canonical name normalized
  away from the original's filename would render as a duplicate, and a same-named
  original blocks updates as a `CONFLICT` forever. On the machine that imported
  it, a memory imported from the slug itself is never rendered back into it, so
  its original stays native there:
  `migrate` skips it (`SKIP`, naming the memory) instead of adopting a file sync
  would then remove. `migrate` resolves the rest by **adopting** the
  hand-authored file — converting it to engram-owned in place — but only when it
  can *prove* canonical supersedes it. Matching is deterministic: recorded import
  `provenance.source`, or slug-equality of the native name (no content similarity —
  that is `curate`'s job). Adoption is gated on **body-identity**: a file is
  adopted only when its body is byte-identical to canonical, so taking ownership
  loses nothing; a file whose body diverged (edited since import, or canonical
  changed) is reported as `DIVERGED` and left byte-for-byte untouched, and a
  non-one-to-one match is reported as `AMBIGUOUS` and left alone. Adoption is
  **non-lossy**: it sets only engram's managed frontmatter fields (name,
  description, metadata.type, metadata.origin) and preserves every other key the
  harness wrote (e.g. Claude Code's `node_type` / `originSessionId`) — the same
  preservation `sync` applies on every render, so a migrated file stays idempotent
  and its harness-native metadata survives. `migrate` is the
  **only** command permitted to modify or delete an unmarked file, and only under
  `--apply`, which adopts from a read of canonical made holding the canonical
  lock shared until the last adoption (an adopted file is a render of
  canonical); dry-run classifies every candidate (`adopt` / `diverged` /
  `ambiguous` / `skip`) and writes nothing. It emits a `curate` `next_step` for
  diverged files, whose reconciliation is a judgment call engram does not make
  deterministically. This command applies to Claude Code. Codex stores native
  memories in one consolidated `MEMORY.md` and receives engram renders as
  separate extension notes. The two writes use different paths, so they cannot
  produce the file collision that `migrate` resolves.
- **`migrate claude-code --shared`** — retires the hand-authored originals of
  shared memories, so a session in the slug a memory was written in stops seeing
  it twice (its original in `MEMORY.md`, its shared render through the rules
  file). For each shared memory imported from Claude, the original is located by
  `provenance.import_source` and **adopted** only when its content (description,
  type, body, parsed exactly as import parses it) is identical to canonical's and
  the shared render already exists: the file and its unmarked index line are
  removed under the slug's lock, and the canonical memory is then detached, since
  the shared render is now where it lives and where an edit to it is imported
  from. `--apply` takes the canonical lock before any other and holds it from
  its read of canonical through the detach, so a refused lock removes nothing. An original that differs is `DIVERGED` and left byte-for-byte (reconcile
  imports its edit first); one that is missing, engram-owned, or whose shared
  render is not written yet is `SKIP`. Dry-run by default.
- **Claude's shared memory.** Claude Code loads memory per project slug, so a
  memory every project should see is not copied into each slug. A memory that is
  `global`, has no `applies_to.cwd`, and is admitted for `claude` on this host is
  rendered **once** into `<claude home>/engram/memory/` (an ordinary engram-owned
  memory dir with its own `MEMORY.md`), and an engram-owned rules file,
  `<claude home>/rules/engram-memory.md`, `@`-imports that index by absolute path,
  so Claude Code loads it in every session. Each project slug holds only the
  rest (project-tier and cwd-narrowed memories); an engram render of a shared
  memory left in a slug by an earlier sync is removed as `STALE`. The rules file
  is written after the index it imports, rewritten when it drifts, removed once
  nothing is shared (unless `STALE` removal is held), and a hand-authored file at
  its path is a `CONFLICT`, never overwritten. Shared renders appear in `sync`,
  `audit`, `diff` and `reconcile` output as their own target,
  `"harness": "claude-code:shared"`, whose rules-file action is named `_rules`.
  Claude reads a shared memory's file outside the session's working directory,
  which Claude Code gates by permission; allow it once in user settings with
  `Read(<claude home>/engram/**)` (engram never edits Claude Code settings).
  **The shared index is on by default; `shared_index: false` turns it off** (see
  Configuration). Every relevant memory then renders into each project slug, as
  before the index existed, and the next `sync` removes engram's shared renders
  and rules file as `STALE`. An edited shared render is held, never removed,
  until `reconcile` imports it; once canonical says what the edit says, the
  render is removed and the slug carries the edit. `migrate claude-code
  --shared` exits `2` with `shared_index_disabled` while the index is off.
  **Edits to a shared render are imported, never overwritten.** Each shared
  render records the hash of the content engram wrote (`metadata.engram_base`,
  the same `description`/`type`/`body` hash as import's merge base). A render
  whose content no longer matches its stamp was edited in place: `sync` holds it
  as a `CONFLICT` (never rewriting or removing it), and `reconcile` imports it
  as its own source, `data.import[]` entry `"harness": "claude-code:shared"`:
  `updated` when canonical has not moved since the stamp (the edit becomes
  canonical and the render is restamped), `unchanged` when canonical already
  says it, `conflict` when canonical moved too (with `differs`, the fields), and
  `invalid` (with `error`) when the edit is not a valid memory. When canonical
  has no live memory by the name, the import gates decide instead: `forgotten`
  when a tombstone holds the name (not a conflict in canonical, but the render
  stays held, exit `3`, until `--keep` discards it); `conflict` with `withheld`
  when a canonical file claims the name but does not load; `conflict` with
  `"canonical": "unknown"` when canonical was not read whole (its root is
  missing, or a file that does not load may be this memory); and `conflict` with
  `"canonical": "removed"` when canonical, read whole, has neither the memory
  nor a tombstone. Neither `--refresh` nor `--keep` settles a `withheld` or
  `unknown` one, and the edit is never discarded meanwhile; the same checks are
  repeated under the lock before anything is saved or discarded. `differs` only
  ever names fields. A render without a stamp (written before stamping) has no
  known base and is simply updated. **`import claude-code --shared`** settles the
  held ones: a dry-run lists them; `--apply` takes every fast-forwardable edit,
  `--refresh <name>` takes a conflicting edit anyway, and `--keep <name>` keeps
  canonical and discards the edit, even one canonical could fast-forward to
  (row outcome `kept`; also how a `forgotten` or removed one is discarded); it then re-syncs the shared dir from canonical as the
  saves left it, still holding the canonical lock, so taken
  edits are restamped and discarded ones overwritten (or removed, for a memory
  no longer shared). A `--refresh` or `--keep` name with no edited render is a
  usage error (`not_edited`). Only `description`, `type` and `body` come from an
  edit; scope, `applies_to` and provenance stay canonical's.
- **`reconcile`** — the on-demand cross-harness convenience: it runs the enricher
  flow — `import` every enabled harness into canonical, `review` for leads, then
  propagate canonical back into the harnesses — in one invocation. Dry-run by
  default. With `--apply`, engram reads canonical and saves imports under one
  canonical lock, then syncs each harness from the resulting canonical store
  while still holding the lock. Import rows reflect the locked decisions and
  save outcomes. An incomplete canonical read holds `STALE` removals. Reconcile **never runs
  curate** (near-duplicate/overlap findings are emitted as `next_steps`, judgment
  left explicit), and propagation **never echoes a memory onto its source** — a
  memory imported from Codex is excluded from Codex rendering, and a
  memory imported from a Claude project slug is not rendered back into *that
  slug* (its `provenance.import_source`; a Claude-imported memory with none is
  kept out of every slug). It still reaches Claude's shared memory and other
  projects' slugs, so a lesson written in one Claude project reaches the rest
  without conflicting on or overwriting native memory. The rule applies on the
  machine that imported the memory (`provenance.import_machine`); every other
  machine renders it normally. Plain `sync` applies the same rule, so the two
  commands reach one fixed point. Each `data.import[]` entry
  carries the same `forgotten` rows, `orphaned` list and `collisions` as `import`.
  Reconcile exits `3` for import conflicts or invalid candidates, held shared
  edits, or propagation conflicts.
  **`--claim-legacy-imports`** is a one-time migration step for the writer. An
  imported memory recorded before `provenance.import_machine` existed counts as
  the origin machine's on every machine, so a consumer keeps it off its source
  harness. Import records the machine only while the native is still there, so
  a record whose native was retired (a deleted Claude file, a re-consolidated
  Codex Task Group) or that still conflicts keeps none. The flag records this
  machine on every remaining `import:*` record without one, after this run's
  imports; it never touches authored or detached memories. `data.claimed_imports`
  lists each record as `{name, harness}`, sorted by name: the records a dry run
  would stamp, or that `--apply` stamped (`[]` when none). Renders on this
  machine do not change, since an unstamped record already counted as its own;
  consumers render the claimed records after their next pull. Before importing,
  it exits `2` with `claim_refused` unless canonical shows this machine as the
  only importer: this machine must have a machine ID, at least one canonical
  record must carry it, and none may carry another machine's. Run it only on
  the single writer that imported those records; never on a consumer, and
  never in a setup where more than one machine has imported, since engram
  cannot tell which of them held a retired original.
- **`forget <name>...`** — retires canonical memories deterministically. Every
  name must exist, or the batch stops before any write (exit `2`,
  `unknown_memory`). Under `--apply`, each memory is tombstoned, then its file
  removed, under the canonical lock; then, still holding it, every
  **engram-owned** render of the
  name is removed from each Claude project slug and Claude's shared memory dir
  (file and marked index line) and from the shared Codex notes directory (every
  note claiming the name), each under its own lock; when that leaves nothing
  shared, the engram-owned rules file importing the shared index goes too. A shared render edited in place and
  not yet imported is removed as well, and its `STALE` note says so
  (`discards an in-place edit not yet imported`), so the dry-run shows the
  edit is lost before `--apply`. A tombstone is
  `<canonical_root>/.forgotten/<name>.yaml`, holding the name, origin, source,
  `forgotten_at`, `--reason`, `--successor`, and the forgotten file's full text;
  discovery never reads that directory. Forgetting a name again (another harness
  reused it) keeps the earlier record as `<name>.<n>.yaml`, so every forgotten
  origin stays blocked. Hand-authored files are never touched:
  each row's `natives` lists where the memory's source still lives (a Claude file,
  which gets an `rm` lead because Claude keeps loading it, or a Codex Task Group,
  which the tombstone keeps out of canonical). A present Codex v2 store adds a
  coverage warning because `natives` covers the v1 Task Groups. `--restore <name>...` writes
  forgotten memories back byte for byte and consumes their latest tombstones.
  An earlier tombstone, if present, becomes the latest. A name held by a
  canonical memory again is refused (exit `3`, `name_taken`), and an unknown
  one exits `2`. If a batch write fails, engram rolls back restored files and
  tombstone changes under the canonical lock. Any rollback failure is included
  in the restore error. Dry-run by default.
- **`detach <name>...`** — keeps an orphan: prefixes an imported memory's
  `provenance.origin` with `detached:`, so orphan detection passes it by. A
  detached memory is an ordinary canonical memory to `reconcile`, which then
  renders it into every harness, its former source included. A memory already
  detached, or not imported, is `unchanged`. An unknown name exits `2`.
- **`status [--all-projects] [--stats]`** — read-only inventory of canonical, native memory
  and managed renders. Unlike `show`, includes native entries and joins physical
  files/Task Groups by the importers' normalized canonical names. Default scans
  the current Claude project slug and shared directory, plus Codex's consolidated
  v1 source, v2 store presence, and Engram's v1 notes directory. Terminal output
  (or `--plain`) shows counts,
  scan paths, sources, absence reasons and diagnostics as readable text. Partial
  evidence still goes to stdout on failure, with the error on stderr; `--quiet`
  suppresses inventory text. `--json` retains the normal response envelope.
  `--all-projects` adds every existing Claude
  project slug; it does not discover repositories, render, invoke an agent,
  contact remote hosts or write even with `--apply`.

  `data.canonical` reports `root`, `state` (`present`, `empty`, `missing`, `error`),
  `count`, `complete` and `diagnostics`. `data.harnesses[]` reports:

  - `harness`, `enabled`, `complete`, `native_unit` (`memory_file` or `task_group`);
  - `locations[]` with path, kind, state, skipped loop-guard count and unmanaged
    note count, and `diagnostics[]` with paths and messages. A `codex_v2`
    location records the root directory's presence. Task Group counts cover the
    v1 source. With a recognized v1 source, a present v2 store adds a coverage
    warning. With v2 and an empty or missing v1 source, inventory reports the
    coverage limit as `inventory_incomplete`;
  - `counts`: accepted `native_entries`, owned `rendered_entries`, distinct
    `native_names`, `rendered_names`, `overlapping_names` and their union
    `distinct_names`. Repeated files count as physical entries, not new names.
    Indexes, rollout summaries and unrelated files are not memory entries;
  - `memories[]`: sorted names, `native_sources` and `rendered_paths`, without
    bodies. A Codex native source identifier includes its Task Group title;
  - `canonical_absent[]`: names absent from both native and managed stores and a
    reason: `harness_disabled`, `source_suppressed`, `scope_excluded`,
    `missing_render`, `unknown_scope` or `unknown_incomplete_scan`;
    a v2 store leaves absence from Codex unverified, with reason
    `unknown_incomplete_scan` for names unseen in the supported paths;
  - `scope_cwds`, `unresolved_slugs` and `scope_complete` explain scope evidence.
    Default uses each harness's normal cwd/root semantics. All-project evaluation
    also uses resolvable scanned slugs. Unresolved slugs or failed enumeration
    cannot prove that a memory is out of scope;
  - `delivery.readiness`: the same home/toggle/native-setting heuristic as
    `config`, explicitly labeled `readiness_basis: configuration_heuristic`.
    Codex's unknown-setting fallback still applies when the v1 render route is
    available. A held v1 render route sets `ready: false`. These checks describe
    static readiness, with effective runtime configuration unverified;
  - `delivery.load_paths[]`: `kind` (`claude_project`, `claude_shared`,
    `codex_extension`), `artifacts[]` (role, path and state), `eligibility` and
    `reason`. Project routes inspect each scanned `MEMORY.md`. The shared route
    inspects its index and rules import; Codex inspects extension instructions
    and reuses the inventoried notes-directory state. Routes are inspected even
    when Engram rendering or shared-index output is disabled: old files may
    still be present. Artifact states are `present`, `empty`, `missing`,
    `different` (wiring bytes differ from Engram's writer), or `error`;
  - `delivery.consumption`: always `state: unknown` with
    `reason: no_session_consumption_evidence`. This command reads no harness
    session context and makes no claim that a memory was loaded, consulted or
    used successfully.

  Load eligibility is `prerequisites_missing` when an inspected route has a
  missing/empty artifact, otherwise `unknown`. Any artifact read failure leaves
  eligibility unknown with `artifact_inspection_failed`, adds diagnostics and
  returns exit 1 / `complete: false`; missing files alone are not errors.
  Different wiring may be valid custom configuration and remains unknown.
  Intact static wiring reports `runtime_loading_unverified`: permissions,
  effective settings, harness/version support, index truncation, individual
  memory references and session loading remain unverified. These are route
  prerequisites, not per-memory delivery guarantees. Artifact bodies are never
  printed; stored-memory counts remain separate from this evidence.

  Absence reasons describe the render policy `sync` and `reconcile` share,
  including source suppression. They are not consumption evidence.
  Disabled harness paths are still inspected, with `enabled: false` reported.
  Parse/read failures return exit 1 / `inventory_incomplete` with partial counts
  and `complete: false`. A nonempty unrecognized Codex source is an error, not an
  empty inventory. Missing paths are explicitly observed as missing (exit 0);
  missing canonical additionally makes overall `complete: false`. Present empty
  stores are distinct from missing stores. Malformed entries are not counted as
  successfully parsed memories; normalization collisions are reported without
  losing physical-entry counts. This is a best-effort filesystem observation,
  not an atomic cross-harness snapshot.

  **Optional statistics:** `--stats` adds `data.stats` in JSON and a readable
  section in plain output. It re-reads observed source paths without taking a
  lock or writing, including with `--apply`. Ordinary `status` does not collect
  these measurements or probe referenced files. Its boundaries remain unchanged.

  - `total` counts successfully measured physical paths, raw stored `bytes` and
    `words`. `word_unit: unicode_whitespace_fields` means Go's `strings.Fields`:
    whitespace-delimited text chunks, including Markdown and metadata, not tokens
    or language-aware words. Canonical files (including readable malformed files),
    Claude memory-directory Markdown and indexes, Codex's consolidated file and
    Markdown notes are included. Loader rules/instructions, rollout bodies,
    tombstones, non-Markdown files and unscanned projects are excluded. Each
    literal path is counted once; canonical takes precedence if stores overlap.
    Symlink aliases with distinct paths count separately. This is text volume,
    not allocated disk usage or memory-entry counts.
  - `sources[]` reports path, harness, kind, storage location, raw bytes/words
    and filesystem `modified_at` in UTC RFC3339. Parsed canonical sources add
    name, declared scope and optional `declared_created`/`declared_modified`
    provenance strings, preserved as declared. Missing declarations are unknown.
    Modification time is not creation, import, loading, last use or usefulness.
    No bodies or automatic age thresholds are emitted.
  - `canonical_scopes[]` groups validated canonical entries by declared scope
    tier across the whole corpus, with stored files/bytes/words and separately
    parsed `body_bytes`/`body_words`. It does not partition `applies_to` axes or
    estimate session payloads. Malformed/withheld files contribute only raw
    source/location totals. `locations[]` groups raw volume by scan location and
    harness; known Claude project contexts add `scope_cwd`. Unresolved contexts
    retain the inventory's scope uncertainty. Codex's consolidated file remains
    one mixed-scope physical file, not invented per-Task-Group disk measurements.
  - `repeated_renders[]` reports names with multiple owned render paths and their
    total stored volume. Same-name copies may differ. `exact_duplicate_renders[]`
    groups owned renders by SHA-256 of the entire stored file, with paths and
    `extra_copies`, `extra_bytes`, `extra_words` beyond one identical copy.
    Identical copies can be intentional delivery to different projects/harnesses;
    neither list establishes semantic duplication or recommends deletion.
  - `reference_forms` lists the bounded detectors: canonical `related` names,
    simple Claude index bullet links to local Markdown basenames, and literal
    Codex `rollout_summaries/<basename>.md` citations. File basenames use ASCII
    letters/digits, dot, underscore and hyphen; Claude permits `./` and a fragment.
    Fenced/indented code is skipped. URLs, absolute/parent paths, general Markdown
    syntax, other body citations and recursive reference traversal are unsupported.
    Referenced files are statted, not read or fetched; link fragments are ignored,
    not checked against headings.
  - `references_checked` counts unique source/kind/target observations, including
    successful controls; `unresolved_references[]` includes `missing`, `not_file`,
    `error` and canonical `unknown_incomplete_canonical`. A missing related target
    is asserted only when canonical discovery is complete. An empty result is
    limited to the reported detectors and scan, not proof all references resolve.

  `stats.complete` inherits inventory/canonical completeness and becomes false
  on measurement/reference inspection errors. Additional failures add
  `stats.diagnostics`, make overall `data.complete: false`, and return exit 1 /
  `inventory_incomplete`, preserving partial metrics on stdout. Missing reference
  targets are observed issues (exit 0), distinct from probe failures. File bytes,
  parsed canonical fields and filesystem timestamps are best-effort observations
  across separate reads, with no atomic snapshot or consumption claim. Totals
  cover successfully measured files only; inventory counts remain independent.

- **`diff --native <claude-code|codex> --name <canonical-name>`** — focused,
  read-only content comparison. Bare `diff` keeps its existing render-status
  contract. This mode returns the named canonical memory (regardless of session
  relevance), its actual path, and matching normalized native memories with their
  source identifiers and bodies. Claude scans all project slugs; Codex reads its
  v1 consolidated `MEMORY.md`. With a v2 store, a matching v1 row remains
  comparable with a coverage warning. If no v1 row matches, the comparison
  returns `comparison_incomplete` because the lesson's presence in v2 is unknown.
  It reads disabled harnesses too and reports `enabled`.
  It does not render, import, invoke an agent or write even with `--apply`.

  Optional `--source-name <normalized-native-name>` compares different identities
  (for example, an orphan and its candidate successor). Optional `--shared`,
  Claude only, explicitly selects `<home>/engram/memory/<source-name>.md` instead
  of native project files, requiring the matching name and Engram ownership.
  The names must be canonical kebab-case; `--native` and `--name` are required
  together, value flags cannot repeat, and `--shared` is invalid for Codex.

  `data` includes `mode: "native"`, harness/name/source-name, `shared`, `enabled`,
  `complete`, `canonical: {state, path, memory?}`, `scan: {path, state, skipped,
  diagnostics}`, `native[]`, `ambiguous` and aggregate `diagnostics`. Canonical
  states are `present`, `missing`, `withheld`, `error`; scan states distinguish
  present/empty/missing/error. Each native row carries `source`, normalized
  `memory`, stable `differs` (all fields), `content_differs` (description, type,
  body), `merge_base` and `relation`. Bodies follow import normalization: Claude
  name normalization and Codex echo removal, not raw file-byte comparison.
  Scope differences derived from the live filesystem remain visible in `differs`.

  `merge_base` reports `available: false` with one of these reasons:

  - `canonical_missing`: no canonical memory of that name.
  - `canonical_unavailable`: canonical memory unreadable or withheld.
  - `ambiguous_source`: more than one native match.
  - `cross_name_comparison`: `--source-name` differs from `--name`.
  - `no_recorded_base`: no import hash, or no render stamp with `--shared`.
  - `lineage_mismatch`: provenance shows a different lineage; not checked with
    `--shared`.

  Otherwise it reports the recorded hash and `native_matches`/`canonical_matches`.
  Claude shared mode uses the render stamp, not canonical's native-import hash.
  Historical base text is not stored and is never fabricated. `relation` is `canonical_missing`,
  `canonical_unavailable`, `same_content`, `different_content`, `native_changed`, `canonical_changed` or
  `both_changed`, describing only the native-authored fields. It is not semantic
  coverage or an import outcome: scope decisions, tombstones and mutation policy
  remain the import/reconcile commands' responsibility.

  Differences and observed missing inputs exit 0. Read/parse failures exit 1 with
  `comparison_incomplete` and partial evidence; a malformed/duplicate target
  canonical memory is withheld, never reported as simply missing. Multiple native
  matches exit 3 / `ambiguous_native`, displaying every source without selecting
  or binding one. Invalid arguments exit 2. Plain output displays both normalized
  memories, metadata, scan diagnostics and partial evidence; JSON retains the
  response envelope. `--quiet` suppresses plain content, retaining error messages.

- **`show <harness>`** — permissive on a disabled harness (proceeds, stderr note);
  contrast `import` (strict). Read vs write, mapped to filesystem semantics.
  `show claude-code` lists the cwd's project slug and Claude's shared memory dir
  together; each item's `target` is `project` or `shared`.
- **`review`** — never mutates; findings compare memory-name tokens, not semantic
  coverage. Each `next_step` offers `engram curate --json` with the explicit
  configuration preserved. That optional no-tools proposer considers the whole
  corpus and validates without writing; one run covers all findings. `reconcile`
  emits the same review leads. The current agent can instead inspect the evidence
  and submit operations through `curate --proposal`; save and review a plan before
  applying either form of proposal.
- **`curate`** — the proposer/applier loop, and the **only** command that invokes
  an agent in its default mode. engram gathers the canonical corpus + `review` findings
  (deterministic), hands them to a headless agent as facts, and the agent returns
  *proposed operations only* (`add` / `update` / `merge` / `remove` / `rescope`
  with reasons) — it never touches a file. engram validates every proposed
  operation against the corpus and the schema; a dry-run reports the plan, and
  `--apply` executes it through the same `store` write-path, holding the
  exclusive canonical-root lock so the multi-file batch is atomic against a
  concurrent apply (a held lock is `locked`, exit `1`, with nothing written).
  If the canonical corpus does not fully parse, agent-driven `--apply`
  returns `corpus_parse` (exit `1`) before invoking the agent.

  **Supplied operations:** `curate --proposal <file|->` validates a strict JSON
  object `{"operations":[...]}` against the current canonical corpus, running
  no agent. `-` reads stdin. The operations use the existing add/update/merge/
  remove/rescope contract; an empty array is valid, while missing/null operations,
  unknown fields at any depth, repeated keys (including case variants), trailing
  data, prose and fenced JSON are refused. Syntax errors are exit 2 /
  `parse_proposal`; input read failures exit 1 / `proposal_read`; invalid
  operations exit 3 / `invalid_proposal`, with per-operation verdicts and no plan
  saved. An incompletely parsed canonical corpus is refused (exit 1 /
  `corpus_parse`), even for validation without saving.

  `--proposal ... --save-plan <file>` saves the validated, resolved operations
  through the existing bound-plan writer. Review that plan, then apply with
  `--plan <file> --apply`. Supplied operations cannot be combined with `--apply`,
  `--plan` or agent flags (`--harness`, `--model`, `--effort`, `--timeout`), and
  `--proposal` cannot repeat (exit 2 / `usage`, before reading input). These
  constraints prevent silently ignoring agent options or applying raw proposals
  without the bound-plan review step.

  `data.proposal` reports the input path (`-` for stdin) and SHA-256 of the exact
  supplied bytes; `operations` shows resolved provenance as apply preserves it.
  No invocation or model proposer is fabricated. Plain validation creates no
  directory, lock or plan. Saving can create the shared-read lock file and a
  new owner-only plan outside canonical; it never changes memories. Existing
  output-path checks, whole-store bindings, stale-plan checks, exclusive apply
  locking and rollback remain in force.

  A supplied proposal is validated against canonical **when submitted**; it
  carries no evidence of the corpus its author originally consulted. Saving
  binds the validation snapshot forward, not backward. Review the saved plan
  against current canonical before applying. Without saving, validation is a
  read-only observation and reserves no operations or corpus version.

  The following details describe the default headless and saved-plan workflows:
  Under `--apply` or `--save-plan`, the corpus the agent is shown is read
  holding the canonical lock shared, which is released before the agent runs:
  a writer holding the lock refuses the run (`locked`, exit `1`) before any
  agent runs, and the agent itself runs with no lock held. A missing canonical
  root is not created, and with no lock to hold it is not read either: the
  agent is shown the empty store that was found, never a root created since,
  and a plan saved from it is bound to that empty store. A plain dry run
  takes no lock. Its lead offers the saved-plan workflow: the dry run keeps no
  plan, so `--save-plan` asks the agent for a new proposal to save and review. **Fail closed**: if any operation in the batch is invalid,
  `--apply` applies nothing (exit `3`). A batch that fails while it is being
  written (an unwritable path, say) is rolled back, so canonical is left as it
  was (a symlinked memory keeps its link, and its target gets back its content
  and mode), and reports `apply` (exit `1`) with an empty `data.applied`; if the
  rollback fails too, it reports `apply_partial`, `data.unrestored` lists each
  file (relative to the canonical root) that still differs from before the
  batch, and the message names each file it could not restore. An `update`,
  or a `merge` that reuses a source's name, keeps the stored memory's provenance
  whatever the agent gives, so the next import sees canonical as ahead of its
  native, not in conflict. A `remove`, and each source a `merge` replaces, is
  tombstoned (as `forget` does, with the operation's reason), so a later import
  does not bring it back. A successful `add` can reuse a forgotten name. Apply
  keeps the tombstone and warns once per reused name in the batch, including
  when applying a saved plan. Merge sources must be distinct, and every target and
  source must be a valid memory name. The tombstone directory,
  `<canonical_root>/.forgotten`, is reserved: curate writes tombstones only into
  a real directory there (created if absent). If it is a symlink, whether to a
  directory, a file, or nothing, a binding and a rollback would see only the
  link while tombstones were written behind it. So `--apply` and `--save-plan`
  (before any agent runs) and `--plan` (in its check, and again under the
  canonical lock before the first write) refuse the store with
  `linked_history` (exit `1`), writing nothing; replace the link with the
  directory it points to. A root that is itself a symlink, a tombstone file
  that is a symlink, and other symlinked directories beneath the root are not
  affected. A plain dry run writes nothing and is not refused.
  The agent is not deterministic, so a plain `--apply` asks it again and can
  commit a different batch from the one a dry run showed. **Saved plans** close
  that gap. `--save-plan <file>` (dry-run only) writes the dry run's validated
  batch to a new file, with each memory exactly as apply would write it (an
  `update`, or a `merge` reusing a source's name, shows the stored provenance it
  keeps). `--plan <file>` re-checks that file against canonical as it is now,
  running no agent, and `--plan <file> --apply` applies exactly that batch.
  `data.plan` reports the file's `path` and the `sha256` of its bytes in both
  steps, so the applied plan can be matched to the reviewed one. A plan is
  bound to the store it was made against: the canonical root, and a digest of
  every file under it as a curate batch's rollback sees it (memories,
  tombstones and any other file; Git's metadata, the lock and write temporaries
  excepted). Raw bytes are compared, and a symlinked memory is compared by its
  link and its target's content; a symlink to a directory, which discovery
  does not descend into, is compared by its link alone. So an edit that
  changes no parsed field (a comment, an unknown key) still makes the plan
  stale: applying over it would discard the edit. `--apply` checks the binding
  and validates again under the canonical lock, immediately before the first
  write, and writes through the
  same atomic, rolled-back batch as a plain `--apply`. `--save-plan` takes the
  binding and reads the corpus under one shared lock, so no engram writer can
  change the store between them, or change it and change it back (a missing
  root is bound as the empty store, unread); the agent runs after that lock is
  released, with no lock held.
  `--save-plan` checks its path before the agent runs: an existing file is
  `plan_exists` (exit `2`; a plan never replaces a file), and a missing
  directory, a path that names no file, or a path that is the canonical root or
  inside it (by file identity, so a symlink into it, a `..` out of one, or
  the location of a root not created yet counts) is `plan_path` (exit `2`). A
  store with any file that does not parse is refused with `corpus_parse` (exit
  `1`), and one that changed while it was read (an edit made outside engram,
  which the lock does not exclude) with `corpus_changed` (exit `1`,
  retryable). A proposal
  with an invalid operation saves no plan (exit `3`, as a dry run), nor does a
  store that changed while the agent ran (`stale_plan`, exit `3`). The plan is
  written owner-only (`0600`), since it carries memory bodies. Reading a plan,
  a file that is not exactly a plan engram writes is `invalid_plan` (exit `2`):
  invalid JSON, an unknown field at any depth, a key repeated in one object
  (including a case variant), data after the plan object, a kind other than
  `engram-curate-plan`, a version other than `1`, or a missing `operations` or
  `corpus` binding. A plan for another canonical root is `plan_root_mismatch`
  (exit `2`). A store that changed since the plan was saved is `stale_plan`
  (exit `3`), with `data.drift` listing each added, removed or changed path,
  relative to the root, and nothing written; save and review a new plan. A plan
  whose operations no longer validate (edited by hand), or that gives a memory
  provenance other than the stored provenance apply keeps, is
  `invalid_proposal` (exit `3`). `--plan` cannot be combined with `--harness`,
  `--model`, `--effort`, `--timeout` or `--save-plan`, nor `--save-plan` with
  `--apply`, and neither flag may repeat (exit `2`, `usage`). `schema` describes
  the plan format under `curate_plan`.
  Model/effort are `--model` / `--effort` (flags win over the per-harness config
  default: claude → `claude-sonnet-5-5`/`high`, codex → `gpt-6.1-terra`/`high`);
  `--harness` picks which agent runs (default `claude-code`). An agent run is
  bounded by `--timeout <duration>` (else `curate.timeout` in config, else
  `20m`; `0` means no deadline): on expiry engram kills the agent and every
  process it started and reports `agent_run` (exit `1`). An invalid duration is
  `invalid_timeout` (exit `2`). When Codex exits nonzero with a usable final
  `turn.failed` event, `agent_run` includes its bounded, single-line message.
  Otherwise the runner reports stderr or the process error. A failed run
  applies no proposal. The trust boundary is that a model *proposes* and engram
  is the sole *mutator*.
- **`hook print`** — emits the JSON snippet wiring `engram sync --apply --quiet`
  to Claude Code SessionStart/Stop. Codex capture is agent-wrapped (documented).
  A hooked sync that runs while a canonical writer holds the lock is refused
  (`locked`, exit `1`) and writes nothing; the next session boundary syncs again.

## Configuration

`config` harness reports include `readiness_basis: configuration_heuristic`.
Their `ready` flag is informational and does not prove loading or consumption.
Use `status` for stored-memory and loader-artifact evidence alongside readiness.

- `--config <path>` selects one YAML file; otherwise engram reads
  `$XDG_CONFIG_HOME/engram/config.yaml` (fallback
  `~/.config/engram/config.yaml`). Missing fields receive built-in defaults,
  except for the explicit harness allowlist below. A missing config file also
  uses defaults. There are no `ENGRAM_*` environment overrides or automatic
  project-config merging. YAML paths are literal; use absolute paths rather
  than `~` or environment variables. See [setup examples](operating.md#configuration-and-readiness).
- Config declares one `canonical_root`, each harness's home dir + enable toggle,
  curation defaults, and **host labels** — a mapping from `hostname -s`
  values to the host identifiers used in `applies_to.hosts`. Host names are
  therefore never compiled into engram; a fresh install knows nothing about any
  specific machine until its config says so.
- With no `harnesses:` section, every harness is enabled at its default home
  (`~/.claude`, `~/.codex`). Once a config has a `harnesses:` section, a harness
  it does not list is **disabled** (a listed harness with no `home` still gets
  the default home); an empty `harnesses:` key disables every harness. A config naming one harness — a scratch area, say — thus
  never writes the others at the user's real homes; commands skip the unlisted
  harness with a warning saying it was not listed, and `config` reports it.
- `harnesses.claude-code.shared_index: false` turns off Claude's shared memory
  index (default on; see Claude's shared memory above). `config` reports the
  resolved value as `data.claude_shared_index`. `data.machine_id` is this
  machine's ID (empty until an applying import assigns one) and
  `data.machine_id_path` the file that keeps it.
- engram never edits another program's config silently; `hook print` emits a
  snippet for the user/agent to place, it does not mutate `settings.json`.

## Example invocations

```bash
# Preview what would render for the current session, as an agent sees it:
engram sync --json

# Apply; branch on the exit code, resolve conflicts if any:
engram sync --apply --json || case $? in 3) engram audit --json ;; esac

# Author a memory from an agent-constructed object:
printf '%s' "$memory_json" | engram remember --from-json - --json

# What does Claude Code currently hold from engram, machine-readably:
engram show claude-code --json

# Health leads the agent can act on:
engram review --json | jq '.next_steps[]'

# Curate with a reviewed plan: propose and save, review, apply exactly that:
engram curate --save-plan curate-plan.json --json | jq '.data.operations'
engram curate --plan curate-plan.json --apply --json

# Supply the current agent's operations without launching another model:
engram curate --proposal proposal.json --save-plan curate-plan.json --json
# Review the saved plan, then use the same --plan ... --apply command above.

# Discover the surface without scraping help text:
engram schema --json
engram help --json

# Wire session-boundary sync for Claude Code:
engram hook print --json
```

## Non-goals (interface)

- No interactive TUI, no prompts, no pager-gated flows.
- No hidden global state or daemon; every call is stateless.
- No secrets via flags or env; engram handles none.
