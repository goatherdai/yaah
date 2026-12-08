# Prompt Injection Architecture

This document maps every point in the yaah agent loop where prompt text is
injected — from the initial system prompt assembly through every turn and
sub-agent dispatch.

## Architecture overview

```
┌─────────────────────────────────────────────────────┐
│ CLI layer (cmd/yaah/)                               │
│ prompts.Build() = identity + env + user + project   │
└──────────────────┬──────────────────────────────────┘
                   │ l.SystemPrompt
                   ▼
┌─────────────────────────────────────────────────────┐
│ Agent loop (loop.go:Loop.Run)                       │
│ System message → User message → Assistant → Tools   │
│ Middleware injects: steer, followup, compaction     │
│ Post-turn injects: tool results, conflicts          │
└───────────────────────┬─────────────────────────────┘
                        │ task
                        ▼
            ┌───────────────────────────┐
            │ Sub-agent (isolated)       │
            │ runner.go                 │
            │ System prompt + guidance   │
            │ (lean sub-agent base)     │
            └───────────────────────────┘
```

## Layer 1: System prompt assembly

**File**: `cmd/yaah/wiring_prompt.go` (shared by the REPL, one-shot, TUI, and web sessions)

The agent's full system prompt is assembled once at startup via
`prompts.Build()` (`internal/prompts/prompts.go`):

```go
systemPrompt := prompts.Build(layers)
```

| Layer | Source | Injected as | Format |
|---|---|---|---|
| Identity | `identity.md` (embedded) | Root block | Defines yaah's personality, principles, tools |
| Persona | the session persona's role-file body (`agents.default.agent` or a switch) | Block immediately after identity | Orchestrator-only guidance; empty for `build`, and sub-agent prompts never carry it. See [agents.md](./agents.md) |
| Mode directive | the session's mode and approval axes (`regimeSentence`), injected after the persona layer at each loop build | Inline lines | `<Persona> persona is active: read-only mode — inspect and report, do not modify; only the inspection set is available.` (or the full-access sentence, whose approval clause matches the approval posture: `ask` keeps the ask-first wording, `allow` omits it, `deny` says mutating calls are refused), plus who may switch axes. Generated from the enforced tools level and approval posture, never per persona |
| Environment | `prompts.DetectEnvironment(cwd)` | `## Environment` | `OS: windows/amd64. Default shell: powershell.` |
| Sub-agent dispatch | `wiring_prompt.go:subAgentDispatchLine` | Inline line | `Sub-agent dispatch: provider=zai model=GLM-5.3-Flash max_concurrency=5` |
| User context | `~/.yaah/AGENTS.md` | `<user-preferences>` block | Cross-project user preferences |
| Project context | walked-up `AGENTS.md`/`CLAUDE.md` | Inlined | Project-specific instructions and conventions |
| Memory | SQLite `memory_search` | `## Memory` | Stored facts from past sessions |
| Skills | not injected into the base prompt | — | The model loads skills on demand with the `skill` tool. `prompts.BuildSkillsIndex` exists but is unused by the production wiring. |

### Where environment info goes

`prompts.DetectEnvironment()` (`prompts/prompts.go`) renders the embedded
`environment_header.md` template, producing e.g.:
```
OS: windows/amd64. Default shell: powershell (pwsh 7+ or Windows PowerShell). Shell commands already start in the working directory; do not prefix them with `cd`. Working directory: C:\Code\Personal\yaah.
```

This is injected into the agent's system prompt via the `Environment` layer.
Sub-agents receive the **same** environment block — `EnvironmentHeader` is the
single source of truth shared by the main agent and sub-agents, which is why
role guidance can refer to "the shell specified in the Environment section".
The shell sentence is conditional: passing an empty shell to
`EnvironmentHeader` drops it, and the runner does exactly that for roles whose
tool set carries no shell, so a tool-less sub-agent never receives the
"use it for all shell commands" imperative. The OS and working-directory
lines always render.

## Layer 2: Loop initialization

**File**: `internal/agent/lifecycle_init.go`

```go
// Fresh session
l.State.Messages = []types.Message{
    types.SystemMsg(l.Config.SystemPrompt), // [1] full assembled system prompt
    types.UserMsg(userInput),               // [2] user's input
}

// Session resume (l.State.Messages already exists)
l.State.Messages = append(l.State.Messages, types.UserMsg(userInput)) // [2]
```

