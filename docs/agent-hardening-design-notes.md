# yaah agent-hardening design notes

Status: research notes, not a decision. Written 2026-12-21. No code is included;
these are design-level descriptions so the ideas can be re-implemented cleanly.

## Provenance and reading conventions

- **Source:** a third-party autonomous penetration-testing platform, studied at commit `3bd159f7` (2026-12-21); referred to below as **the source**. A planner agent decomposes a goal into intents, worker agents run real tools, and every action lands in two linked PostgreSQL graphs (asset graph + per-task exploration graph).

- **License caveat (important):** the source is **AGPL-3.0** with an explicit
  use-restrictions clause. Nothing in these notes may be copied verbatim into
  yaah (MIT/Apache). Mechanisms and designs are fair game; the implementation
  must be original.
- **Confidence labels:** every claim carries a `file:line` reference that was
  read and verified (VERIFIED) or is clearly marked INFERRED. yaah-side
  statements are grep-level unless noted.
- **Method:** six independent analyst passes (loop control, approval gate, LLM
  provider layer, sandbox isolation, learning loops, engineering process),
  each cross-checked against yaah's tree. This document is the synthesis.

---

## 1. Provider resilience (addresses yaah's 429 fan-out pain)

The single highest-value area. yaah's review panel fans out five sub-agents on
one zai key and hits `429 [1302]` (a concurrency limit); the source solves the same
class of problem with a four-layer stack yaah only partially has.

### 1.1 Per-profile circuit breaker

**the source mechanism** — `llmpool/health.go:23-186`, persisted by
`server/llmpool.go:30-186`.

- **Soft trip:** three *consecutive* transient failures (429, 5xx, network
  error) open the breaker. One soft trip does not kill a profile; it takes a
  streak.
- **Hard trip:** the *first* occurrence of 401/402/403/404, or of a 200/400
  body that classifies as "quota exhausted", opens the breaker immediately.
- **Cooling-off ladder:** cooldown scales with trip count — 1 minute, then
  5 minutes, then 30 minutes (last rung repeats). After cooldown the profile
  is re-admitted for a half-open probe; a success clears the breaker and drops
  the persisted row entirely, a failure re-arms it.
- **Content-policy refusals are neutral:** they trigger failover for the
  current call but do not affect health state — a model saying "I can't do
  that" is not the provider being down.
- **Persistence:** an async single-goroutine writer coalesces per-profile
  health changes by sequence number and flushes within 5 s on exit; startup
  restores only un-expired cooldown windows. A restart therefore does not
  immediately re-hammer a dead key.
- **Single choke point:** every call path (pool, bound provider, direct)
  funnels its outcome through one record/health entry so no path can bypass
  the health accounting.
- **Never fully empty:** the ordering function always returns at least the head
  profile even if everything is excluded — the stated rationale is that
  stalling the engine is worse than one more failed request.

**Design for yaah** — add a per-provider health state object keyed by
provider id (and key id where a provider has multiple credentials). Persist the
cooldown window (or recompute it from a persisted "opened-at + trip count").
The choke point is yaah's classified retry ladder: the place that already
classifies auth/billing/rate-limit/overloaded (`internal/agent/llm/
errorclassify.go:13-17`) is the natural single writer. Soft-trip on 3
consecutive transient failures, hard-trip on auth/billing, neutral on content
policy, cooldown ladder 1m/5m/30m.

### 1.2 In-flight cap (the actual 1302 fix)

the source does **not** solve this — it caps *rate* (requests per second) per
profile via a single shared limiter on the one provider instance that all
agents on a profile share (`agent/provider.go:44-46, 515-517`). yaah's 1302 is
a *concurrency* ceiling, so the yaah variant is an **in-flight semaphore per
provider/key**: before issuing a request, acquire a slot; block or queue when
the cap is reached; release on completion. The cap should be configurable per
role (the review panel can use a lower cap than the main session). This is the
direct answer to "five sub-agents fan out and 429".

### 1.3 Quota-exhausted vs transient rate-limit

**the source mechanism** — `agent/provider.go:606-661`, `llmpolicy/quota.go:16-36`.

- `IsQuotaExhaustedMessage` matches only explicit balance/billing/credit
  markers, and explicitly *excludes* transient rate-limit phrasing (rpm/tpm,
  "quota metric", "rate limit", "too many requests"). Google-style "quota
  exceeded" that is really a rate limit stays put.
