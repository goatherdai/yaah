# Work-Unit Root Worktrees — Phase 1 Development Plan

## 1. Objective and scope

**Goal.** Decouple the repository that subagent proposals are applied to from the orchestrator's process cwd. In Phase 1, yaah launched in a git repo `R` creates an isolated *root worktree* `W` under `R/.yaah/...`, binds a first-class **work unit** to `W`, and all `delegate` proposals cut their worktrees from `W` into `W/.yaah/goatherd-worktrees/<proposal-id>` and settle into `W`.

**Success criteria.**

- Orchestrator cwd remains `R` (prompt/instruction discovery, `--workspace` containment unchanged).
- Subagent worktrees, their path validator, jail writable roots, prompt cwd, and settlement all uniformly use `W`.
- Nested worktrees can be adopted after a crash and reclaimed by janitor/`goatherd prune`.
- Existing behavior is byte-for-byte unchanged when the feature is off.

**Non-goal (Phase 2).** Applying `W`'s aggregate delta back into `R`. Multiple repos in one process, non-git launch directories, downward discovery and per-dispatch repo selection landed in Phase 2A/2B.

**Phase 2A (landed).** A session can provision several work units (`work_units.units` plus `-w`), each with its own root scope and proposal registry. `delegate(work_unit: "wu:<name>")` selects a unit per dispatch; the proposal tool routes settlement by proposal id. End-to-end test: `internal/dispatch/workunit_multi_e2e_test.go`.

**Phase 2B (landed).** `work_units.repos` names git repositories, `work_units.units` entries can target one by name, and `work_units.discover` finds repos below a non-git launch directory. `internal/dispatch/repores.go` owns discovery and resolution; `worldinfo` and `yaah doctor` report/validate the targeted repos.

## 2. As-is architecture (the constraints)

| Concern | Current implementation | Consequence |
|---|---|---|
| Repo path | `retained_repo_path` (`internal/config/load.go:294-297`), empty → `os.Getwd()` independently at `runner.go:243-246`, `scope.go:40,92,168`, `retained.go:898-904`, `wiring_stages.go:1108` | No session-cwd awareness; one repo per process |
| Worktree root | `retained.go:2770-2779`, default `<repo>/.yaah/goatherd-worktrees`; relative roots resolve against process cwd (`:2775-2777`) | Must use an absolute root for nesting |
| Root scope | `scope.go:76-102`, ID `scope:<owner>`; resume assumes `scope:<sessionID>` (`:83-88`) | One git sandbox/baseline per session |
| Proposal repo | `retainedProposal.repoPath` (`retained.go:412`), stamped from `rt.RepoPath` at `:1489`, `:1962`, `dispatch_container.go:470`, `proposal_rehydrate.go:164,283` | Already a per-proposal field, but ambient |
| Settlement | Verify via root scope sandbox (`git_delta.go:830-850,1291-1313`; `proposal_conflict.go:980-1021`), write via `p.repoPath` (`git_delta.go:1178,1218`) | Checks and writes must target the same repo |
| Registry | `LoadProposalRegistry(repoPath, ...)` (`proposal_rehydrate.go:18-83`), loaded once (`runner.go:233-247`), keyed only by proposal ID | No work-unit or repo dimension |
| Non-git launch | `CreateRootScope` probe fails → pure-causal root → `retainCapable=false` (`wiring_stages.go:1186`) → `retainedLane=false` (`:1324`, `wiring.go:418-430`) | Silent fallback to shared host lane |
| Nested cleanup | `WorktreeOwnedBy` assumes `<repoPath>/.git` is a dir (`recovery.go:383-437`, `os.SameFile` at `:425-436`); `scanWorktreePaths` stamps one `trustedRepo` (`:295-324`) | Nested worktrees cannot be reclaimed |
| Container lane | `checkHostGitWorkTree` refuses linked worktrees (`workspace_bootstrap.go:46-66`) | Phase 1 is worktree-lane only |

## 3. Target design

### 3.1 Concepts

- **Canonical repo (`R`)**: the git repo yaah was launched in. Owner of the work-unit inventory; source only for creating `W`.
- **Work unit (`W`)**: a registered linked worktree of `R`, at `<R>/.yaah/work-units/<id>`. Owns a root scope and a `RetainedRuntime`. All subagent proposals in the unit are cut from it.
- **Proposal worktree**: today's retained-lane worktree, now cut from `W` into `<W>/.yaah/goatherd-worktrees/<proposal-id>`.
- **Inventory**: persistent list of work units keyed by `(sourceRepo, directory)` with an ownership/strategy field, modeled on OpenCode's `worktree` DB table.

