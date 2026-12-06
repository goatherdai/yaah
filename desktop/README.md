# yaah desktop

The Wails v3 desktop shell (ADR-001, epic `yaah-gtka`). The shell embeds a
Vite + React + TypeScript + Tailwind frontend and drives the yaah engine
through per-workspace `yaah acp serve` sidecars managed by
`services.WorkspaceService`.

## Layout

```
desktop/
├── main.go              # Wails app: window, service binding, event sink
├── services/            # Sidecar lifecycle (stdlib-only, no Wails imports)
│   ├── workspace.go      # WorkspaceService: spawn, handshake, calls, stop
│   └── resolve.go        # yaah binary discovery (YAAH_BIN / PATH / beside app)
└── frontend/            # Vite + React + TS + Tailwind
    ├── bindings/         # Hand-written bridge bindings (see note below)
    └── src/
```

## Build

The frontend must be built before the Go build: `main.go` embeds
`frontend/dist`.

```bash
cd desktop/frontend && npm install && npm run build
cd .. && go build -tags gtk3 .    # Linux with webkit2gtk-4.1 (GTK3 backend)
```

Wails v3 defaults to the GTK4 backend (`webkitgtk-6.0`); `-tags gtk3`
selects the GTK3 backend for systems that only ship `webkit2gtk-4.1`.
macOS and Windows need no tags (native WebKit / WebView2).

## Run

```bash
YAAH_BIN=/path/to/yaah go run -tags gtk3 .
```

`ResolveYaahBinary` finds the engine via `YAAH_BIN`, then `PATH`, then a
binary shipped beside the app.

## Bindings note

`frontend/bindings/desktopbridge.ts` is hand-written against
`Call.ByName("main.DesktopBridge.<Method>")`. The `wails3` CLI's binding
generator would emit the same contract with typed event support; it is
blocked on this toolchain by its GTK4 (`webkitgtk-6.0`) build
requirement. Replace the hand-written module with generated bindings
when the CLI lands.

## System dependencies (Linux)

GTK3 backend: `webkit2gtk-4.1`, `gtk+-3.0`, `libsoup-3.0`,
`gio-unix-2.0` (pkg-config names). Default GTK4 backend: `gtk4`,
`webkitgtk-6.0` instead.
