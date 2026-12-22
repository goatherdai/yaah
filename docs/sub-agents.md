# Sub-agents

yaah delegates complex work to specialist sub-agents. This page covers roles,
budgets, escalation, quality gates, session directives, retained proposals,
and the evidenced contract every sub-agent returns.

## The team

The orchestrator keeps the main conversation focused on planning and
judgement. Sub-agents do the long-running exploration, implementation, and
validation in parallel.

Eight roles are built in and work in any project with no setup:

| Role | Persona | Defaults | Specialty |
|---|---|---|---|
| `developer` | Charley | 100 iterations, 50 turns, 900s | Implement features, fix bugs, edit files |
| `analyst` | Jack | 75 iterations, 24 turns, 1200s | Research from code, docs, and the web; no file changes |
| `tester` | Casey | 30 iterations, 8 turns, 300s | Run suites, analyze failures, measure coverage |
| `reviewer` | Tim | 25 iterations, 12 turns, 600s | Generalist: inspect code, complexity, dead code, maintainability |
| `functional-reviewer` | Fiona | 40 iterations, 20 turns, 600s | Independent functional/logic-correctness pass over a sealed diff |
| `maintainability-reviewer` | Malcolm | 40 iterations, 20 turns, 600s | Independent pass for coupling, cohesion, dead code, structure |
| `interface-impact-reviewer` | Iris | 40 iterations, 20 turns, 600s | Independent pass for interfaces, callers, and blast radius |
| `meta-reviewer` | Morgan | 30 iterations, 12 turns, 600s | Fold independent review passes into one severity-ranked verdict |

The four specialists are the built-in roles behind
[`workflows/code-review-panel.yaml`](../workflows/code-review-panel.yaml).
They are embedded in the binary (built-ins win on name conflict), so the
shipped workflow works in a fresh project without copying role files.
`reviewer` stays as the generalist for ordinary one-pass reviews and existing
configs; the specialists are additive. The project-level `code-reviewer` role
remains a custom role because it drives GitHub PR comments. See
[code-review-policy.md](code-review-policy.md) for the topology and evidence.

In-session, the `review_panel` tool wraps these roles: one call fans three
passes (one per specialty) or five (with two repeat samples, the default —
set `review.passes_per_round`) over a sealed proposal, folds them through the
meta-reviewer, and returns only the folded verdict — the per-pass reports stay
in their own transcripts. The blocking rule (`error` at ≥2 sources) is applied in code;
an unreadable fold fails closed. The tool settles nothing: apply or release
the proposal yourself from the verdict. Because the passes take the
session's runner directly, each surfaces in the Subagents pane as an
`rt-N` dispatch while the panel runs — the same pane delegate dispatches
(`sa-N`) and background jobs (`bg-N`) use, with a proposal continue/fork
surfacing the same way.

There is no default role and no full-tools fallback: every dispatch names a
role. Unknown role names are rejected when the registry-backed role list is
available. A role with an empty tool set is valid (for example a joke-teller
or a no-tool judge). Role files carrying `mode: primary` or `mode: all` are
orchestrator personas instead of dispatch targets (`all` remains both);
see [agents.md](./agents.md).

Sub-agents inherit the orchestrator's provider and model unless a routing
source says otherwise. The resolution chain is, highest first:

1. per-call `provider` / `model` on the `delegate` call,
2. `agents.subagent.roles.<role>.provider` / `.model` (config-authoritative),
3. the role file's `provider:` / `model:` frontmatter,
4. `agents.subagent.provider` / `.model` (the global sub-agent override),
5. the parent session's model and provider.

Provider and model resolve independently, so a source may name only one of
them. A provider switch clears the inherited sub-agent model (it may not
exist on the new provider), but the parent session's model remains the last
resort. A provider name that does not resolve — unknown, or configured
without a key or base URL — warns and falls through to the next source.

`delegate` exposes `provider` / `model` to the model itself, so a dispatch
can route elsewhere when the orchestrator asks for it. Prefer the role file
or config for stable routing and treat those parameters as a per-dispatch
escape hatch. `temperature` / `top_p` come from the role file only.

Multiple `delegate` calls in one turn fan out in parallel, bounded by
`agents.subagent.max_concurrency` (default 3).

