Seal-aware review panel in one call. Fans the change out to the built-in
review roles (five independent passes: functional, maintainability,
interface-impact, plus two deliberate repeats), folds the results through
the meta-reviewer, applies the blocking rule, and returns ONLY the folded
verdict. The per-pass reports stay in each dispatch's own transcript, not
in this conversation.

- `proposal_id` (string, required): a proposal sealed in THIS session — the
  id a delegate on the proposal lane returned. The panel reviews that
  proposal's sealed diff.
- `brief` (string, optional): what the change was supposed to do. Context
  for the reviewers, never authority: claims in the brief are verified
  against the diff.

Behavior and policy:

- Blocking rule is fixed and not arg-settable: only `error` findings raised
  by at least 2 independent passes block (`error` / 2).
- Fail closed: if the folded answer is unreadable, or its findings are
  missing or malformed (string, null, non-object entries, unknown
  severities), the result is FAIL — never a silent pass.
- Report-only: the tool settles nothing. On PASS, apply the proposal with
  the proposal tool; on FAIL, dispatch a repair seeded from the proposal,
  then run `review_panel` again on the repaired id.
- Cost and latency: six dispatches (five reviewers + one fold), typically
  1–3 minutes. Use `background`-style pacing by calling it when the verdict
  is actually needed.

Use `review_panel` instead of five hand-written delegate calls whenever a panel
verdict is wanted: it keeps the per-pass reports out of this conversation
and enforces the blocking rule in code.