### 3.2 Nesting geometry

```
R = /path/to/repo                       (canonical; orchestrator cwd)
└─ .yaah/
   ├─ work-units.json                   (inventory, atomically written)
   └─ work-units/
      └─ wu-<slug>/                     W = root worktree (linked worktree of R)
         ├─ .git                        (file → shared common dir)
         └─ .yaah/
            └─ goatherd-worktrees/
               ├─ proposal-<ts>-<seq>/  subagent A
               └─ proposal-<ts>-<seq>/  subagent B
```

`W` must be **registered** before any proposal is cut from it. That single invariant gives ancestry tracking, safe adoption, and safe cleanup.

### 3.3 Invariants

1. No `os.Chdir`; the work-unit repo travels as data (`RetainedRuntime.RepoPath`, `RootScopeID`).
2. Root scope sandbox, `p.repoPath`, and proposal worktree source are all `W`.
3. Orchestrator cwd and tooling (`--workspace`, skills, AGENTS.md) remain rooted at `R`.
4. All stored paths are canonicalized with `cwdpath.Canonical` (`internal/cwdpath/cwdpath.go:22-40`).
5. Worktree roots are absolute (avoid `filepath.Abs` against process cwd).
6. Container lane refuses `W` explicitly with a clear error.

## 4. Data model and persistence

### 4.1 `WorkUnit` (new, `internal/dispatch/workunit.go`)

```go
type WorkUnit struct {
    ID           string    // "wu:<slug>"
    SourceRepo   string    // canonical R, realpath
    RootWorktree string    // W, realpath, registered
    RootScopeID  string    // "scope:wu:<id>"
    WorktreeRoot string    // W/.yaah/goatherd-worktrees, absolute
    Bootstrap    string    // optional setup command
    Strategy     string    // "git" (reserved for future)
    Status       string    // active | settled | archived
    CreatedAt    time.Time
}
```

### 4.2 Inventory

- File: `<R>/.yaah/work-units.json` (local, ignored, like proposals). Write via `internal/atomicfile`.
- Operations: `Create`, `Get`, `List`, `Refresh`, `Remove`.
- `List` is a pure file read; `Refresh` alone reconciles with `git worktree list --porcelain` (reuse `recovery.RegisteredWorktreePaths`, `recovery.go:364-381`) and prunes missing directories.
- Name collisions get `-2 … -10`, then fail (OpenCode precedent: `core/src/worktree.ts:217-224`).

### 4.3 Identity in durable state

Add `work_unit_id` and canonical `repo_path` to:

- `retainedProposalMeta` (`internal/dispatch/retained_proposal_meta.go:29-67`)
- `proposalMeta` (`internal/dispatch/git_delta.go:485-512`)
- Seal/settle trace facts (`retained.go:2382-2405`, `dispatch_container.go:438-457`, `git_delta.go:1238-1263`, `proposal_merge.go:182-203`)

This is what makes multi-work-unit recovery and Phase 2 cheap.

## 5. Work breakdown by milestone

### M0 — Configuration and CLI surface

**Files:** `internal/config/load.go`, `internal/config/validate.go`, `cmd/yaah/root.go:77-100`, `cmd/yaah/session_options.go:16-86`, `cmd/yaah/flag_scope.go:20-28`, `docs/configuration.md`, `README.md`.

- Add `agents.default.work_units.enabled` (default `false`) and `agents.default.work_units.root` (default `.yaah/work-units`, relative to canonical repo; absolute/`~/` allowed).
- Add persistent `-w/--work-unit[=name]` to create a work unit from the cwd repo, then start the session bound to it. Reject with `--resume`/`--session` initially.
- Validate: root must be absolute after expansion; must be inside or explicitly allowed relative to `R`; reject blank/non-string values.
- `sessionOptionsFromFlags` snapshots the flag; `agentFlagNames` classifies it.
- **Exit:** config parity test (`cmd/yaah/config_parity_test.go:48`) updated; flag parse tests; no behavior change when disabled.

### M1 — Work-unit inventory and root worktree creation

**Files:** new `internal/dispatch/workunit.go`, `internal/dispatch/workunit_test.go`, `internal/dispatch/retained.go:2520-2585, 2770-2854`, `internal/atomicfile`.