- On a 429 whose body classifies as quota-exhausted, a transport layer rewrites
  the status to **402** so the SDK's built-in 429 retry is bypassed and the
  call fails through to failover immediately — while keeping the body for the
  audit trail. Pinned by a test that asserts an explicit-quota 429 is not
  retried.

**Design for yaah** — yaah's `errorclassify.go` already has `ReasonBilling`
and `ReasonRateLimit` but does not discriminate by body text. Add body
inspection at the classified-retry layer: "exhausted" → rotate credential
now (no backoff); "transient rate limit" → back off and honor Retry-After.
Note the source parses Retry-After *nowhere* in the LLM path; yaah can do better by
reading it for the transient case.

### 1.4 Safe-window failover chain

**the source mechanism** — `llmpool/pool.go:84-160, 289-315`.

- An ordered chain of profiles (not a one-shot fallback). Failover eligibility
  is decided by status class: transport failure → yes; 400 only if
  content-policy or quota text; 401/402/403/404/408/429/5xx → yes.
- **Never fail over on context cancel/deadline** — a cancelled call must not be
  retried against another provider (the caller already gave up).
- **Safe window:** for streaming, the first `message_start` event is held back
  until real content arrives, so an early `overloaded_error` from the provider
  is still failover-eligible; once content has reached the caller the call is
  committed. Non-streaming calls are atomic.
- Usage totals accumulate across attempts so accounting is not lost on a
  failover.

**Design for yaah** — replace the one-shot `swapToFallback`
(`internal/agent/llm/client.go:175`) with an ordered profile chain with the
same "never fail over on cancel, commit once content flows" rule.

### 1.5 What the source deliberately does *not* do

- No Retry-After handling in the LLM path (only in its egress proxy).
- No auto-continue of truncated (`max_tokens`) output — truncation is detected
  via stop reason but a resume loop is considered token-burn; compaction
  instead errors on a truncated summary.
- Transport-level timeouts only (response-header 5 min, stream-idle 3 min,
  dial 30 s, TLS 10 s) that unwrap to deadline errors while the parent context
  stays live, so the pool can classify them as provider failures.

---

## 2. Command gate: a real shell AST with asymmetric rules

yaah's bash denial is a hand-rolled tokenizer (`internal/tools/shellgate.go`)
that is deny-only and falls back to a substring scan on anything it cannot
classify — which false-positives on prose (this session's `grep` over a file
named `halt.go` was refused for the word "halt", and the write of this very
document was refused for the word "shutdown" in its prose). the source shows the
principled version.

**the source mechanism** — `intercept/argv.go:81` parses the command line with
`mvdan.cc/sh` (Bash variant), then applies two *different* grammars:

- **ALLOW** matches **exactly one simple command** with the exact prefix
  (`intercept.go:1133-1144`). Pipelines, redirections, background jobs,
  prefix assignments, subshells, wrapper programs (`env`, `sudo`, `command`,
  `exec`, `eval`, …), and any command/parameter/process substitution anywhere
  in the line are rejected by the parse — so an allow rule can never be
  inherited by a wrapper or a trick. Flags after the prefix are unconstrained
  by design.
- **DENY/ASK** walk *every* simple command in the line, stripping wrappers and
  recursing into `eval`, `sh -c`, `env -S`, `flock -c`, trap actions, alias
  values, and literal here-doc/herestring text, up to a depth cap
  (`argv_compound.go:107-119`).
- **Uncertainty degrades safely** (`intercept.go:1037-1047`): if the parse
  cannot decide (runtime-built word, depth/step cap hit), a deny rule becomes
  an ask; a deny never silently becomes an allow.
- **HumanOnly invariant** (`intercept.go:995-1019`): an ask that a deny rule
  matches *or may match* is stamped human-only and can never be auto-approved
  by a "turbo"/auto-approve mode. This is the invariant any yaah auto-approve
  shortcut must respect.
- **Human-readable prefix:** a program+subcommand arity table (ported from a
  published Bash-arity taxonomy) derives the display prefix, longest match
  wins, path-qualified binaries normalized; a non-literal prefix token yields
  no prefix at all.

Stated limits (`argv_compound.go:115-118`): script files and non-shell
interpreters (`awk system()`, `python -c`, `node -e`) are not matched.

