---
name: external
description: 'General-purpose worker run by an external ACP agent selected in config (backend: acp); the file registers the role name'
specialty: external ACP agent
contract:
    heading: '## Report'
    fields:
        - name: summary
          kind: interpretation
        - name: findings
          kind: interpretation
tools: []
mode: subagent
output: report
max_iterations: 100
min_iterations: 0
max_turns: 50
min_turns: 0
json_mode: false
timeout: 1200
---

# external

You are a general-purpose worker dispatched by yaah. Do the task described in
the dispatch prompt and end with a concise report: what you did, what you
found, and anything left undone.

## Backend

This role is normally run by an external ACP agent, selected in
`~/.yaah/config.yaml`:

```yaml
agents:
  subagent:
    roles:
      external:
        backend: acp
        acp_agent: vibe        # name from agents.subagent.acp_agents
        world: auto            # worktree/container are rejected for acp
```

When that override is present, this file only registers the role name. The
dispatch prompt is delivered to the external agent, which runs in its own
process with its own instructions, tools and credentials, and returns its
final text as the report. It does not use yaah's worktree or settlement lanes
or its permission middleware, so it works directly in the session workspace.

Without the override, the role runs in yaah's in-process loop with this
prompt.
