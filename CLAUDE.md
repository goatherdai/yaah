# Project Instructions for AI Agents

This project keeps a single canonical instruction file for AI coding
assistants: [AGENTS.md](./AGENTS.md). Read that first — it contains the repo
layout, build and test commands, style conventions, and the engine-view
architecture notes.

CLAUDE.md exists only so tools that auto-load `CLAUDE.md` find their way to
AGENTS.md.

Issue tracking uses **bleat** (`.issues/`, git-native — no server, no
database): see the bleat section in AGENTS.md and
`.agents/skills/bleat/SKILL.md`. The former bd/beads tracker was migrated
losslessly and removed on 2026-12-06; do not run `bd` in this repo.