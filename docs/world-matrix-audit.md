# World matrix audit (2026-12-28)

Read-only audit of the combinatorial world matrix: the independently
selectable backend axes, what CI actually samples of their cross-product, and
where the recommendations are tracked. Measured at `16ebb1b4`
(`refactor/split-trace-doctor`); sizes and counts are from that commit. This
doc feeds the containment-backend usage audit (yaah-3uxr) and the
machinery-proportionality decision (yaah-xnri).

The authoritative statement of isolation vs egress is the table in
[configuration.md](./configuration.md#the-isolation-vs-egress-matrix); this
doc points at it and does not restate its rows.

## The axes

| Axis | Values | Where chosen | Validation today | CI representation |
|---|---|---|---|---|
| `workspace.backend` | local / containerd / remote | config | containerd refused at load off-Linux; remote doctor-checked (config, connectivity, protocol version, image digest) | local real; containerd and remote fakes only |
| `agents.subagent.world` (+ per-role override) | auto / container / worktree | config | per-dispatch resolution, degradations recorded | worktree real (tmpdir git repos); container via `sandboxfake` |
| lane / mode | shared / proposal / report | config + role | scattered; some invalid combos refused only at dispatch time (yaah-nf68) | real |
| `agents.subagent.network` | allow_all / deny_all / broker (+ `network_hosts`) | config | run time; Windows has no kernel network axis, restrictive postures fail closed | partial |
| jail mechanism | landlock / winacl / seatbelt / none | platform-selected | fail-closed probe per contract | one per OS runner |
| placement tier | paddock / auto / advisory | runtime probe | doctor reports effective placement + host capability | probe-level |
| `grants` | ordered world-relative roots, per-role | config | disjointness checked at load | partial |
| `traces.backend` | sqlite / postgres | config | load | sqlite |
| consumer surface | TUI / REPL / web / ACP / desktop | command | — | TUI/REPL/ACP tested; desktop is a separate module |

CI runs three OS runners (ubuntu, macos, windows; Go 1.26) and cross-compiles
all six release targets, but never sets a live-backend knob.

## Findings

- **[WM-F1] The axes multiply; tests sample additively.** Four dispatch axes
  alone (workspace.backend × world × lane × network, 3⁴) give 81 cells before
  platform, grants, and consumer surface. The authoritative doc table names
  six *rows*. No mechanism ties a newly added axis value to any test.
- **[WM-F2] The containment-relevant backends have zero real-backend cells in
  CI.** `sandboxfake` backs 16 test files; the remote substrate tests spin an
  in-process fake yate server (`yateserver` imported as a test double); croft
  appears only inside fakes. The one real end-to-end harness —
  `internal/tools/workspace_activation_live_test.go`: real containerd daemon
  and contract image, probe → D1 bootstrap → tool dispatch → diff → accept →
  apply-out — is deliberately inert by default (`YAAH_LIVE_CONTAINERD_ADDR` /
  `YAAH_LIVE_CONTAINERD_IMAGE`, root, 30-minute budget) and is wired into no
  CI job.
- **[WM-F3] Escape-class bugs concentrate at the fake/real boundary.**
  yaah-pvm8 (worktree git writes fail on `index.lock` permissions), yaah-1043
  (orphaned dispatch containers, no recovery path), yaah-0qjm (module cache
  sealed into the proposal delta), yaah-iflw (HOME redirection hides the
  Playwright browser cache), yaah-1055.1 (`/tmp` and module-cache writes) —
  all real-backend interaction bugs found after landing.
- **[WM-F4] Validity checking is piecemeal and recorded per dispatch only.**
  Platform-invalid combos refuse at load for containerd, but lane/role combos
  refuse at dispatch time (yaah-nf68) and Windows egress postures fail closed
  at run time. The resolved-cell evidence
  (`yaah.subagent.confinement.v1`: requested vs resolved, backend, tier,
  `enforced`, writable root) is per-dispatch; no session-level record names
  the exact cell a session ran.
- **[WM-F5] Assets to build on.** `yaah doctor` already probes capability per
  combo (`auto` with no usable backend → WARN, `paddock` → FAIL; remote:
  config, connectivity, protocol version, digest attestation); dispatch traces
  record requested-vs-resolved placement; the configuration doc's
  isolation-vs-egress table is deliberately the single authority.

## Recommendations and tracking

| # | Recommendation | Tracked as |
|---|---|---|
| R1 | One resolved-world descriptor at session start; validity predicates at config load (every dispatch-/run-time refusal of a statically-invalid combo becomes a load-time refusal); session-level confinement fingerprint | yaah-fq6t |
| R2 | Publish a three-tier support matrix (first-class: CI-green per push; verified: live suites on a schedule; experimental: labeled in doctor and features.md); wire the live containerd/yate suites into scheduled CI | yaah-ovr1 |
| R3 | Pairwise covering-array canary dispatches over the fake substrate (every axis value and every interacting pair in ≥ 1 cell) plus a coverage meta-test, so a new value fails CI until it enters a cell | yaah-i5go |
| R4 | Fake-fidelity guard: run the canary against fake and live backends and diff the recorded confinement evidence | yaah-uup7 (blocked by yaah-i5go) |
| R5 | Rule out build-tagging the containment backends: the cost is interaction surface, not binary size, and tags would break the one-tree cross-compile guarantee for little test relief | comment on yaah-xnri |
| R6 | Collapse pseudo-choice: Windows `deny_all`/`broker` refuse at load; containerd and yate declared as transport variants of one substrate (they already share the `SessionSandbox` image-contract probe and accept seam) | yaah-fq6t + comment on yaah-xnri |

## Non-goals

Not a deprecation proposal: no backend is removed or demoted here. Evidence
for keep/shrink/deprecate verdicts is gathered by yaah-3uxr; the verdicts are
yaah-xnri's to record in [architecture.md](./architecture.md).
