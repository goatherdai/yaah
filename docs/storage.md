# Storage model: `state.db` and `trace.db`

yaah has two durable stores with different jobs. They overlap in content, and
that overlap is intentional. They are **not replicas** and are not required to
be byte-identical.

| | `state.db` | `trace.db` |
|---|---|---|
| **Role** | Active conversation and retrieval model | Append-only evidence, causal record, and recovery source |
| **Default path** | `~/.yaah/state.db` (or `$YAAH_HOME/state.db`) | `~/.yaah/trace.db` for the `sqlite` backend; `goatherd_trace.{backend,dsn}` selects the backend and path (PostgreSQL is supported) |
| **Primary consumer** | Resume, session picker, history, FTS5, embeddings | `goatherd-trace`, `proposal`/supervision provenance, contract recovery, `rebuild` |
| **Mutation** | Positional rows are rebased/truncated on compaction or restore; sessions can be deleted | Append-only; facts are never rewritten |
| **Message text** | The active rows the next Run resumes from | A content-bearing transcript mirror, capped at 64KiB per free-text field |
| **Sub-agent work** | Not persisted | Persisted under a synthetic owner; the parent mapping is in `trace_owners` |
| **Failure mode** | Writes are debounced; a hard crash can drop buffered rows | Append intents and content facts are durable before the process advances |
| **Deletion** | `sessions delete` removes session/message rows and stale `trace_owners` rows | Owner-scoped eviction (`EvictOwnerPath`) on `sessions delete`, then GC; shared cited facts survive |

## What is deliberately duplicated

For a main-session turn, both stores may contain:

- the system prompt, cwd, and model (`sessions` / `session:context`)
- the user prompt (`messages` / `turn:created`)
- assistant content, reasoning, signature, and tool calls
  (`messages` / `assistant:message`)
- tool arguments (`messages.tool_calls` / trace declarations)
- tool output (`messages` / `tool:<name>:result`)
- token counts (`sessions` totals / `turn:completed`)

This is the cost of crash-safe evidence: trace writes its own content before
`state.db`'s debounced message write can be lost. The duplication is not a
cache; it is a **write-ahead/audit tier beside a mutable read model**.

## What is not duplicated

- **Sub-agent intermediate messages** exist only in `trace.db`. `state.db`
  intentionally skips sub-agent persistence; only the final delegate result
  reaches the parent transcript.
- **Causal structure** — fact edges, owner scopes, frontiers, contexts,
  witness refs, retained context — exists only in trace.
- **Retrieval and product state** — FTS5, vector embeddings, pagination,
  titles, session ordering, compaction state, deterministic message IDs —
  exists only in `state.db`.
- **After compaction**, `state.db` has deleted/replaced active rows while trace
  still holds the earlier facts. The two stores then describe different views
  of the same session on purpose.

## Compaction archive (`transcript_archive`)

Compaction REPLACES the active rows with a summary head plus the preserved
tail, which is the right shape for the model's context and the wrong one for a
transcript: `state.db` alone cannot rebuild the scrollback a live session
kept. The rows a rollover drops are therefore copied to `transcript_archive`
first, keyed by a rollover generation (`gen`), and a resume prepends them in
order (yaah-mxly). The rollover cards land at their true positions with no
projection change, because the archived rows include the carrier row each
rollover installed — the TUI already replays a continuation notice or trim
marker as a card.