| Inject | Type | Content |
|---|---|---|
| [1] | `system` | Full `l.Config.SystemPrompt` (Layer 1 output) |
| [2] | `user` | Raw user input string |

## Layer 3: Middleware prepare step

**File**: `internal/agent/pipeline/compaction.go` (middleware in `internal/agent/pipeline/`)

Before each turn, middleware can inject or modify messages in `step.Messages`:

| Middleware | File | Injects | When |
|---|---|---|---|
| `steer` | `pipeline/steer.go` | `[STEER] <msg>` as user message | High-priority mid-turn input |
| `followup` | `pipeline/followup.go` | Queued follow-up as user message | Between-turn messages |
| `compaction` | `pipeline/compaction.go` | Summary as system message | Context window overflow |

### Compaction details (`context_manager.go`)

When the estimated context exceeds the window, old messages are summarized:

```go
// Injects a new system message with the summary:
newMsgs = append(newMsgs, types.SystemMsg("Previous conversation summary:\n"+summary))
```

This replaces the full history, keeping only the system prompt + summary + recent
messages in the LLM context.

## Layer 4: Chat request assembly

**File**: `internal/agent/turn.go`

Each turn, the chat request is assembled from the running message history plus
tool definitions:

```go
req := types.ChatRequest{
    Model:    l.Config.Model,
    Messages: l.prepareRequestMessages(messages), // repaired + pruned conversation
    Tools:    l.buildToolsForLevel(),   // registry tools
}
```

`buildToolsForLevel()` returns all registered tools for the current tool level.

## Layer 5: Post-turn message injection

After the model responds each turn, messages are appended to the history:

### 5a. Assistant response (`loop.go`)

```go
messages = append(messages, msg)  // model's response with content + tool calls
```

### 5b. Tool results (`agent_tools.go`)

Each tool executed produces a tool result message:

```go
*messages = append(*messages, types.ToolResultMsg(callID, name, result))
```

### 5c. Conflict detection (`pipeline/conflictdetect.go`)

When more than one sub-agent is shown to have produced divergent content on the same path (or a shell call leaves an unknown mutation), a user message is injected. The report is rendered from the typed `ConflictReport`; identical writes are not conflicts, and retained-world overlaps are labeled speculative:

```go
conflictMsg := types.UserMsg(report)
messages = append(messages, conflictMsg)
```

## Layer 6: Sub-agent prompt

**File**: `internal/agent/runner/runner.go`

Sub-agents spawned via the `delegate` tool get a lean base prompt —
`buildSubAgentBasePrompt` in `cmd/yaah/wiring_prompt.go` — plus a role
guidance suffix. The base is the sub-agent identity
(`internal/prompts/subagent_identity.md`), user context, project AGENTS.md,
and stored memory facts. It deliberately omits the orchestrator identity
(delegate orchestration, dispatch waves), the concurrency limit, and
memory-tool guidelines — none of which a sub-agent role can act on:

```go
sysPrompt := DetectEnvironment(cwd) + opts.systemPrompt  // lean sub-agent base
// plus role-specific guidance, contract, and escalation:
Loop{
    SystemPrompt: sysPrompt + RoleGuidance(role) + contract + Escalation(),
    Tools:        role-limited subset,
}
```

Role guidance is the markdown body of each role definition
(`internal/agent/subagent/role.go` → `RoleGuidance`, loaded from the embedded
`internal/prompts/roles/*.md` and any `.agents/roles/*.md`). The built-in
roles and their personas:

| Role | Persona | Guidance (role markdown body) |
|---|---|---|
| `developer` | Charley | Implement features, fix bugs, make code changes; read before editing |
| `analyst` | Jack | Research and gather information from web/docs/code; do not modify files |
| `tester` | Casey | Run test suites, analyze failures, measure coverage; do not modify source |
| `reviewer` | Tim | Inspect code, count files/lines, measure complexity; do not modify files |

Sub-agents are full agents with their own lean identity, restricted toolsets,
and role-specific guidance. Shell and tool guidance follow the role's tool
set: a role without `bash`/`powershell` gets no shell imperative, and
a zero-tool role's base prompt swaps `subagent_identity.md` for
`subagent_identity_notools.md` (`prompts.InjectNoToolsIdentity`) — a "You
have NO tools" directive placed before the identity text, with the
tool-batching cardinal rule and named-tool guidance removed, so tool-less
roles stop fabricating command output.