- Implement `WorkUnit` + inventory (`Create/Get/List/Refresh/Remove`) with atomic writes and canonicalization.
- Create `W` via `goatherdgit.NewWorktreeSandbox(R, W).Create(ctx, SandboxSpec{})`, reusing the retry-on-stale-registered logic at `retained.go:2542-2552`.
- Before creation, add **two** exclude entries to `R`'s `.git/info/exclude`: the work-unit parent (relative to `R`) and `<W-relative>/.yaah/goatherd-worktrees/` (relative to `W`, shared common dir). Reuse `ensureWorktreeRootExcluded`/`appendGitInfoExclude` (`retained.go:2795-2842`).
- Bootstrap command runs with cwd = `W` and `YAAH_WORKUNIT_BASE`/`YAAH_WORKUNIT_PATH` env (OpenCode precedent).
- **Exit:** tests cover create/list/refresh/prune, `-2` collision, dirty removal requiring force, nested source registered requirement, restore after missing directory.

### M2 — Root scope per work unit

**Files:** `internal/agent/runner/scope.go:57-102`, `internal/agent/supervision/{batch.go:173-185,reaper.go:424-438}`, `cmd/yaah/wiring_stages.go:1106-1203`.

- Add `CreateWorkUnitRootScope(mgr, workUnitID, W)` wrapping `CreateRootScope` with owner `wu:<id>`, producing `scope:wu:<id>`.
- Make the resume reattach lookup (`scope.go:83-88`) take the owner ID explicitly; session roots keep `scope:<sessionID>`.
- Teach supervision reaper/batch that work-unit roots are non-target and must be spared.
- Wire ordering: `buildWorkspace` → recovery → **create/attach work unit + root worktree + root scope** → `wireDispatchPosture` → `buildDelegateTool`.
- **Exit:** test that two work units in one process get distinct root scopes and distinct baselines (Phase 2 prep); resume reattaches the same work-unit scope.

### M3 — Retained runtime binding and dispatch

**Files:** `cmd/yaah/wiring_stages.go:1339-1415`, `internal/agent/runner/runner.go:129-137, 175-299`, `internal/jobs/output.go:26-106`, `internal/dispatch/api.go:66-101`.

- `DelegateToolOpts` gains a work-unit binding; `NewDelegateTool` builds `RetainedRuntime{RepoPath: W, WorktreeRoot: abs(W/.yaah/goatherd-worktrees), RootScopeID: scope:wu:<id>, Proposals: registry}`.
- Add `WorkUnitID` to `jobs.SubAgentParams` and `dispatch.DispatchRequest`, empty = session default. No tool-schema change in Phase 1; this is internal plumbing for Phase 2.
- Gate `retainedLane` on the work unit's root scope, not on cwd being a git repo.
- **Exit:** integration test that a proposal worktree lands under `W`, prompt cwd = `W` (`runner/subagent_prompt.go:57-70`), tool validator rooted at the nested worktree (`runner/registry.go:164-226`), and settlement writes into `W`.

### M4 — Nested cleanup, recovery, janitor

**Files:** `internal/agent/recovery/recovery.go:295-437`, `internal/janitor/{janitor.go:166-301,collector.go:114-287}`, `cmd/yaah/goatherd.go:203-253`.

- Rewrite `WorktreeOwnedBy` to resolve the common dir with `git -C <repo> rev-parse --path-format=absolute --git-common-dir` and compare via `os.SameFile` against the child's `gitdir:` parent, instead of `<repoPath>/.git`.
- In `scanWorktreePaths`, derive each fork's repo from the work-unit inventory by matching `RootWorktree` ancestry, not the session's single `trustedRepo`.
- Teach janitor to classify nested proposal worktrees and to verify against the work unit's repo; keep the "never auto-delete on startup" invariant (`recovery.go:7-10`).
- Add `forceRequired` semantics for dirty work-unit removal, mirroring OpenCode.
- **Exit:** crash-recovery test on a worktree cut from `W`; `goatherd prune` and `janitor run` both reclaim a settled nested worktree and refuse a live one.

### M5 — Settlement semantics and release

**Files:** `internal/dispatch/retained.go:2230-2423`, `internal/dispatch/proposal_merge.go:18-253`, `internal/dispatch/proposal.go:50-92`.