The archive is **display-only**. It is never loaded into the prompt, never
embedded, never searched, so history compaction evicted cannot re-poison a
turn. It is bounded by whole generations (the oldest rollovers are pruned once
a session's archive passes a few thousand rows) and removed with the session.
Only the TUI resume path reads it: ACP's `session/load` replay and the model's
own transcript keep reading the post-rollover rows.

## Fidelity limits

`trace.db` is a recovery/evidence store, not a backup of every byte:

- the transcript content fields introduced by `yaah-o86` — session/system
  prompt, assistant content, reasoning, signature, refusal, the assistant
  tool-call argument copies, and tool output — are capped at 64KiB and carry
  `*_truncated` markers;
- oversized tool output carries the loop's `output_spill` path, not a second
  copy of the full body; the declaration `args` payload keeps its existing
  schema and is not covered by this cap, so trace is not a byte-exact backup
  of every field;
- trace records a provider-shaped conversation (`rebuild`) but does not carry
  every `state.db` concern: titles, embeddings, FTS index, session ordering, or
  the compaction working set.

`yaah goatherd-trace rebuild <session>` can reconstruct a transcript from trace
facts alone. It does not replace a resume: resume still reads `state.db`.

## Retention and deletion

`yaah sessions delete` (and the ACP `session/delete` callback) is a two-store
operation with a fixed order. First it **evicts** the session's trace owner
paths — the session's own owner and every sub-agent owner mapped to it in
`trace_owners` — through the kernel's owner-scoped eviction
(`EvictOwnerPath`): the affected `path_entries`, owner ordinals and named
blobs are removed and the owner is tombstoned, so the trace store is no longer
an append-only bystander to a delete. Then it removes the session, its
messages, the archive rows and the stale `trace_owners` mappings from
`state.db`, and finally schedules a trace garbage-collection sweep.

The order is kernel-first on purpose: a crash between the halves leaves content
evicted and the session model intact, which is the retryable direction.

**Worktree residue ledger.** A retained dispatch records its worktree only in
the trace (the fork record's `sandbox_path`), so evicting those paths would
erase the last address of a directory that may hold the only copy of unmerged
work. Before evicting, the delete therefore copies each recorded worktree
address — with the repository it was cut from — into
`<repo>/.yaah/janitor-residue.json`. `yaah janitor scan` reports those entries
as `deleted-session-residue` once their owner is gone from the trace, and
`yaah janitor run` reclaims them only after re-proving ownership and that the
worktree is still in the age window and no longer live. Deleting a session
still never tears a worktree down; it only keeps the directory reclaimable.
The ledger write is best-effort: a failed write logs and the delete proceeds,
leaving that worktree unreclaimable (the safe direction).

Two scoping rules are deliberate, not gaps:

- **Visibility is unconditional; reclamation is not.** A ledger worktree is
  reported even while it is still a live, registered git worktree — that
  visibility is the whole point of the ledger. But `yaah janitor run` refuses
  a worktree that is still owned *and* registered, so a **registered orphan
  must be deregistered first** (`git worktree remove`, or the runtime teardown
  that a normal seal runs) before the sweep will reclaim it. The janitor never
  auto-deletes a registered worktree: that would risk deleting live work. So
  an entry can sit at `reclaimable: false` indefinitely until its registration
  is cleared.
- **Single-repository assumption.** The evictor records every worktree under
  the session's `retained_repo_path` (see below), because the per-owner
  work-unit repo resolver is not available at eviction time. A work-unit child
  forked from a *different* repository is therefore recorded under the session
  repository; at reclaim the ownership check against that repo is false, so the
  janitor refuses it — the safe direction (a live or foreign worktree is never
  deleted), but the directory goes unreclaimed. A same-repo session, the common
  case, records the correct provenance.

Where the ledger lands is controlled by `retained_repo_path` (config) — the
same value `yaah janitor scan` reads the ledger back from. When it is unset,
`yaah sessions delete` falls back to the current working directory, so a
delete run from *outside* the repository writes the ledger to the wrong place
and the scan never sees it. Set `retained_repo_path` explicitly (or run the
delete from inside the repository) so the write and the read agree.

Do not treat session deletion as full redaction. Eviction makes the session's
trace content unreachable and reclaimable, but shared records cited by other
owners survive by design, and contexts/witnesses are reclaimed by the sweep
rather than by the delete. Retention and redaction policy is tracked in
`yaah-1e6g`; any future redaction must preserve causal consistency (contexts,
frontiers, witnesses) rather than deleting rows behind the store's back.

## Why not one store yet?

A single physical store would be simpler, but the current split is not just
legacy:

- the kernel owns its store layout (SQLite by default, PostgreSQL via
  `goatherd_trace.backend: postgres`) and does not expose the `TraceStore`
  interface needed for co-location;
- the kernel has no FTS/vector query path, session pagination, or read model
  that `state.db` provides;
- `state.db` compaction is destructive/rebase-based, while trace is
  append-only and cut-based — the one exception is a session delete's
  owner-scoped eviction (`EvictOwnerPath`), which tombstones the deleted
  owners' paths rather than rewriting anything in place;
- sub-agent transcripts have no `state.db` home at all.

The realistic future options are a shared content-addressed body store (both
stores keep metadata and reference the same bodies) or co-located logical
schemas with `state.db` as a projection over trace facts. Both need a
retention/GC contract and an upstream storage seam. They are intentionally
deferred to the investigation above rather than attempted as a schema merge.

## Practical rule

- Need to **resume or search** a session: `state.db`.
- Need to know **what happened, in what order, with which authority**, or
  recover an interrupted transcript: `trace.db`.
- Need to **delete** user data: remove the state session with
  `yaah sessions delete`, which evicts the session's trace owner paths first;
  treat full trace redaction (records other owners cite) as an open item until
  `yaah-1e6g` lands.
