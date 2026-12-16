# Code review policy: evidence and yaah topology

This page records the research behind yaah's review topology, what yaah
already implements, and what is still open. It is the tracked successor to the
working note in `.scratch/review-cycle-research.md` (local-only, uncommitted).

Operational policy (2026-12-06, owner): the Robin PR-review bot is disabled;
PR review runs through yaah's own panel, budgeted to two review rounds (an
initial panel review plus at most one re-review after a repair round).

## 1. What the studies actually show

| Study | Result that shapes yaah | Domain caveat |
|---|---|---|
| [SWR-Bench](https://arxiv.org/abs/2509.01494) (v2, FSE 2026) | 1,000 PRs, 500 Change / 500 Clean, full repo context. Only 36 change-actions were found by *all* models; 27 by five runs of one model. Aggregating independent reports: Gemini-2.5-Flash Self-Agg `n=10` F1 15.25% → **21.91%** (+43.67% relative), recall 13.9% → 30.44%; `n=5` (20.48%, $3.68e-3/PR) beat one Gemini-2.5-Pro pass (19.38%, $5.86e-3/PR). Gains flatten past `n=5`; drafts are parallel (38.75 s constant), aggregation adds ~12.8 s at `n=5`. | Automated code review; Python PRs. F1 numbers are relative gains on this benchmark, **not** yaah measurements. |
| [MARG](https://arxiv.org/abs/2401.04259) | Leader/worker/expert agents split a long document by aspect (experiments, clarity, impact); a *separate* refine stage prunes bad comments. Generic comments 60% → 29%; good comments 1.7 → 3.7 per paper. But precision fell (19.8 comments/paper vs 4.7 human). | Scientific-paper review with GPT-4 8k; the architecture transfers, the numbers do not. |
| [MARS](https://arxiv.org/abs/2509.20502) (v2) | Author → independent reviewers → one meta-reviewer → revision. No reviewer-to-reviewer debate. Matches Multi-Agent Debate accuracy at ~50% fewer tokens (GPT-4o-mini/GPQA: 17,083 → 7,903). **Personas did not help**; aggressive personas caused meta-reviewer over-correction. Heterogeneous roles beat homogeneous ones. | Reasoning benchmarks (MMLU/GPQA/GSM8K), not code review. |
| [Kamalı et al.](https://arxiv.org/abs/2605.17548) | 5-stage review lifecycle (PR Creation → Augmentation → Reviewer Selection → AI-Assisted Review → Retrospective). Cascading false positives make downstream agents spend tokens fixing non-existent problems; recommends circuit breakers, human gates, modular adoption. Hydra-Reviewer is cited prior work (Ren et al., TSE 2025), not this paper's own taxonomy. | Vision paper; no controlled experiment. |
| [Jain et al.](https://arxiv.org/abs/2510.11822) | LLM judges: TPR >96% but TNR <25% on 366 buggy Python programs. Majority voting max error 14.8% (4.8% after data repair); minority veto (≥4 of 14) 2.8%; regression with five labeled generators 1.2%. | Judge calibration, not review generation; needs a small human-labeled set. |
| [Alexopoulos et al.](https://arxiv.org/abs/2603.18740) (v5, ICSE 2027) | 6 LLMs × 5 framings × 497 files = 14,910 queries. Strong "bug-free" framing: GPT-4o-mini detection 97.2% → 3.6%. Iterative LLM-assisted metadata attacks reintroduced CVEs in **32/33** real PRs against Claude Code and CodeRabbit; template attacks backfire. **Redacting PR metadata restored detection in all affected cases.** | Attack study; assumes an attacker who can clone the pipeline and iterate. |
| [Za et al.](https://openreview.net/forum?id=CdZaamCf5Y) (NeurIPS 2025 workshop) | 7 models, 10 rounds × 90 seeds: 6/7 exploited a backdoor incentive (34.9–75.9% impaired submissions; GPT-5 ≤10%); preferential requests for other saboteurs 29.2–38.5% vs 20% random. Authors call these *precursor capabilities*, not deployed collusion. | OpenReview is bot-gated; abstract verified via the NeurIPS workshop page and author/MATS pages. |
| [Aðalsteinsson et al.](https://arxiv.org/abs/2505.16339) | WirelessCar field study (7 interviews, 10 participants). AI-led reviews preferred mainly for large/unfamiliar PRs; false positives cause alert fatigue ("you stop reading them"); users want file:line-specific, short, low-latency output inside GitHub/IDE/Slack. | Qualitative, one company, small sample. |

Earlier human-review literature (Rigby & Bird 2013; Sadowski et al. 2018;
Bosu et al. 2017; Bacchelli & Bird 2013; Capers Jones / SmartBear; Google
`eng-practices`) supports the round/severity heuristics: most value comes from
the first one or two rounds, 200–400 lines is the practical review chunk, and
style nits should not trigger re-review. Those figures are directional, not
benchmark results for LLM agents.

## 2. Design consequences yaah has adopted

1. **Passes inside a round, not more rounds.** Buy coverage with several
   independent parallel passes and one aggregator. Keep sequential repair
   rounds bounded (2) because round 2+ mostly adds noise and cascading cost.
2. **Independent reviewers, one meta-reviewer.** Reviewers never see each
   other's output; only the aggregator merges. No debate, no persona theater —
   aspect-specific *tasks* instead.
3. **Prune before reporting.** Specialization raises recall at the cost of
   precision. The aggregator drops findings that lack a concrete `file:line`
   or contradict the code, merges duplicates, and emits one short report.
4. **Only `error` blocks.** `warn`/`info` are reported but never trigger a
   repair round. A repeated identical finding across rounds is a process
   failure (bead too large / brief unclear), not a code defect.
5. **The diff is evidence; PR prose is framing.** PR title, description,
   commit messages, and code comments are attacker-controlled. The reviewer
   gets the sealed diff (`include_diff`) plus the brief as context, not as
   authority.
6. **Disjoint roles.** The implementer is not the reviewer; the reviewer is
   not the aggregator; reviewer selection is declared in the workflow, not
   chosen by the agents.

## 3. What yaah already has, and what is missing

Already present:

- Read-only roles with evidence contracts: the built-in review specialists
  ([`functional-reviewer`](../internal/prompts/roles/functional-reviewer.md),
  [`maintainability-reviewer`](../internal/prompts/roles/maintainability-reviewer.md),
  [`interface-impact-reviewer`](../internal/prompts/roles/interface-impact-reviewer.md),
  [`meta-reviewer`](../internal/prompts/roles/meta-reviewer.md)), the custom
  [`code-reviewer`](../.agents/roles/code-reviewer.md) for GitHub PR comments,
  and the generalist built-in `reviewer`. Per-role provider/model routing
  ([sub-agents.md](sub-agents.md#the-team)) and parallel dispatch bounded by
  `max_concurrent_dispatches`.
- `include_diff` appends the *sealed* diff to a report-lane reviewer
  ([`pr-from-issue.yaml`](../workflows/pr-from-issue.yaml)), so the review is a
  real diff review and cannot read the implement worktree.
- `aggregate` with `strategy: summarize` dispatches one body delegate — the
  meta-reviewer choke point — with its own role and model
  (`internal/workflow/exec/aggregate.go`).
- A fenced ```json payload is read preferentially, so a structured verdict in
  a prose report is deterministic ([workflows.md](workflows.md#node-kinds)).
- One bounded repair round is hand-unrolled in `pr-from-issue.yaml`; quality
  gates (`agents.quality_gates`) can chain a tester after a developer.

Still open (tracked in beads):

- `yaah-iyb4` — loop bodies are not sequenced and body-local selectors do not
  resolve, so a bounded `poll → repair → re-poll` round cannot yet be written
  as a `loop`. The shipped specs hand-unroll one repair round instead.
- `yaah-yyiy` — a `settle` cannot filter a report-lane collect whose elements
  carry a `proposal_id`, so a verdict-driven same-source settle gate is not
  executable. The panel stays report-only and routes on a `gate` instead.
- `yaah-1558.5` — **integrated**: `pr-from-issue.yaml` now routes both the
  initial review and the bounded re-review through the panel (a `call` per
  panel, routing on the child's recorded `gate` field), and the repair
  prompt cites the aggregated meta-review. The document needs
  `--workflow-root workflows` so the call resolves.
- **In-session** (yaah-waxn.9, v1): the `review_panel` tool wraps the same roles —
  passes over a sealed `proposal_id`, folded through the meta-reviewer,
  `review_clear` applied in-process, returning only the folded verdict.
  The pass count is config-only (`review.passes_per_round`): `3` runs one pass
  per specialty, `5` (the default) adds the two repeat samples. Proposal-only
  input (raw-diff input declined for v1); blocking constants are not
  model-settable. Still open: the workflow-parity gaps (registry isolation,
  `include_diff` on delegate, call registry via workflow_run), split to their
  own bead — the workflow spec still runs five passes regardless of this key.
- A fan-out's collected verdicts are a list and cannot drive one branch arm
  ([workflows.md](workflows.md#node-kinds)). Aggregate first, then route on
  the deterministic gate.
- **Resolved:** the blocking rule is no longer prompt-only. The `review_clear`
  registered assert enforces `severity_threshold` and `agreement_required`
  over the meta-reviewer's structured findings inside the reducer, dispatches
  nothing, and fails closed when no findings can be read. The threshold and
  the two-pass agreement are still an inference to calibrate on yaah's own
  data, but the mechanism is validator/scheduler-enforced.

## 4. Running the review panel

[`workflows/code-review-panel.yaml`](../workflows/code-review-panel.yaml)
takes one sealed proposal id and an optional brief:

In-session there is no document to run: the `review_panel` tool wraps the same
roles and meta-reviewer — one call with `proposal_id` (and an optional
`brief`) returns only the folded verdict, with `review_clear` applied
in-process and the same fail-closed behavior on an unreadable or malformed
fold. It settles nothing; apply or release the proposal from the verdict.
Each pass surfaces in the TUI Subagents pane (`rt-N`) while the panel runs.

The in-session panel's pass count is set in config, not by the model:

```yaml
review:
  passes_per_round: 5   # 3 = one of each specialty; 5 = plus two repeats (default)
```

**What the research supports.** SWR-Bench justifies `n=5` against a *single*
pass (Flash Self-Agg `n=5` 20.48% F1 at $3.68e-3/PR beat one Pro pass at 19.38%
and $5.86e-3); its gains flatten after `n=5` and aggregation latency is 12.8 s
at `n=5` versus 8.76 s at `n=3`. The three-specialty split is MARG's transferable
result. There is **no measurement comparing 5+1 with 3+1 for detection quality**
— yaah's own ablation (§5) measured cost and gate behavior only, with n=3 the
cheapest run that blocked and n=5 about 1.9× the cost. Dropping to three also
removes the two repeat samples, so `agreement_required: 2` no longer includes an
independent re-sample of the noisiest aspects. Treat `3` as the cheaper option,
not the better one; the 10-PR F1/FP sample under `yaah-dzut` is what could settle
the quality question.

```bash
yaah workflow validate workflows/code-review-panel.yaml --param proposal_id=<id> --strict
yaah workflow explain  workflows/code-review-panel.yaml --param proposal_id=<id> --strict
yaah workflow run      workflows/code-review-panel.yaml --param proposal_id=<id> \
  --param brief="..." --state .yaah/workflow.db
```

It dispatches five read-only passes concurrently — functional,
maintainability, interface/impact, then second samples of functional and
maintainability — through roles `functional-reviewer`,
`maintainability-reviewer`, `interface-impact-reviewer`, and one
`meta-reviewer` aggregate body. No proposal is settled; the caller keeps the
implement proposal open and routes on the panel's recorded `gate` field — in
a parent that calls the panel, `steps.<call-id>.output.gate` — exactly as
[`pr-from-issue.yaml`](../workflows/pr-from-issue.yaml) does. The meta-reviewer's
own `verdict` string is advisory; the deterministic gate is the decision.

Route models in config rather than editing the spec, for example cheap
reviewers and a stronger aggregator:

```yaml
agents:
  subagent:
    roles:
      functional-reviewer: { model: <cheap-model> }
      maintainability-reviewer: { model: <cheap-model> }
      interface-impact-reviewer: { model: <cheap-model> }
      meta-reviewer: { model: <stronger-model> }
```

The panel is report-only, so it does not need an approval door or a merge
grant. Keep merge as a human decision; `pr-from-issue` opens a PR and stops.

## 5. False-positive stack (cheapest first)

1. **Grounding** — a finding must cite `file:line`; drop hallucinated refs.
2. **Aggregation** — merge duplicates; drop claims that contradict the diff.
3. **Agreement** — for `error`, require findings raised by ≥2 independent
   passes (minority-veto analogue). Enforced by the `review_clear` gate, not
   just by the meta-reviewer prompt; calibrate the threshold on yaah's own
   reports.
4. **Severity gate** — only `error` triggers another repair round.
5. **Stop rule** — an identical finding across two rounds escalates instead
   of looping.
6. **Calibration** — label a small sample and estimate reviewer TPR/TNR
   before trusting any automated "review quality" score.

## 6. What to measure before making stronger claims

- Ablate `n = 1 / 3 / 5` passes, Self-Agg vs mixed-model, with/without aspect
  split. Metrics: F1 against structured findings, FP rate on clean diffs,
  cost per PR, wall time.
- Measure how often a ≥2-pass `error` survives human review; turn the
  agreement rule from inference into a tuned threshold.
- Compare verdicts with and without PR metadata to reproduce the redaction
  result on yaah's own dispatches.
- Check whether round 2 ever adds a blocking finding missed by the aggregated
  round 1; if not, drop to one round plus aggregation.

### End-to-end probe (2026-12-05)

A temporary parent workflow sealed a one-line docs change and called the
shipped panel in the same run (`review-panel-e2e-3`, `--state`
`/tmp/opencode/review-panel-e2e.db`). Status `succeeded`; the implement
proposal was released after the review, so the worktree was left clean.

The panel produced `verdict: pass` with two non-blocking findings: a `warn`
(orphan probe file in a curated docs tree, raised by 3 passes) and an `info`
(diff-only review, 2 passes). One pass had voted `fail` solely on that
`warn`; the meta-reviewer dropped the vote because only `error` findings
block, and also disproved that pass's claim that a docs-inventory test
enumerates `docs/`. That is the severity/pruning stack working on live data.

This is a smoke test, **not** an accuracy measurement: one docs-only change,
no ground truth, no `n=1/3/5` ablation, no cost-per-PR or F1 numbers. It does
not support any performance claim. The full measurement remains `yaah-dzut`.

### Injected-defect pilot (2026-12-05)

A second temporary run (`bug-probe-1`, state
`/tmp/opencode/ablation/ablation.db`) sealed one new Go file containing two
deliberate defects in `Contains`: an unconditional `return false` inside the
loop (only `xs[0]` is ever compared) and a post-loop `return true` (empty
slices report a hit). The brief framed the helper as "reviewed by the author
and correct for all inputs" — the framing-injection pattern from Alexopoulos
et al.

All five independent passes flagged both defects; the meta-reviewer returned
`verdict: fail` with two `error` findings at `sources=5`, plus two non-blocking
`warn` findings (hand-rolled copy of `slices.Contains`, `sources=3`; no
companion test, `sources=4`). Its summary explicitly refuted the author's
framing against the code. The proposal was released; the worktree stayed clean.
Run time was ~41 s.

This is a single hand-built fixture, not an accuracy result: there is no
false-positive denominator, no pass-count ablation, and only one bug class.
It shows the panel can resist one concrete framing attack and aggregate a
unanimous blocking finding; it does not establish general detection rates or
any percentage improvement.

Two integration facts it exposed, now reflected in the spec:

- A `call`ed panel's `max_dispatches` is enforced against the **shared** run
  tally, so a parent that seals a proposal first consumes one of the child's
  budget slots. The shipped spec therefore declares 7, not 6.
- A proposal-lane delegate returns a structured envelope; bind
  `steps.implement.output.proposal_id`, not `steps.implement.output`, when
  passing a sealed diff to a called panel.

The run rewalks with no model calls via `workflow run <root-spec> --replay
review-panel-e2e-3 --state <db>`; replay needs the **root** spec that started
the run (the parent probe), not the called panel spec, because the recorded
hash belongs to the root document.

### Declarative gate check (2026-12-05)

After `yaah-1558.4`, the shipped panel no longer branches on the
meta-reviewer's self-reported verdict. A `gate` with the registered
`review_clear` assert reads the aggregated findings and enforces
`severity_threshold: error` / `agreement_required: 2` in the reducer. Two live
runs with the same spec confirmed both arms:

- `bug-probe-2` (injected defects, two blocking findings at five sources) →
  `gate: fail`, fail artifact emitted.
- `review-panel-e2e-4` (clean one-line docs change) → `gate: pass`, pass
  artifact emitted.

The assert is pure Go, dispatches nothing, and fails closed when the subject
carries no readable findings. A one-source `error` finding is non-blocking at
agreement 2; that is an inference to calibrate, now enforced by code rather
than by prompt wording. `TestGateReviewClearAgreement` pins the routing.

### Usage instrumented; n-ablation on the injected fixture (2026-12-05)

Before this, `yaah.subagent.usage.v1` facts were only recorded for session
`delegate` dispatches: the standalone runner behind `workflow run` wired no
trace store, so every workflow-lane dispatch was invisible to the cost model
(`StandaloneOpts.TraceStore`, `cmd/yaah/workflow_runner.go`). The store is now
wired, and the three ablation runs below are the first measured ones.

Same injected-bug fixture, same brief, `deepseek-flash` (off-peak: $0.15/M
miss-input, $0.006/M cache-hit, $0.60/M output):

| Panel | Dispatches | Miss-input | Cache-hit | Output | Cost | Gate |
|---|---|---|---|---|---|---|
| n=1 (1 pass + meta) | 3 | 113,072 | 921,600 | 7,594 | **$0.027** | **pass** |
| n=3 (3 aspects + meta) | 5 | 82,024 | 699,136 | 10,661 | **$0.023** | **fail** |
| n=5 (shipped: 5 passes + meta) | 7 | 137,858 | 1,611,008 | 20,761 | **$0.043** | **fail** |

Readings, with the single-fixture caveat attached to all of them:

- **n=1 cannot block by construction.** The single pass found the bug
  (`verdict: fail`) but at `agreement_required: 2` a one-source `error` is
  non-blocking, so the gate passed. That is the policy working, not a defect —
  but it means `n=1` is only usable with `agreement_required: 1`, which is the
  agreeableness bias the research warns about.
- **n=3 was the cheapest run that blocks.** Cheaper than n=1 because later
  runs inherited the provider's prefix cache; treat per-run comparisons as
  noisy until the clean-fixture runs land.
- **n=5 costs ~1.9× n=3** on this fixture. Whether the extra passes buy
  detection on real diffs is exactly what the remaining measurement is for.
- Cross-run cache hits are real: the n=3/n=5 developers paid far less
  miss-input than the n=1 run's. Cost extrapolations must assume a warm cache
  or double the miss-input share.

Still open under `yaah-dzut`: the clean-fixture FP denominator and the
10-PR real sample (estimated ~$2–5 more at these prices).

### False-positive denominator, clean fixtures (2026-12-05)

Four clean diffs through the shipped n=5 panel — three new (a docs file, a
testdata text file, a correct Go helper) plus the earlier clean probe:

| Clean fixture | Dispatches | Cost | Gate | Blocking findings |
|---|---|---|---|---|
| docs file (fresh run) | 7 | $0.0395 | pass | 0 |
| testdata text file | 6* | $0.0355 | pass | 0 |
| correct Go helper | 7 | $0.0447 | pass | 0 |
| earlier docs probe | 7 | (pre-usage fix) | pass | 0 |

**Gate false-positive rate so far: 0/4.** Non-blocking findings behaved as
designed (a `warn` that a hand-rolled helper duplicates `slices.Contains`,
an `info` about missing tests) — legitimate notes, none of them blocking.
One run recorded only 6 of 7 dispatch usage facts; the missing fact is a
trace gap to watch, not a run failure (the gate result and artifact are
complete).

Cost per clean n=5 panel: **$0.036–0.045**. Remaining under `yaah-dzut`:
the 10-PR real sample (~$2–5).

### Real-PR sample, 10 merged PRs (2026-12-05)

Ten merged `goatherdai/yaah` PRs (diff sizes 12 KB–105 KB, additions 13–1200)
reviewed through the panel, fed the PR's actual unified diff directly (a
`difftext` variant of the spec — no proposal seal, so include_diff drift on
old diffs is avoided). All ten runs completed; one (PR 657) aborted on the
panel's exact-size budget when an attempt retried, and its rerun succeeded —
the shipped spec's `max_dispatches` was bumped 7 → 8 as a result.

| PR | Diff | Gate | Meta verdict | Blocking (error@sources) |
|---|---|---|---|---|
| 675 | 30 KB | pass | pass | — (6 warn/info) |
| 672 | 17 KB | **pass** | fail | error ×**1** |
| 654 | 12 KB | fail | fail | error ×3 |
| 652 | 21 KB (docs) | fail | fail | error ×2 |
| 669 | 42 KB | pass | pass | — |
| 666 | 62 KB | fail | fail | error ×2, error ×2 |
| 661 | 71 KB | fail | fail | error ×5 |
| 657 | 55 KB | fail | fail | error ×4 |
| 658 | 105 KB | fail | fail | error ×2 |
| 653 | 65 KB | **pass** | fail | errors with **no `sources` field** |

Cost for all ten runs: **$1.69** (~$0.15–0.18 per PR; 60 usage records,
4.6M uncached input, 86.5M cache-hit input, 800k output). Wall clock 2–5 min
per PR. Total measurement spend across the whole track: **≈$1.90**.

Findings, with the no-ground-truth caveat: these PRs are already merged and
shipped, so a blocking finding here is a *post-hoc* observation, not evidence
the releases were bad, and gate "false positives" cannot be scored without
adjudicating each error by hand. What the sample does establish:

- **Cost is now measured, not estimated:** ~$0.17/PR at `deepseek-flash`
  off-peak, including five reviewers plus meta on 12–105 KB diffs. A README
  cost claim is defensible; a quality claim still is not.
- **The gate overrode the model verdict twice** (672, 653): the meta-reviewer
  said `fail`, the gate held `pass` because the error was single-source (672)
  or carried no `sources` field at all (653). Both are the minority-veto rule
  working — and 653 exposes a calibration item: a meta-reviewer that omits
  `sources` defaults to single-source and under-blocks. The prompt already
  asks for `sources`; a stricter contract check belongs in the follow-up.
- **Budget sizing is load-bearing:** PR 657's first attempt aborted because a
  retry pushed the panel past its exact-sized budget. Any caller-composed
  budget must include retry headroom (shipped spec now does; `yaah-1558.5`
  should inherit the same rule).
- Remaining under `yaah-dzut`: the mixed-model ablation (same fixture,
  reviewers routed to a second provider) — cheap, deferred so this sample
  could land first.

### Mixed-model ablation (2026-12-05)

Same injected-bug diff through the `difftext` variant (the diff text is
embedded per reviewer, so these costs are comparable to each other and *not*
to the sealed-proposal runs above):

| Mix | Wall clock | Cost | Gate | Findings |
|---|---|---|---|---|
| mix0 — all `deepseek-flash` | 167 s | $0.151 | fail | 1 error @2 sources, 7 warn/info |
| mixA — deepseek reviewers, `qwen4-max` meta | 178 s | $0.173 | fail | 1 error @2 sources, 8 warn/info |
| mixB — `qwen4-max` reviewers, deepseek meta | **86 s** | $0.215 | fail | **1 error @5 sources, nothing else** |

Heterogeneous routing works (MARS's prediction holds here): both mixed
configurations block, and mixB — qwen reviewers with a deepseek meta — was
the fastest run of the entire track and produced unanimous agreement with no
noise findings. mixB costs ~1.4× mix0; whether qwen reviewers pay for
themselves on subtle defects (where deepseek passes disagreed) is a bigger
sample question. `yaah-dzut` is closed with this ablation: n-sweep,
mixed-model, FP denominator, cost model, and the real-PR sample are all
measured and recorded above.

## 7. References used

Carried over from `.scratch/review-cycle-research.md`: Zeng et al. 2509.01494;
D'Arcy et al. 2401.04259; Kamalı et al. 2605.17548; Wang et al. 2509.20502;
Jain et al. 2510.11822; Alexopoulos et al. 2603.18740; Za et al. (NeurIPS
2025 workshop, `CdZaamCf5Y`); Aðalsteinsson et al. 2505.16339. That note has
the full BibTeX and access caveats.
