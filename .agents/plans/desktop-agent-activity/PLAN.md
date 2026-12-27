---
name: desktop-agent-activity
description: Add the TUI-style one-line agent activity display to the desktop app.
status: completed
---

Derive activity from the existing per-session ACP conversation state and stream events, with no parallel event channel. Add a small activity projection for thinking/reasoning, responding, tools, compaction, approval, and elicitation; render one reserved line between the transcript and composer; and cover transitions with frontend tests. Verify with the desktop frontend test, typecheck, and lint gates.