Project-level roles live in `.agents/roles/*.md`; user-level roles live in
`~/.agents/roles/*.md`. This repository ships examples (security auditor,
Go developer/tester, single-command checker, counter, consolidator, and a
couple of no-tool novelty roles). Built-in role names always win; custom roles
are additive.

## Custom roles

A role is a markdown file with YAML frontmatter. The filename (minus `.md`)
is the role name; `name:` is the display persona. The frontmatter has a
published JSON schema,
[`docs/schemas/rolefile-frontmatter.schema.json`](./schemas/rolefile-frontmatter.schema.json)
(the same document lives in the code as `rolefile.SchemaJSON`) — tests
pin its property set to the parser's frontmatter fields, so it cannot
drift from what yaah actually reads. Editors and second implementations
should validate against that file; note that key order inside
`permissions:` is policy (last-match-wins) and JSON tooling will not
preserve it.

```markdown
---
name: Auditor
specialty: security
description: Scans for vulnerabilities, secrets, and unsafe patterns
mode: subagent
contract:
  heading: "## Audit"
  fields:
    - { name: severity, kind: interpretation }
    - { name: files_scanned, kind: evidence }
    - { name: issues_found, kind: interpretation }
    - { name: findings, kind: interpretation }
    - { name: summary, kind: interpretation }
tools:
  - read
  - grep
  - glob
  - ls
  - bash
max_iterations: 30
min_iterations: 8
max_turns: 20
min_turns: 12
timeout: 180
---

You are a SECURITY AUDITOR. Find vulnerabilities, hardcoded secrets, and
unsafe patterns. Report findings with file paths, line numbers, and severity.
Do NOT modify files.
```