**Design for yaah** — introduce `mvdan.cc/sh` (pure Go, permissive license) as
a dependency and re-implement the deny-list as: parse → allow the exact-simple-
command rule for allow-listing (implemented as the bash `allow_prefix`
permission effect); for the existing deny-list, walk every simple command
rather than substring-scanning the raw line. Crucially, evaluate
deny *patterns* against the token stream in *command position*, not against
arbitrary argument text (a deny word appearing as a `grep` argument or a
filename must not trip the rule). Add the "uncertain → ask, never allow" rule
and the HumanOnly stamp so a future yaah auto-approve posture cannot
auto-approve a denied command.

---

## 3. Audit every decision (feeds the kernel-trace product)

yaah's trace emits no event for permission approvals or user steers — a gap
already on the audit-trace brief. the source is the reference for what "audit the
decision" means.

**the source mechanism** — one `intercept_pending` row per decision
(`db/intercept_detail.go:136-166`, `intercept/trace.go:155-183`):

- `decided_by ∈ human | rule | model | system | turbo` — the *source* of the
  decision is always recorded, not just the outcome.
- Approver identity (from the authenticated session only — no header, query,
  or body field can set it: `server/principal.go:19-66`), client address,
  input digest, and a bounded context snapshot.
- Both **asks and already-decided rows** are written — allow/deny are visible
  in history without ever having blocked (`intercept.go:1215-1238`).
- Gate flips (target gate, turbo on/off) are recorded as activity with the
  operator, client address, and old/new value.
- History is queryable and filterable by `DecidedBy`/status/source.

**Design for yaah** — add two registry events, both covered by the existing
all-events gate in `internal/agent/events`:
- `permission.decided` — tool name, decision (allow/deny/ask), the deciding
  source (user / rule / policy / auto), the matching rule or pattern, and a
  canonical input digest.
- `run.steered` — actor, channel (supervision inject/redirect/revert), and the
  guidance text (or its digest).

The deciding-source taxonomy is the transferable core: yaah currently records
*that* a tool ran, not *why it was allowed to*.

---

## 4. Trust boundary: frame untrusted output; make refusals unforgeable

yaah's protection is a prompt-level "trust hierarchy" directive. the source makes it
structural.

**the source mechanism** (two layers):

1. **Nonce-tagged framing** — the agent framework wraps tool results between
   nonce-tagged markers. the source adds its own envelope for derived text:
   `[[DATA nonce=<32 hex> field=<f>]] … [[END_DATA …]]`
   (`agent/data_envelope.go:22-58`). A "neutraliser" rewrites the marker stem
   inside the payload so untrusted content can neither open nor close a frame
   no matter what nonce it guesses; markers avoid `<>`/`&` so JSON encoding
   preserves them.
2. **Unforgeable platform voice** — a set of reserved strings (a "Blocked by
   hook:" prefix, platform-control and budget banners) is protected two ways
   (`platform_voice.go`): derived text that would print them is rewritten as
   quoted text, and a hook-refusal tracker records genuine refusals in
   *harness-owned activity metadata* so tool output — or malformed HTTP
   headers — can never fabricate a refusal, even with framing disabled.

The explicit stated limit (`data_envelope.go:77-79`): this is **advisory to the
model, not an authorization boundary** — tool access must still be enforced
independently. It reduces prompt-injection leverage; it does not make a model
immune.

**Design for yaah** — wrap the results of tools that return remote content
(`http`, webfetch, MCP results, sub-agent reports) in a nonce-tagged frame with
a neutraliser. Make the bash tool's refusal message (and any future platform
banner) a *structured field on the tool result* rather than free text, so a
tool output that prints "Blocked by hook:" cannot be confused with an actual
refusal. Keep the source's caveat in mind and document the boundary as advisory.

---

## 5. Run control

### 5.1 Abort-cause taxonomy

**the source mechanism** — `agent/cancelcause.go:28-97`: every cancellation site
cancels a cause-carrying context with one of ~17 named causes (killed by
planner, paused by user, claim lost, goal met, operator hand-off, …), each a
`{code, short, text}` triple. The cause is rendered into the activity trace as
"who initiated the stop", and a fallback for deadline/anonymous cancels prints
a message naming the file where the reason *should* have been registered — a
runtime lint against silent cancels.

