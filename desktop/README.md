# yaah desktop

The Wails v3 desktop shell (ADR-001, epic `yaah-gtka`). The shell embeds a
Vite + React + TypeScript + Tailwind frontend and drives the yaah engine
through per-workspace `yaah acp serve` sidecars managed by
`services.WorkspaceService`.

## Layout

```
desktop/
├── main.go              # Wails app: window, service binding, event sink
├── assets/              # App icon source (SVG) and embedded PNG/ICNS/ICO assets
├── services/            # Sidecar lifecycle (no Wails imports; uses yaah internal ACP/JSON-RPC)
│   ├── workspace.go      # WorkspaceService: spawn, handshake, calls, stop
│   └── resolve.go        # yaah binary discovery (YAAH_BIN / PATH / beside app)
└── frontend/            # Vite + React + TS + Tailwind
    ├── bindings/         # Hand-written bridge bindings (see note below)
    └── src/
        ├── state/        # WorkbenchProvider: session/workspace/layout state + commands
        ├── components/   # Shell, sidebar, chat pane, panels, dialogs
        ├── hooks/        # Reusable view behaviour (stick-to-bottom)
        ├── lib/          # Pure logic: reducers, guards, layout, diff, markdown helpers
        └── types/        # Wire types for the ACP surface and panel payloads
```

### Frontend architecture

- **State** lives in one provider (`src/state/workbench.tsx`). The session
  slice — active session, per-session conversations, unread marks — is a
  reducer (`src/lib/workbench-sessions.ts`), so `busy` derives from
  `conversation.turn` instead of a parallel map and the stream handler can
  compare events against the active session atomically.
- **Contexts split by update frequency**: a streamed chunk re-renders the
  conversation pane only; a draft keystroke re-renders the composer only.
- **Stream events are batched per animation frame** (`src/lib/event-batch.ts`)
  and the transcript memoizes per item, so chunk rate never costs a full-tree
  render.
- **Dialogs are Radix Themes dialogs** (focus trap, `aria-modal`, focus return)
  and stay mounted while closed so focus can return to the trigger.
- **Styling has one order-of-precedence contract**: `index.css` declares
  `@layer theme, base, radix, components, utilities` and imports the Radix
  stylesheet into `radix`. Tailwind utilities therefore override Radix
  component styles without `!important`, and app surfaces come from `@theme`
  tokens (`bg-canvas`, `bg-surface`, `bg-panel`).
- **Long sessions are windowed**: the transcript mounts the newest 50 items and
  pulls older ones in on demand, keeping the reader's line in place.
- **Tests**: `npm run test:ui` covers pure logic in node and components in
  jsdom; `npm run test:e2e` drives the real UI against the Wails mock in
  `src/test/wails-mock.ts`.
- **Static gates**: `npm run lint` (ESLint, zero warnings) and
  `npm run format:check` (Prettier) run in CI and in `task lint`. `tsc` still
  runs as part of `npm run build`.

## Install

Released builds are bare binaries on the same GitHub release as the CLI
(`yaah-desktop-<goos>-<goarch>`), installed by the root installers, which
verify them against the release's `checksums.txt`:

```bash
curl -fsSL https://raw.githubusercontent.com/goatherdai/yaah/main/install.sh | sh
```

On macOS the installer also assembles `~/Applications/yaah.app`; on Windows
`install.ps1` adds a Start Menu entry. On Linux it installs a freedesktop
launcher and scalable icon under `${XDG_DATA_HOME:-~/.local/share}`. The Linux
build uses the `gtk3` tag (`webkit2gtk-4.1`). The desktop finds its engine as
`yaah` on `PATH`, so the CLI stays a prerequisite. DMG/NSIS/deb installers,
signing and an in-app updater are not built yet; re-run the installer to update.

## Build

The frontend must be built before any Go command: `main.go` embeds
`frontend/dist`, so `go build`, `go vet`, and `go test` all fail on a
clean checkout until the frontend is built (CI builds it first for the
same reason).

```bash
cd desktop/frontend && npm install && npm run build
cd .. && go build -tags gtk3 .    # Linux with webkit2gtk-4.1 (GTK3 backend)
```

Wails v3 defaults to the GTK4 backend (`webkitgtk-6.0`); `-tags gtk3`
selects the GTK3 backend for systems that only ship `webkit2gtk-4.1`.
macOS and Windows need no tags (native WebKit / WebView2).

## Tasks

`Taskfile.yml` wraps the common commands: `task generate:bindings`,
`task build:frontend`, `task build:go`, `task build:all`, `task test:go`,
`task test:ui`, `task lint:ui`, `task lint`, `task dev`, and `task run`. The
binding contract test in `main_test.go` keeps the generated bindings in sync
with `DesktopBridge`.

## Run

```bash
YAAH_BIN=/path/to/yaah go run -tags gtk3 .
```

`ResolveYaahBinary` finds the engine via `YAAH_BIN`, then `PATH`, then a
binary shipped beside the app.

## Configuration editor

Settings uses the engine's config loader and validation pipeline for saves.
The Permissions page supports `allow`, `allow_prefix`, `deny`, and `ask` rules;
`allow_prefix` is bash-only and requires a non-empty literal command prefix for
one simple command. Saves preserve comments, credentials, unknown fields, and
non-editable provider settings such as `max_inflight`.

## Provider credentials

Settings can save and delete API keys for providers whose `config.yaml` entry
uses exactly `api_key: ${ENV_VAR}`. Keys live in the macOS Keychain, Windows
Credential Manager, or the Linux Secret Service through
`github.com/zalando/go-keyring`; the standard library has no cross-platform
credential-vault API. The vault account is the environment variable name, so
providers that reference the same variable share one entry.

The bridge returns only provider names, variable names, and credential status
to React. Stored values are injected into each newly spawned ACP sidecar's
environment, replacing any inherited entry with the same name. They are not
written to `config.yaml`, set process-wide, returned by the bridge, or copied
into terminal processes. Saving or deleting a key waits for active prompts,
restarts running sidecars, and reloads the current frontend session. OAuth
providers continue to use `yaah login`; literal keys remain in `config.yaml`
and are read-only in Settings.

## Bindings note

Bindings under `frontend/bindings/` are generated by `wails3` (`task
generate:bindings`), with `-ts -names` so calls keep the
`Call.ByName("main.DesktopBridge.<Method>")` wire contract that
`src/test/wails-mock.ts` and `main_test.go` rely on. Regenerate after changing
`DesktopBridge` or its Go model structs (do not edit generated files).
`src/lib/desktop-bridge.ts` adapts the generated Go-derived types (wider
string enums, nullable fields) to the renderer's narrowed display contracts.

Generated files are excluded from ESLint and Prettier; `bindings/**` is
git-tracked so a clean checkout builds without the `wails3` CLI.

## System dependencies (Linux)

GTK3 backend: `webkit2gtk-4.1`, `gtk+-3.0`, `libsoup-3.0`,
`gio-unix-2.0` (pkg-config names). Default GTK4 backend: `gtk4`,
`webkitgtk-6.0` instead.
