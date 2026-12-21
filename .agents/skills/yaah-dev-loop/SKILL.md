---
name: yaah-dev-loop
description: Build, run, and iterate on yaah's ACP server (`yaah acp serve`) over stdio JSON-RPC. Use when developing yaah itself (internal/acp, cmd/yaah/acp_cmd.go, the agent loop, tools) and you want to exercise the change through a live ACP connection. yaah's MCP support is client-only; ACP is the agent-facing server surface.
version: 1.1.0
author: local
license: MIT
platforms: [windows, linux, macos]
prerequisites:
  commands: [go, powershell or bash]
  env_vars: [DEEPSEEK_API_KEY or another provider key yaah is configured to use]
metadata:
  hermes:
    tags: [yaah, acp, dev-loop, hot-reload, stdio, json-rpc, otel]
---

# yaah Dev Loop (ACP over stdio JSON-RPC)

The dev loop: **edit yaah source → `go build` → drive a fresh `yaah acp serve`
process over stdio JSON-RPC → inspect the `session/update` stream and the
durable trace**. The host agent does **not** restart — each drive spawns a new
yaah process, so the new binary is picked up automatically.

This is a port of Karpathy's [autoresearch](https://github.com/karpathy/autoresearch)
philosophy to ACP server development: one process to modify, one fixed restart
ritual, one comparable signal (the next `session/prompt` returns the new
behavior).

Protocol reference: `docs/acp.md` (method table, session lifecycle, client
setup). MCP support in yaah is client-only — `mcpServers` on `session/new`
and the `session/mcp` status extension are the client side and remain fully
supported; there is no MCP server mode to develop against.

---

## Prerequisites

| Requirement | Why |
|---|---|
| Go 1.26.3+ | `go.mod` requires Go 1.26.3 |
| `~/.yaah/config.yaml` with a working provider | needed for `session/prompt` to actually call an LLM |
| An ACP client or a stdio driver | Zed / a VS Code ACP extension, or the printf pipelines below |
| `git` | for diffing what you changed |

The dev loop needs no external OTel collector: judge behavior from the
`session/update` stream and the durable trace (`yaah goatherd-trace`), and
enable `observability.otel.enabled` only when you want span export.

---

## One-time setup (per machine)

### 1. Build yaah

```bash
go build -trimpath -ldflags '-s -w' -o yaah .
```

If you also `go install ./...`, keep the PATH copy in sync with the repo
build — a stale binary is the most common source of confusion (see
Troubleshooting). Simplest: always drive `./yaah` from the repo root.

### 2. Pick a driver

- An ACP client (Zed, VS Code ACP extension) configured to spawn
  `yaah acp serve`; or
- The stdio JSON-RPC pipelines below — no client setup needed.

---

## The loop (single iteration)

```bash
# 1. Edit source (anywhere under cmd/, internal/, main.go)
# 2. Rebuild
go build -o yaah .                                # ~3 s cold, <1 s warm

# 3. Drive a fresh process (Linux/macOS)
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":true,"writeTextFile":true}},"clientInfo":{"name":"devloop","version":"1"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  "{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"session/new\",\"params\":{\"cwd\":\"$PWD\",\"mcpServers\":[]}}" \
  | timeout 5 ./yaah acp serve 2>/dev/null
```

Every drive is a fresh process, so each iteration tests the new binary —
there is no long-lived server to swap. If you drive through an ACP client
that spawns the binary itself, end the session and start a new one after
each build. Kill orphaned processes from earlier iterations:
`pkill -f 'yaah acp serve'` (Linux/macOS) or
`Get-Process yaah | Stop-Process -Force` (Windows PowerShell).

### The drive sequence

1. `initialize` — `protocolVersion: 1`; the result's `agentInfo.version`
   confirms which binary answered.
2. `notifications/initialized`.
3. `session/new` — requires the client's absolute `cwd`; `mcpServers`
   declares client-side MCP servers (`[]` for none).
4. `session/prompt` — stays open until the turn ends and answers with a
   `stopReason`; tool approvals arrive as `session/request_permission`
   requests the driver must answer.
5. Read the `session/update` stream — agent message chunks, tool calls,
   compaction cards — plus the yaah extensions (`session/compact`,
   `session/steer`, `session/followup`, `session/mcp`).

Expected `initialize` result (abridged):