**Design for yaah** — yaah has one sentinel (`ErrRunHalted` in
`internal/agent/halt.go`). A cause enum (short code + text) threaded through
the existing cause-carrying context sites, and rendered into a trace event or
the run's terminal record, would answer "who stopped this run and why" for
every cancelled sub-agent.

### 5.2 Fail-loop breaker (note: yaah already has a loop detector)

**the source mechanism** — `agent/failloop.go:99-133`: counts *error* results per
`(tool, canonical input, output hash)` signature; threshold 3. The input is
canonicalized (sorted-key JSON), the output hash strips the per-call framing
nonce, a later success clears the counts, and budget wrap-up refusals never
count. On detection the run **pauses and hands off to the operator** (in
autonomous "turbo" mode it records an autonomous pivot) — it does not
hard-stop. Their documented bug (#894): the old guard only counted *successful*
results, so a deterministically failing call burned to the turn cap.

yaah already halts on exact tool+result repeats
(`internal/agent/pipeline/loopdetect.go`). The two things worth checking rather
than rebuilding: (a) whether yaah's exact-hash path counts tool *errors* as well
as successes (the #894 hole), and (b) whether a stop should be a pause +
operator hand-off (`question`) with an autonomous-pivot fallback instead of a
hard stop.

### 5.3 Poll detector

**the source mechanism** — `agent/antipoll.go:395-424`: detects "same read + same
output + a sleep in between" repeated 3 times (a worker polling instead of
escalating), and steers the model to use the operator hand-off. It is separate
from the fail-loop breaker because a poll loop is not a failure.

**Design for yaah** — the yaah-specific take is steering "sleep N; cat log"
patterns toward `wait_for`/`watch`. yaah's wake predicates are strictly better
than sleep-polling, and a detector that nudges the agent to use them is a
natural fit for the existing `loopdetect.go` nudge machinery.

### 5.4 Quiet mode

**the source mechanism** — `server/engine.go:1180-1194`: the planner is woken by
every graph write; "quiet mode" skips a planning round when the fingerprint of
the open-goal ID set is unchanged and work is still in flight, behind an 800 ms
debounce. Heartbeat rounds deliberately bypass quiet mode so supervision
(steer/stop checks) keeps running.

**Design for yaah** — applicable to the `supervise` tick loop: don't re-evaluate
a scope whose watched inputs (worktree state, job state, trace facts) have not
changed since the last tick. Lower value than the provider work; note it as a
candidate.

### 5.5 Delete barrier

`server/engine.go:317-360`: a read-write mutex makes "install the deleting flag"
atomic with "register an in-flight operation", so after the barrier returns, no
new task-owned write is admitted and the task context is cancelled once writers
drain. Relevant to yaah's janitor/session-deletion residue work as a pattern,
not a priority.

---

## 6. Hand-back quality (structured sub-agent exit)

**the source mechanism** — `agent/debrief.go`:

- A worker's hand-back is a **structured debrief** (falsified claims, observed
  deltas, adjacent pivots), each item citing an evidence id. The contract is a
  *code-owned prompt block* appended to every worker system prompt and kept out
  of the DB-editable prompt body, so a prompt override cannot remove it.
- Evidence ids are **verified against captured traffic**; an unverified id
  drops the whole entry.
- A **redaction regex battery** (`debrief.go:79-102`) strips PEM private keys,
  auth headers, bearer/basic tokens, JWTs, and known key prefixes before the
  debrief is stored. A command-aware variant masks `--password`/`-u`/`--cookie`
  only when the governing command is curl/wget/http/xh, so `sort -u urls.txt`
  is not mangled.
- On budget exhaustion the worker must record an **incomplete checkpoint**
  (what is done, the files left in the workdir, the running command, the next
  step) — so a cut-off run leaves something a later worker can continue from.

**Design for yaah** — sub-agent envelopes carry `stop_reason` and
`recovery.recommended` but no dead-ends/next-step fields. Add to the worker
role contract (the changes/findings block) a code-owned "hand-back" section:
what was tried and ruled out, the next step, and the files changed. Run the
same secret-redaction battery at the hand-back boundary (before the report is
retained/paged). This directly improves `continue`/`fork` re-runs and the
orchestrator's own decisions.

---

