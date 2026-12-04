# Jails in yaah — what they do and how they work

This is a code-level explanation of confinement as implemented today (yaah @ `HEAD`,
`goatherd-runtime v0.28.0` plus the pinned `sandbox/landlock`, `sandbox/seatbelt`,
`sandbox/winacl` and `sandbox/croft` nested modules — see the require block in
`go.mod`). For the
user-facing configuration contract, see
[configuration.md, "Sub-agent dispatch lane and confinement"](./configuration.md#sub-agent-dispatch-lane-and-confinement);
for the security boundary statement, see [SECURITY.md](../SECURITY.md#confinement-and-egress-for-dispatched-sub-agents).
For the proposed lane-neutral proposal interface and container-lane parity roadmap,
see [lane-neutral-proposals-rfc.md](./lane-neutral-proposals-rfc.md).

## TL;DR

- A **jail** in yaah is a kernel-enforced boundary around the **child processes a
  dispatched sub-agent starts** (`bash`, `powershell`, `go test`, `git`, …). It is
  *not* a jail around yaah itself, the parent conversation, or the tools that run
  inside the yaah process.
- yaah's `internal/jail` package does **not** implement confinement. It selects a
  backend per OS and guards a Linux re-exec trick (the "trampoline"). The actual
  mechanisms live in nested `goatherd-runtime/sandbox/*` modules.
- Confinement applies to **dispatched sub-agents only**. The orchestrator stays
  unconfined so it can reach everything, judge the result, and settle the proposal.
- The default (`agents.subagent.containment: auto`) jails where the host can and
  **degrades visibly to advisory** where it cannot. `paddock`/`jail` fails closed.
  `off`/`none`/`advisory` never jails.
- A jailed child's writable roots are the **dispatch world** (normally a linked git
  worktree) plus a `.yaah-scratch/` housekeeping directory inside it. Reads and
  executable loading are largely unrestricted by design; the jail is a *write*
  boundary first and a *network* boundary second.
- "Isolation", "jail" and "settlement" are three different controls. A worktree
  decides **where files live**; the jail decides **what child processes can write
  and connect to**; settlement decides **which changes reach the parent tree**.

## 1. Vocabulary

| Term | Meaning | Where it lives |
|---|---|---|
| **paddock** / jail | A per-process confinement mechanism that lowers a spec into kernel rules, probes them, then launches a child. | `goatherd-runtime/sandbox/containment.Backend` |
| **world** | Where a dispatch does its work: a git worktree or a per-dispatch container. | `goatherd-runtime/sandbox.Sandbox` (substrate axis) |
| **grants** | Declared writable roots, relative to the world. Narrowed roots are enforced by the jail (host lane) or by workspace masking (container lane). | `internal/tools.ResolveGrants`, `internal/dispatch/dispatch_authority.go` |
| **egress** | Network posture of a confined child: `allow_all`, `deny_all`, `broker`. | `agent/runner/confinement.go`, `sandbox/confinement`, `sandbox/egress` |
| **trampoline** | Re-exec of the yaah binary with a sentinel argv slot, used to confine a task *before* running the requested command. Linux/Windows only. | `internal/jail/jail.go`, backend `MaybeRun*` entry points |
| **croft** | A **world** (containerd namespaces/cgroups/netns), not a jail. It substitutes for a jail on that lane; it does not compose with one. | `sandbox/croft` |

The runtime deliberately keeps two disjoint axes: `sandbox.Sandbox` (a place to
work) and `containment.Backend` (a way to restrict a process). There is no runtime
package literally called `jail`; yaah's package of that name is the glue.

## 2. End-to-end: config key to kernel rule

```
agents.subagent.{containment,network,network_hosts,grants}
  │  config load + validate
  ▼
cmd/yaah wiring ── egress broker (if network: broker)
  │  DelegateToolOpts.SubCfg / SubNetwork
  ▼
buildSubAgentRegistry  ── workdir-less egress gate, PathValidator
  │  resolveSubAgentConfinement
  ▼
subAgentConfinement record ── trace facts yaah.subagent.confinement[.degraded].v1
  │  NewConfinedLocalWorkspace + narrowed roots + scratch/proxy env
  ▼
LocalWorkspace.Exec  ── paddock fails closed / auto degrades
  │  ConfinementSpec{WritableRoots, Network} + LaunchRequest
  ▼
containment.LaunchConfined(backend, …)  ── ProfileFor → Probe → Launch
  │
  ▼
Landlock ruleset · Seatbelt SBPL via sandbox-exec · WinACL restricted token
```

1. **Config.** `SubAgentConfig.Containment`, `.Network`, `.NetworkHosts` and
   `.Grants` are declared at `internal/config/load.go:359,420,434,439`; values are
   validated at `internal/config/validate.go:171-194` so an unknown value cannot
   silently mean "unconfined". Empty `containment` is `auto`; empty `network` is
   `allow_all`.
2. **Composition.** `wireSubAgentNetwork` (`cmd/yaah/wiring.go:384-404`) starts an
   `egress.Broker` for `network: broker`, obtains its loopback port, and lowers the
   mode to a `confinement.NetworkPolicy` via `SubAgentNetworkPolicy`
   (`internal/agent/runner/confinement.go:255-271`). `buildDelegateTool`
   (`cmd/yaah/wiring_stages.go:1685-1732`) carries both into the delegate tool and
   then into `taskRunnerOpts` (`internal/agent/runner/runner.go:244-246`).
3. **Per-dispatch decision.** `buildSubAgentRegistry`
   (`internal/agent/runner/registry.go:92`) first runs `requireEnforceableEgress`
   for dispatches with no workdir, *before any lane gate*, so a shared-mode
   dispatch cannot silently drop a restrictive posture. On the workdir lane it
   builds a worktree-rooted `PathValidator` and calls
   `resolveSubAgentConfinement` (`registry.go:231-251`).
4. **Resolution.** `resolveSubAgentConfinement`
   (`internal/agent/runner/confinement.go:127-219`) normalizes the posture, probes
   `jail.Backend()` + `Available()`, resolves grants (including per-role overrides),
   and produces either an advisory record (no workspace) or a
   `LocalWorkspace` with narrowed writable roots. It then applies
   `tools.ConfinementScratchEnv(workdir)` and the broker proxy variables. A scratch
   setup failure **fails the dispatch** rather than dropping the jail.
5. **Tool execution.** Every shell-capable tool calls `ws.Exec`. `LocalWorkspace.Exec`
   (`internal/tools/substrate/workspace.go:610-662`) re-checks `Available()`,
   resolves the placement again, and either takes the advisory path or calls
   `confinedExec` (`:761-846`), which builds `ConfinementSpec` and `LaunchRequest`
   and calls `containment.LaunchConfined` at `:791`. A launch failure returns
   `ExitCode: -1` — the command never ran.
6. **Reporting.** The pre-run fact `yaah.subagent.confinement.v1` records what was
   resolved (requested/resolved/backend/tier/enforced/writable root/network/broker
   port). A post-run `yaah.subagent.confinement.degraded.v1` records the truth if
   the jail was lost at exec time (`task_runner.go:798,1166-1170`). The same report
   flows into `jobs.SubAgentConfinement`, which settlement uses to cite the
   enforcement the run *actually* had.

## 3. `internal/jail`: selector and trampoline guard

`internal/jail/jail.go` is small (114 lines) and does two things.

**Backend selection** (`:36-57`): a `detectors` map keyed by `runtime.GOOS` —
`linux → landlock.Detect`, `windows → winacl.Detect`, `darwin → seatbelt.Detect`,
nothing elsewhere. This is a runtime lookup because yaah forbids build tags
outside two platform files, and because the runtime root module never imports a
backend member. Critically, member `Detect()` returns **nil unless `Available()`
succeeds**: `Backend()` reports *availability*, not mere presence (a compiled-in
but disabled Linux LSM degrades). Callers still re-check `Available()` because
kernel state can change between selection and use.

**Trampoline guard** (`MaybeRunTrampoline`, `:83-106`; called first in `main.go:22`
and in several `TestMain` functions): Landlock confinement is "restrict self, then
`exec`". The backend re-enters the yaah binary with `__landlock_exec__` in argv;
the binary must hand control to the backend before normal CLI dispatch. The wrapper
sets `YAAH_CONFINEMENT_TRAMPOLINE_ACTIVE` before delegating, so the marker reaches
every descendant via the inherited environment. If a confined process tree tries
to start *another* confined exec, the second trampoline is refused with the
backend's `ConfineFailedRC` (3) and an explanation. This is not theoretical:
a nested confined `go test` once produced ~1942 live `runner.test` processes and
an OOM (documented at `jail.go:65-73`); Landlock domains are not composable here
anyway. Probe sentinels are still delegated under the marker so `doctor` and
`worldinfo` capability probes work inside a confined tree. The marker is
explicitly *not* a security boundary — it is an inherited env var a caller can
unset; only the backend's confinement is authoritative. If `os.Setenv` fails, the
guard fails closed.

`internal/jail/jail_test.go` pins the detector key set, the delegation behavior,
the nesting refusal, marker cleanup and the fail-closed branch.

## 4. The shared backend contract

All three paddock modules implement `containment.Backend`
(`goatherd-runtime@v0.28.0/sandbox/containment/backend.go:73-94`):

- `Name()`, `EnforcementTier()`, `Available() (bool, string)`,
  `SupportsNetwork(confinement.NetMode)`.
- `ProfileFor(roots, network)` — lowers the spec into an opaque, serializable
  profile. Yaah's side of that spec is
  `confinement.ConfinementSpec{WritableRoots, Network}`. Roots are canonicalized
  (`confinement.Canonical`: `EvalSymlinks` + `Abs`) because path-beneath/subpath
  rules bind to real directories.
- `Probe(profile, workingRoot, roots)` — **establish the rules on canary children
  and verify them before the real command**. A probe failure maps to
  `ErrPaddockNotEstablished`; the command does not run.
- `Launch(profile, LaunchRequest)` — `Command`, `WorkingRoot`, `Cwd`, `Env`,
  `Stdin`, `Timeout`.

`containment.LaunchConfined` (`sandbox/containment/confined.go:15-37`) is the
orchestration seam: resolve spec → `Available` → `SupportsNetwork` → `ProfileFor`
→ `Probe` → `Launch`; a nil backend fails closed. `containment.ResolvePlacement`
(`placement.go:8-26`) defines the three placements:

| Placement | Behavior |
|---|---|
| `paddock` | Confine, or refuse. |
| `auto` | Confine if available, otherwise run advisory. |
| `advisory` | Never confine. |

Two practical details: empty network mode means **deny-all** in the runtime's
`ResolveSpec` (`sandbox/confinement/spec.go:63`), which is why yaah normalizes an
unset posture to `allow_all` at `confinement.go:136-141` — otherwise "nobody set a
key" would silently mean "no network". And `containment.Denied` / `DeniedExit`
(`containment/deny.go`) classifies denials by stderr strings ("permission denied",
"operation not permitted", "access is denied"); the runtime documents this as a
heuristic, not the authority — the probe is the authority.

## 5. The four backends

### 5.1 Linux — Landlock (`sandbox/landlock`)

**Mechanism.** Raw syscalls (`syscall_linux.go:14-24`):
`SYS_LANDLOCK_CREATE_RULESSET`, `ADD_RULE`, `RESTRICT_SELF` (glibc wrappers are
absent pre-2.36). `confine()` (`:137-205`) creates a ruleset, adds
`LANDLOCK_RULE_PATH_BENEATH` rules for each canonical writable root and for
`/dev`, optionally adds a `LANDLOCK_RULE_NET_PORT` rule, sets
`PR_SET_NO_NEW_PRIVS`, then calls `landlock_restrict_self`. The LSM attaches the
domain to the task, so `confineSelf` locks the OS thread (`runtime.LockOSThread`)
and `unix.Exec`s the target command in place (`trampoline_linux.go:21-54`).

**What it restricts.** Filesystem **write** rights only: `WRITE_FILE`,
`REMOVE_DIR/FILE`, `MAKE_*`. Reads and exec are deliberately *not* handled, so
toolchains can load libraries and read the repository. `REFER`, `TRUNCATE` and
`IOCTL_DEV` are also excluded for kernel 5.13 / ABI-v1 compatibility — meaning
e.g. truncation of an already-open file is not governed by this profile. Network
rules cover **TCP connect only**, require Landlock ABI ≥ 4 (kernel 6.7), and carry
no host, DNS or UDP semantics.

**`/dev` exception.** `devWriteRoot = "/dev"` (`syscall_linux.go:113-130`) is always
granted: Landlock's add-rule needs a *directory*, so allowing `/dev/null` means
allowing the whole subtree — including world-writable `/dev/shm`. Landlock has no
deny rules, so that cannot be carved back out. It is pinned as a forced trade-off
by `dev_linux_test.go`. "Sole writable root" therefore means "sole root under the
dispatch world", with `/dev` as the explicit exception.

**Launch and probe.** `Backend.invoke` (`backend.go:250-290`) re-execs
`os.Executable()` with one of three sentinels — `__landlock_exec__`,
`__landlock_probe__`, `__landlock_netprobe__` (`trampoline.go:8-19`) — and runs
with `cmd.Dir`, inherited environment, optional stdin and a timeout (the backend
ceiling is 10 minutes). Secrets travel in the environment, not argv. A bare
command is resolved with `exec.LookPath` because `unix.Exec` does not search
`PATH`. `Probe` (`backend.go:121-190`) verifies: an out-of-root write is denied;
each declared root accepts a unique canary write; a path inside the workdir but
outside all roots is denied; and, for network postures, a connect to
`127.0.0.1:1` is denied while the broker's pinned port is admitted.

**Enforcement tier.** `native-syscall-deny`.

### 5.2 macOS — Seatbelt (`sandbox/seatbelt`)

**Mechanism.** `exec.CommandContext(ctx, "/usr/bin/sandbox-exec", "-p", <SBPL>, command…)`
(`mechanism_darwin.go:25,318-354`). Seatbelt applies a per-process profile to the
child it spawns, so **no trampoline is needed**. `sandbox-exec` is deprecated by
Apple but still ships; if it is missing, `Available()` is false and the host
degrades/refuses rather than running silently unconfined.

**Profile.** `renderSBPL` (`sbpl.go:29-63`) emits a version-1 profile:
`(allow default)` — reads and exec remain open — then `(deny file-write*)`,
then `(allow file-write* (subpath "<root>"))` for each root and `/dev`, and
finally `(deny file-write* (literal|subpath "<root>/.git"))` rules **placed last
so they win under Seatbelt's rule ordering**. A whole-repository writable root
still cannot rewrite history. Network: `deny_all` → `(deny network-outbound)`;
`broker` → deny, then allow `network-outbound` to `localhost:<port>` (SBPL only
understands `localhost`, not a numeric address). Host allowlisting is therefore
**cooperative**, not kernel-pinned; only the port is pinned.

**Canonicalization and probe.** `canonicalAll` (`profile.go:99-108`) resolves
symlinks because Seatbelt does not resolve `subpath` symlinks (`/var/...` must be
written as `/private/var/...`). `probe` (`mechanism_darwin.go:62-123`) warms up
with `/usr/bin/true` to prove the profile was accepted (otherwise write checks
could pass vacuously), then checks canary writes inside/outside roots and probes
the network with `nc -z -w 1` against loopback listeners. Enforce timeout 10
minutes; probe timeout 2 minutes.

**Enforcement tier.** `native-sandbox-deny`.

### 5.3 Windows — winacl (`sandbox/winacl`)

**Why it is complicated.** Windows has no unprivileged per-process path-scoped
write-*deny* primitive, so the backend composes four kernel-enforced layers
(`doc.go:1-86`):

1. **Restricted token** via `CreateRestrictedToken(..., WRITE_RESTRICTED |
   LUA_TOKEN | DISABLE_MAX_PRIVILEGE, …)` (`token_windows.go:104-153`). Access is
   checked twice (normal SIDs ∩ restricting SIDs). `SandboxInert` is deliberately
   avoided: it would exempt the child from AppLocker/SRP.
2. **One write-capability SID per root** (`sid.go:17-43`): SHA-256 of the
   canonical path becomes `S-1-4-<a>-<b>`, used as a restricting SID.
3. **Low integrity level** on the token plus a Low **no-write-up** mandatory label
   on each granted root (`token_windows.go:155-169`, `grant_windows.go:118-195`).
   This is the layer that actually denies writes to ungranted directories.
4. **`FILE_DELETE_CHILD` deny** for Everyone on each root (`grant_windows.go:150-165`),
   because deletes can also be authorized by the parent directory.

Grants **mutate the real directory DACL/SACL**, tree-wide via NTFS inheritance,
serialized by a bounded per-path lock; a mismatched profile is refused because
the SID *is* the authority. `spawnAndWait` uses `CreateProcessAsUser` with a
suspended process, an explicitly built UTF-16 environment, duplicated stdio, and
a kill-on-close job assigned **before** `ResumeThread`.

**Limits that matter in practice.** Reads are unrestricted and there is **no
network axis**: `SupportsNetwork` admits only `allow_all`, so `deny_all`/`broker`
fail closed at dispatch. NTFS hard links alias the file object, so a hard link
inside a granted root grants an external alias (tier `native-access-check-deny`,
not "full"). Because CNG/BCrypt needs Everyone as a restricting SID and DLL init
needs the logon SID, a directory writable by Everyone *and* stamped Low remains
writable to a confined child even when it is not a granted root — pinned as a
known residual boundary by `boundary_test.go:351-402`. A trampoline is still used
(`__winacl_runner__`, `__winacl_probe__`, `__winacl_probe_child__`); no default
execution ceiling, with a 24h wait bound.

**Enforcement tier.** `native-access-check-deny`.

### 5.4 Croft — a world, not a jail (`sandbox/croft`)

Croft implements `sandbox.Sandbox` (the substrate axis) over containerd
namespaces, cgroups and an unshared network namespace. It declares
`trace.ContainContained`, explicitly not `ContainFull`: there is no syscall-tier
denial, so its exec results never carry `Denied`/`AuthorityEvidence`.
`checkAuthority` (`exec.go:86-122`) **refuses** `PlacementPaddock`, authority-match
claims and confinement specs that do not match the constructed container. The
runtime's rule is "do not layer Landlock inside the container" — a container
substitutes for the jail on that lane; it does not compose with one.

Its network modes are `none` (unshared netns, loopback only), `host` (share the
daemon host netns) and `broker` (veth with no default route and a single-port
host proxy admitting `BrokerHosts`). yaah lowers `agents.subagent.network` onto
these modes for the container lane rather than onto a paddock. On non-Linux,
croft registers nothing, so `OpenSandbox("containerd", …)` fails closed.

### 5.5 Comparison

| | Landlock (Linux) | Seatbelt (macOS) | winacl (Windows) | Croft (container) |
|---|---|---|---|---|
| Kernel primitive | LSM ruleset on the current task, then `exec` | SBPL profile applied by `sandbox-exec` to a child | Restricted token + per-root write SIDs + Low IL label | containerd namespaces/cgroups/netns |
| Trampoline | Yes (`__landlock_*__`, nested guard in yaah) | No | Yes (`__winacl_*__`) | No |
| Write boundary | Path-beneath roots + `/dev`, deny-closed | `deny file-write*` then allow roots and `/dev`, `.git` denied last | DACL/SACL grants on roots, no-write-up labels | Container FS, grant-shaped by workspace config |
| Reads / exec | Unrestricted | Unrestricted (`allow default`) | Unrestricted | Container boundary only |
| Network | TCP connect, ABI ≥ 4: `allow_all`/`deny_all`/port pin | `deny_all` enforced; `broker` pins port, host list cooperative | `allow_all` only; restrictive postures refused | `none`/`host`/`broker` netns modes |
| Known gaps | Truncate not handled; whole `/dev` writable; port pin is not loopback-only | Whole `/dev` writable; host allowlist cooperative; deprecated `sandbox-exec` | Everyone-writable Low dirs; hard-link aliases; no network | Not a syscall jail; `paddock` refused |
| Tier | `native-syscall-deny` | `native-sandbox-deny` | `native-access-check-deny` | `ContainContained` |

## 6. What this means for a running sub-agent

**Files.** With no `grants:` set, a confined command may write only the dispatch
world (the linked worktree) and its `.yaah-scratch/`. With `grants:` set, roots
are narrowed to those paths; an all-readonly declaration means no writable roots,
and the scratch root is still appended when it exists
(`workspace.go:762-772`). Writes outside the roots fail with a kernel denial;
`confinedExec` appends a `ConfinementHint` to the output naming the boundary, and
it does so based on *evidence in the output*, not the exit code — a composite
`git add -A; echo rc=$?` can exit 0 while still being refused
(`workspace.go:803-839`).

**Housekeeping is redirected, not exempted.** `tools.ConfinementScratchEnv`
(`internal/tools/confinement.go:36-70`) points `HOME`, `TMPDIR`,
`XDG_CACHE_HOME`, `GOCACHE`, `npm_config_cache` (and on Windows `TEMP`, `TMP`,
`APPDATA`, `LOCALAPPDATA`, `USERPROFILE`) into the in-worktree scratch, which is
scrubbed before sealing so it never appears in the proposal. `GOMODCACHE` is
deliberately pinned against the *pre-redirect* environment so a confined build
reads the shared module cache, and `GIT_CONFIG_GLOBAL` points at a shim that
includes the real global config files by path (no credential content lands in the
worktree). Credential stores (`~/.ssh`, `~/.git-credentials`, `~/.npmrc`,
`~/.netrc`) are intentionally unreachable: the unconfined worktree bootstrap
prepares authenticated inputs before the body runs. Any symlink in the path from
worktree to scratch is refused, failing the dispatch rather than quietly jailing
a body whose `HOME`/`TMPDIR` point outside the root.

**Git writes are refused by design.** A linked worktree's index and object store
live in the *original* repository's `.git`, outside the jail. `git add`,
`commit`, `stash` are refused by the kernel, and the git tool additionally gates
writes on `ws.Confined()`; the sub-agent is told this up front. Seatbelt adds an
explicit `.git` deny rule even when the repo root is writable. The orchestrator
commits at settlement; granting `<repo>/.git` as a second writable root would
let a confined sub-agent rewrite the host's refs and objects.

**Network.** `allow_all` (default) leaves egress ungoverned. `deny_all` refuses
TCP egress. `broker` pins egress to the broker's loopback port and advertises it
via `HTTP_PROXY`/`HTTPS_PROXY` (with `NO_PROXY=localhost,127.0.0.1`); the broker
admits only exact host names from `network_hosts` (patterns are a validation
error, not a silent empty allowlist). Four caveats are load-bearing:

- The pin is **by port, not address**: Landlock and Seatbelt have no address-level
  rule; another host on that port may still be reachable. The broker's host list
  does the real policy work, cooperatively.
- Tools that execute *in the yaah process* (`http`, `webfetch`) are outside the
  jail, so a restrictive posture **omits them from the sub-agent's toolset** rather
  than leaving a one-call hole.
- `deny_all` does not make a dispatch silent: model requests (including
  embeddings) and the update check are made by yaah itself, and are bounded by the
  always-on URL guard instead.
- The retained-lane bootstrap runs unconfined before the body; that is where
  authenticated inputs are prepared on purpose.

**What is never jailed.** The orchestrator/parent process, parent-side tools,
`http`/`webfetch`, the bootstrap, and model/control traffic. A per-dispatch
container is a different boundary from a host jail; the two are not stacked.

## 7. Failure modes and fail-closed behavior

"Backend present" and "backend enforceable" are different states:

- `Backend()` already folds in `Available()`, so a disabled LSM or missing
  `sandbox-exec` never selects a paddock.
- A backend can still pass `Available()` and fail its **conformance probe** at
  launch time. `Exec` records the first reason once per workspace, logs a WARN and
  takes the advisory path under `auto` — but only when doing so would not lose
  something the operator asked for.
- `degradeBlocker` (`workspace.go:670-685`) withholds that fallback for a
  non-`auto` placement, a declared `grants:` set, or a restrictive `network`.
  Those cases fail the dispatch with a message naming the setting that would
  change it.
- `requireEnforceableEgress` (`confinement.go:303-342`) refuses a restrictive
  posture when there is no workdir, no jail placement, no usable backend, or no
  network support (Landlock ABI < 4; winacl has none).
- An explicit `paddock` with no backend fails at `Exec` with
  `ErrPaddockNotEstablished` and exit code -1.

| Situation | Result |
|---|---|
| `auto`, no usable backend | Advisory host run, visible WARN, trace records `resolved: advisory` |
| `auto`, backend passes `Available()` but probe fails | One-time downgrade to advisory, WARN, post-run `confinement.degraded.v1` fact |
| Same, but `grants:` / restrictive `network` / `paddock` | Dispatch fails closed with an actionable reason |
| `paddock`, no backend | Dispatch fails closed (`ErrPaddockNotEstablished`) |
| `network: broker` on winacl, or Landlock ABI < 4 | Dispatch refused before the body runs |
| `containment: off` with restrictive `network` | Dispatch refused; no jail to hold the rule |

`yaah doctor` (`internal/doctor/checks.go:419-579`) runs the same probe and reports
`OK` (jail or container enforcement), `WARN` (`auto` degrades), or `FAIL`
(`paddock` cannot be established, or a restrictive egress posture cannot be
enforced). `worldinfo` (`internal/worldinfo/worldinfo.go:357-485`) shares the
probe for status/TUI/web/ACP surfaces: `auto` + jail → `paddock`, `paddock` with
no jail → `refused`, otherwise `advisory`/`off`.

## 8. How the jail ties into authority and settlement

`internal/permissionplan` compiles the declared effect surface into a
`PermissionPlan` with two monitors: `MonitorJail` (pre-action) owns writes and
network, and `MonitorSettlement` (commit) owns the delta. Coverage is
conservative — an unprovable clause is a gap — and `Digest()` is a stable SHA-256
of the sorted canonical clauses/assignments/fallback. Writes/network are assigned
to the jail only when containment is `jail` or fallback is explicitly `enforce`;
otherwise there is no monitor to cite.

The digest is the citable identity, not a runtime object. `authorityForDispatch`
(`internal/dispatch/dispatch_authority_plan.go:21-114`) lowers config to the plan
and the world config (writable roots, workspace mask, network) separately; the
worktree lane restarts from config but **restates containment from the jail the
runner actually reported** (`worktreeContainment`, `:237-245`), so an `auto` run
that degraded produces a different digest from one that was actually jailed.
Settlement stores the digest in the sealed proposal and writes it into
`yaah.proposal.settled.v1` (`proposal_merge.go`, `git_delta.go:534-644`). The
shell guard in `internal/agent/supervision` is a separate, earlier gate: it can
strip a tool call before it ever reaches the jailed workspace. See
[supervision-parity.md](./supervision-parity.md) for the two-monitor model.

## 9. Practical checklist

- **Am I jailed?** `yaah doctor` (Containment row), the session status's jail
  name/tier line, or the sub-agent trace fact `yaah.subagent.confinement.v1`.
  An advisory run under `auto` is reported as advisory, not silently as jailed.
- **`Permission denied` in a dispatch?** Check the appended confinement hint and
  the writable root; the usual causes are a git write (by design), a path outside
  the worktree/grants, or `/dev/shm` semantics. Narrow grants are a common source
  of surprise — they replace, not extend, the legacy single writable root.
- **Need network off?** Set `network: deny_all` or `broker` **and** keep a jail
  (`auto`/`paddock`), on a host with network support. Remember the in-process
  tools are omitted under a restrictive posture, and model traffic is unaffected.
- **Need a container boundary instead?** Use `agents.subagent.world: container`;
  do not expect a host jail to be layered on top.
- **Nested confinement is not supported** — the trampoline guard refuses it by
  design, including inside a confined `go test`.
- **`containment: off`** is the explicit opt-out for work that genuinely needs
  host-wide writes; it is also the remedy when the scratch redirect cannot be set
  up safely.

## 10. Source map

| Concern | Entry point |
|---|---|
| Backend selector + trampoline guard | `internal/jail/jail.go` (`:36-57`, `:83-106`) |
| Process entry hook | `main.go:17-24` |
| Config keys and validation | `internal/config/load.go:359,400-445`; `internal/config/validate.go:171-194` |
| Network/broker wiring | `cmd/yaah/wiring.go:384-404`; `internal/agent/runner/confinement.go:255-271,350-364` |
| Per-dispatch resolution | `internal/agent/runner/registry.go:92,164-251`; `internal/agent/runner/confinement.go:127-219` |
| Workspace and exec | `internal/tools/substrate/workspace.go:263-328,607-846` |
| Scratch redirect | `internal/tools/confinement.go:36-100` |
| Capability probe / placement / launch | `goatherd-runtime/sandbox/containment/{backend,confined,placement}.go` |
| Landlock | `goatherd-runtime/sandbox/landlock@{syscall_linux,trampoline,backend}.go` |
| Seatbelt | `goatherd-runtime/sandbox/seatbelt@{sbpl,mechanism_darwin,backend}.go` |
| winacl | `goatherd-runtime/sandbox/winacl@{token_windows,sid,grant_windows,runner_windows,backend}.go` |
| croft | `goatherd-runtime/sandbox/croft@{backend,config,exec}.go` |
| Observability | `internal/doctor/checks.go:419-591`; `internal/worldinfo/worldinfo.go:357-485`; `internal/jobs/context.go:438-489` |
| Authority / settlement | `internal/permissionplan/`; `internal/dispatch/dispatch_authority_plan.go`; `internal/dispatch/proposal_merge.go` |

Module sources are in the Go module cache (`go env GOMODCACHE`) at the versions
pinned in `go.mod:12-16`; line numbers above refer to those pinned copies.
