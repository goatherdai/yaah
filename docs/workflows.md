# Workflows

A workflow is an orchestration written down: a YAML or JSON document
(`yaah.workflow/v1`) that names what should be dispatched, in what order,
with what prompts, budgets, and settlement verbs. The document is the
artifact a team reviews; `yaah workflow validate` checks it, `explain`
diagrams and prices it, and `run` executes it — deterministically, with
every dispatch, proposal, and settlement recorded.

This file is the user guide and reference; the design source is
[workflow-dsl-plan.md](workflow-dsl-plan.md), whose §9 the
[security model](#security-model-and-threat-surface) below states
operationally.

## The idea in one example

```yaml
apiVersion: yaah.workflow/v1
kind: Workflow
metadata:
  name: audit-one-module
spec:
  budgets:
    max_dispatches: 4
    max_concurrent_dispatches: 2
  steps:
    - id: audit
      kind: delegate
      role: developer
      lane: report
      prompt: |
        Audit inventory/a_models.py and report its public functions.
    - id: find
      kind: emit
      needs: [audit]
      value: "{{ steps.audit.output }}"
      path: audits/a_models.md
```

Four facts are the whole surface:

- **The document decides.** Which nodes exist, what each dispatch says, how
  many may run at once, and what gets written — all from the spec. The
  document decides the *orchestration*; host configuration decides the
  *capabilities* (roles, network, worlds, model).
- **`needs` is the graph.** Independent steps run concurrently up to the
  document's cap; `needs: [a, b]` runs after both.
- **Every proposal gets exactly one disposition.** A `lane: proposal`
  dispatch seals a retained proposal; a `settle` node applies, selects,
  releases, or discards it. A run that ends with an open proposal fails by
  rule, not by accident.
- **Fail closed, everywhere.** A document that does not validate does not
  run. Unknown fields, oversized prompts (64 KiB), and unbudgeted loops are
  refused with a stable `WFxxx` code and the node path that caused it. A role
  the host does not delegate to produces WF030, a **warning** — refused only
  under `--strict` (see [Validation and the WF codes](#validation-and-the-wf-codes)).

## Document anatomy

```yaml
apiVersion: yaah.workflow/v1   # required, only v1
kind: Workflow                 # required
metadata:
  name: my-workflow            # required; stable identity
  version: 1.0.0               # optional
spec:
  params: ...                  # declared parameters, with types
  defaults: ...                # lane/network/grants inherited by dispatches
  budgets: ...                 # ceilings the scheduler enforces at runtime
  on_abort: ...                # disposition of proposals left open on an aborted run
  steps: ...                   # the node list; ids required on top level
```

- **`params`**: declared up front; a spec may not reference an undeclared
  param. `run --param name=value` and `--param name=json` bind them.
- **`defaults`**: `lane`, `network`, `grants` — inherited by every
  `delegate`, and narrowing is the only direction: a step may tighten its
  host-given ceiling, never raise it.
- **`budgets`**: `max_dispatches` (the scheduler stops the run when crossed),
  `max_concurrent_dispatches`, `max_wall_clock_seconds`, `max_tokens`. These
  are runtime-enforced, not advisory: a run that lies about its budget is
  stopped at the budget, not the workload (pinned by the bench cost-bomb
  test).
- **`on_abort`**: what a run does with proposals it has not disposed of when
  it ends without succeeding — `halt` (leave them open and report; the default),
  `release_all`, or `discard_all`. It is a document-level declaration, not a
  per-producer one. WF025 demands it wherever a proposal may remain open at
  exit; `workflows/pr-from-issue.yaml` uses `on_abort: release_all`.

## Node kinds

| Kind | What it does | Key fields |
|---|---|---|
| `delegate` | Dispatch one sub-agent on a lane | `role`, `prompt`, `lane`, `grants`, `network`, `world`, `max_turns`, `timeout_seconds`, `output` |
| `fanout` | One body per item of a list | `over` (literal list or selector), `as` (item binding), `max_parallel`, `collect`, `join`, `quorum`, `on_item_failure` |
| `loop` | Repeat a body until a terminator | `max_iterations` (required), `until`, `collect`, `body`, `continue_from` |
| `branch` | Route on a selector | `on` (selector), `cases` entries `value:` + `then:` (a node-level `when` is the condition selector, not a case field), `default` |
| `gate` | Deterministic check | `assert` (registered asserts), or `judge` (a dispatched verdict), `on_pass`/`on_fail` jump labels |
| `select` | Choose one candidate proposal | `candidates`, `judge` or `policy: first_success \| smallest_diff`, `judge` dispatches with the fixed verdict shape |
| `settle` | Dispose proposals: one verb per handle | `proposals`, `where`, `action: select\|apply\|release\|discard`, `policy`, `on_conflict`, `on_empty` |
| `aggregate` | Combine outputs | `inputs` (selector list), `strategy: concat\|json_merge\|summarize`, `body` (for `summarize`) |
| `call` | Run a registered subworkflow | `workflow` (name under `--workflow-root`), `params`, `max_depth` |
| `emit` | Write a value to an artifact | `value`, `path` (a **literal**, not a template; one `emit` per artifact name) |
| `human` | **Not implemented** — declared in the schema so a document can express the intent, but the executor refuses the node (a human response is an approval door v1 does not have) | `prompt`, `on_timeout` |

The registered deterministic asserts are `nonempty`, `all_succeeded`,
`count_ge`, `count_eq`, `diff_within_limit`, and `review_clear`. The last one
implements the review policy from
[code-review-policy.md](code-review-policy.md): with `severity_threshold` and
`agreement_required` it reads structured findings out of the subject (a
`json`-fenced payload in a report wins, and a called workflow's nested outputs
are walked), and passes only when no finding at or above the severity carries at
least that many `sources`. It never trusts the reviewer's own `verdict`
string, and an unreadable subject fails closed. `workflows/code-review-panel.yaml`
uses it in place of a branch on the meta-reviewer's verdict.

Notes worth knowing per kind:

- **`delegate`** with `lane: proposal` seals the sub-agent's work as a
  retained proposal (a real worktree). `steps.<id>.output.proposal_id` is
  the handle a settle node disposes. With `lane: report` (or the default),
  the value is the report text; a report that carries a JSON object exposes
  its fields as `steps.<id>.output.<field>`. Deliver that JSON inside a fenced
  code block tagged `json`: the fenced block is read first, and only a report
  with no fenced payload falls back to the first decodable object in the
  text. The fence is what makes the read deterministic — a report's prose
  holds brace pairs, and a Go `Theme{}` literal in it is a complete, empty
  JSON object, so "the first object in the text" is neither reliably the
  payload nor an error (on a branch it surfaced as `value has no field
  "verdict"` before this rule existed). A fence tagged with any other language
  (or with none) is not a *preferred* candidate, but the whole-text fallback
  still scans it, so a decodable literal in a Go fence can still be read when
  no `json` block yields a payload. A report that fences a schema example
  before its real payload reads the example — the first block that decodes to
  a non-empty object wins.
- **External ACP agents.** A `delegate` role configured with
  `backend: acp` and `acp_agent: <name>` runs its turn in an external ACP
  agent instead of yaah's in-process loop; no new node kind is involved.
  The agent is launched as a child process and driven over stdio, and its
  final text is delivered as the node's report exactly like an in-process
  delegate. Such roles are **report-lane only**: an external agent cannot
  honour a sealed worktree, world grants, goatherd scopes, or proposal
  settlement, so config validation rejects `world: worktree|container`
  for them and a `lane: proposal` delegate must not name one. Usage, model,
  transcript, and stop facts reported over ACP flow into the same node
  envelope; tool calls inside the external agent are not visible to yaah's
  permission middleware. The child is started in the session workspace (or the
  manifest's `cwd`), but yaah cannot sandbox the external process — treat the
  configured ACP agent as trusted code. Permission requests are denied by
  default; an interactive session in `ask` mode prompts the user instead,
  and setting `auto_approve: true` on the agent answers them with
  `allow_once` without asking — an explicit per-agent trust decision. A
  standalone `yaah workflow run` has no approval surface, so there the
  deny default stands. Persistent
  `allow_always` grants are not enabled by any config key. Descendants
  spawned by the external agent are not reaped by yaah.
- **`fanout`/`loop`** bodies are node lists; each item/iteration mints body
  instances (`steps.<id>.items[2].body[0]`, `steps.<id>.iters[1].body[0]`).
  The `collect` accumulates one entry per succeeded item/iteration — the
  body's last node's recorded value — and is readable both by selectors
  (`from: steps.<id>.collect`) and templates (`{{ steps.<id>.collect }}`).
- **`settle`** requires its `proposals` and `where` to read the same source;
  a `where` may filter on the handle identity (`proposal_id`, `producer`) or
  on the other fields the source element carried. The same-source gate pattern
  is therefore ONE collect whose elements carry both the proposal id and the
  verdict, filtered on its own field (`where: {from: steps.review.collect,
  field: verdict, equals: pass}`). Making that shape executable on a review
  fan-out is a tracked follow-on: a report-lane collect retains no proposal, so
  the `proposals` handle must still name a proposal-lane producer today.
  A `where` that reads a *different* source is a cross-step join, which the
  scheduler has no mechanism for — **WF038** refuses it at the door, where it
  used to surface only as a run-time abort (`settle_source_unavailable`) after
  every upstream dispatch had already paid for the work. Express a cross-step
  verdict gate as declared routing: a `branch` on the other step's verdict,
  whose arms settle the same proposal set with their own verbs (apply on the
  pass arm, release on the other). `workflows/pr-from-issue.yaml` is the worked
  example. Note that a branch routes on one scalar — a fan-out's collected
  verdicts are a list, so a fan-out's review cannot drive a single arm.
  The aggregated review topology those constraints shape is documented in
  [code-review-policy.md](code-review-policy.md).
  The fail arm may instead seed a repair delegate from the proposal
  (`seed_from`) and release the source after it: WF021 accepts that arm
  (yaah-m2b6), but keep both arm applies on the default `path_disjoint`
  policy — `three_way` applies on both arms still draw WF023, which has no
  branch-arm exclusivity model.
- **`on_abort`** decides what an unsucceeded run does with the proposals it
  has not disposed of. `halt` (the default) leaves them open and names them
  in the close reason; `release_all` releases each one, which exports its
  worktree to the retention path and is **recoverable**; `discard_all`
  discards each one, which is destructive and is a deliberate opt-in. Choose
  it only when the sealed work is worthless by definition: under
  `discard_all` a failure in *any* downstream node destroys every proposal
  still open upstream, including work that had already passed review.

## Values and templates

`{{ ... }}` segments bind:

- `{{ params.<name> }}` — declared parameters.
- `{{ steps.<id>.output }}` and `{{ steps.<id>.output.<field> }}` — a
  succeeded step's recorded value; structured reports decode on demand.
- `{{ steps.<id>.collect }}` — a container's accumulation.
- `{{ <as-name>.<field> }}` — a fan-out item binding (`as: dep` → `{{ dep.version }}`).
- `{{ index }}` — the item/iteration counter, inside bodies only.
- `{{ run.id }}`, `{{ run.attempt }}` — the run's identity and this attempt.

Selectors (`from`, `over`, `until`, `where`, `when`) are the structured
form: `from: steps.a.output.list` plus at most one predicate
(`equals`, `not_equals`, `in`, `not_empty`, `exists`).

## Validation and the WF codes

`yaah workflow validate` (and `run`, before anything dispatches) decodes,
resolves, and runs five families:

| Range | Family |
|---|---|
| WF001–WF005 | structure: does the document describe a graph at all |
| WF010–WF014 | values: does every value resolve, in scope, in shape |
| WF020–WF029, WF038 | linearity: is every proposal settled exactly once, and does a settle's filter read the set it filters |
| WF030–WF037 | authority and cost: what may it touch and spend, against *this* host |

Findings print as `code path message`, ordered by code then path. Severity
is a contract:

- **Errors** (WF001–WF029, WF038 mostly) mean the document is invalid — it will
  never run.
- **Warnings** (WF030, WF031, WF032, WF033, WF035) are host-relative
  facts: roles, worlds, network ceilings, budget ceilings, configured caps.
  A different host might accept them. `--strict` promotes warnings to
  refusals — CI and self-modification flows should use it.
- **Errors** also include WF034 (unbounded repetition), WF036 (inline secret
  markers), and WF037 (a `gate` with invented assert vocabulary, no single
  condition, no judge, or an empty judge prompt): document-intrinsic
  defects refused on every host, whatever its configuration.

## Commands

```text
yaah workflow validate <spec> [--param n=v]... [--strict] [--json]
                              [--workflow-root <dir>] [--workflow-dir <dir>]...
yaah workflow explain   [<spec>] [--param n=v]... [--json] [--strict]
                                 [--workflow-root <dir>] [--workflow-dir <dir>]...
                                 [--from-trace <run_id> --state <db>]
yaah workflow run       <spec>   [... validate flags ...]
                                 [--run-id <id>] [--state <db>] [--artifact-root <dir>]
                                 [--replay <run_id>]
yaah workflow resume    <run_id> --state <db> [--param n=v]... [--strict] [--json]
                                 [--workflow-root <dir>] [--workflow-dir <dir>]...
                                 [--artifact-root <dir>] [--spec <path>]
yaah workflow list      [--workflow-dir <dir>]... [--json]
```

- **`validate`**: the gate. Report (JSON) kind `yaah.workflow.validate.v1`;
  status `valid`/`invalid`/`unresolved` — a document that never became a
  graph reports one WF001 and no other findings can be trusted.
- **`explain`**: the DAG, the authority union (every dispatch with its
  grants and world), the worst-case cost estimate, and the settlement
  dispositions — before anything runs. With `--from-trace`, it replays a
  finished run's own record instead of the plan and reports divergences
  between the document and what actually happened.
- **`run`**: validate-and-execute. `--state` makes the run durable and
  gives `explain --from-trace`, `resume`, and `--replay` a record to read.
  `--artifact-root` is where `emit`'s `path:` writes, relative to that
  directory; without the flag an artifact lands under the run's own default,
  `.yaah/workflow-artifacts/<run-id>/` in the run's working directory, so a
  report a run produces is written whether or not the flag was passed. The
  resolved working directory is part of a durable run's record, so `resume`
  keeps writing there (see [Durability](#durability-recovery-and-replay)).
  `--replay <run_id>`
  re-derives the same orchestration doors from the run's checkpoint with the
  runner never called (see [Replay](#durability-recovery-and-replay)).
- **`resume`**: continue a durable run from its committed state — every
  node that terminated stays terminated; only work the record does not show
  is dispatched. A finished run is final: resume refuses it (`already
  finished`), because its disposition is a fact, not a todo.
- **`list`**: discovery only — it opens no document and executes nothing.
  Search order is `--workflow-dir` (repeatable, prepended), then
  `workflows/` in the workspace and in each ancestor up to the git
  repository root, then `~/.yaah/workflows`. The git root is the project
  boundary, so a directory above it is never searched. Documents are
  deduplicated by base name and the earlier directory wins; `--json` emits
  `[{ "name", "path", "dir" }]`.
- **Bare names.** `validate`, `explain`, `run`, and `list` share one search:
  each takes the repeatable `--workflow-dir` and resolves a bare name through
  that same order, so `yaah workflow run kickoff` finds
  `workflows/kickoff.yaml` without a path.

Reports: `run --json` emits `yaah.workflow.run.v1` (status, dispatch tally,
per-node states, outputs, artifacts, warnings); `explain --json` emits the
same shape; `explain --from-trace --json` emits `yaah.workflow.trace.v1`
(the typed record set, proposals, settlements, divergences).

### In-session surfaces

The same documents run from inside a session, and every surface resolves
names through the same discovery function (the `--workflow-dir` prefix is
CLI-only; the in-session tools start from the session workspace):

- **Tools.** `workflow_run` and `workflow_list` are on the default belt, so
  the orchestrator can run a spec and read its report without leaving the
  turn. `workflow_run` is always on; an approval gate on it is not shipped yet.
- **TUI.** `:workflow run <spec>` runs a document and renders the report as a
  durable block; `:workflow run` with no spec opens a picker over the
  discovered specs; `:workflow list` prints them. Bare `:workflow` only
  prints usage. A read-only (plan) session refuses `:workflow run`: the
  shared launcher's mode floor applies to every command surface.
- **ACP.** `workflow/list` is advertised read-only for a client's picker, and
  the `/workflow list` / `/workflow run <name>` built-in commands are the
  palette's execution surface: deterministic, model-free, driving the same
  shared launcher the TUI's `:workflow` pair uses. A read-only (plan) session
  refuses `/workflow run` — `workflow_run` is withheld from the belt there,
  and the commands are no bypass around that floor — and a second run while
  one holds the process-wide slot is refused. Progress arrives as
  `yaah/workflow_progress` notifications and the report as an agent message
  chunk (see [acp.md](./acp.md)).

Not shipped: `propose` (model-authored specs plus a bounded repair loop),
`render` (a template gallery and metrics), and an approval-gated
`workflow_run` — the tool is always-on, the gate is outstanding.

## Durability, recovery, and replay

- **Durable runs.** `run --state <db>` commits node state per event, so a
  killed process leaves a record that `resume` continues: no completed node
  is re-dispatched, and no proposal is ever settled twice.
- **The run's tree is recorded.** A durable run writes its resolved workspace
  root (an absolute path) into the record, which is the base of the default
  artifact root. `resume` therefore repairs a run's artifacts in the tree the
  run worked in, no matter which directory the resuming process was started
  from — resuming from elsewhere is no longer a way to scatter one run's
  output across two trees. `--artifact-root` on the resume still wins, and a
  record written before the field existed falls back to the resume process's
  working directory (the old behavior). `run --replay` uses the recorded tree
  the same way.
- **Adoption** of a crashed session's orphaned worktree is a host command,
  not a graph edge: `yaah goatherd` scans the durable trace and reports the
  adopted worktrees. The workflow surface's part is reporting — the
  `orch-recovery` bench spec delegates the scan and emits `recovery.txt`.
- **Replay** (`run --replay <run_id>`): re-drive a completed run's
  orchestration through the same scheduler with **no model called**. Recorded
  answers are substituted from the run's checkpoint — each dispatch's
  envelope, each settlement's outcome, each call node's bindings — and the
  original run's own state is untouched (settle answers are replayed from the
  records, never re-merged, so no worktree is touched). Because the answers
  are fixed, replay is *equivalence testable*: what the reducer derives from
  known answers must reproduce the recorded node outcomes and dispositions.
  A record that is not there is refused loudly, never filled in by a model
  call.

Crash/resume determinism is proven at the scheduler core with seeded kill
schedules (`internal/workflow/exec/resume_property_test.go`): a converged
resume equals the baseline run, every proposal settles at most once across
lives, attempt ordinals never repeat.

## Security model and threat surface

A workflow file is untrusted input. This is the threat model the adversarial
security suite (`yaah-0u0v.26`) enforces; §9 of
[workflow-dsl-plan.md](workflow-dsl-plan.md) is the design source. The
inventory below stands alone — each row names the threat, the rule that
refuses it, and the test that pins it.

### Positions

- **The spec proposes; the runtime disposes.** A document is a reviewed
  artifact. It cannot read files, run shell, or call arbitrary tools.
  Its only verbs are dispatch declared roles, emit values, settle
  proposals, and call registry subworkflows.
- **Fail closed.** Every attack in the inventory below either never
  decodes, never resolves to a graph, or produces a diagnostic that names
  the rule (stable `WFxxx` code) and the node path it anchored to. There is
  no code path from a hostile artifact into the checklist.
- **Warnings are host-dependent facts, not verdicts.** Authority and cost
  findings (WF030–WF033, WF035) are printed as warnings by default because
  their truth depends on the host's declared ceilings; `--strict` promotes
  them to refusals. The runtime still enforces the document's *own* declared
  budgets at execution — a spec that runs despite a warning cannot exceed
  the budget it authored.

### Threat inventory

| # | Threat | Defense | Pinned by |
|---|--------|---------|-----------|
| 1 | Oversized spec, node flood, prompt-size bomb, template-depth bomb | decode limits: 1 MiB spec, 256 nodes, 64 KiB prompt, depth 8 | `spec.TestAdvSpec*` |
| 2 | Integer overflow in control fields (`max_iterations`…) | `intValue` range check: out-of-range integers are refused, never truncated | `spec.TestAdvIntegerOverflowIsRefused`, `spec.FuzzParse` |
| 3 | YAML alias-expansion bombs, structural nesting cliffs | yaml.v3's excessive-aliasing and depth limits, pinned by tests | `spec.TestAdvSpecAliasExpansionBomb`, `TestAdvSpecStructuralNestingBomb` |
| 4 | Unknown fields, duplicate keys, trailing data | strict decode: unknown field refusal at the exact key | existing decoder tests; fuzz |
| 5 | Role escalation, imposture | WF030 against the host's role registry | `validate.TestAdvRoleEscalation` |
| 6 | World and grant escapes: climbing grants, absolute paths, overlapping grants, emit artifact escapes | WF031; world-relative holds without host config | `validate.TestAdvWorldEscape`, `TestAdvGrantEscape`, `TestAdvEmitArtifactEscape` |
| 7 | Network widening past the host ceiling | WF032 | `validate.TestAdvNetworkWidening` |
| 8 | Cost bombs: budget widened, loops × loops over budget, unbounded loop/fanout, turns/tokens widened | WF033–WF035; the declared budget is enforced by the scheduler at runtime | `validate.TestAdvCostBombs`, `cmd.TestWorkflowRunRefusesCostBombAndEscapes` |
| 9 | Call traversal (`../outside`, file extensions), unregistered names | call names are a registry charset resolved under `--workflow-root` only; WF002 | `validate.TestAdvCallTraversal` |
| 10 | Invented assert vocabulary | WF037: asserts are a fixed registry | `validate.TestAdvGateInventedAssert` |
| 11 | Inline secrets in spec text | WF036 markers: private keys, bearer lines, `AKIA`, GitHub/GitLab/Slack/npm/Google tokens, `sk-` keys, JWTs | `validate.TestAdvInlineSecretsBattery` |
| 12 | Prompt injection in spec text and interpolated report values | Spec text is data; undeclared template references never resolve, so injection cannot exfiltrate out-of-scope values | `validate.TestAdvInjectionPayloadIsData` |
| 13 | Decoder/validator panics or hangs on hostile bytes | standing fuzz harnesses | `spec.FuzzParse`, `validate.FuzzValidate` |

### Self-modification gate

When an orchestrator emits a spec, it must travel the same road a human
author's does: `validate` → `explain` → dry-run → `run`. The commands enforce
the gate mechanically — `run` runs the same analysis as `validate` and refuses
before any dispatch when it fails (under `--strict`, on the first warning).
There is no API surface that executes a document the analysis refused. A
separate approval gate on the in-session `workflow_run` tool is outstanding
(see [In-session surfaces](#in-session-surfaces)).

### Accepted risks

- Warning-class findings default to proceed: a host that runs a warningful
  document without `--strict` is trusting its own configuration to make the
  warning false. Declared-budget runtime enforcement is the backstop.
- Secret markers are shape heuristics: a credential outside every marker is
  not caught by WF036; the emission gate and role confidentiality are the
  remaining lines.
- yaml.v3 library limits are external: pinned by tests today, but a future
  parser swap must re-earn both pins.

## Examples

Checked in and validated by CI (`TestBenchSpecsValidate`,
`TestExampleSpecsValidate`):

- **Bench tasks** — each `bench/orchestration-tasks/orch-*/spec/workflow.yaml`
  is a task from the orchestration bench expressed as the document:
  `orch-fanout` (parallel audits), `orch-settle-discard` (discard path),
  `orch-guard` (supervised retry loop), `orch-quality-gate` (bounded repair
  through a gate), `orch-escalation` (honest refusal to fabricate),
  `orch-recovery` (report the adopted worktree). Each has a model-free CI
  run (`cmd/yaah/workflow_bench_spec_test.go`,
  `workflow_bench_run_test.go`) pinning the dispatch tallies, artifacts,
  concurrency, loop folds, and settlement dispositions from the document
  itself.
- **A real chore** — `examples/workflows/dependency-upgrade.yaml`: the
  dependency-upgrade sweep this repo would actually run (inventory →
  per-dependency retained upgrade → verify → apply what passed, discard what
  did not, report). See its header for the exact commands.

To run one:

```console
$ yaah workflow validate examples/workflows/dependency-upgrade.yaml
$ yaah workflow explain  examples/workflows/dependency-upgrade.yaml
$ yaah workflow run      examples/workflows/dependency-upgrade.yaml \
      --param deps='["gopkg.in/yaml.v3"]' --artifact-root /tmp/upgrades
```

Live, model-backed bench runs stay manual (`bench/orchestration-tasks/spec-run.sh`,
[SPEC-DRIVEN.md](../bench/orchestration-tasks/SPEC-DRIVEN.md)); CI proves
the same runs model-free with deterministic runners, so every artifact and
count above is reproducible without a provider.