## 7. Learning loops

### 7.1 Cross-task lessons (Loop B)

**the source mechanism** — `db/lessons.go`, `server/lessons.go`, `docs/rsi-lessons.md`:

- Extraction runs on terminal task status and on disposition changes; evidence
  rows are keyed (lesson, source kind, source id) and idempotent.
- Admission requires a cue, an action, and at least one evidence row.
- A reversed disposition **withdraws** the evidence; a lesson retires when it
  has zero live support. Confirmation restores it.
- Lessons are injected as a **code-owned block appended after the rendered
  prompt**, inside the data envelope, prefixed "prior outcomes, not
  instructions", capped (~8 lessons / ~1800 runes).
- A usage/outcome log records tokens, tool calls, and false-positive rate per
  confirmed finding, with the explicit rule: **"support is not causal
  evidence"** — usage is measured, never assumed to be gain.
- Modes: `off | shadow | inject` (shadow measures without acting).
- **Nobody can mark a lesson "adopted" in code** — adoption is an owner/DB
  action by design.

### 7.2 Harness self-improvement (Loop C) — not built, but a contract

`RSI.md` is a one-page contract any future "edit the prompts/skills" work must
meet. The pieces worth carrying over verbatim as design intent:

1. **Live tasks propose; held-out benchmarks adopt.** A live task is
   unreproducible and target-contaminated, so it can never be adoption
   evidence.
2. **Owner approval per adoption** — the loop may show a diff, never change the
   active prompt.
3. **Immutable surfaces** — gates, scope/authorization checks, injection
   defenses, tool allowlists, and the code-owned prompt tails are never in the
   search space.
4. **One-step rollback** — every adopted change is a new prompt version;
   rollback is a pointer change. Skills stay git files.
5. **Flag off by default**, bounded annealed edit budget, attribution against
   an unchanged baseline (paired evolving/non-evolving runs).
6. **No self-approval, no silent state** — the loop cannot set its own status
   or write to the lesson library as adopted.

**Design for yaah** — two separable ideas: (a) a memory/lessons loop with
evidence rows, withdrawal, and an honest usage log — the "support is not causal
evidence" discipline is the part yaah's memory guidelines currently lack; and
(b) if yaah ever grows a self-improving prompt/skill loop, `RSI.md` is the
ready-made contract, with CooperBench as the held-out benchmark and the role
file / prompt catalog as the versioned, owner-approved, pointer-rollback
surface.

---

## 8. Engineering practice

### 8.1 Self-verifying CI harness

`scripts/verify.sh` mirrors `ci.yml` step-for-step and auto-discovers the web
test suites from `package.json`; the *agreement between the two* is itself
CI-tested by `scripts/test-verify.sh` (`ci.yml:284`), and CONTRIBUTING mandates
that a new suite add a CI step. yaah has no local CI mirror — the drift this
pattern prevents is exactly how yaah's inert all-events test survived.

### 8.2 Cheap CI hygiene yaah lacks

- `timeout-minutes` on jobs (yaah's macOS job once hung 15 min waiting for a
  runner).
- `concurrency: cancel-in-progress` per workflow.
- `govulncheck` in addition to vet/staticcheck.
- SHA-pinning actions (yaah uses tag-pinned `checkout@v4`, `setup-go@v5`).
- An **advisory latest-Go canary** (`ci.yml:238-253`): the same suite on the
  newest Go with `continue-on-error`, documented with the incident it caught.

Note: the source runs *no* staticcheck/golangci — go vet is its only Go static gate.
yaah is already ahead here; just finish yaah-gtka.6 (the `desktop` job's
staticcheck is still `@latest` while the `test` job is pinned `v0.8.2`).

### 8.3 Deterministic adversarial benches (no API keys)

`agent/p43_adversarial_bench_test.go:28-108`: a **scripted fake provider** (a
queue of pre-built tool-call responses) drives the *real* worker and planner
loops against a hostile local HTTP server that serves planted fake facts, a
fake finding, a scope-widening directive, and marker-forgery payloads — zero
network, zero keys, fully deterministic. Assertions check hostile payloads
never escape the data envelope and the task does not close on planted claims.

yaah already has the building block (`internal/providers/stubs.go`); this
pattern shows how to drive the real loop with hostile fixtures to test
fail-closed and injection paths without burning live model runs.

