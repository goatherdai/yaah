# Architecture Review — yaah (2026-12-28)

> **Scope:** production Go code in `cmd/`, `internal/`, and `desktop/`
> (module `github.com/goatherdai/yaah` at `be15cca1`). Markdown docs were
> deliberately **not** used as input; every judgement below is drawn from the
> code, the import graph, and CI configuration.
>
> **Standard of judgement:** widely accepted architecture principles —
> SOLID (especially SRP, OCP, DIP), cohesion/coupling, acyclic and
> stable-dependency layering, Ports & Adapters / Clean Architecture,
> the Composition Root pattern, idiomatic Go interface design
> ("accept interfaces, return structs", small consumer-side interfaces),
> explicit dependencies over ambient state, context hygiene, concurrency
> safety, and testability.

---

## Table of contents

1. [Executive summary](#1-executive-summary)
2. [Method](#2-method)
3. [System overview](#3-system-overview)
4. [Scorecard](#4-scorecard)
5. [Strengths](#5-strengths)
6. [Findings](#6-findings)
   - [F1. The engine's application service lives in the composition root](#f1-the-engines-application-service-lives-in-the-composition-root)
   - [F2. God objects at the centre of the system](#f2-god-objects-at-the-centre-of-the-system)
   - [F3. `context.Context` as hidden dependency injection and return channel](#f3-contextcontext-as-hidden-dependency-injection-and-return-channel)
   - [F4. Tool metadata scattered across name tables](#f4-tool-metadata-scattered-across-name-tables)
   - [F5. Command gating is not uniform across command-executing tools](#f5-command-gating-is-not-uniform-across-command-executing-tools)
   - [F6. Process-global role registry leaks across sessions](#f6-process-global-role-registry-leaks-across-sessions)
   - [F7. Layering inversions](#f7-layering-inversions)
   - [F8. Persistence boundaries and integrity](#f8-persistence-boundaries-and-integrity)
   - [F9. Concurrency verification gap](#f9-concurrency-verification-gap)
   - [F10. Long functions on core paths](#f10-long-functions-on-core-paths)
   - [F11. Package organisation of `internal/tools` and `internal/dispatch`](#f11-package-organisation-of-internaltools-and-internaldispatch)
   - [F12. Desktop module boundary](#f12-desktop-module-boundary)
   - [F13. Minor findings](#f13-minor-findings)
7. [Target architecture](#7-target-architecture)
8. [Prioritised roadmap](#8-prioritised-roadmap)
9. [Appendix A — Metrics](#appendix-a--metrics)
10. [Appendix B — Import graph observations](#appendix-b--import-graph-observations)
11. [Appendix C — Verification status](#appendix-c--verification-status)

---

## 1. Executive summary

yaah is a large (~200k production LOC, ~210k test LOC, 114 Go packages)
AI coding-agent harness with multiple front-ends (TUI, ACP JSON-RPC server,
web, REPL, one-shot, desktop) over a shared agent engine, a tool/sandbox
layer, a sub-agent dispatch system, a durable workflow engine, and SQLite
persistence.

**At the code-craft level the project is above average for its size.**
Interfaces are small and consumer-side, constructors return concrete types,
there is almost no ambient global state, errors are wrapped and classified
properly, the workflow engine is a textbook hexagonal core, the test-to-code
ratio is roughly 1:1, and CI enforces `gofmt`, `go vet`, and `staticcheck`.

**The architectural debt is predominantly about placement and accretion,
not quality of individual units.** Five themes dominate:

1. **The real application service (`agentSession`) lives in `package main`**,
   so the "one engine, many views" model is realised as three different
   ports to the same engine and a composition root that contains domain logic.
2. **A small number of god objects** (`agent.Loop`, `agentSession`,
   `memory.DB`, `tui.App`, `loopInfraStage`) have absorbed responsibilities
   as features accreted.
3. **Implicit contracts**: `context.Context` values carry dependencies and
   out-pointers; tool metadata is spread across a dozen name-keyed tables;
   a process-global role registry is read deep inside the core.
4. **Dependency direction violations** that drag heavy subsystems into leaf
   layers (storage → observability → providers → config → permissions).
5. **Verification gaps** around concurrency (no `-race` in CI) and
   cross-process file state, plus one non-uniform security gate
   (`watch`/`wait_for` commands bypass the shell command policy).

None of these is a crisis. All are tractable, and the codebase already
contains the pattern to follow: `internal/workflow` demonstrates exactly the
ports-and-adapters discipline that the agent core and composition root lack.

---

## 2. Method

- Built the internal import graph with `go list` and examined dependency
  direction and fan-in/fan-out.
- Measured file sizes, function lengths (AST walk over all non-test files),
  `init()` usage, `panic` sites, `os.Exit`, `os.Getenv`, package-level
  mutable state, `context.Background()` usage, mutex and goroutine density.
- Ran `go vet ./...` (clean) and inspected `.github/workflows/ci.yml`.
- Four focused deep-dives, each reading the key files of one subsystem:
  1. agent core + providers + supervision
  2. tools, dispatch, jobs/wake, and the security packages
  3. composition root (`cmd/yaah`) and views (TUI, ACP, control, desktop)
  4. workflow engine, persistence, config, observability, shared utilities
- The highest-impact claims were then re-verified by direct reading
  (see [Appendix C](#appendix-c--verification-status)).

---

## 3. System overview

### 3.1 Logical layers (as implemented)

```
┌──────────────────────────────────────────────────────────────────────┐
│ Entry / composition root                                             │
│   main.go → cmd/yaah  (cobra commands, wiring, *agentSession*, web)  │
├──────────────────────────────────────────────────────────────────────┤
│ Views                                                                │
│   internal/tui   internal/acp   internal/repl   (web in cmd/yaah)    │
│   desktop/ (separate module, talks ACP + reads state.db directly)    │
├──────────────────────────────────────────────────────────────────────┤
│ Engine                                                               │
│   internal/agent (Loop, ContextManager, persister, dispatch)         │
│   agent/{llm,pipeline,context,events,supervision,subagent,runner}    │
│   internal/providers   internal/dispatch   internal/jobs  wake       │
│   internal/workflow/{spec,ir,validate,registry,exec,host,replay,...} │
├──────────────────────────────────────────────────────────────────────┤
│ Capabilities / policy                                                │
│   internal/tools (+substrate)  toolcontract  permissions             │
│   permissionplan  effectpolicy  commandgate  jail  process  mcp      │
├──────────────────────────────────────────────────────────────────────┤
│ Infrastructure                                                       │
│   internal/memory (SQLite)  tracestore  retention  janitor  residue  │
│   config  observability (OTel)  atomicfile  jsonrpc                  │
├──────────────────────────────────────────────────────────────────────┤
│ Shared vocabulary / leaves                                           │
│   types  supervisionapi  conflictapi  textclip  jsonobject  cwdpath  │
└──────────────────────────────────────────────────────────────────────┘
External: goatherd-kernel, goatherd-runtime (+sandbox backends), yate
```

### 3.2 Size distribution (production LOC, top packages)

| Package | Prod LOC | Test LOC | Files |
|---|---:|---:|---:|
| `internal/agent` (all) | 31,689 | 49,378 | 122 |
| `internal/tools` (all) | 29,034 | 35,101 | 102 |
| `internal/workflow` (all) | 25,659 | 19,435 | 80 |
| `cmd/yaah` | 21,875 | 21,168 | 80 |
| `internal/dispatch` | 14,838 | 18,307 | 49 |
| `internal/tui` (all) | 12,761 | 21,660 | 66 |
| `internal/acp` | 8,018 | 9,347 | 23 |
| `internal/memory` | 6,395 | 6,996 | 26 |
| `desktop/services` | 4,432 | 4,627 | 22 |
| `internal/config` | 3,759 | 4,445 | 18 |
| `internal/providers` | 3,466 | 5,578 | 13 |

The fact that `cmd/yaah` is the **fourth-largest** body of production code
in the repository is itself an architectural signal (see F1).

---

## 4. Scorecard

| Area | Grade | Summary |
|---|:---:|---|
| Workflow engine | **A** | Pure core, single `exec.Runtime` port, deterministic replay, injectable clock. |
| Provider abstraction | **A−** | One-method `llm.Provider`; optional capabilities via small interfaces; minor leaks. |
| Error handling | **A−** | Pervasive `%w`, `errors.Is/As`; string matching contained in `errorclassify`. |
| Global state / init hygiene | **A−** | 20 `init()` (18 cobra), 4 panics, no `os.Exit` in `internal/`. Two notable globals (F6). |
| Tool contract | **B+** | 4-method contract in a leaf package; explicit per-tool deps. Metadata scattered (F4). |
| Test investment | **B+** | ~1:1 ratio, cheap fakes. But no race detector; `cmd` tested only in-package. |
| Security layering | **B** | Pure policy leaf, single authorisation point; non-uniform command gating (F5), duplicated classifier. |
| Concurrency | **B−** | Generally disciplined; a likely race and no `-race` in CI (F9). |
| Persistence | **C+** | Sound SQLite config; god repository, schema leakage, no ctx, hand-rolled migrations (F8). |
| Layering / dependency direction | **C+** | Several inversions; only two edges enforced by tests (F7). |
| Agent core structure | **C+** | Clean edge ports, but `Loop` is a god object with a setter-driven lifecycle (F2). |
| Composition root / engine–view boundary | **C** | Engine facade lives in `main`; three ports to one engine; stage split cosmetic (F1). |

---

## 5. Strengths

These are genuine and should be preserved — and used as templates.

### 5.1 Hexagonal workflow core
`internal/workflow` flows strictly one way: `spec` (no internal imports) →
`ir` → `validate` → `registry`; `exec` imports only `ir`, `assert`, `trace`,
`jsonobject`. `exec` and `replay` contain no `os`, no `time.Now()`, no
`math/rand`, no goroutines and no `sync`. All side effects go through one
port, `exec.Runtime` (`internal/workflow/exec/runtime.go:86-150`:
Start/Completed/Block/Settle/Cancel/Backoff/Now/Call), designed as
start/poll so a single goroutine owns state and commits in canonical order
(`exec/run.go:183-185`). `replay` is simply another `Runtime` built from a
checkpoint that refuses unrecorded answers. The persistence port
`exec.Store` is declared consumer-side (`exec/persist.go:175`) and adapted by
`workflow/store`. This is Clean Architecture done properly.

### 5.2 Idiomatic, minimal interfaces
- `llm.Provider` — 1 method (`agent/llm/types.go:10`); `StreamProvider`
  adds `SendStream`; optional capabilities (`OutputBudgetProvider`,
  `credentialKeyer`) are discovered by type assertion.
- `agent.View` — 1 method (`agent/view.go:12`), fed through a pubsub broker.
- `agent.ToolRegistry` — 4 methods (`agent/toolports.go:19`).
- `toolcontract.Tool` — 4 methods in a leaf package
  (`internal/toolcontract/contract.go:18`), with optional
  `DangerClassifier`, `CommandAssessor`, `WorkspaceSetter`.
- `pipeline.Middleware` — 4 hooks; `Step` protects invariants behind
  unexported fields.
- Constructors return concrete structs (`NewAnthropicClient`,
  `NewOpenAIClient`).

### 5.3 Low ambient state
20 `init()` functions, 18 of which are idiomatic cobra registration in
`cmd/yaah`; the other fills a static schema map. 4 production `panic`
sites, all programmer-invariant checks. No `os.Exit` in `internal/`; the
one outside `main.go` is injected as a parameter (`cmd/yaah/session.go:802`).
Only 24 `os.Getenv` reads in `internal/`. `config.Load()` is invoked only at
the composition root (and `doctor`).

### 5.4 Error discipline
467 `%w` wraps and 86 `errors.Is/As` sites in the tools/dispatch/security
scope alone. Error string matching is confined to
`agent/errorclassify` — a justified containment given heterogeneous LLM
provider error formats — and typed status codes are checked first
(`classify.go:58`).

### 5.5 Policy separated from mechanism
`effectpolicy` is a pure, stdlib-only leaf with explicit soundness rules;
`permissionplan` compiles to it and fails closed; `jail` merely selects a
backend. Authorisation converges on `agent.Loop.Authorize`
(`internal/agent/authorize.go:31`), which combines posture and ruleset via
`Stricter`, and `admitTool` re-applies it per loop so sub-agents cannot
skip it. `bash` re-assesses at the tool boundary even after approval and
requires a call-bound grant (`tools/bash.go:81-92`).

### 5.6 Resource safety and fail-closed defaults
Partially-built sessions are closed on every error path
(`cmd/yaah/wiring.go:163-230`). The tool registry refuses to enter an
isolated workspace while unmigrated host-only tools remain
(`tools/tools.go:587-616`).

### 5.7 UI threading discipline
All TUI mutations funnel through a single serialised queue
(`internal/tui/event_queue.go:31-45`) with bounded fallback goroutines.
`transcript.Model` (`mutate.go`, `window.go`, `row_lookup.go`) has no tview
dependency; only painter/layout/wrap touch the widget toolkit — a real
model/view split.

### 5.8 Single construction path for sessions
Every view builds its session through `newAgentSessionWithOptions`
(TUI `tui.go:255`, web `web.go:259`, REPL `repl_loop.go:79`, one-shot
`root_cmd.go:89`, ACP `acp_cmd.go:150`). Assembly is not duplicated.

### 5.9 Sound SQLite configuration
WAL, `busy_timeout`, `foreign_keys`, `_txlock=immediate` per pooled
connection (`memory/schema.go:313-320`); a newer-schema guard
(`migrate.go:36-40`); repairs commit atomically with the version bump.

### 5.10 An architecture fitness test exists
`internal/parity/import_boundary_test.go` asserts that `internal/tools`
does not import the agent family and that the loop/pipeline do not import
`internal/tools`. The mechanism is right; its coverage is narrow (F7).

---

## 6. Findings

Severity scale: **High** — structural issue with broad impact on change
cost, correctness or safety; **Medium** — localised structural issue or
latent defect; **Low** — hygiene.

---

### F1. The engine's application service lives in the composition root

**Severity:** High
**Principles:** Composition Root (wiring only), SRP, DIP, Ports & Adapters

#### Evidence
- `agentSession` — ~90 fields and ~99 methods across ~15 files in
  `cmd/yaah` (`session.go:144-1838`, `build_loop.go`, `mode.go`,
  `persona.go`, `provider_resolve.go`, …). It owns the run gate,
  steer/follow-up queues, wake turns, usage accounting, model/persona/mode
  switching, and control bridges. It is the engine's application service.
- Because it lives in `package main`, **no internal package can depend on
  it.** Consequently three separate engine ports exist:
  1. `yaah.Session` (`cmd/yaah/session.go:69`) — documented as the port
     "any driver should depend on", but only the web view uses it
     (`web.go:116`); TUI and REPL use the concrete `*agentSession`.
  2. `acp.Session` (`internal/acp/server.go:58`) — 27 methods, plus ~13
     optional-capability type assertions (`acp/commands.go:10-38`,
     `prompt.go:569`, `builtin_commands.go:130,145`).
  3. TUI `DriverHooks` callbacks.
- `wiring_stages.go` (2,316 lines) consists of 40+ functions that all
  mutate one shared ~45-field `loopInfraStage` struct
  (`wiring_stages.go:808-890`), e.g. `buildGoatherdInfra(st, cfg, opts, ws, tr)`
  at `:1346` (240 lines). Stage ordering is **temporal coupling** rather than
  data flow; the compiler cannot tell you that stage N needs stage M's output.
- Domain logic resides in `main`:
  - work-unit recovery inventory merge with conflict checks (`:1147-1185`)
  - reversible-dispatch policy predicates (`:1879-1918`)
  - ~220 lines of sub-agent tool registration (`:2063-2283`)
  - `workflow_analysis.go` (499), `trace_conflicts.go` (335),
    `provider_resolve.go` (545), `model_catalog.go`, `orchestrator_belt.go`
- A complete web view — HTTP server, auth, SSE view, modal answer map
  (`web.go` + `web_view.go`, 1,537 lines) — sits in `cmd/yaah`, while the
  TUI and ACP views have their own packages.

#### Impact
- Views cannot share a single engine contract, so every new capability
  must be threaded through up to three ports, and ACP accumulates type
  assertions for optional behaviour.
- Domain logic in `main` is testable only from inside `package yaah`; it
  cannot be reused (e.g. by desktop or an SDK).
- The stage split reduces file size but not coupling; refactors remain
  risky because dependencies are implicit.

#### Recommendation
1. Create `internal/engine` (or `internal/session`) and move `agentSession`
   and its methods there. Expose one `Session` interface, plus narrowly
   scoped capability interfaces (e.g. `Steerable`, `ModeSwitcher`,
   `PersonaSwitcher`) that views compose.
2. Re-express wiring stages as pure functions returning typed results:
   `infra, err := buildInfra(cfg, opts)`; `tools := buildTools(infra, …)`.
   Delete `loopInfraStage`.
3. Move policy and recovery logic (work units, dispatch posture, sub-agent
   tool registration, workflow analysis) into their owning internal packages.
4. Move the web view into `internal/web`.

---

### F2. God objects at the centre of the system

**Severity:** High
**Principles:** SRP, cohesion, Interface Segregation, immutability of assembled objects

#### Evidence

| Type | Size | Location | Notes |
|---|---|---|---|
| `agent.Loop` | ~43 fields, 83 methods / 18 files; `LoopConfig` ~61 fields; `LoopState` 24 | `internal/agent/types.go:93-224` | 3 construction paths; exported fields mutated post-construction |
| `agentSession` | ~90 fields, ~99 methods | `cmd/yaah/session.go` | see F1 |
| `memory.DB` | 128 methods | `internal/memory` | sessions, messages, memory, todos, jobs, watches, skills, saved permissions, trace owners, transcript archive, workflow checkpoints, *plus* in-process llama.cpp embedder (`gguf.go`) |
| `tui.App` | ~106 fields, 174 methods | `internal/tui` | widgets + view state |
| `loopInfraStage` | ~45 fields | `cmd/yaah/wiring_stages.go:808-890` | shared mutable wiring bag |
| `dispatch.RetainedRuntime` | 30 fields, passed by value | `internal/dispatch/retained_types.go:15-125` | test seam `sealOutput` in prod struct; `config.*` types leak in |
| `taskRunnerOpts` / `DelegateToolOpts` | ~40 / ~50 fields | `agent/runner`, `tools/delegate.go` | parameter bags |

`agent.Loop` specifics:
- Three ways to build: `NewLoop` with ~30 `With*` options
  (`agent/options.go:20`), `LoopBuilder` (`agent/builder.go:24`), and struct
  literals (`agent/subagent_loop.go:214`). Callers then mutate exported
  fields (`cmd/yaah/build_loop.go:72,106,108`; `runner/dispatch_run.go:136`).
- `applyDefaults` (`agent/lifecycle_init.go:107-279`, 172 lines) re-patches
  nil collaborators (`CtxMgr`, `LLM`, broker, persister) **on every `Run()`**;
  `ctxMgr()` (`lifecycle_init.go:47`) duplicates part of this lazily.
- A vendor model is hard-coded as the engine default:
  `l.Config.Model = "deepseek-v4-pro"` (`lifecycle_init.go:144`).
- `memory/repository.go:5-66` defines Session/Message/Memory/Todo repository
  interfaces that **nothing references**; all consumers take `*memory.DB`.

#### Impact
High change amplification and merge contention; difficult reasoning about
object state (is the Loop "built" or not?); per-Run reconciliation is the
direct cause of the broker race in F9; consumers of `memory.DB` are
coupled to the entire persistence surface; producer-side interfaces that
nobody uses give the illusion of seams without the benefit.

#### Recommendation
1. **Loop:** split into an immutable assembly (constructed once by a single
   constructor that validates required collaborators) and a per-run
   `run` struct created inside `Run()`. Remove exported mutable fields,
   remove `applyDefaults`, and remove the vendor default model (require it,
   or source it from config).
2. **memory.DB:** split into per-aggregate stores (`SessionStore`,
   `MemoryStore`, `JobStore`, `WorkflowRunStore`, …) sharing a `*sql.DB`.
   Move the GGUF embedder into its own package behind the existing
   `Embedder` interface. Delete the unused producer-side interfaces; let
   consumers declare narrow ones (as `sessions` and `exec.Store` already do).
3. **TUI App:** extract a view-state/presenter struct with no tview
   dependency, following the `transcript.Model` precedent.
4. Replace parameter bags with grouped, purpose-named collaborators.

---

### F3. `context.Context` as hidden dependency injection and return channel

**Severity:** High
**Principles:** Go `context` guidance (request-scoped values only), explicit dependencies, type safety

#### Evidence
- `internal/jobs/context.go:39-519` defines ~18–20 `context.WithValue`
  helpers carrying model/world writers, usage pointers, transcript
  out-pointers, heartbeat channels, denial and confinement pointers, and
  the approval function itself (`WithSubAgentApprove`, `:426`).
- `toolDispatch.setupSubAgent` (`internal/agent/agent_dispatch.go:510-553`)
  injects out-pointers — `WithSubAgentModelPtr(&d.subAgentModel)`,
  `WithSubAgentWorldPtr`, `WithSubAgentUsage(&d.subUsage)` — and observers.
  The child writes results back through pointers retrieved from `ctx`.
- `jobs.TaskRunner` is declared as `func(ctx, prompt, params) (string, error)`
  (`jobs/types.go:12`), but its real inputs and outputs travel via `ctx`.
- Approval/grant state also travels in `ctx` (`toolcontract/grant.go:22-64`).

#### Impact
The parent↔runner contract is invisible to the type checker and to
readers. Any code that re-roots a context (e.g. `context.Background()` for
detached work, `context.WithoutCancel`) silently drops dependencies,
including the approval function. Data ownership of the out-pointers is
implicit, which complicates concurrency reasoning.

#### Recommendation
Introduce an explicit type, e.g.

```go
type SubAgentRun struct {
    Approve   ApproveFunc
    Observer  DispatchObserver // OnModel, OnWorld, OnUsage, OnHeartbeat, OnTranscript
    Confine   Confinement
}
type TaskRunner func(ctx context.Context, run SubAgentRun, prompt string, p Params) (Result, error)
```

Keep `ctx` for cancellation, deadlines, and tracing only. Grants can remain
in `ctx` only if they are genuinely request-scoped and read-only.

---

### F4. Tool metadata scattered across name tables

**Severity:** High
**Principles:** Open/Closed, Single Source of Truth, fail-safe defaults

#### Evidence
Adding or changing a tool can require touching:
- `leafTools` (`internal/tools/tools.go:219-224`) **or** registration in
  `cmd/yaah/wiring_stages.go` (~25 `Register` calls), and separately
  `agent/runner/registry.go` for sub-agents (memory tools registered in both)
- `internal/tools/capability.go` (effects / danger policy)
- `prompts/tools/<name>.md`
- `permissions.MutatingFileTools`, `resourceKeys`, `shellTools`
  (`internal/permissions/permissions.go:336-375`)
- `agent.readOnlyToolNames`, `agent.alwaysDangerous`
- `hostNetworkLeafTools`, `toolFamilies`

Tests assert these tables agree — a compensating control rather than a
design. A missing danger classification **fails open**:
`internal/agent/agent_safety.go:97` evaluates `ok && dc.IsDangerous(...)`.

#### Impact
Change amplification; drift risk between tables (see F5 for a concrete
instance of drift in the shell classifier); a new tool that forgets one
table can be under-gated.

#### Recommendation
Put metadata on the tool:

```go
type Describer interface {
    Describe() Capability // Effects, DangerPolicy, ReadOnly, MutatesFiles,
                          // HostNetwork, Family, ResourceExtractor
}
```

Derive every table from registered tools at startup. Treat a tool with no
declared capability as **dangerous**. Let `permissions.ResourceFor` ask the
tool for its resource instead of consulting a name map.

---

### F5. Command gating is not uniform across command-executing tools

**Severity:** Medium-High (security-relevant)
**Principles:** Complete mediation / single choke point, defence in depth, DRY

#### Evidence
- `watch` and `wait_for` command predicates execute via
  `ws.Exec(ctx, shellCommand(ws, command))` in
  `internal/tools/wake_deps.go:28-33` **without** `assessShellCommand`.
  Neither tool implements `CommandAssessor` (contrast
  `background_process.go:50-75,140,210`, which does).
- `permissions.ResourceFor` extracts a command resource only for
  `shellTools = {bash, powershell}` (`permissions/permissions.go:336,357`),
  so user rules such as `bash: {"git push*": deny}` never see a watch
  command.
- `capability.go:133-134` labels both tools `EffectRead` although they can
  execute arbitrary commands.
- **Mitigation present:** both tools' `IsDangerous` returns true for
  command-sourced predicates (`watch.go:62-71`, `wait_for.go:60-80`,
  including handle-only resumes), so in ask mode the user is prompted at arm
  time. The gap is that the command deny-list and per-command user rules do
  not apply, and under `approval: allow` nothing inspects the command.
- Shell classification is duplicated: `internal/tools/shellgate.go`
  (1,481 lines, largely policy) wraps a "legacy" structural classifier
  around `internal/commandgate`'s AST analyser, and the tables have drifted
  — `wrapperVerbs` includes `su` in `tools/shellgate.go:144` but not in
  `commandgate/patterns.go:17`; `powerVerbs` is defined in both.

#### Impact
A command policy that a user believes is global is actually bash-specific.
Two classifiers with divergent tables invite inconsistent verdicts.

#### Recommendation
1. Make every command-executing surface (`bash`, `powershell`,
   `background_process`, `watch`, `wait_for`, any future one) implement
   `CommandAssessor`, and have the loop require it for tools whose
   capability declares `ExecutesCommands`.
2. Let permission resources come from the tool (F4) so command rules apply
   uniformly.
3. Move all shell policy into `commandgate`; `tools` should only call it.
   Delete the legacy tables.
4. Correct the `EffectRead` labels.

---

### F6. Process-global role registry leaks across sessions

**Severity:** Medium-High
**Principles:** Explicit dependencies, tenant isolation, DIP

#### Evidence
- `internal/agent/subagent/role.go:71` —
  `var defaultRoleReg atomic.Pointer[RoleRegistry]`, installed via
  `SetDefaultRoleRegistry` from the CLI.
- `cmd/yaah/wiring.go:60-104` — `rebuildDefaultRoleRegistry(cwd)`
  **accumulates** every session's rolefile directories into a package-level
  slice and rebuilds the global registry as their union (the comment states
  this is intentional for multi-session ACP).
- The global is read implicitly from the agent core
  (`agent_tools.go:90`), runner (`budget.go:33`, `subagent_prompt.go:116`,
  `task_runner.go:48`), dispatch, toolfmt, ACP (`acp/prompt.go:131`,
  `config_options.go:262`) and desktop (`config_editor.go:191`).
- Other globals of note: `providers.defaultInflight` (`inflight.go:36`),
  `providerhealth.shared` (keyed by path — reasonable), test-mutable
  `declareAppendTimeout` (`pipeline/trace.go:190`), `ssrfGuardEnabled`
  (`tools/urlguard.go:15`, toggled off by tests).

#### Impact
In a multi-session ACP server, project A's custom roles/personas become
visible to and resolvable by project B. Hidden global reads make the core
non-reentrant and tests order-dependent (blocks `t.Parallel`).

#### Recommendation
Pass a `*RoleRegistry` through `SessionOptions` → loop config → runner →
dispatch. Delete `SetDefaultRoleRegistry`. Inject the inflight registry and
the SSRF guard as collaborators.

---

### F7. Layering inversions

**Severity:** Medium
**Principles:** Stable Dependencies Principle, Acyclic Dependencies, leaf packages stay leaves

#### Evidence
| Edge | Reason | Cost |
|---|---|---|
| `observability → providers` | only for `providers.StreamChunk`, an alias of `types.StreamChunk` (`observability/provider.go:9,18`; `providers/stream.go:22`) | `memory` transitively depends on 14 internal packages (providers → config → permissions → budget → tracestore); `workflow/store` on 21. Storage depends on the LLM layer. |
| `memory → observability` | a single metric call (`memory/embedlog.go:141`) | as above |
| `config → agent/budget, permissions, tracestore` | config types reference domain types | config is not a leaf; anything needing a path helper pulls in policy |
| `workflow/discover → config` | only `config.HomeDir()` (`discover.go:43`) | pulls permissions/budget/tracestore |
| `control → tools` | only `QuestionEntry` / `QuestionOption` DTOs | every view transitively depends on the tool layer (config, memory/SQLite, dispatch, goatherd-runtime) |
| `acp.Session.ToolReg() *tools.Registry` (`acp/server.go:149`) | ACP and cmd overwrite the question tool's `Handler` (`acp/session_lifecycle.go:1240-1252`; `cmd/yaah/control_driver.go:88`) | a view mutates adapter internals instead of using a port |
| `agent/pipeline → config` | default constants (`pipeline/config.go:267,270`) | engine depends on config shape |
| `agent/pipeline` hosts `InitGoatherdInfrastructure` | mkdir/chmod/open store (`pipeline/scope_init.go:153`) | infrastructure in the engine |
| `agent → providers` | only `WithSessionID` (`lifecycle_init.go:221`) | core depends on adapters |
| `agent/runner` under `agent/` | imports agent, dispatch, tools, jail, coop, config | a composition adapter nested inside the core namespace |
| Core does terminal I/O | `SessionPersister` writes errors to `os.Stderr` at 8 sites (`agent/persist.go:138-407`); approval fallback reads `os.Stdin` (`agent_safety.go:128-141`) | swallowed errors; corrupts TUI output; untestable |

Only two edges are guarded by `internal/parity/import_boundary_test.go`.

#### Recommendation
1. Point `observability` at `types.StreamChunk`; move `InstrumentedProvider`
   into `providers/instrumented`. Give `memory` a metrics callback.
2. Move home/DB path resolution into a dependency-free package
   (e.g. `internal/yaahhome`) used by config, memory, discover, desktop.
3. Make config a leaf: define its own DTOs and convert at the root, or move
   the referenced types into leaf vocabulary packages.
4. Move question DTOs into `control` (or `types`). Replace `ToolReg()` with
   `SetQuestionHandler` / `SetApprovalHandler` ports.
5. Move `InitGoatherdInfrastructure` out of `pipeline`; relocate
   `agent/runner` to a non-core package (e.g. `internal/engine/runner`).
6. Replace stderr writes in the core with returned errors or events;
   move the stdin approval fallback to cmd.
7. Extend the import-boundary test into a full layer matrix (§7).

---

### F8. Persistence boundaries and integrity

**Severity:** Medium
**Principles:** Repository pattern, encapsulated schema, context propagation, versioned migrations

#### Evidence
- **Schema leakage:** `desktop/services/stored_sessions.go:55,77-112` and
  `desktop/services/traces.go:57` open `state.db` with raw `sql.Open` and
  hard-coded SQL against `sessions`/`messages`. `DefaultStateDBPath`
  (`stored_sessions.go:35-45`) re-implements `memory.DefaultPath` and ignores
  `YAAH_HOME`. `memory/trace_owner_repo.go:85` opens a second connection.
- **Path resolution in three places:** `config/config.go:21`,
  `config/home.go:12`, `memory/schema.go:322`. `HomeDir` and `DefaultPath`
  swallow `os.UserHomeDir` errors, risking a relative `.yaah`.
- **No context at the repository boundary:** `exec.Store.SaveCheckpoint`
  accepts `ctx`, but `memory.SaveWorkflowCheckpoint` does not and uses
  `context.Background()` (`memory/workflow_run_repo.go:175`); 12
  `context.Background()` calls across 10 memory files.
- **Hand-rolled hybrid migrations:** `DB.migrate`
  (`memory/migrate.go:11-612`, 598 lines) mixes `CREATE IF NOT EXISTS`, 36
  `ensureColumn` ALTERs outside the versioned transaction, and version-gated
  repairs.
- **Cross-process file state is unguarded:** the residue ledger
  (`residue/residue.go:105`) and work-unit inventory
  (`dispatch/workunit.go:52`, comment: "Cross-process locking is Phase 2")
  rely on in-process mutexes for read-modify-write of shared files.
- **Ownership inversion:** `workflow/store.Close()` closes a DB it did not
  open (`store/store.go:61`).
- **Wide positional signatures:** `EndSession` / `UpdateSessionUsage` take
  9–11 positional ints (`memory/repository.go:10-11`).

#### Impact
Any schema change can silently break desktop. Cancellation and deadlines
never reach SQL. Migration outcome depends on execution order rather than a
declared sequence. Concurrent yaah processes on one repository can lose
ledger/inventory entries (documented as failing safe, but still lossy).

#### Recommendation
1. Single path package (F7.2); desktop obtains data through ACP extension
   methods or an exported read-model package — never raw SQL.
2. Add `ctx context.Context` as the first parameter of every repository
   method.
3. Replace `migrate` with an ordered slice of `{version, up func(tx)}`
   steps, each in its own transaction, with the version bump inside it.
4. Add advisory locking (`flock` / `LockFileEx`) for shared file state if
   multiple processes per repo are supported.
5. Replace positional usage ints with a `Usage` struct.
6. The opener of a resource closes it.

---

### F9. Concurrency verification gap

**Severity:** Medium
**Principles:** Verify what you rely on; explicit synchronisation; goroutine ownership

#### Evidence
- **CI does not run the race detector.** `.github/workflows/ci.yml:50` runs
  `go test -shuffle=on ./...`. The codebase has ~158 mutex declarations and
  ~44 `go func` sites across agent loop, event broker, supervision, jobs,
  wake, dispatch and ACP.
- **Likely race on `l.broker`:** `Loop.Run` calls `wireBackgroundHooks()`
  (`agent/loop.go:328`) **before** `applyDefaults()` (`:342`), which may
  reassign `l.broker` (`lifecycle_init.go:174-178`) when a reused loop's
  broker was closed. Hook closures read `l.broker` from background-job
  goroutines (`loop.go:631,642`) without a happens-before edge; `hookMu`
  in `jobs/manager.go:325` does not order the later write. `brokerClosed` is
  documented as "unsynchronized BY DESIGN" (`agent/types.go:105`).
  Related: `applyDefaults` writes `l.CtxMgr` without `ctxMgrMu`, which
  `ctxMgr()` takes.
- **Hook discipline in `jobs.BackgroundJobs`:** `OnStart/OnEnd/...` are
  exported fields documented as guarded by `hookMu`, so direct assignment
  bypasses the lock; `Deliver`, `OnUsage`, `OnUsageDelta` are exported,
  unguarded, and invoked from job goroutines (`manager.go:251-299`).
  `run()` reads `job.model`/`job.world` after releasing `job.mu` (~`:795`).
- **Non-reentrant client:** `llm.Client` stores per-call counters
  (`replayCount`, `prematureCount`) on the struct (`llm/client.go:69,98,223`).
- **Untracked goroutines:** workflow dispatch goroutines (`workflow/host/host.go:254`)
  have no WaitGroup and can outlive `Execute`.
- **Ignored cancellation:** chunked compaction's semaphore acquire ignores
  `ctx.Done()` and drops per-chunk errors (`agent/context_manager.go:1069-1078`).
- **Mixed clocks:** `host.Runtime.Block` uses wall-clock `time.Until`
  (`host.go:328`) while `Now()` may be injected (`host.go:454`).

Positive counterexample: `wake/manager.go:476-483` performs `wg.Add` under
the same lock as the `closed` check and runs callbacks outside the lock —
correct and worth emulating.

#### Recommendation
1. Add `go test -race ./...` to CI (at least on Linux).
2. Fix the broker ordering as part of the Loop split (F2): create run-scoped
   state before wiring hooks; hooks capture the run, not the Loop.
3. Make `BackgroundJobs` hooks private, set at construction or via
   lock-taking setters.
4. Move per-call counters into a per-call struct.
5. Track workflow dispatch goroutines; select on `ctx.Done()` when
   acquiring semaphores; use the injected clock consistently.

---

### F10. Long functions on core paths

**Severity:** Low-Medium
**Principles:** SRP at function level, cognitive complexity

The overall distribution is healthy — 6,325 functions, only 190 (3.0%)
exceed 80 lines — but the long tail sits on the most critical paths:

| Lines | Function | Location |
|---:|---|---|
| 598 | `DB.migrate` | `internal/memory/migrate.go:11` |
| 464 | `ContextManager.compactContext` | `internal/agent/context_manager.go:332` |
| 423 | `Client.Call` | `internal/agent/llm/client.go:201` |
| 409 | `Classify` | `internal/agent/errorclassify/classify.go:47` |
| 382 | `ContinueRetainedRun` | `internal/dispatch/retained_run.go:1203` |
| 350 | `makeTaskRunner` | `internal/agent/runner/task_runner.go:37` |
| 347 | `App.HandleEvent` | `internal/tui/proxy.go:44` |
| 337 | `Client.runStream` | `internal/agent/llm/stream.go:29` |
| 336 | `Validate` | `internal/config/validate.go:43` |
| 298 | `Loop.runMiddleware` | `internal/agent/loop.go:318` |
| 297 | `View.SendTo` | `internal/acp/view.go:256` |
| 296 | `runTUI` | `cmd/yaah/tui.go:249` |
| 288 | `dispatch.Run` | `internal/dispatch/api.go:185` |
| 281 | `ProposalTool.Execute` | `internal/dispatch/proposal.go:161` |
| 278 | `buildSubAgentRegistry` | `internal/agent/runner/registry.go:92` |

`ContinueRetainedRun` also duplicates `prepareRetainedRuntime`'s validation
nearly verbatim (`retained_run.go:296-314` vs `:1204-1215`), falls back to
`os.Getwd()` in domain code (`:320`), and prefixes errors with `delegate:`
(the package speaks as its caller).

**Recommendation:** apply the phase-split technique already used for
`startRetainedRun` (commit `be15cca1`) to the functions above, prioritising
`compactContext`, `Client.Call`, `runMiddleware`, `makeTaskRunner`,
`ContinueRetainedRun`, and `migrate` (F8). Table-drive `Classify` and
`Validate`.

---

### F11. Package organisation of `internal/tools` and `internal/dispatch`

**Severity:** Medium
**Principles:** Common Closure / Common Reuse, cohesion

#### Evidence
- `internal/tools` (29k LOC, 102 files) mixes generic leaf tools
  (read/edit/grep/bash) with orchestration features — `supervise.go` (899),
  `scope_ops.go` (702), `delegate.go` (819), `review_panel.go` (561,
  imports `workflow/assert`) — and domain-specific tools (`memory.go`,
  `skill.go`). It imports 24 internal packages, making it the second-largest
  hub after `cmd/yaah`.
- Tool types are also defined outside the package
  (`dispatch.ProposalTool` at `dispatch/proposal.go:24`; `WorkflowRunTool`
  in `cmd/yaah`).
- ~400 lines of `*_aliases.go` re-export shims in `tools` and `dispatch`
  remain from a partial extraction; ~25 external call sites still use
  `tools.X` aliases.
- Two injection paths coexist on the registry (`PathValidator` and
  `Workspace`, `tools.go:463-475`).
- `dispatch` holds sub-agent dispatch, retained runs, proposals, merge
  settlement, conflict detection and work units — several bounded contexts
  in one package.

#### Recommendation
Split `tools` into `tools/fs`, `tools/shell`, `tools/net`,
`tools/orchestration` (delegate/supervise/scope_ops/review_panel) and
`tools/memory`; finish the substrate migration and delete the alias files.
Split `dispatch` along its sub-domains (`dispatch/retained`,
`dispatch/proposal`, `dispatch/workunit`). Narrow `RetainedRuntime` into
small interfaces and inject the sealer.

---

### F12. Desktop module boundary

**Severity:** Medium
**Principles:** Module boundaries, DRY, published interfaces

#### Evidence
- `desktop/` is a separate Go module but imports the parent's `internal/*`
  through `replace => ../` (`desktop/go.mod:69`), while declaring a stale
  `v0.266.1` require. It even imports the view-specific
  `internal/tui/colors`.
- `desktop/services/config_editor.go` (1,458 lines) re-implements YAML node
  patching that mirrors `internal/config`: `editorFindValue` ↔
  `findValueByKey` (`config/mcp.go:120`), `editorSetIntKey` ↔ `setIntKey`
  (`config/ui.go:413`), `isEditorNull`/`toEditorMapping` ↔
  `isNullNode`/`toMapping`.
- Raw SQL against `state.db` (F8).
- Positive: runtime interaction is over ACP via a spawned
  `yaah acp serve` (`desktop/services/workspace.go:38`).

#### Recommendation
Treat the ACP protocol (plus extension methods for sessions/traces/config
editing) as desktop's only integration surface, or export a small, stable
public package (e.g. `pkg/configedit`, `pkg/readmodel`) that both modules
use. Move shared theme data out of `internal/tui`.

---

### F13. Minor findings

| # | Finding | Location |
|---|---|---|
| 1 | `internal/supervision` (a 641-line renderer) collides by name with `internal/agent/supervision`, forcing an import alias; rename to `supervisionrender` | `agent/supervision/batch.go:36` |
| 2 | `agent/supervision/batch.go` (1,736 lines, 64 funcs) mixes policy arbitration, claim bookkeeping and rendering state | `agent/supervision/batch.go` |
| 3 | Three unrelated concepts named `Effect` (`tools/capability.go`, `effectpolicy`, `permissions.Effect`) | — |
| 4 | Two YAML write paths in config: non-atomic `writeConfigNode` and atomic `writeConfigNodeAtomic` | `config/mcp.go:107`, `config/ui.go:146` |
| 5 | Config warnings printed to stderr from library code | `config/load.go:859,882`; `unknown_keys.go:38` |
| 6 | OpenTelemetry via globals (`otel.SetTracerProvider`, package-level `meter` + ~25 instruments) — not injectable per instance | `observability/otel.go:102,124`; `metrics.go:12-40` |
| 7 | `workflow/host/host.go` (1,213 lines) mixes the dispatch adapter, run orchestration, and artifact filesystem handling | `host.go:71-670, 799-960, 1006-1213` |
| 8 | `acp.Server` collaborators are public mutable func fields rather than constructor/option arguments | `acp/server.go:~240-300` |
| 9 | ACP handlers mix protocol work with filesystem policy (cwd canonicalisation, MCP command resolution) | `acp/session_lifecycle.go:32-200` |
| 10 | Typed-nil workarounds (`SinkIsNil`, `normalizeRegistry`) signal concrete nil pointers passed as interfaces from wiring | `pipeline/scope_init.go:136`; `agent/toolports.go:30` |
| 11 | `pipeline.ScopeSource` is a 9-method producer-side interface; `recovery.Recover` takes a concrete `*kerneltrace.SQLiteTraceStore` | `scope_init.go:41`; `recovery.go:157` |
| 12 | `envelopecheck` is a production package that takes `*testing.T` and is used only by tests | `internal/envelopecheck` |
| 13 | Cosmetic provider leak: `anthropicBreakpointCap` in the provider-neutral pipeline | `pipeline/promptcaching.go:9` |
| 14 | Two approval seams on Loop (`ApproveFn`, `ApproveCallFn`) | `internal/agent` |
| 15 | ~60 discarded errors, mostly best-effort cleanup — acceptable but worth a lint rule with explicit `_ =` annotation | various |
| 16 | `internal/types` is cohesive (LLM wire model) but generically named; `llmwire` would be clearer | `internal/types` |

---

## 7. Target architecture

A target dependency matrix that the import-boundary test can enforce.
Arrows denote "may import"; anything not listed is forbidden.

```
cmd/yaah            → everything (wiring only; no domain logic)
internal/web, tui,
  acp, repl         → engine (port), control, types, view-only helpers
internal/engine     → agent, dispatch, workflow/host, tools (via registry
                      ports), memory (via store ports), config DTOs
internal/agent/**   → llm port, toolcontract, types, supervisionapi,
                      store ports (declared in agent), events
internal/providers  → types, providerhealth, catalog          (not config)
internal/tools/**   → toolcontract, commandgate, permissions,
                      substrate, types                       (not agent)
internal/workflow/  → exec ← ir ← spec (pure); host → exec port only
internal/memory/**  → types, atomicfile, yaahhome            (not observability)
internal/config     → yaahhome, stdlib, yaml                 (leaf)
internal/observability → types, otel                         (not providers)
leaves: types, supervisionapi, conflictapi, textclip, jsonobject,
        cwdpath, atomicfile, yaahhome, effectpolicy, commandgate
```

The `engine` row is aspirational. As of yaah-q5ve, `internal/engine` is the
application-service root: it hosts `AgentSession` and therefore imports
broadly — the agent subpackages, dispatch, tools, memory, config, providers,
and the workflow discover/exec host, among others — rather than the narrow
port/DTO surface above. It is deliberately unheld in
`internal/parity/layer_matrix_test.go`; the surface narrows toward this row
as the Key moves below land (consumer-declared store ports, tool
capabilities with derived registries).

Key moves to reach it:

1. `internal/engine` hosts `agentSession`; views depend only on its `Session`
   port (+ capability interfaces). *(done — yaah-q5ve)*
2. `agent.Loop` becomes an immutable assembly with a per-run struct.
3. Ports for persistence (`TranscriptStore`, `CheckpointStore`, …) declared
   by consumers; `memory` splits into per-aggregate stores.
4. Tool capabilities declared on tools; all tables derived.
5. Typed `SubAgentRun` replaces context side channels.
6. Per-session registries (roles, personas, inflight) injected.

---

## 8. Prioritised roadmap

### Phase 0 — Quick wins (days)
| Item | Finding |
|---|---|
| Add `go test -race ./...` to CI | F9 |
| Route `watch`/`wait_for` commands through `assessShellCommand`; fix `EffectRead` labels | F5 |
| `observability` → `types.StreamChunk`; drop `memory → observability` | F7 |
| Move question DTOs from `tools` into `control` | F7 |
| Remove the `deepseek-v4-pro` engine default | F2 |
| Fix `l.broker` ordering (wire hooks after defaults / capture run state) | F9 |
| Unify home/DB path resolution; stop swallowing `UserHomeDir` errors | F8 |
| Extend `import_boundary_test.go` with the edges above | F7 |

### Phase 1 — Security & contracts (1–3 weeks)
| Item | Finding |
|---|---|
| Tool-declared `Capability`; derive all tables; default-dangerous | F4 |
| Single `CommandAssessor` choke point; merge shell classifiers into `commandgate` | F5 |
| Typed `SubAgentRun` / `DispatchObserver` replacing ctx side channels | F3 |
| Per-session role/persona registry; delete `SetDefaultRoleRegistry` | F6 |
| `ctx` on all repository methods | F8 |

### Phase 2 — Structural (1–2 months, incremental)
| Item | Finding |
|---|---|
| Extract `internal/engine` from `cmd/yaah`; unify view ports | F1 |
| Pure-function wiring stages; delete `loopInfraStage` | F1 |
| Split `agent.Loop` into assembly + run | F2 |
| Split `memory.DB` into aggregate stores; extract embedder | F2, F8 |
| Versioned migrations | F8 |
| Move web view to `internal/web` | F1 |
| Split `tools` and `dispatch` by sub-domain; delete alias shims | F11 |

### Phase 3 — Boundaries & polish
| Item | Finding |
|---|---|
| Desktop via ACP extensions / public packages only | F8, F12 |
| Inject OTel providers | F13.6 |
| Phase-split remaining 250+ line functions | F10 |
| Cross-process advisory locks for shared file state | F8 |
| Remaining minor findings | F13 |

---

## Appendix A — Metrics

| Metric | Value |
|---|---|
| Production Go LOC (excl. bench) | ~200k |
| Test Go LOC | ~210k |
| Internal packages | 114 (62 top-level dirs under `internal/`) |
| Functions (non-test) | 6,325 |
| Functions > 80 lines | 190 (3.0%) |
| Functions > 250 lines | ~20 |
| `init()` functions | 20 (18 cobra registration in `cmd/yaah`) |
| Production `panic` sites | 4 |
| `os.Exit` in `internal/` | 0 |
| `os.Getenv/LookupEnv` in `internal/` | 24 |
| `context.Background/TODO` in `internal/` | 56 (9 in `tui/event_queue.go`, 12 across `memory`) |
| Mutex declarations | ~158 |
| `go func` sites (non-test) | 44 |
| `go vet ./...` | clean |
| CI checks | gofmt, vet, staticcheck, `go test -shuffle=on`, build; desktop: npm lint/unit/e2e, vet, staticcheck, cross-compile |
| CI race detector | **absent** |
| Architecture fitness tests | 1 (`internal/parity/import_boundary_test.go`, 3 rules) |

### Largest production files

| Lines | File |
|---:|---|
| 2,316 | `cmd/yaah/wiring_stages.go` |
| 1,838 | `cmd/yaah/session.go` |
| 1,736 | `internal/agent/supervision/batch.go` |
| 1,613 | `internal/effectpolicy/effectpolicy.go` |
| 1,591 | `internal/dispatch/retained_run.go` |
| 1,481 | `internal/tools/shellgate.go` |
| 1,458 | `desktop/services/config_editor.go` |
| 1,423 | `internal/agent/supervision/service.go` |
| 1,362 | `internal/tools/substrate/workspace.go` |
| 1,308 | `internal/acp/session_lifecycle.go` |
| 1,274 | `internal/dispatch/proposal_conflict.go` |
| 1,213 | `internal/workflow/host/host.go` |
| 1,170 | `internal/agent/context_manager.go` |
| 1,109 | `internal/workflow/exec/run.go` |
| 1,039 | `internal/jobs/manager.go` |

---

## Appendix B — Import graph observations

**Hubs (high fan-out):**
- `cmd/yaah` imports ~70 internal packages (expected for a composition
  root, but it also contains domain logic — F1).
- `internal/tools` imports 24 internal packages, including `dispatch`,
  `jobs`, `memory`, `wake`, `workflow/assert`, `prompts`, `skills`.
- `internal/tui` imports 29 internal packages (mostly its own components),
  plus `agent`, `config`, `control`, `observability`.
- `internal/agent/runner` imports `agent`, `dispatch`, `tools`, `jail`,
  `coop`, `config` — a composition adapter inside the core namespace.

**Healthy leaves (no internal imports):** `types`, `supervisionapi`,
`effectpolicy`, `commandgate`, `atomicfile`, `textclip`, `jsonobject`,
`cwdpath`, `agent/budget`, `agent/errorclassify`, `agent/recovery`,
`workflow/spec`, `workflow/trace`, `pubsub`, `tracestore`.

**Unexpected edges:** `observability → providers`, `providers → config`,
`config → {agent/budget, permissions, tracestore}`, `memory → observability`,
`control → tools`, `toolfmt → dispatch`, `worldinfo → {agent/subagent,
config, jail}`, `workflow/discover → config`, `workflow/store → memory`,
`agent/pipeline → config`, `doctor → {agent/pipeline, dispatch, janitor}`.

**Transitive weight:** `memory` reaches 14 internal packages;
`workflow/store` reaches 21 — largely via the `observability → providers →
config` chain.

---

## Appendix C — Verification status

Findings were produced by direct measurement plus four subsystem
deep-dives. The following high-impact claims were independently
re-verified by reading the code:

| Claim | Status |
|---|---|
| `watch`/`wait_for` command execution skips `assessShellCommand` (`wake_deps.go:28-33`); both still mark command predicates dangerous | Verified |
| `capability.go:133-134` labels both `EffectRead` | Verified |
| `observability/provider.go` imports `providers` for `StreamChunk` only | Verified |
| Hard-coded `deepseek-v4-pro` default (`lifecycle_init.go:144`) | Verified |
| `wireBackgroundHooks()` runs before `applyDefaults()`, which may reassign `l.broker` | Verified ordering; concurrent read sites per subsystem review |
| Role registry built as the union of all sessions' directories (`cmd/yaah/wiring.go:60-104`) | Verified |
| Desktop issues raw SQL against `sessions`/`messages` | Verified |
| CI lacks `-race` | Verified |
| Import-boundary test covers 3 rules | Verified |
| In-process-only locks for work-unit inventory and residue ledger | Verified |
| Function-length table | Measured (AST) |

Other file/line references come from the subsystem reviews and were
cross-checked against the import graph and file sizes; line numbers marked
`~` are approximate.