Role frontmatter accepts the same ordered `permissions` resource effects as
`agents.default.permissions`: ordinary `allow`/`deny`/`ask` globs, plus the
bash-only `allow_prefix` literal-simple-command effect. A bare tool-wide effect
cannot be `allow_prefix`, and using it on another tool fails the role parse.
See [configuration.md](./configuration.md#permission-rulesets) for ordering,
quoted-prefix, and catch-all examples.

`mode:` (optional, default `all`) selects the capability: `subagent`
is delegate-only, `primary` makes the file an orchestrator persona that is
excluded from `delegate`, and `all` is both. Persona behavior (prompt body,
tool narrowing, budget, switching) is covered in
[agents.md](./agents.md).

`provider:` / `model:` route that role's dispatches (chain above).
`temperature:` / `top_p:` add sampling overrides for the role's requests;
omit a key to use the provider's default — an explicit `0` is a real value,
not "unset". Persona files carry the same keys for the session they run.

`allow_commands:` (optional) is the role's shell-command allowlist for the
blocking sub-agent guard: patterns matched in full against the raw command
(`*` and `?`, `*` crossing arguments), e.g.

```yaml
allow_commands:
  - "git status*"
  - "git diff*"
  - "go test*"
  - "go build*"
```

A `bash`/`powershell` (or command-running `background_process`) call whose
command matches one of these dispatches; anything else is denied with a
synthesized result. A command carrying a shell control or redirection
operator — `;`, `&&`, `||`, `|`, a backtick, `$(`, `${`, `>`, `<`, or a
newline — matches no pattern and is always denied: `git status*` compiles to
a prefix match, which would otherwise admit `git status; rm -rf .` exactly as
it admits `git status -s`. Write one entry per single command. Omitting the
key inherits —
`agents.default.supervisor.rules.destructive_guard.allow_commands`, else the
built-in deny-all; an explicit `allow_commands: []` locks the role's shell
down even when the global default admits commands. The config role entry
(`agents.subagent.roles.<role>.allow_commands`) wins over this key.

Per-turn checkpointing is configured in `config.yaml`, not in the role-file
frontmatter: set `agents.subagent.roles.<role>.turn_checkpoints: true`.
The restore limit is `agents.default.max_turn_restores`. See
[configuration.md](./configuration.md#retained-worktrees-and-turn-checkpoints).

## Structured escalation

When a sub-agent cannot resolve a blocker, it emits a structured escalation
instead of silently failing:

````
```escalation
{"severity":"blocker","summary":"file not found","detail":"...","suggestion":"..."}
```
````

Severity is `info`, `warning`, `blocker`, or `critical`. The event is
surfaced to the orchestrator, which decides whether to retry, narrow the
task, or halt the wave. The escalation does not automatically cancel sibling
sub-agents.

## Quality gates

A completed sub-agent can be validated before its result is accepted:

```yaml
agents:
  quality_gates:
    developer: [tester]
```

When `developer` finishes, a `tester` is dispatched with the output as
context. A failing verdict annotates the result with
`[quality-gate:FAIL]`. Gates run after escalation parsing as well.

For a multi-pass review topology built from these roles — independent aspect
reviewers plus one aggregating meta-reviewer — see
[code-review-policy.md](code-review-policy.md) and
[`workflows/code-review-panel.yaml`](../workflows/code-review-panel.yaml).

## Session directives

Directives are policy statements injected into the orchestrator prompt:

```bash
yaah -d "prefer table-driven tests" -d "always run go vet" "implement X"
```

Or in config:

```yaml
agents:
  default:
    directives:
      - "always run tests after implementation"
```

CLI directives are prepended to config directives. Sub-agents do not inherit
these; give them per-role directives under
`agents.subagent.roles.<role>.directives`.

## Budget model: floors and ceilings

Each dispatch resolves two dimensions: **iterations** (a hard loop cap that
yields `MaxIterationsError`) and **tool turns** (a soft cap that strips the
tool list and forces a text-only answer).

- `max_iterations` / `max_turns` are ceilings, resolved from the per-call
  argument, per-role config, the role file, then a fallback.
- `min_iterations` / `min_turns` are floors: a per-call override cannot drop
  below them. Config floors outrank role-file floors.
- Floors never shrink the other dimension. If a floored turn budget would
  reach the iteration cap, iterations grow to leave headroom, bounded by the
  delegate schema's `max_iterations` ceiling (100). Unfloored turns are clamped to `iterations - 1`.

```markdown
---
name: Auditor
max_iterations: 30
min_iterations: 8
max_turns: 20
min_turns: 12
---
```

The effective budget and its source are recorded on sub-agent spans and
reported by `list_subagents`, so a trace answers which layer set a value.

### Wall-clock timeout

`timeout` (per role) and `agents.subagent.default_timeout` are **total-run
wall-clock budgets**, not per-request timeouts. The clock starts at dispatch
and includes provider time-to-first-token, reasoning, streaming, and tool
calls. When it expires mid-call, the failure is attributed to the budget
rather than the provider: in the retained lane the run is sealed with a
timeout note, and in the direct lane the delegate returns a structured
timeout result. The provider did not reject the request. A provider-internal
request deadline while the dispatch is still live, or a parent deadline that
fires first, is not reported as role-budget exhaustion.

Reasoning models can spend a long time thinking before their first content
block, and a parallel wave can increase per-request latency. Budgets that
work for a solo cheap model can expire before the first content block when
several reasoning agents run at once. Size them from the role's expected
thinking time, not from the number of tool calls: a short budget that fits a
counter role may not fit a developer role that thinks for longer. Raise
`agents.subagent.roles.<role>.timeout` or `agents.subagent.default_timeout`
for long-reasoning roles, and check the role named in the timeout error
before suspecting the provider or the network.

#### Continuing a timed-out report

A **report-lane** dispatch (a role whose role file declares `output: report`)
that stops early keeps the conversation it had captured. The transcript is
written to the trace store before the dispatch world is torn down, and the
foreground completion envelope carries it as `transcript_id` (a background
job's completion envelope does not carry the transcript fields yet — yaah-2aba);
`recovery.recommended` then names the continuation route. Nothing else survives: the report world is
destroyed with the attempt, so `continue_from` reseeds the **conversation on a
fresh worktree at your current tree** — any edits the stopped attempt made are
gone, and the result's `warnings` says so. The resumed run is asked for the
final report from the findings already in that conversation rather than to
explore again.

```json
{"description":"finish the review","prompt":"unused — the wrap-up ask replaces it",
 "role":"reviewer","continue_from":"sha256:…"}
```

`continue_from` is report-output roles only (a proposal is carried forward with
the `proposal` tool's `continue`/`fork`, by proposal id), mutually exclusive
with `seed_from` and `base_ref`, and consume-once per transcript in a session:
a second continuation of the same transcript is refused, and the consumption
mark is in-process only — a restarted session does not track it. A
conversation over the durable cap (8 MiB) is **dropped, not truncated**, and the
envelope reports `transcript_omitted`: nothing was kept, so redispatching is
the only route. Note the asymmetry with the proposal lane: a proposal is
reseeded from its *sealed workspace and basis*, while a report continuation is
reseeded from its *conversation only*.

## Retention and isolation

A sub-agent's work is retained, not trusted: it runs in its own world and
returns a proposal the orchestrator settles.

- **Retention.** In a local session the goatherd root scope always exists
  (tracing is integral), so each proposal-lane dispatch runs in a detached
  `git worktree` by default and returns a sealed proposal. With a configured
  per-dispatch container world, the work is a whole-path `GitDelta` manifest
  under `.yaah/proposals/<id>/` instead. `select` fast-forwards onto the
  dispatch basis, `apply` is path-disjoint (three-way for a worktree,
  whole-path post-images for a container), `release` exports the delta to a
  retention path in every lane before dropping the record — a container lane's
  already-ended manifest lands under `.yaah/proposal-releases/<id>` so the work
  survives the proposal's consumption, and the settlement envelope's `retained`
  names the exported path — and `discard` removes the worktree or manifest. On the
  host-target container lane, `select`/`apply` never delete a path the parent
  had not committed at dispatch (the basis capture stages untracked files), so
  such a delete is dropped and named in the settle note. A
  rejected attempt never touches the parent tree. The default basis is the
  parent's workspace captured at dispatch; `delegate(base_ref: <ref>)` names a
  different one, seeding the world at that commit and measuring the proposal's
  delta against it. Because `select` fast-forwards onto the basis, a
  `base_ref` proposal settles with `apply` whenever the ref names a commit
  other than the parent's HEAD: its basis is deliberately some other commit, so
  `select` fails closed by design, while `apply` lands when the parent's
  CURRENT content on the proposal's own paths still matches the stored basis. A
  `base_ref` naming HEAD is not such a case and settles with `select` — but
  only while the parent's working tree still matches that commit: the basis is
  the commit's tree, not the captured working tree, so an uncommitted edit
  makes `select` fail closed there too. The apply comparison just described is
  a content comparison against the basis, not a commit-time one, so a basis
  behind HEAD — and any divergence that predates the dispatch — is more likely
  to be refused as a path overlap; that refusal is the correct report of a real
  conflict, not a defect.
- **Report roles.** A role whose frontmatter declares `output: report`
  decouples the output contract from the substrate (yaah-7yf): a report that
  can mutate runs in an isolated report world (worktree or container) so
  scratch writes, builds, and test runs stay off the parent tree, but returns
  the report text directly — no proposal is sealed and nothing needs settling;
  the report world is torn down when the dispatch returns. A report role that
  carries no tool capable of changing the workspace skips the fork entirely
  and runs directly on the shared workspace, so its reads see fresh data.
  Roles that declare nothing keep the proposal lane, and an explicit
  `output: proposal` always seals.
- **Supervised lane upgrade.** With an explicit `supervisor.enabled: true`, a dispatch that lane routing would run directly on the shared workspace — and whose role can change the workspace — is upgraded to the report lane (an isolated worktree forked at HEAD, or at `base_ref` when the dispatch names one), so its work is revertable by construction. Today's role routing already isolates a workspace-mutating dispatch (proposal or report lane, both of which own a world) and reaches the shared lane only for a role that cannot write, so in a default session this upgrade is a GUARD rather than the mechanism: it fires for a lane source that is not the role registry — a plugin or hand-built `LaneForRole` routing a mutating role to shared while a retained runtime exists (not the nested seam: a nested dispatch has no retained runtime and is refused under `require_reversible` instead) — and what a default session actually gets from supervision is the second promise: a pre-run snapshot that cannot be captured fails the dispatch instead of letting it run unrevertable, for a dispatch whose scope owns an isolated world; a dispatch on the session's shared sandbox was never revertable, so a capture failure there does not abort it. A read-only role is never upgraded: it can write nothing a revert would undo, and it keeps the shared lane's fresh reads. Two consequences: the dispatch does not see the session's uncommitted working-tree edits, and under `supervisor.require_reversible: true` a per-call `revertable: false` and any NESTED dispatch (a sub-agent calling `delegate`) are refused at the tool boundary — a grandchild would otherwise write on the session tree, where the parent's revert cannot reach it.
- **Supervisor policy modes.** `supervisor.policy` (default `none`) decides who runs the meta-agent supervision loop over the session's dispatches (design §4.7–§4.9). `agent` registers the `supervise` tool so the DISPATCHING AGENT's own turn cycle is the loop. `headless` runs a host loop instead: one stateless JSON-mode completion per tick over the rendered snapshot, with the locked v1 meta-prompt as the system prompt — no conversation, no tools, and a required `supervisor.policy_model` (missing is a load-time validation error). Both modes apply every decision through the same Batch arbiter (cooldowns, action mask, intervention cap, stop > revert > redirect > steer precedence, revert preconditions) and record every action — taken or dropped — into the dispatch envelope and the trace. Under `headless` one loop serves all of the session's supervised dispatches (the batch's membership is the live descendant scopes), and it never outlives them: it stops when the last supervised dispatch settles, and session teardown stops and joins it before the rules service closes.
- **Shared mode.** `agents.subagent.mode: shared` is the explicit
  direct-to-host opt-out. Without a trace store, or in a containerd/isolated
  session, the retained lane is not available and dispatches use the direct
  lane.
- **Result envelope.** Every lane — proposal, report, shared, error, and
  background completion — returns the same typed envelope (yaah-was9.1). Its
  shared fields are `status`, `dispatch_id`, `role`, `lane`, `world`, `model`,
  `duration_ms`, `stop_reason`, and `result` (the raw report text). The
  proposal lane adds `proposal_id`/`files`/`diff`/`next`, plus — on the
  dispatch, `show` and `list` surfaces — `selectable`/`selectable_reason`
  (whether `select` is expected to land now, and why not when it is false; a
  true is advisory and the kernel still fails closed). A failure adds
  `error` (untruncated), `partial`, and `recovery` (`retryable` +
  `recommended`, derived from `stop_reason`). A background completion arrives
  later as a follow-up carrying the same envelope, and `subagent_jobs
  status`/`wait` expose a bounded `result` plus `result_available` for
  terminal jobs.
- **Turn checkpoints.** A role whose config sets
  `agents.subagent.roles.<role>.turn_checkpoints: true` captures workspace and
  conversation before each turn, so a turn that fails in the tool phase or
  exhausts its iteration budget rewinds instead of losing the attempt.
- **Continuation.** Any open worktree proposal with a captured transcript can be
  carried forward, not only a turn-exhausted one. `proposal continue` re-runs it
  for `extra_turns` more turns (default 5, max 50), seeded from its captured
  conversation and sealed workspace, and seals a superseding proposal; the
  original is discarded so settlement stays consume-once. `proposal fork` does
  the same but leaves the original open, so one attempt can be branched into
  several continuations and compared. A continuation is a fresh clone with its
  own worktree and scope, so it cleans up at settlement like any other proposal.
  A continuation that itself exhausts its budget is eligible again. Only one
  operation per proposal runs at a time — settlement verbs and `continue`/`fork`
  mutually exclude, and an in-flight refusal is retryable — so issue them
  sequentially. Container-lane proposals cannot be continued: their world ended
  at seal. Every re-run gets a new workspace root, so steer it with
  repo-relative paths; paths from a prior run are refused by containment. The
  sealed envelope's `notes` records `continued from <id>` (or `fork of <id>` for `fork`) plus
  `(original discarded)` for `continue`, and `(no delta vs parent)` when the
  re-run produced the same delta.
- **Threading.** `delegate(seed_from: <proposal_id>, seed_mode: workspace)`
  starts a new dispatch — its own role, prompt, and toolset — from a retained
  proposal's sealed workspace, in a fresh clone; the source proposal stays open.
  `seed_mode: conversation` also carries the captured messages and is same-role
  only. Worktree lane only; report-lane roles cannot be seed sources. The same
  new-workspace-root rule applies.
- **Naming a basis.** `delegate(base_ref: <branch|tag|commit>)` is the third
  basis source next to `seed_from` and the default capture, never a modifier of
  either (passing `base_ref` with `seed_from` or `seed_mode` is refused). The
  ref is resolved in the PARENT repository before the worktree exists, peeled
  to a commit (`^{commit}`), checked present, and turned into the synthesized
  workspace state the fork applies — so a worktree is still created at HEAD and
  then seeded, exactly as for threading. Consequences: a ref must already be
  present locally, because `git fetch` is a write refused inside a dispatch
  world, so an unfetched `origin/main` is refused with a message saying so; a
  ref carries no uncommitted state; the world may be a project or report
  worktree but never a container or shared one; and the proposal settles with
  `apply`, not `select`, when the ref names a commit other than the parent's
  HEAD (a `base_ref: HEAD` dispatch stays selectable, but only while the
  parent's working tree still matches that commit). A base-ref dispatch records
  no basis/repo divergence warning — the mismatch is the point.
- **Durable proposals.** A worktree proposal's conversation, result, and
  dispatch params are carried by the sealed output itself (execution snapshot +
  metadata + retained diff), and at startup the proposal registry is rebuilt
  from the kernel-recovered scopes and sealed outputs. A recovered proposal can
  be listed, shown, settled, and continued after a restart; an output without
  proposal metadata is reported and skipped. Proposal ids embed a timestamp
  plus a per-boot sequence suffix: the suffix restarts at `:1` after a restart,
  so treat the whole id as opaque and never assume monotonic suffixes across
  boots.
- **Stop reason.** Dispatch and continuation envelopes carry `stop_reason` —
  `completed`, `turn_budget`, `iteration_budget`, `max_tokens`, `timeout`,
  `halted`, `canceled`, or `provider_error` — so the orchestrator can choose
  continue, fork, or redispatch without parsing the report prose.

Because every retained dispatch is isolated, several can be compared safely:
issue two or three calls for one task in a single turn, read the proposals,
keep one, and discard the rest.

A worktree contains tracked files only. Gitignored build inputs must be
recreated by `retained_worktree_bootstrap`. See
[configuration.md](./configuration.md#retained-worktrees-and-turn-checkpoints)
for the worktree prerequisites and tuning.

`yaah -w[=name]` (or `agents.default.work_units.enabled: true`) puts one
isolated root worktree between the orchestrator and its subagents: proposals
are cut from and settle into that root instead of the launch repository.
Several subagents can share it; `-w` starts a new session and cannot be
combined with `--resume` or `--session`, and `work_units.enabled` is refused
with `--resume` rather than creating a fresh root that hides sealed proposals.
When a session has several work units, pass `delegate(work_unit: "wu:<name>")`
to choose which root a dispatch is based on and settles into; the `proposal`
tool finds the owning unit by proposal id. See
[work-unit root worktrees](./configuration.md#work-unit-root-worktrees).

## Evidenced contracts

Every sub-agent returns a structured response with a contract heading and
fields marked as `evidence` (raw tool output: commands, exit codes, file
paths, URLs) or `interpretation` (synthesis: findings, confidence,
summaries). Evidence fields can be trusted directly; interpretations are
spot-checked when confidence is low. This avoids re-running work the team
already did.

## Report and shared results are retained, not just inlined (yaah-tv32)

A report-lane dispatch owns an isolated world that is torn down when it returns,
and a shared-lane dispatch never had one, so neither leaves a proposal or a
worktree to read a report back out of. Both therefore retain their full report
on a terminal record in the session's jobs registry before returning: the
envelope carries a bounded head plus a marker naming the total byte count and
the `subagent_jobs status` call (`result_offset`/`result_limit`) that pages the
rest, consecutive pages concatenate to the retained text exactly, and the record
is visible in `subagent_jobs list` and survives a resume when the session has a
job store. That retention needs the session's jobs registry: a dispatch built
without one (a hand-constructed tool, a test harness) retains nothing and
carries the whole report inline instead, so nothing is withheld and there is no
route to page. `output_limit` keeps its meaning — it bounds what the runner
produced — so paging recovers what the envelope withheld, not what that cap
withheld.
A run the generator stopped short is separate and is now reported honestly: a
report cut at the provider's output token limit, or one that stopped at its turn
budget, comes back `partial: true` with the real `stop_reason` and recovery
advice pointing at a re-dispatch, never as an ordinary completion.