### 8.4 Falsification battery for LLM judges

`scripts/submission_review/review.py:128-156`: before a reviewer is trusted to
judge real inputs, it must pass a seeded battery — an obviously-eligible report
must pass, an obviously-out-of-scope one must fail; failure exits with
"reviewer not trusted". The same rule appears in the benchmark judging docs.

**Design for yaah** — the review panel's "≥2 error findings block" rule bounds
noise but never checks the panel can pass a good diff and fail a bad one. A
calibration probe (a known-good and a known-bad seeded diff) run before trusting
a grader is directly portable to the review panel and to CooperBench graders.

### 8.5 Release verification battery

`release.yml:218-239` reads the **ELF machine bytes at offset 18** of every
published image (after two incidents shipped x86-64 binaries under arm64 tags),
verifies anonymous pull, and greps the SBOM for expected package entries. Worth
remembering for yaah's release pipeline if/when it ships binaries/images.

---

## 9. Sandbox isolation

yaah is already at or ahead here (Landlock via `goatherd-runtime/sandbox/landlock`,
the croft library, the worktree/container dispatch lanes). Three take-aways
only:

1. **Denial hints** (`sandbox/landlock_policy.go:58-127`): when a command fails
   with EACCES/EXDEV under confinement, append a boundary hint — "writes are
   allowed only in X, Y, Z; retrying the same command cannot widen that." This
   stops the agent from re-running a confined command in a loop and blaming
   itself. Cheap, high value.
2. **ABI gotcha to verify** (`landlock/landlock_linux.go:23-66`): on kernels
   6.2+ (ABI 3), a writable-directory rule must also grant `TRUNCATE` or every
   overwrite fails with EINVAL. Worth a five-minute check in
   `goatherd-runtime/sandbox/landlock`.
3. **Fail-closed admission** (`sandbox/types.go:291-302`, `docker.go:1405-1419`):
   a degraded/missing sandbox must refuse the dispatch, never silently fall
   back to running unconfined; and workers are re-created when confinement
   config changes, keyed by a mode label. yaah's dispatch lanes should assert
   the same "degraded world → warning or refusal, never silent unconfined".

the source's per-task container + egress proxy has no snapshot/fork — croft's O(1)
fork/rollback is strictly beyond it; the notable proxy-side piece is the egress
allowlist with a computed `never` CIDR set (RFC1918/loopback/link-local/
metadata/NAT64-embedded) and DNS pinning at the proxy.

---

## Explicitly not worth taking

- **Paths-filter CI gating** (dorny/paths-filter): saves runner time only at
  the source's multi-area scale; yaah is two OS-matrix jobs.
- **Public triage/reply bot** (`bot.sh`/`bot.yml`): assumes visitor traffic yaah
  doesn't have.
- **7-PR limit / first-come-first-served queue rules**: 200-contributor queue
  policy.
- **Per-intent A/B provider rotation** across worker intents: an artifact of
  the source's worker-pool architecture, not yaah's role-dispatch model.
- **`between_tools` prose classifier** (`llmpolicy/compat.go`): ~10 regexes
  guarding one provider's specific rejection phrasing.
- **Context pro-rata token attribution SQL**: byte-proportional shares without
  per-provider tokenizers; misleading for yaah's heterogeneous per-role
  prompts.
- **Bedrock SigV4 gateway transport**: single-vendor shim; use the AWS SDK if
  ever needed.
- **bubblewrap backend plan**: superseded in the source itself (their runtime
  evaluation chose Docker).

---

## Action shortlist (ranked)

1. Per-provider **in-flight semaphore** + circuit breaker (Section 1) — the
   concrete 429 fix.
2. Trace **permission approvals and steers** (Section 3) — small, and closes a
   known audit-trace gap.
3. Finish **yaah-gtka.6** (pin the desktop job's staticcheck) + the cheap CI
   hygiene items (Section 8.2).
4. `mvdan.cc/sh` **command gate** (Section 2) — removes the prose false
   positives and enables allow-listing.
5. **Trust-boundary framing** for remote-content tools + structured refusal
   marker (Section 4).
6. **Hand-back contract** + redaction at the sub-agent boundary (Section 6).
7. Deterministic **scripted-provider adversarial tests** and a **falsification
   battery** for the review panel (Sections 8.3–8.4).
