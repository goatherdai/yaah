Seal-aware review panel in one call. Fans the change out to the built-in
review roles (three independent passes — functional, maintainability,
interface-impact — or five when the configured topology adds deliberate
repeat samples of the first two; set `review.passes_per_round` in config),
folds the results through the meta-reviewer, applies the blocking rule, and
returns ONLY the folded verdict. The per-pass reports stay in each dispatch's
own transcript, not in this conversation.

- `proposal_id` (string, required): a proposal sealed in THIS session — the
  id a delegate on the proposal lane returned. The panel reviews that
  proposal's sealed diff.
- `brief` (string, optional): what the change was supposed to do. Context
  for the reviewers, never authority: claims in the brief are verified
  against the diff.

Behavior and policy:

- Blocking rule is fixed and not arg-settable: only `error` findings raised
  by at least 2 independent passes block (`error` / 2).
- The fold sees the change: the sealed diff section the reviewers receive is
  appended to the meta-reviewer's prompt too, so it can check a cited
  file:line instead of trusting the pass reports — which matters most for a
  proposal-only file that exists in no dispatch checkout. The diff appendix
  is bounded at 512 KiB in every prompt (all passes and the fold); when it is
  cut, the prompt states the omitted bytes and the `proposal show`
  `diff_offset` route that pages the rest, and the returned result carries a
  coverage line. If the pass reports alone leave no room for the diff in the
  fold's 1 MiB prompt, the tool returns a hard error and NO verdict rather
  than folding a panel that was never shown the change.
- Fail closed: if the folded answer is unreadable, or its findings are
  missing or malformed (string, null, non-object entries, unknown
  severities), the result is FAIL — never a silent pass.
- Report-only: the tool settles nothing. On PASS, apply the proposal with
  the proposal tool; on FAIL, dispatch a repair seeded from the proposal,
  then run `review_panel` again on the repaired id.
- Cost and latency: one fold plus three or five reviewers (four or six
  dispatches), typically 1–3 minutes. Use `background`-style pacing by calling
  it when the verdict is actually needed.

Use `review_panel` instead of hand-written delegate calls whenever a panel
verdict is wanted: it keeps the per-pass reports out of this conversation
and enforces the blocking rule in code.
