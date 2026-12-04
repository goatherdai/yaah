# Lane-neutral proposal interface — RFC / ADR

**Status:** proposed
**Date:** 2026-12-03
**Decision owner:** product owner
**Scope:** retained sub-agent dispatch worlds, proposal lifecycle and the tool surface
the meta-agent uses to review and settle them.

Related: [jails.md](./jails.md) (mechanisms),
[configuration.md, dispatch lane and confinement](./configuration.md#sub-agent-dispatch-lane-and-confinement)
(user-facing contract), [supervision-parity.md](./supervision-parity.md) (two-monitor model),
[architecture.md, retained sub-agents](./architecture.md#retained-sub-agents-and-workspace-isolation).

## 1. Problem statement

Retained dispatch has two world implementations today:

- a **git worktree** on the host, optionally bounded by a host jail (`landlock`,
  `winacl`, `seatbelt`); and
- a **per-dispatch container** (croft), whose boundary is namespaces, cgroups and
  an unshared netns.

The proposal machinery was built worktree-first. The container lane seals a
`GitDelta` manifest and destroys its world, which means the two lanes differ in
settlement strategy (`three_way` is worktree-only), basis selection (`base_ref`,
`seed_from`, `continue_from` are worktree-only), continuation (`continue`/`fork`
are worktree-only), work-unit support (work units are git root worktrees), and
recovery (no failed-seal artifact on the container lane). Failure advice is not
world-aware and can promise verbs that will be refused
(`internal/dispatch/envelope.go:341-358`, `failure_class.go:47-54`).

That is acceptable for an exceptional lane; it is not acceptable if containers
are a **standard** lane. This RFC defines the lane-neutral contract that makes
every world a peer and leaves room for future lanes.

## 2. Decisions (from the product owner interview)

| # | Decision | Rationale |
|---|---|---|
| D1 | The container lane is a **standard** proposal lane, not the default; worktree+jail stays the normal host lane. | Parity without forcing a new default. |
| D2 | From the meta-agent's viewpoint the lanes should look the same, and the interface must be defined well enough to add future lanes. | A single verb set and an extensible world abstraction. |
| D3 | Where a capability is genuinely unavailable (notably during implementation), use **typed capability negotiation**, not generic errors. | The model should know what it can do before trying. |
| D4 | Ultimately the container lane **must** support `continue`/`fork` and `three_way`, and its world **must not end at seal**. | Parity is the goal, not permanent degradation. |
| D5 | Retained world model: **hybrid** — keep the container paused for fast resume, with a persisted snapshot as the authoritative fallback after TTL, restart or task loss. | Durability and low idle cost without losing exact state. |
| D6 | Config selects the lane (`world: auto|container|worktree`); tool results report typed world, capability and enforcement metadata. Verbs stay uniform. | Config-driven placement, observable outcomes, no lane-specific tool calls. |
| D7 | Work units become **world-agnostic**. | Membership and provenance must not assume a git root worktree. |
| D8 | First shipped increment: **capability layer + honest metadata**. | Define the contract before changing the substrate. |
| D9 | Capabilities are **per-proposal with lane defaults**. | A lane sets expectations; a particular proposal's current state decides what is actually available. |

Explicit non-goals: making containers the default; faking syscall-deny evidence
for containers; changing the host jail mechanisms; removing existing worktree
proposal behavior.

## 3. Model and terminology

- **Lane** — an implementation of a dispatch world: `worktree`, `container`, and
  future implementations. A lane declares a baseline set of capabilities and a
  world-lifecycle contract.
- **World** — the retained state behind a proposal. States: `active` (running or
  resumable), `paused` (task frozen, snapshot taken), `snapshotted` (task gone,
  durable snapshot remains), `reclaimed` (no world remains).
- **Proposal** — a lane-neutral record: id, world handle (or the fact of
  reclamation), basis, artifact (sealed output *or* manifest), enforcement
  evidence, plan digest, and a capability set computed from the lane baseline
  plus the proposal's current state.
- **Capability** — a verb-level property at a point in time: `select`, `apply`,
  `apply_three_way`, `release`, `discard`, `continue`, `fork`, `resume_in_place`,
  `continue_from` (report lane), `seed_from_source`, `base_ref_seed`, `checkpoint`,
  `work_unit_member`, `recover`.
  A capability is absent when the precondition is not met, not merely when the
  lane "doesn't do that" in the abstract. `resume_in_place` is the narrow
  optimization of resuming a still-live retained task; losing it leaves
  `continue` available via the durable snapshot.

The existing split between `output` (worktree) and `delta` (container) in
`retained.go:383-397` remains an *internal* representation detail. The public
contract is the proposal view, not the artifact type.

## 4. The public contract

### 4.1 Tool surface

`delegate`, `proposal list`, `proposal show`, `proposal select`/`apply`/`release`/`discard` and the delegate
verbs keep their current names and argument shapes. Additive result fields:

```
ProposalView {
  id, status, ...
  world:             "worktree" | "container" | <future lane>
  world_state:       "active" | "paused" | "snapshotted" | "reclaimed"
  capabilities:      ["select", "apply", "apply_three_way", "continue", "resume_in_place", "continue_from", ...]
  enforcement:       { tier, backend, enforced, requested, resolved }
  basis:             { kind: "git" | "snapshot", digest }
  plan_digest, manifest_digest?     // currently trace-only
  unavailable:       [{ capability, reason, remediation }]  // optional
}
```

This makes the two currently-hidden gaps visible without changing how the model
calls the tools: `proposal list` JSON gains `world` (absent today,
`retained.go:673-711`), digests move from trace-only to result metadata, and the
advice templates stop promising unavailable verbs.

### 4.2 Typed refusal

An unsupported action returns a structured status, not a generic error string:

```
status: "capability_unavailable"
capability: "continue"
world: "container"
world_state: "reclaimed"
reason: "world was reclaimed at seal; no snapshot remains to reseed from"
remediation: "create a new delegate; set world: worktree to use continue"
```

This is the D3/D9 contract: lane defaults tell the model what to expect, the
proposal's capability set tells it what is true *now*, and a refusal explains
which precondition failed. Today's refusals (`retained.go:1066-1102`,
`1856-1887`, `baseref.go:305-313`) are the seed of this machinery, but their
reasoning is currently scattered across call sites.

### 4.3 Internal seam for future lanes

Introduce a lane interface with three responsibilities, so adding a lane does
not touch dispatch orchestration:

```
WorldLane {
  Name() LaneKind
  BaselineCapabilities() []Capability
  Provision(ctx, request) (WorldHandle, error)
  Seal(ctx, handle) (Artifact, WorldHandle, error)   // artifact + retained world
  Capabilities(ctx, proposal) []Capability           // per-proposal, D9
  Resume(ctx, proposal) (WorldHandle, error)
  Reclaim(ctx, handle) error
  Settlement(ctx, proposal, verb, opts) (Settlement, error)
}
```

Worktree and container lanes implement it; `world: auto` remains a resolution
policy above the interface. The lane interface deliberately says nothing about
git, containers or jails — those are lane internals. This is the extensibility
requirement in D2.

## 5. Capability matrix (initial)

| Capability | Worktree today | Container today | Container target |
|---|---|---|---|
| `select`, `apply`, `release`, `discard` | yes | yes | yes |
| `apply_three_way` | yes | no (`p.delta != nil` gate, `retained.go:2456-2467`) | yes (phase 2) |
| `continue`, `fork` | yes | no (`retained.go:1885-1887`) | yes (phase 1) |
| `seed_from_source` | yes | no (`retained.go:1066-1076`, `1742-1757`) | yes (phase 1) |
| `base_ref_seed` | yes | no (`baseref.go:305-313`) | yes (phase 2) |
| `continue_from` (report) | yes | no (`retained.go:1092-1094`) | yes once transcript is captured |
| `checkpoint` | yes | currently misreports: captures inherited host git sandbox (`task_runner.go:325-332`) | yes via world checkpoint (phase 1) |
| `recover` | yes | no failed-seal artifact (`dispatch_container.go:420-437`) | yes (phase 2) |
| `work_unit_member` | yes | no (`retained.go:2278-2280`) | yes (phase 3, D7) |
| syscall-deny evidence | yes when jailed | **never** | **never** — tier stays `ContainContained` |

The last row is a permanent difference, not a gap to close: croft refuses
`PlacementPaddock` and authority-match digests and cannot emit `Denied`/
`AuthorityEvidence` (`goatherd-runtime/sandbox/croft/exec.go:86-122`). Honest enforcement metadata
is part of the contract; capability parity must not turn into a claim of
enforcement that did not happen.

## 6. Retained container lifecycle (D5)

```
dispatch   → container created, world = active
seal       → pause task, persist snapshot + transcript + manifest + basis + digest
             world = paused                 (NOT destroyed)
resume     → if paused task healthy: unpause; else provision from snapshot
             world = active
fork       → new world provisioned from the source snapshot; source untouched
settle/    → consume artifact once, destroy task, release snapshot lease
discard
TTL/restart→ reclaim task; snapshot remains authoritative, world = snapshotted
            (`resume_in_place` drops; reseed-from-snapshot remains)
crash      → janitor reconciles proposal registry ↔ container leases
```

Invariants that must hold across every transition:

1. **Consume-once.** A sealed artifact is settled exactly once; continuation
   produces a superseding proposal, never a second settlement of the same one.
2. **Basis fidelity.** The basis recorded on a continued or forked proposal is
   the state actually seeded — never a silently substituted session tree. The
   existing `base_ref` fallback refusal (`retained.go:1044-1060`) is the model.
3. **Cited enforcement.** The settlement plan cites the enforcement the body
   actually ran under, including a degraded or snapshotted world
   (`dispatch_authority_plan.go:237-245`).
4. **Bounded cost.** Paused tasks do not consume CPU; retained worlds are capped
   by count and TTL; snapshot leases are released on settlement; an orphan
   sweeper exists as it does for worktrees.

Why a hybrid rather than a live-only world: live containers cannot survive a
containerd or host restart, while worktrees can. A snapshot as the source of
truth makes continuation durable; the paused task is an optimization for the
common case, and its loss only removes `resume_in_place`, not `continue`.

## 7. World-agnostic work units (D7)

Today a work unit is a registered git root worktree with nested proposal
worktrees (`workunit.go:26-46,60-73`), and the container path refuses it
(`retained.go:2278-2280`) because bootstrap rejects linked worktrees
(`workspace_bootstrap.go:28-66`). In the lane-neutral model:

- A unit carries a **root world handle** (lane + snapshot/ref/worktree) instead
  of a git directory.
- Proposals record unit membership by id; dispatch and settlement route by unit
  rather than by process cwd.
- Provenance and recovery read the unit inventory, not a single trusted repo —
  the same property the worktree lane gained in the work-unit work.
- Bootstrap becomes lane-aware: worktree lanes use the present copy-in;
  container lanes seed from the unit's snapshot or captured state.
- Capability `work_unit_member` is present only when both the unit and the
  proposal's world can express that provenance.

Phase 3 keeps the worktree implementation as the first lane behind the new
abstraction, then ports the container lane; unit behavior must stay unchanged
for existing worktree sessions.

## 8. Migration and compatibility

- Result fields are **additive**; older clients ignore them.
- Existing container proposals were sealed with their worlds destroyed. Their
  capability set is computed honestly (`world_state: reclaimed`, no
  `continue`/`fork`); no attempt is made to resurrect them.
- Existing worktree proposals gain lane defaults plus per-proposal capabilities
  with no change to settlement semantics.
- Failure envelopes and `next` advice become capability-aware, removing the
  stale `continue`/`fork`/`recover` suggestions for container proposals.
- Plan digests remain the citable identity of the two-monitor model. Adding
  manifest digests to results changes presentation, not the digest contract.

## 9. Sequencing

| Phase | Deliverable | Why here |
|---|---|---|
| 0 (D8) | Lane-neutral proposal view, typed capabilities, world/enforcement metadata in `list`/`show`/`settle`, world-aware advice. | Contract first; small, testable, no daemon dependency. |
| 1 | Retained container world: pause + durable snapshot + transcript; `continue`/`fork`, `seed_from`, `checkpoint`, resume-in-place capability. | D4/D5; highest feature payoff, highest lifecycle risk. |
| 2 | Settlement parity: `three_way` (host-target first, then persisted base images for session-target), `base_ref`, failed-seal artifacts/`recover`. | Makes existing container proposals settle like worktree ones. |
| 3 | World-agnostic work units (D7). | Widest blast radius; benefits from phases 0–2 abstractions. |
| 4 | Registration contract and tests for a third lane. | Proves the extensibility requirement rather than asserting it. |

Phase 0 success criteria: no stale advice anywhere; capabilities present and
derived from lane default + current world state; unsupported verbs return the
typed structure; an advisory/degraded run never advertises enforcement it lacks;
table-driven tests cover both lanes without needing containerd.

Phase 1 success criteria: a container proposal survives seal in `paused`;
`continue`/`fork` works after a process restart via snapshot; consume-once and
basis fidelity hold; TTL/count caps and an orphan sweeper are in place; a lost
paused task degrades to `snapshotted` and only drops `resume_in_place`.

## 10. Risks and open questions

- **Capability surface size.** Too many per-proposal capabilities become noise
  in tool results; decide whether to expose only "interesting" absences.
- **Resource governance.** Retained containers need TTL/count limits and a
  sweeper comparable to the worktree janitor; otherwise many open proposals can
  exhaust containerd storage.
- **Snapshot durability.** Snapshot leases and the proposal→world mapping must
  survive daemon restarts, or D5's authoritative fallback is not authoritative.
- **Transcript persistence.** The container path currently installs no
  transcript sink (`dispatch_container.go:382-398`); conversation-mode
  `seed_from` and `continue_from` depend on it. Workspace-mode `seed_from`
  seeds from the source's sealed workspace state and recorded basis instead
  (`resolveThreadSeed`, `retained.go:1781-1783`), so phase 1's snapshot work
  is not blocked on transcript persistence.
- **Base content for session-target `three_way`.** The manifest stores post-images
  only (`git_delta.go:83-95`); session-target proposals need base images
  persisted at seal or a retained snapshot to merge against.
- **Lane registration.** The exact `WorldLane` seam in §4.3 needs a prototype
  with two implementations before it is frozen.

## 11. Future lanes: remote worlds and remote agents

The `WorldLane` seam in §4.3 exists so a lane that is neither a local worktree nor
a local container can be added without changing dispatch orchestration. Two
candidates follow from the same contract.

### 11.1 Remote world (VM or hosted service)

The agent loop stays in yaah; a lane implementation proxies world operations to
a Linux VM over an API. The VM is the **substrate**, not the disposable unit: one
long-lived VM runs containerd/croft and manages a container per dispatch, just as
the host does today. The service exposes create-from-basis, exec with streaming
and cancellation, file IO, capture/apply, seal, pause/resume/reclaim, and a
capability probe. A Windows-native yaah can therefore use a Linux container
world without importing croft or compiling Linux-only code.

The VM can be local (WSL2, Hyper-V) or hosted (e.g. an Azure Linux VM). Remote
means the transport and trust model change, not the lane shape: TLS plus scoped
credentials and a private endpoint; repo contents and staged secrets cross the
host boundary; sealed manifests and plan digests must be verified on arrival;
and enforcement facts must be typed from a service rather than observed directly
in the kernel. An attested/confidential VM is an option when a stronger evidence
claim is needed; otherwise the lane reports `ContainContained`, never
syscall-deny. Egress postures are enforced inside the VM (netns/proxy), with
network-security groups as an additional layer rather than a substitute.

Operationally, prefer one VM per session or a small pool over a VM per dispatch:
a boot per dispatch is rarely worth it when containers already isolate work.
Sealed artifacts and retained snapshots should live in durable storage *outside*
the VM, so a VM restart leaves proposals settleable and a lost retained world
reports `reclaimed` (or rebuilds from the exported snapshot). Shell traffic is
chatty over a network, so streaming, batching and generous deadlines matter;
idle paused worlds need TTL/count caps and a sweeper as on the host. Config would
select `world: remote` with an endpoint and credential rather than a containerd
socket, and doctor would check connectivity, attestation and version
compatibility.

### 11.2 Remote agent

A different boundary moves the whole sub-agent into the VM and drives it over an
API. The ACP client lane already adapts external ACP agents to `jobs.TaskRunner`
(`internal/acpclient`, `agents.subagent.acp_agents`, role `backend: acp`), so the
"run an agent elsewhere, get a result" plumbing partly exists. The gap is policy
and evidence: external agent tool calls bypass yaah's permission and shell guard
by default ([docs/acp.md](./acp.md#acp-agent-client-protocol)), so a remote agent
doing untrusted work needs policy enforced inside the VM plus a protocol that
carries budgets, supervision interventions, trace facts, transcript, sealed
proposal identity, settlement digest and cancellation. Model calls happen inside
the VM too, which changes the credential and network posture. It composes with
the lane contract: the remote agent returns a proposal artifact and yaah still
settles against the cited digest.

## 12. Decision record

| Decision | Outcome |
|---|---|
| Container default? | No; worktree+jail remains the normal host lane, containers are a peer lane. |
| Uniform verb set? | Yes; config selects the lane, results report typed metadata. |
| Unsupported verbs? | Typed capability negotiation, per-proposal with lane defaults. |
| Container world at seal? | Retained: paused task plus authoritative snapshot. |
| Container `continue`/`fork`/`three_way`? | Required, phased in after the contract lands. |
| Syscall-deny evidence for containers? | Never advertised; `ContainContained` remains honest. |
| Work units? | Become world-agnostic, phased after the other parity work. |
| First increment? | Capability layer and honest metadata. |
| Remote VM / hosted lanes? | Deferred, but designed for: one long-lived VM per session or a pool, containers per dispatch; no VM per dispatch. Evidence and artifacts cross the API verified, never implied. |