```json
{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"sessionCapabilities":{"list":{},"resume":{},"close":{},"delete":{}}},"agentInfo":{"name":"yaah","version":"..."},"authMethods":[{"id":"openai-api-key","name":"OpenAI API key"},{"id":"anthropic-api-key","name":"Anthropic API key"},{"id":"providers-config","name":"Provider config file"}]}}
```

### The autoresearch discipline

Karpathy's pattern: **agent edits, agent runs, agent judges, human reviews the
log.** Apply it here:

- Make **one** observable change per iteration.
- Confirm the swap via the `initialize` result's `agentInfo.version` — don't
  just trust `go build`.
- Judge behavior from the `session/update` stream and the durable trace
  (`yaah goatherd-trace show <session>`), not from the model's narrative.
- Use `session/prompt` for end-to-end checks, not micro-benchmarks.
- Do **not** trust the model. Middleware has been observed claiming to run
  when the trace shows it did not — always check the trace data, not the
  model's self-report.

---

## Comparison to autoresearch

| | autoresearch | yaah-dev-loop |
|---|---|---|
| What the agent edits | one Python file | any yaah `.go` file |
| Time budget per experiment | fixed 5 min wall clock | drive startup ≈ 1 s, `session/prompt` runs are unbounded |
| Primary metric | `val_bpb` (lower is better) | `agentInfo.version` change + `session/update` shape |
| Storage | results table, no DB | SQLite `state.db` + `trace.db` |
| Human review | wake up to a log | inspect the update stream and trace after each drive |
| Iteration rate | ~12/hour | ~60/hour (most of the time is LLM, not build) |

The **philosophy is identical**: minimize the cost of one experiment so you can
do many, and keep the experiment self-contained so results are comparable.

---

## Troubleshooting

### The drive returns nothing, or the process exits immediately

Check that every request line is valid newline-delimited JSON-RPC and that
`initialize` comes first. Run `yaah doctor` from the repo to surface config
problems. Confirm the binary is the one you just built: `./yaah version`
should report your checkout's commit hash.

### Stale binary on PATH

The binary on `PATH` may predate your checkout (an older `go install`
target). Either keep the repo build and the PATH copy in sync (copy after
every `go build`), or always drive `./yaah` from the repo root explicitly
(recommended — the whole point of this skill).

### Orphaned `yaah acp serve` processes

Previous drives can leave processes holding the SQLite DB. Verify only the
processes you expect are running:

```bash
pgrep -af 'yaah acp serve'                            # Linux/macOS
Get-Process yaah | Format-Table Id, StartTime         # Windows PowerShell
```

Kill the rest before the next drive.

### `session/prompt` returns `session init: ...`

The first prompt in a session is slow (5–10 s) because it builds the agent
session: loads config, opens the SQLite DB, discovers MCP servers (client
side), indexes skills. If it then errors, run `yaah doctor` from the repo to
surface config problems.

### A client hangs waiting for a response

JSON-RPC requires the response to echo the request `id` even when it is `0`.
The id lives in `internal/jsonrpc/message.go`: `Message.ID` is a
`json.RawMessage` echoed verbatim, so a numeric id (0 included) is non-empty
raw bytes and the `omitempty` tag cannot drop it. If a client still hangs,
check that the server (`internal/acp`, built on `internal/jsonrpc`) copies
`msg.ID` into the response verbatim rather than re-marshaling it. Rebuild
after any change there.

### Tests fail after edit but `go build` is clean

`go build` does not run tests. Run them:

```bash
go test ./...
```

CI parity is `gofmt -l . && go vet ./... && go run honnef.co/go/tools/cmd/staticcheck@latest ./... && go test -shuffle=on ./...`.

---

## Sanity script (run once after setup)

Save as `scripts/dev-loop-smoke.ps1` and run from the repo root:

```powershell
# Build, drive initialize over stdio, check the handshake, report
$ErrorActionPreference = 'Stop'
go build -o yaah.exe . | Out-Null
$init = '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":true,"writeTextFile":true}},"clientInfo":{"name":"smoke","version":"1"}}}'
$output = $init | & .\yaah.exe acp serve 2>$null
if ($output -match '"protocolVersion"') {
    Write-Host "[ok] ACP initialize handshake works" -ForegroundColor Green
} else {
    Write-Host "[FAIL] initialize response missing protocolVersion" -ForegroundColor Red
}
```

If green, the dev loop is ready.