- Confirm `select`/`apply`/`discard` settle into `W`; verify against `W`'s root scope digest. No algorithm change needed if M2/M3 are correct.
- `proposal release` exports a patch from `<W>/.yaah/goatherd-worktrees/releases/...`; document that applying that patch to `R` is Phase 2.
- **Exit:** three-way apply test from a nested worktree; release patch test; digest recorded in trace fact includes `work_unit_id`.

### M6 — Docs, guardrails, rollout

**Files:** `docs/architecture.md:619-640`, `docs/sub-agents.md:303-360`, `docs/configuration.md:104-106,345-347,731-794`, `docs/goatherd-parity.md`, `AGENTS.md`.

- Document nesting geometry, `work_units` config, `-w`, container-lane refusal, and cleanup rules.
- Explicit error when `world: container` is selected with a work unit.
- Feature off by default; existing sessions unchanged.

## 6. Test plan

| Area | Cases |
|---|---|
| Inventory | create/list/refresh/prune; realpath canonicalization; collision suffixing; missing dir; foreign/cross-project source refused |
| Root worktree | nested from registered source succeeds; unregistered source refused; dirty removal needs `force`; bootstrap env/cwd |
| Root scope | `scope:wu:<id>` distinct scopes; resume reattach; supervision spares roots |
| Dispatch | worktree location under `W`; prompt cwd; path validator + jail rooted at nested worktree; `base_ref` resolved in `W` |
| Settlement | apply writes to `W`; digest from `W`; three-way merge from `W`; release patch |
| Recovery | adoption after crash in nested worktree; `WorktreeOwnedBy` with linked `.git` file; single `trustedRepo` no longer stamped |
| Janitor | reclaim settled nested worktree; refuse live/unsettled; refuse adopted |
| Config/CLI | parity test; flag parse; conflict with `--resume`/`--session`; disabled default |
| Negative | non-git cwd unchanged behavior; container lane clear refusal; relative worktree root rejected |

## 7. Risks and mitigations

| Risk | Mitigation |
|---|---|
| Root-scope assumptions in supervision/reaper keyed by session ID | Explicit owner ID parameter; tests for both root kinds |
| `CleanPreserveUntracked` sweeping nested worktrees | Add both info/exclude entries before creation; test `git status` in `R` and `W` |
| File-based inventory concurrency (ACP multi-session) | Phase 1 single work unit per session; atomic writes; document; Phase 2 adds locking |
| Deep paths / symlinks / Windows | Canonicalize all paths; keep roots absolute; cross-platform path tests |
| `info/exclude` is repo-wide | Accept in Phase 1; document as known side effect |
| Container sessions | Explicit refusal; no silent degradation |
| Instruction discovery stops at nearest `.git` | Orchestrator stays at `R`; subagents see `W` — intended |

## 8. Phase 2 enabling work (built in now, not implemented now)

- Inventory keyed by `(sourceRepo, directory)` → multiple work units per process.
- `work_unit_id` in metadata and facts → recovery/janitor can disambiguate.
- No chdir + directory-as-data → per-session work-unit selection is a lookup, not a wiring rewrite.
- `WorkUnitID` on `SubAgentParams` → eventual `delegate` tool argument or context binding.
- Deferred: work-unit→canonical-repo apply-back. Downward discovery and named repos are Phase 2B (`internal/dispatch/repores.go`).

## 9. Effort estimate (one engineer)

| Milestone | Rough size |
|---|---|
| M0 config/CLI | 0.5–1 day |
| M1 inventory + root worktree | 1.5–2 days |
| M2 root scope | 1–1.5 days |
| M3 runtime/dispatch | 1–1.5 days |
| M4 recovery/janitor | 2–3 days |
| M5 settlement/release | 0.5–1 day |
| M6 docs + full test pass | 1–2 days |

**Total: roughly 7–11 working days**, with M4 the main risk area. Minimum viable slice is M0–M3 + the `WorktreeOwnedBy` part of M4; M5/M6 can follow.

## 10. Decisions still needed

1. **Resolved:** the root worktree directory is `<slug>` (auto-generated as `wu-<timestamp>`), the work-unit ID is `wu:<slug>`, and the root scope ID is `scope:wu:<slug>`.
2. Inventory format: JSON vs YAML in `.yaah/work-units.json` (yaah uses YAML for config, JSON for catalog).
3. `-w` semantics: create a new session (OpenCode style) vs rebind the current one.
4. Whether `work_units.enabled` defaults on when cwd is a git repo (recommendation: **off** for Phase 1).
5. Whether apply-back to `R` is Phase 1.5 or Phase 2 (recommendation: Phase 2).