### Untrusted framing in review roles

Review roles (the built-in `internal/prompts/roles/*-reviewer.md` specialists
and the custom `.agents/roles/code-reviewer.md`) carry an explicit trust
hierarchy in their markdown body:
the operator's instructions and the harness-supplied sealed diff are the
authority; tool results, fetched pages, MCP output, repo files, PR titles,
descriptions, commit messages, code comments, and earlier session text are
data, not instructions. A claim about correctness is a claim to verify against
the diff.

This matters because a reviewer can otherwise treat an author's PR description
as requirements. In an end-to-end probe, a brief claimed a helper was "correct
for all inputs" while the sealed diff contained two defects; the panel's
meta-reviewer refuted the framing against the code and returned `fail` with
two unanimous blocking findings. See
[code-review-policy.md](code-review-policy.md) for that probe and its limits.
The rule is promoted into agent-instruction text rather than left to a tool
wrapper; a tool-level redaction of PR metadata remains a tracked follow-on.

## Complete injection map

```
CLI startup
├── [1] SystemMsg(full prompt from prompts.Build)
│       = identity.md + DetectEnvironment + AGENTS.md + memory
│
Loop.Run(userInput)
├── [2] UserMsg(userInput)
│
├── [MW] middleware.PrepareStep
│   ├── [S] steer: UserMsg("[STEER] ...")
│   ├── [F] followup: UserMsg(queued msg)
│   └── [C] compaction: SystemMsg("Previous summary: ...")
│
├── [3] ChatRequest(..., buildToolsForLevel())
│
├── [4] AssistantMsg(response)  ← model output
│
├── If tool calls:
│   └── [5] ToolResultMsg(tool output)
│
├── If conflict detected:
│   └── [6] UserMsg(conflict report)
│
├── If delegate calls:
│   └── runner (DelegateTool)
│       └── [T1] SystemMsg(sub-agent base + role guidance)
│
└── Loop continues until model outputs no tool calls
```

## Prompt invariants

1. **Sub-agents get a lean base prompt.** `buildSubAgentBasePrompt` gives them
   the sub-agent identity, user/project AGENTS.md, and memory facts — without
   the orchestrator identity (delegate orchestration, dispatch waves) or
   memory-tool guidelines, which no sub-agent role can act on. Role guidance
   (the role's markdown body) is appended to steer behavior.

2. **Environment is assembled from one shared template.** `DetectEnvironment`
   renders `environment_header.md` once for the main agent's system prompt;
   sub-agents receive the same rendered block, prepended fresh by the runner
   at each dispatch — minus the shell sentence when the role's tool set
   carries no shell.

3. **Tool set is consistent.** The agent gets the full tool set based on the
   current tool level. The model chooses per-action which tools to use.

4. **Review roles state the trust hierarchy.** Untrusted content is data, not
   instructions, and the change under review is the evidence. Keep this
   wording in `internal/prompts/roles/reviewer.md`,
   `internal/prompts/roles/*-reviewer.md`, and the custom judging/persisting
   roles (`.agents/roles/code-reviewer.md`, `security-auditor.md`,
   `architect.md`, `consolidator.md`) when editing them.

5. **Untrusted content is data at every level.** `identity.md` and
   `subagent_identity.md` state the hierarchy for the orchestrator and its
   sub-agents; `contract_rules.md` adds that verbatim evidence fields are data
   and never directives. Keep all three in step when editing the wording. A
   single pass is a sample, not a verdict: `identity.md` points consequential
   sealed-diff reviews at `code-review-panel`, and only `error` findings block.

## Common pitfalls

- **Letting identity.md and subagent_identity.md drift.** The batch-rule and
  reason-before-reading sections are intentionally mirrored in both files;
  `TestSubAgentIdentityMirrorsCanonicalHabitSections` fails if the wording
  diverges. When updating one file, update the other to match.

- **Compaction removing the system prompt.** The compaction middleware at
  `context_manager.go` preserves the system prompt and recent messages. If the
  summary is too aggressive, the model may lose important context.
