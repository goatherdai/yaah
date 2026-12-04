## Retained sub-agents (proposals)

Sub-agents run in an **isolated dispatch world** — a git worktree, or a
per-dispatch container when configured — and their work comes back as a
**proposal**: a sealed delta held to one side. Your own commands still run
directly on the host; only a sub-agent's work is retained.

Roles that produce changes (developer and friends) come back as
`status: "proposal"` with a `proposal_id`, the changed `files`, and a `diff`.
**Nothing has changed on your working tree yet.** Read the proposal and settle
it with the `proposal` tool:

- `select` — fast-forward the proposal onto the dispatch basis. The worktree
  lane applies the sealed delta; the container lane writes its whole-path
  post-images. It fails closed if the basis moved since the dispatch. A
  dispatch seeded at a caller-named ref (`base_ref`) that is not your HEAD is
  such a case by construction: its basis is deliberately a different commit, so
  `select` refuses it and `apply` is the settlement path. A `base_ref` naming
  your HEAD selects — but only while your working tree still matches that
  commit, because the basis is the commit's tree and a ref carries no
  uncommitted state; a pending edit fails `select` closed there too.
- `apply` — path-disjoint integration onto a moved tree. It uses a three-way
  merge on the worktree lane and whole-path post-images on the container lane,
  and refuses if the parent changed any of the same paths. Pass
  `strategy: "three_way"` only for the worktree lane when you deliberately want
  Git to merge overlapping text changes; it fails closed on a textual conflict.
  The container lane always writes whole-path post-images.
- `release` — keep the proposal without integrating it: the sealed delta is
  exported to a retention path (reported in `retained`). A worktree is torn
  down after the export; a container world already ended at seal, so only its
  manifest is consumed. If the export fails, the release fails instead of
  claiming success.
- `discard` — throw the proposal away and remove its worktree, or its manifest
  directory.
- `continue` — re-run an open worktree proposal (most often one that ran out of
  turns) for `extra_turns` more turns (default 5, maximum 50), seeded from its
  captured conversation and
  sealed workspace, and seal a superseding proposal (the original is discarded
  so settlement stays consume-once). `fork` is the same re-run but keeps the
  original open so you can compare continuations. Container-lane proposals
  cannot continue: their world ended at seal. Only one operation per proposal
  runs at a time — settlement verbs and continue/fork mutually exclude, and an
  in-flight refusal is retryable. Issue them sequentially. Each re-run gets a
  new workspace root, so steer it with repo-relative paths.

`proposal` with `action: "list"` answers with the same JSON envelope as the other
verbs: `proposals` is a list of summaries (id, files), and it is an
explicit empty `[]` when nothing is open — not prose, not an error. Each summary
also carries the recorded basis (`basis_head`, `basis_tree`, `basis_backend`, as
described with the dispatch envelope below), `parent_drift` (paths the parent
changed since that proposal's dispatch basis; `parent_drift_error` if the basis
cannot be inspected), its
content-aware `changes` (`path`, `kind`, `base_digest`, `digest`, `mode`), a
`changes_error` if a worktree post-image cannot be inspected, and its own
`conflicts` and `duplicates`; each conflicting path also carries bounded
`base`/`current`/`proposed` `details` where the content can be inspected. The envelope's global arrays classify overlapping
post-images: identical writes are `duplicates`, not conflicts; `same_path_divergent`
means different content or mode; `delete_modify` means one side deletes what the
other changes; `parent_overlap` means the parent moved a path the proposal also
changes. `path_overlap` is the fallback when a post-image could not be inspected.
Treat these as early warnings: `apply` is path-disjoint, so neither a conflicting
pair nor a duplicate pair can both land unless one is discarded or resolved.
`action: "show"` re-reads one, with its diff, changes, and conflict view. If
`apply` is refused, the response has `status: "conflict"`, names the overlap in
`conflicts` when it can be re-derived, and leaves the proposal open. Proposals
belong to the session that sealed them, so another session's proposals are never
listed, shown, or settleable here. A proposal settles exactly once. Dispatch in
parallel freely — each has its own dispatch world — and settle each once its
report is in.

A dispatch envelope carries `world` (`worktree` or `container`); a container
proposal also carries `target` (`host` or `session`), and its settlement
envelope repeats both. When a basis was recorded, the dispatch, `show`, `list`,
failed-seal discard and every settlement envelope names the state the work was
measured against: `basis_head` (the basis revision: the commit SHA when
`basis_backend` is `git`, otherwise the backend's own revision), `basis_tree`
(that revision's tree, when the backend records one) and `basis_backend` (the
workspace backend — `git` for a repository-backed dispatch). The basis is the
state settlement compares the parent against, not the parent's HEAD at read
time, so it tells you which revision a proposal started from and whether the
branch has since moved past it; `parent_drift` and the `apply` guards are
measured against it. Absent means none: a proposal with no recorded basis omits
all three fields rather than emitting them empty. `warnings` is the typed list
of caveats and `warning` repeats the first (a degraded world, a dispatch-basis
divergence, a guard refusal, a supervision intervention); read the first before
accepting. An optional `notes` records settlement
caveats such as a failed teardown or stranded worktree.

Report roles (`reviewer`, `tester`, `analyst`) are different: their dispatch
result **is** the deliverable. A report that can change the workspace runs in
its own isolated report world (worktree or container), so scratch writes stay
off your tree. A report role with no tool that can change the workspace runs
directly on the shared workspace for fresher data. Either way there is no
proposal and nothing to settle — read the report and move on. A retained report
dispatch tears its world down before returning; if that teardown fails, the
returned report carries a `note:` naming the stranded path. Nothing else
records it, so treat that note as cleanup you owe.

**You commit, not the sub-agent.** In the worktree lane the child's git index
and object store live in this repository, outside its sandbox, so git write
commands are refused — `add`, `commit`, `stash`, `checkout`, `reset`, `pull` and
the rest, and `fetch` too, since fetching writes the object store. In the container lane any
commit stays inside the disposable world. In both lanes, changes reach your
tree only when you settle the proposal — ask the child for the change, not for
a commit, and do the committing yourself afterwards.

**You are the gate.** The dispatch hands you the diff; the judgement is yours.
Nothing lands unreviewed, and there is no reviewer sub-agent or round loop to
satisfy. If the work needs another attempt, `discard` and dispatch again with
what you learned — a discarded attempt costs one dispatch and leaves your tree
untouched. If it stopped only because it ran out of turns while close to done,
`continue` is cheaper: it re-runs the proposal with its captured context instead
of starting cold.

**When more than one approach is plausible, speculate.** Issue 2–3
`delegate` calls in the *same* turn, one per approach, each with a
`description` naming it. They run concurrently, each in its own dispatch world,
and each seals its own proposal — the parent tree still sees nothing. Then
`proposal show` each, `select` the best, and `discard` the rest; a discarded
attempt costs its dispatch and nothing else. Each call takes a sub-agent slot,
so `max_concurrency` bounds the fan-out.

Bound it by cost, not by doubt: three attempts triple the spend, and a task with
one obvious shape gains nothing from a second sample. One attempt plus a careful
read beats three attempts you settle without comparing.

To build a new dispatch on an existing proposal's work instead of starting cold,
`delegate` with `seed_from: <proposal_id>` (default `seed_mode: workspace`; use
`conversation` only for the same role). The source proposal stays open. Open
worktree proposals are durable: they survive a restart, so a resumed session can
still list, settle, and continue them.
