# ADR-001: Desktop application (Wails v3 + ACP sidecars)

- **Status:** Accepted; amended 2026-12-16
- **Date:** 2026-12-05 (original decision), 2026-12-16 (amendment)
- **Epic:** `yaah-gtka` (open); implementation tracked in bleat children
- **Note:** this file is reconstructed from the epic and its child issue notes. The original untracked source `.scratch/adr/desktop.md` is not present in this checkout; the amendment items below come from `yaah-gtka.5` and the `yaah-gtka.1` spike findings.

## Context

yaah already ships a pure-Go agent harness with several frontends: a TUI, a
REPL, a browser UI (`yaah web`, HTTP/SSE), and a first-class ACP v1 server
(`yaah acp serve`) used by editors such as Zed. Users also want a native
desktop application with local project access while keeping a single agent
engine and session store.

Requirements that shaped the decision:

- The root module must stay pure Go with `CGO_ENABLED=0`; WebView and Node
  dependencies must not enter it.
- Desktop, CLI, editor integrations and other clients must share the same
  sessions (`~/.yaah/state.db`) and the same agent capabilities — no parallel
  engine implementation.
- Cross-platform packaging for macOS, Linux and Windows must be feasible with
  one codebase.
- The desktop shell must not dirty a user's code checkout with issue-tracker
  state (handled separately by bleat's canonical store).

## Decision

1. **Separate Go module.** The desktop app lives in `desktop/` as module
   `github.com/goatherdai/yaah/desktop`. The module path under the root prefix
   is required for Go's `internal/` import rule to permit sharing ACP wire
   types. The module uses a committed
   `replace github.com/goatherdai/yaah => ../`. A root `go.work` is an
   optional per-machine convenience only; it is gitignored and must not be
   part of CI (spike finding, `yaah-gtka.1`).
2. **Wails v3 shell.** A native webview (WebKit on macOS, WebView2 on Windows,
   WebKitGTK on Linux — GTK4 by default, GTK3 with `-tags gtk3`) hosts an
   embedded Vite + React + TypeScript + Tailwind frontend. No Electron, no
   Tauri, no bundled Chromium.
3. **Per-workspace ACP sidecars.** `WorkspaceService` spawns one
   `yaah acp serve` child per workspace with `cmd.Dir` set to the workspace,
   performs the ACP `initialize` handshake (protocol version 1, agent name
   `yaah`), multiplexes newline-delimited JSON-RPC over stdin/stdout, and
   tears the child down with stdin-EOF plus a bounded kill fallback. A dead
   sidecar is reaped so a crashed workspace can be reopened.
4. **Thin client boundary.** Every agent capability goes through ACP. The Go
   shell owns process lifecycle, protocol, panels and persistence; React owns
   only presentation state. The agent loop and tools are never imported or
   reimplemented by `desktop/`.
5. **Bridge and events.** Frontend-to-Go calls go through a `DesktopBridge`
   Wails service; Go-to-frontend streaming goes through scoped Wails events
   `yaah:stream:<workspaceId>`. Bindings are hand-written until the `wails3`
   generator toolchain is available, guarded by a bidirectional contract test.
6. **Read-only panels.** Session and trace views read `~/.yaah/state.db` and
   the trace store read-only (WAL + busy_timeout). Because `state.db` is a
   single global database, every panel filters by workspace cwd.
7. **Updates.** Engine updates stay delegated to `yaah update`; on Windows,
   sidecars are stopped first to release file locks. The shell updater is an
   open make-vs-buy decision (`yaah-gtka.4`): Wails v3 ships an updater, so
   `creativeprojects/go-selfupdate` is not adopted by default.
8. **CI.** The desktop module has its own job (Node 22, WebKitGTK system deps,
   frontend build + unit tests, `go vet`, both GTK build tags, Windows
   cross-compile, pinned staticcheck, shuffled Go tests). The root job's
   `gofmt -l .` already walks `desktop/`; root gates set `GOWORK=off` so they
   never see the second module.

## Consequences

- One agent engine, one session store, one protocol contract across all
  clients; desktop changes cannot diverge from CLI/ACP behavior.
- Startup and per-turn interaction pay a process boundary and JSON
  serialization cost; acceptable for a desktop client, unacceptable for the
  in-process TUI (which remains a peer view, not an ACP client).
- ACP v1 omissions matter: image/audio prompt blocks and
  `additionalDirectories` are unsupported, `fs/*` and `terminal/*` are
  partial, and loaded sessions do not replay compaction cards as structured
  cards. The shell must advertise client capabilities deliberately.
- ACP v2 removes several v1 surfaces used here (`session/load`, `tool_call`,
  `fs/*`, `terminal/*`). All protocol handling stays behind a narrow client
  boundary so an adapter can be introduced later.
- Linux builds require WebKitGTK system packages; the CI job installs both
  GTK4 and GTK3 variants.

## Alternatives considered

- **Electron or Tauri:** larger binaries / different toolchain; Wails keeps the
  shell in Go next to the engine module.
- **Reuse `yaah web` over HTTP/SSE:** single SSE client, token-gated, weaker
  session model; not suitable as the foundation for a multi-workspace app.
- **Embed the engine in-process:** breaks the root module's pure-Go/CGO=0
  constraint and couples the shell to the agent loop.
- **Run the TUI on ACP:** would lose typed in-process events that the TUI needs
  (subagent bracketing, control hooks, local config surfaces); TUI and ACP
  remain sibling views.

## Amendment record

- 2026-12-05: original decision validated by spike `yaah-gtka.1`.
- 2026-12-16: replace-directive module model recorded; placeholder repository
  URLs corrected to `github.com/goatherdai/yaah`; Wails built-in updater noted
  as pending make-vs-buy; `go.work` marked optional; CI gates and pinned
  staticcheck documented.
