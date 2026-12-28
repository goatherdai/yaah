# yaah

**A vendor-free agent harness for orchestrating a team of AI coding agents.**

Yaah ships as a single Go binary. An orchestrator agent works directly, or
dispatches specialist sub-agents that research, implement, test, and review in
parallel. Sub-agents run in isolated worlds and return sealed proposals or
structured reports, so the orchestrator reviews a diff before anything reaches
your working tree.

It speaks any OpenAI-compatible API or the Anthropic Messages API, keeps
sessions and memory in local SQLite, and connects to MCP servers as a
client. No accounts, telemetry, or hosted service required.

## Why orchestration

A single agent doing a large task spends most of its context reading files,
running tests, and retrying. yaah splits that work:

- **The orchestrator plans, judges, and lands.** The main conversation stays
  focused on the task and the review.
- **Sub-agents do the long-running work.** Each role gets a focused tool set,
  its own iteration and turn budget, and a structured evidence contract.
- **Parallel and isolated.** Independent work runs at once in its own git
  worktree or container; a rejected attempt costs one dispatch and leaves your
  tree untouched.
- **Confined where the host can.** Dispatches run inside a kernel-enforced jail
  (Landlock, winacl, or Seatbelt) whose only writable root is the dispatch
  world. See [confinement and egress](docs/configuration.md#sub-agent-dispatch-lane-and-confinement).
- **Supervised while running.** A tick-based supervision loop watches every
  dispatched sub-agent: a deterministic rules engine (destructive shell guard,
  error-rate and stuck-call detection, evidence and intent loops) and a policy
  decider can steer, redirect, or revert a live run — or halt it — instead of
  waiting for the attempt to finish. See [Supervised agents](#supervised-agents).
- **Waits, not polls.** `wait_for` blocks inside one turn on a predicate;
  `watch` arms one that outlives the turn and wakes the session with a batched
  digest, so a slow CI run or a long build costs no polling turns.
- **Heterogeneous by default.** An external ACP agent (for example Mistral
  Vibe's `vibe-acp`) can run as a `delegate` or workflow backend in its own
  process, with its own credentials; its permission requests are denied by
  default and can be surfaced to the user in an interactive session.
- **Recovers its own attempts.** Dispatch-boundary retry, failed-seal recovery,
  `base_ref` seeding, paged dispatch reports, and honest truncation notices
  keep a long run inspectable instead of opaque.
- **Speculative by design.** Compare several proposals and land the best one;
  sub-agents never commit.
- **Evidence-shaped review.** The `code-review-panel` workflow runs five
  independent read-only passes over a sealed diff and folds them through one
  meta-reviewer, so a verdict is an aggregation rather than a single model's
  first guess — and in-session, the `review_panel` tool wraps the same roles into
  one call: a sealed `proposal_id` in, one folded verdict out, with the
  blocking rule (`error` at ≥2 sources) applied in code and an unreadable
  fold failing closed. The in-session tool uses three reviewers (one per
  specialty) or five (the default) via `review.passes_per_round`; the workflow
  spec still runs five. See
  [code-review-policy.md](./docs/code-review-policy.md).

Eight roles are built in: `analyst`, `developer`, `tester`, and `reviewer`
(the generalist), plus four review specialists — `functional-reviewer`,
`maintainability-reviewer`, `interface-impact-reviewer`, and `meta-reviewer`.
Add your own in `.agents/roles/*.md` or `~/.agents/roles/*.md`; a role file with
`mode: primary` or `mode: all` becomes a selectable orchestrator persona
(built-ins: `build`, the default, and read-only `plan`). See
[sub-agents.md](docs/sub-agents.md) and [agents.md](docs/agents.md).

## A dispatch in one picture

```mermaid
flowchart LR
  O["orchestrator"] -->|"delegate(role, task)"| W["isolated dispatch world<br/>worktree or container"]
  W -->|"sealed proposal"| P["proposal<br/>diff · files · status"]
  P -->|"select / apply"| O
  P -->|"release / discard"| X["attempt not landed<br/>host tree untouched"]
```

Report roles return their text directly and seal nothing. Retained mode is the
default; a local session gets a worktree per dispatch, and a container-backed
session gets a sibling container. `agents.subagent.mode: shared`, or a session
without a trace store, runs dispatches directly on the host. Lane selection,
world resolution, turn checkpoints, and settlement are documented in
[sub-agents.md](docs/sub-agents.md#retention-and-isolation) and
[goatherd-parity.md](docs/goatherd-parity.md#dispatch-worlds).

An open worktree proposal can be carried forward: `proposal continue` re-runs it
with `extra_turns` more turns, seeded from its conversation and sealed
workspace, and supersedes it; `proposal fork` keeps the original open so its
branches can be compared. Continue/fork calls on one parent are serialized.
`delegate` with `seed_from` starts a new dispatch from a proposal's sealed
workspace (`seed_mode: workspace`, or `conversation` for the same role).
Worktree proposals survive a restart, and dispatch or continuation envelopes
carry `stop_reason` so the orchestrator can choose continue, fork, or redispatch
without parsing the prose.

## Supervised agents

A dispatch is not a fire-and-forget promise. Every retained run has its own
world, and a supervised run captures a pre-run snapshot, so supervision can
change course while the agent works instead of reviewing the wreckage
afterwards.

The `supervise` tool is one tick of that loop. Each call returns a compact
snapshot — every worker's label, feature, call and error counts, modified
files, trailing tool calls, in-flight call, whether a revert is available, and
how many ticks since you last intervened — and your next call supplies
`decisions` for the snapshot you just read. Actions are ordered by cost,
`none` → `steer` → `redirect` → `revert`:

- `steer` keeps the conversation and tool context and reads your guidance as
  the next message — the cheap fix for drift or a missing fact.
- `redirect` starts a fresh loop on the same scope with clean framing.
- `revert` is redirect plus a workspace rollback to the pre-run snapshot, for
  a destructive command or a corrupted tree.

`wait: "tick"` (the default) applies the decisions, advances one interval and
returns the next snapshot, so the agent's ordinary turn cycle *is* the
supervision loop; `wait: "settled"` blocks until every supervised worker has
finished and returns the intervention records. Decisions pass through one Batch
arbiter — cooldowns, action masks, intervention caps,
stop > revert > redirect > steer precedence, and revert preconditions — and
every action, taken or dropped, is recorded in the dispatch envelope and the
trace with its outcome and drop reason.

Two layers watch a run:

- **Advisory rules**, on by default: a per-role shell allowlist that denies
  unapproved commands before execution, high error-rate and stuck-call
  guidance, plus the orchestrator's `evidence_guard`, `intent_loop`, and
  `loop_detection` middleware. Firings arrive as `[STEER]` messages.
- **A policy decider.** `supervisor.policy: agent` registers `supervise` and
  makes the dispatching agent the loop; `headless` runs a host loop instead —
  one stateless JSON-mode completion per tick over the rendered snapshot with a
  locked v1 meta-prompt — so a measurement or an unattended run needs no model
  in the driving seat.

Supervised dispatches are revertable by construction: a workspace-mutating
dispatch that would otherwise run on the shared tree is upgraded to an isolated
world, and a failed pre-run capture on a scope that owns one fails the dispatch
instead of running unprotected. `supervisor.require_reversible: true` makes that
refusal explicit for a scope with no isolated world.

```yaml
agents:
  default:
    supervisor:
      enabled: true
      policy: agent          # none | agent | headless
      policy_model: ""       # required for headless
      interval: 5s
      actions: [steer, redirect, revert]
      rules:
        destructive_guard: { enabled: true }
        high_error_rate: { threshold: 0.5, window: 10 }
        stuck_detection: { repeat_threshold: 3 }
```

See [configuration.md](docs/configuration.md#supervision),
[sub-agents.md](docs/sub-agents.md), and
[supervisor-policy-design.md](docs/supervisor-policy-design.md).

## Memory and context

Two mechanisms with different triggers keep the agent coherent:

- **Compaction** is pressure-driven. At `agents.default.compaction_threshold`
  (~50% of `context_window` by default) or `:compact`, history is summarized
  into one `system` message so the agent keeps continuity without re-reading
  the transcript. It is capacity management, not learning.
- **Consolidation** is cadence-driven. Every
  `agents.default.consolidate_turns_interval` /
  `agents.default.consolidate_iters_interval`, a restricted consolidator
  sub-agent writes durable atoms (decisions, facts, constraints) to SQLite.

Atoms are `session`-scoped by default; `global` atoms are the ones you promoted.
Skills are tracked as first-class memories (provenance, usage, an append-only
ledger, archive-not-delete), and a staleness sweep reclaims only consolidation
atoms that were never recalled.

See [features.md](docs/features.md#memory) for the memory CLI, tiers, and
retrieval, and [compaction-as-sleep.md](docs/compaction-as-sleep.md) for the
full design and guardrails.

## Install

macOS / Linux:

```bash
curl -fsSL https://raw.githubusercontent.com/goatherdai/yaah/main/install.sh | sh
```

Windows (PowerShell):

```powershell
iwr -useb https://raw.githubusercontent.com/goatherdai/yaah/main/install.ps1 | iex
```

From source (Go 1.26.3+):

```bash
go install github.com/goatherdai/yaah@latest
```

Both installers verify every download against the release's `checksums.txt`
and also install the desktop app (`yaah-desktop`, preview): on macOS it
appears as **yaah** in `~/Applications`, on Windows in the Start Menu, and on
Linux as **yaah desktop** in the application launcher with its bundled icon
(needs WebKitGTK 4.1). For the CLI alone use
`curl -fsSL …/install.sh | sh -s -- --cli-only` or set `YAAH_NO_DESKTOP=1`.
Re-running the installer updates the desktop; `yaah update` covers the CLI.

`yaah update` replaces the binary in place. On Windows the swap runs after
yaah exits and needs exclusive access to `yaah.exe`, so close other yaah
processes first; an unapplied swap is reported by the next `yaah update` and by
`yaah doctor`.

Docker with OTLP tracing:

```bash
export DEEPSEEK_API_KEY=sk-...
docker compose --profile cli build
docker compose --profile cli run --rm yaah "explain this codebase"
```

Traces go to `host.docker.internal:4318` (Docker Desktop; on Linux, map that
name to `host-gateway`). Run SigNoz or another OTLP backend separately; the
compose file does not start one.

## Quick start

```bash
yaah doctor                     # check providers, tools, and local state
yaah config edit                # add a provider and API key
yaah "explain this repo"        # one-shot
yaah                            # interactive REPL
yaah tui                        # full-screen terminal UI
yaah web                        # browser UI on port 8080
yaah web --listen 127.0.0.1:8081 # specify a port
```

The default config lives at `~/.yaah/config.yaml` (or
`$YAAH_HOME/config.yaml`). A scaffold is written on first run. See
[configuration.md](./docs/configuration.md).

## Examples

**Parallel investigation.**

```bash
yaah "Work out how context compaction is triggered. Dispatch an analyst to trace the code path and a tester to find existing coverage, then summarize both with file references."
```

Both dispatches go out in one turn; the orchestrator synthesizes their reports
instead of filling its context with raw file reads.

**Implement, test, and review as one wave.**

```bash
yaah "Add a per-model max_tokens override to provider config. Have a developer implement it, a tester run the affected suites, and a reviewer inspect the diff. Do not call it done until the tests pass."
```

Quality gates encode the order:

```yaml
agents:
  quality_gates:
    developer: [tester]
```

**Speculate on an approach.**

```bash
yaah "We need faster session search. Dispatch two developers with different designs in parallel, compare their proposals, and apply the one with the smaller diff."
```

Each dispatch is its own world. Read both proposals and settle the winner with
`proposal select` or `proposal apply`; neither attempt touched your tree.

**Add a specialist role.** Create `.agents/roles/security-auditor.md` with
frontmatter for the name, specialty, tools, and budgets, then ask for it by
name:

```bash
yaah "Audit the authentication surface with the security-auditor role."
```

Built-in roles cannot be shadowed; custom roles are additive. See
[custom roles](docs/sub-agents.md#custom-roles) for the full file.

**Drive yaah from another agent.** `yaah acp serve` exposes yaah as an Agent
Client Protocol (ACP) v1 agent over stdio — the agent-facing server surface —
usable from Zed, a VS Code ACP client, or any ACP-capable host for editor
integration, automation, and agent-to-agent coordination. MCP support is
client-only: yaah connects to external MCP servers but does not serve MCP
itself.

```bash
yaah acp serve
```

## Isolation and confinement

A retained dispatch runs in a linked git worktree, or a per-dispatch container
when the host offers one (`agents.subagent.world: auto`). Where the host can
jail processes, the dispatch's shell runs under Landlock (Linux), winacl
(Windows), or Seatbelt (macOS), with the dispatch world as its only writable
root. `agents.subagent.network` can deny egress or pin it to a broker allowlist
(Linux; an unsupported posture fails closed). Hosts without a usable jail
degrade visibly; `paddock` fails closed. See [how jails work](docs/jails.md).
The orchestrator is never jailed, and
a confined sub-agent cannot commit — the orchestrator settles the proposal. A
role can enable per-turn checkpoints so a failed or budget-exhausted turn
rewinds instead of losing the attempt.

A work unit takes isolation one step further. `yaah -w[=name]` (or
`agents.default.work_units.enabled: true`) provisions one root worktree under
`.yaah/work-units/` and binds it to a first-class work unit: dispatches are cut
from and settle into that root, never the launch repository's cwd. Several work
units can coexist, each targeting a named or auto-discovered repo
(`work_units.repos`, `work_units.discover`), and
`delegate(work_unit: "wu:name")` routes one dispatch to a chosen unit. See
[work-unit root worktrees](docs/configuration.md#work-unit-root-worktrees).

Resolution rules, platform mechanisms, and the isolation-vs-egress matrix are
in [configuration.md](docs/configuration.md#sub-agent-dispatch-lane-and-confinement)
and [goatherd-parity.md](docs/goatherd-parity.md#dispatch-worlds).

## Workflows

A workflow is orchestration written down: a `yaah.workflow/v1` YAML or JSON
document that names the dispatches, the role and prompt for each, the graph
that orders them, the budgets that bound them, and the settlement verb that
disposes each proposal. The document is the artifact — reviewed like code,
diffed in a pull request, and re-runnable years later.

`yaah workflow validate` checks a document without running it, across five
rule families (structure, values, linearity, calls, authority-and-cost) and
reports findings as `code path message`. `yaah workflow explain` prints the
plan those same validators computed: the DAG, every role, world, grant, and
network mode a node may touch, the worst-case dispatch count this host will
honor, and each proposal's guaranteed disposition. Review the plan before
spending a token.

`yaah workflow run <spec>` executes it deterministically. `--state` commits
node state per event, so `yaah workflow resume <run_id>` continues a crashed
run without re-dispatching finished nodes or settling a proposal twice;
`--replay <run_id>` walks the same graph with the recorded answers substituted
and **no model called at all**; and `yaah workflow explain --from-trace` reports
where a recorded run diverged from its document.

The orchestrator can drive the same surface mid-conversation: the
`workflow_run` and `workflow_list` tools sit on the default belt, the TUI
offers `:workflow run` and `:workflow list` (a picker when no argument is
given), and ACP exposes read-only `workflow/list` for a client's selector —
execution goes through the `workflow_run` tool on the default belt. Bare names
resolve against `--workflow-dir`, then `./workflows` and each ancestor up to the
git root, then `~/.yaah/workflows`.

```bash
yaah workflow explain workflows/security-audit.yaml --param target=internal/auth
yaah workflow run workflows/security-audit.yaml --param target=internal/auth \
  --state .yaah/workflow.db

# Or hand the document to the orchestrator and let it run the tool
yaah "Run examples/workflows/dependency-upgrade.yaml against modernc.org/sqlite."
```

Seven ready specs ship in `workflows/` — `code-review`, `code-review-panel`,
`dev-issue`, `fix-bug`, `pr-from-bead`, `refactor`, `security-audit` — with two
longer examples in `examples/workflows/`. `pr-from-bead` routes its review
through the shipped `code-review-panel`, so give its run
`--workflow-root workflows` (or any directory containing the panel spec).
The panel spec is explained in
[code-review-policy.md](./docs/code-review-policy.md). Node kinds, the validation codes, durability and replay,
and the security model are in [workflows.md](docs/workflows.md).

## Commands

```bash
yaah                              # interactive REPL
yaah "prompt"                     # one-shot
yaah --session <id> "continue"    # resume a session (also --resume=<id>)
yaah --approval allow "..."       # override approval policy
yaah --workspace ~/code "fix X"   # confine file tools to a directory
yaah -w[=name] "fix X"            # isolated work-unit root for subagents (opt-in)
yaah -d "always run tests first" "fix X"

yaah tui                          # terminal UI
yaah web [--listen addr]          # browser UI
yaah acp serve                    # ACP server (agent-facing)

yaah workflow validate|explain|run|resume|list  # declarative orchestration specs

yaah login|logout [provider]      # OAuth sign-in
yaah config show|edit             # inspect or edit config
yaah doctor                       # diagnostics
yaah memory add|search|stats      # persistent memory
yaah skill list|show|create|edit  # skills
yaah mcp list|add|remove          # MCP servers
yaah sessions list|show|delete    # inspect stored conversations
yaah goatherd [containers | prune <path> | prune-container <id>]
yaah goatherd-trace list|show|profile|conflicts|rebuild
yaah janitor scan|run             # classify and reclaim dispatch residue
yaah update [check]               # update the binary
yaah version
```

## Documentation

| Doc | Contents |
|---|---|
| [architecture.md](./docs/architecture.md) | Agent loop, middleware pipeline, tool dispatch, context management, streaming, persistence, traces |
| [goatherd-parity.md](./docs/goatherd-parity.md) | Goatherd parity ledger: full scorecard, dispatch worlds, settlement, intentional divergences |
| [acp.md](./docs/acp.md) | Agent Client Protocol server, methods, and editor integration |
| [workflows.md](./docs/workflows.md) | Workflow documents: node kinds, validation codes, durability and replay, security model |
| [code-review-policy.md](./docs/code-review-policy.md) | Research behind the review panel: multi-pass aggregation, aspect roles, meta-reviewer, false-positive stack, and open gaps |
| [storage.md](./docs/storage.md) | `state.db` / `trace.db` ownership, intentional overlap, fidelity limits, retention |
| [sub-agents.md](./docs/sub-agents.md) | Roles, budgets, escalation, quality gates, retained proposals, custom roles |
| [configuration.md](./docs/configuration.md) | Full `config.yaml` reference: providers, agents, sub-agents, confinement, workspace, supervision, hooks, observability |
| [features.md](./docs/features.md) | TUI/REPL/web, memory, MCP, tools, approval, workspace containment, tracing |
| [prompts.md](./docs/prompts.md) | System prompt assembly and every injection point |
| [agent-instructions.md](./docs/agent-instructions.md) | The model-facing sub-agent instruction map and its injection points |
| [agents.md](./docs/agents.md) | Personas, role files as orchestrator personas, mode/approval axes, selection and switching |
| [glossary.md](./docs/glossary.md) | Supervision vocabulary and Shepherd ↔ yaah synonyms |
| [supervisor-policy-design.md](./docs/supervisor-policy-design.md) | Batch arbiter, policy decider, `supervise` tool, and headless loop design |
| [compaction-as-sleep.md](./docs/compaction-as-sleep.md) | Compaction, consolidation, and memory hygiene design |
| [code-organization.md](./docs/code-organization.md) | Package layout and file-size guidelines |
| [tui-components.md](./docs/tui-components.md) | TUI component system |
| [web-ui.md](./docs/web-ui.md) | Web UI architecture and wire events |
| [isolated-workspace-testing.md](./docs/isolated-workspace-testing.md) | Live containerd workspace test runbook |

## Credits

yaah's review panel — independent aspect passes, a single meta-reviewer, and
a deterministic severity/agreement gate — is our implementation of patterns
from published research, not a novel invention. The topology and the policy
knobs are informed by:

- Zeng et al., *SWR-Bench* (arXiv:2509.01494) — multi-review aggregation, and
  the n=5 cost/quality point
- D'Arcy et al., *MARG* (arXiv:2401.04259) — aspect-specialized reviewer
  panels and a separate refinement stage
- Wang et al., *MARS* (arXiv:2509.20502) — independent reviewers with one
  meta-reviewer instead of round-table debate
- Kamalı et al., *Rethinking Code Review in the Age of AI*
  (arXiv:2605.17548) — review-as-lifecycle, cascading-error and circuit-breaker
  concerns
- Jain et al., *Beyond Consensus* (arXiv:2510.11822) — the agreeableness bias
  and minority-veto aggregation behind `agreement_required`
- Alexopoulos et al., *When AI Agrees Too Much* (arXiv:2603.18740) — PR
  metadata as an attack surface; redaction and diff-first review
- Za et al., *Studying Coordination and Collusion in Multi-Agent LLM Code
  Reviews* (NeurIPS 2025 workshop) — disjoint implement/review roles
- Aðalsteinsson et al., *Rethinking Code Review Workflows with LLM
  Assistance* (arXiv:2505.16339) — false-positive fatigue, concise
  file:line-specific output

Full summaries, numbers, and caveats live in
[code-review-policy.md](./docs/code-review-policy.md). Benchmark figures in
that document are the cited papers' results, not measurements of yaah; yaah's
own measurements are recorded there as they happen.

## Development

```bash
go build .
go test ./...
go vet ./...
gofmt -l .          # must be empty
go run honnef.co/go/tools/cmd/staticcheck@latest ./...
```

See [CONTRIBUTING.md](./CONTRIBUTING.md) for the PR process and
[AGENTS.md](./AGENTS.md) for the repository layout and conventions.

## License

`MIT OR Apache-2.0` — your choice. See [LICENSE](./LICENSE).
