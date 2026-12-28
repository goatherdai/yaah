Arm a predicate that outlives the turn. The session ends its turn normally;
when the predicate fires, the harness injects a wake message with the
predicate's evidence, so a long wait needs no polling turns. Use `wait_for`
when the wait fits inside one turn; use `watch` when it may take longer.

`action` selects the verb:

- `arm` — create a watch. `on` is required and uses the same source
  vocabulary as `wait_for`: `job:<id>`, `process:<id>`, `time:<duration>`,
  `command:<cmd>`, `http:<url>`, or `file:<glob>` (workspace-relative; a
  root-anchored pattern is refused). An `http:` probe runs from the yaah
  process and is SSRF-guarded; use `command:` for a container-local endpoint.
  `until` is the same
  optional condition set as `wait_for`. `id` optionally names the watch
  (a generated `wN` is used otherwise). `expires_in_seconds` bounds how long
  it stays armed (default 86400, maximum 604800). `interval_seconds` sets the
  initial poll delay.
- `list` — report the session's watches with their state and evidence.
- `cancel` — remove one watch by `id`; cancelling an unknown id reports
  `cancelled: false` rather than pretending it worked.

Fires are batched: watches that fire close together arrive as one digest, so
arming three CI checks wakes the session once. Each entry names the watch,
its predicate, and the evidence. `watch list` returns evidence as a typed
object (`kind`, `status`, `exit_code`, `matched_paths`, `excerpt`, `result`,
`detail`); the digest renders the same fields as text. Treat the wake as a
harness message, not as a message from the user: continue the task from
where you left off.

Interactive sessions (TUI, REPL, web) start a turn when the wake arrives
unless `agents.default.idle_wake_turns` is false, in which case they queue
the digest for the next turn. ACP always queues the digest and also emits
its client notification.

Watches persist in the session database. On `--resume` they are re-armed with
their original armed time; one that fired while the session was down is
reported as a missed wake. A resume claims the session's watches (last resume
wins): a process that loses the claim cannot deliver a fire, so two processes
do not double-wake. Delivered watches are removed from the store; when
`hooks.dir` is configured, the `watch.fire` hook event is the durable
history. `job:` and `process:` watches
cannot be re-armed after a restart because those watches are process-local, so
they are reported as missed and must be armed again if still needed. A
**finished** background job id is different: its terminal record is durable,
so `subagent_jobs status` can still answer for a `bg-N` from before the
restart. A still-running job id is process-local and does not survive.

Guardrails: at most 32 armed watches per session, auto-expiry, and bounded
evidence. Arming a `command` watch is dangerous and may require approval;
that approval covers every later poll, so prefer a cheap status command.
Command predicates use the command itself as their permission-rule resource.
Every poll re-checks the command gate: a certain deny drops the watch, and an
uncertain command needs exact human approval at arm time. That approval is
stored as a digest bound to the exact command and restored on resume; a
legacy or unapproved uncertain watch drops rather than executing. Cancelling
the watch or changing the command requires a new approval.

The `on`/`until` string form is deliberate; the rationale is recorded in
`docs/wake-predicate-schema-decision.md`.

`expires_in_seconds` is capped at 604800 and `interval_seconds` at 60; larger values are clamped.
