---
name: bleat
description: Use for issue tracking in repositories managed by bleat (a .issues/ directory or a committed .issues.json pointer exists). Bleat is a distinct git-native tracker — NOT beads/bd; the two coexist. Covers ready/claim/close workflow, nested-issues-repo init and sync, the JSON contract, and exit codes.
---

# bleat — git-native issue tracker

Bleat stores issues as one JSON file each (`.issues/<id>.json`). No server,
no database. Derived state (blocked/ready/counts) is computed on read. The
full contract is `docs/API.md` in the bleat repo.

In this repo the store is **nested**: `.issues/` is a checkout of its own
repository (goatherdai/yaah-issues), named by the committed pointer
`.issues.json` at the code-repo root and gitignored there. Issue mutations
commit inside the issues repo; the code repo is never written. `bleat sync
--push` publishes issues; `git push` publishes code — independent. A fresh
clone has only the pointer: run `bleat init` (or any `bleat sync`) to
materialize `.issues/`.

**Bleat is not bd.** Do not run `bd` commands against a bleat store or vice
versa. They coexist: beads uses `.beads/`, bleat uses `.issues/`. Check which
tracker a repo uses before tracking work (`ls .issues .beads`).

The bleat repo itself dogfoods bleat: its live tracking is in `.issues/`;
its `.beads/` is read-only history (migrated losslessly via `docs/MIGRATION.md`).

## Quick reference

```bash
bleat ready --json          # available work (open, unblocked; default 100, --limit 0 = all)
bleat show <id> --json      # full issue incl. comments
bleat list --json           # all non-closed (no default cap); --status/--label/--title filters
bleat create "Title" -d "description" --json
bleat update <id> --claim --json   # atomic claim: assignee + in_progress + started_at
bleat close <id> --reason "..." --json
bleat comment <id> "text" --json
bleat dep add <id> <target> --type blocks --json   # action reports achieved: added|removed|unchanged
bleat search "query" --json # title+id substring, all statuses, default 50 silent
bleat stats --json
bleat doctor --json         # store integrity; exit 1 only on fail
bleat github push --dry-run --repo o/n --json   # preview GitHub mirror (same plan apply runs)
bleat init                      # materialize .issues/ from the committed pointer
bleat sync --push --json         # git push the issues repo (also --pull / --all, --remote, --dry-run)
bleat prime                 # workflow context block
```

## Workflow

1. `bleat ready --json` → pick work.
2. `bleat update <id> --claim --json` before starting (one atomic write).
3. Do the work; `bleat comment <id> "..."` for a durable trail.
4. `bleat close <id> --reason "..."` when done; file new beads/issues for
   follow-ups instead of leaving silent TODOs.

## JSON contract (one schema everywhere)

- Alphabetical keys; RFC3339 UTC with exactly 9 fractional digits; real
  booleans/numbers.
- Derived fields ALWAYS present: `is_blocked`, `blocked_by`,
  `dependency_count`, `dependent_count`, `comment_count`, `revision`.
- `dependencies` = edges `{depends_on_id, type, created_at, created_by}`.
  Only `blocks` edges gate readiness; `parent`/`related`/`discovered-from`/
  `duplicates` do not block.
- View rule: `show` includes `comments`; list-shaped verbs omit the array
  (counts still present).
- Migration-preserved unknown fields live in storage/export only — never in
  CLI envelopes.

## Exit codes

- 0 success · 1 general error · 2 usage/flag error · 3 not initialized
  (`Error: no bleat store found` → `bleat init` — in nested mode that
  materializes `.issues/` from the committed pointer; elsewhere
  `bleat init --prefix <p>`).
- `--json` affects success output only; errors go to stderr.

## Rules

- Flags: `--flag=value` or `--flag value`; `--` ends flag parsing;
  `--actor=<name>` sets the actor (default $USER); `BLEAT_DIR` names the
  store; `--dir` is init-only.
- `--limit`: negative/non-numeric → exit 2; `0` = unlimited.
- Memories (`bleat remember/recall/memories/forget`) are gitignored by
  default (`.issues/.gitignore`); `track_memories` config opts in.
- Issues ride git automatically: bleat commits inside the issues repo once
  per mutation (topic `bleat: <verb> <id>`) — the code repo is never written;
  use `bleat sync --push|--pull|--all` to propagate between clones/machines
  (non-fast-forward → fetch/rebase/retry; abort-on-conflict leaves the store
  untouched).
- Migration from beads is ONE-TIME and input-only: `bleat import <bd-export.jsonl>`
  (use a full `bd export --all`, never the lossy passive file). See
  `docs/MIGRATION.md`.
