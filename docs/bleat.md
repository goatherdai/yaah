# bleat — git-native issue tracking

yaah tracks its own work with **[bleat](https://github.com/goatherdai/bleat)**,
a git-native issue tracker: issues are git-tracked files under `.issues/`,
one deterministic JSON file per issue. No server, no database — every derived
value (blocked, ready, counts, the reverse dependency index) is computed at
read time. Issues ride with the repository: they branch, diff, review, and
merge like any other tracked file.

The dogfood cutover landed on 2026-12-06 (PR
[#691](https://github.com/goatherdai/yaah/pull/691)): all 676 issues were
migrated losslessly from the former beads/Dolt tracker, the `.beads/` store
was torn down, and the shipped workflows and agent instructions now drive
`bleat`. **Do not run `bd` in this repo.**

## Why git-native

The former tracker (beads) kept issues in an embedded Dolt database behind a
local server: state that could not ride a PR, needed lifecycle care
(`dolt-server-lifecycle` was a core skill), and synced through a separate
remote. bleat removes all of that:

- **Issues ride PRs.** A claim, a comment trail, a close reason — all visible
  in the diff a reviewer already reads.
- **No runtime.** No server process, no socket, no database files; the CLI
  reads and writes plain files.
- **Small merges.** File-per-issue keeps cross-machine conflicts rare and
  local; normal `git pull --rebase` resolves races.
- **Derived state is honest.** Blocked/ready/counts are computed from the
  dependency edges on every read — nothing to get stale.

## Store layout

```
.issues/
  <id>.json        # one file per issue (e.g. yaah-xex7.json), git-tracked
  config.json      # store config (prefix, track_memories)
  .gitignore       # ignores memories/ by default
  memories/        # bleat remember/recall — LOCAL ONLY, gitignored
```

Memories keep the same sensitivity policy the old tracker had: they are
local to a developer's working copy and never committed unless
`track_memories` is explicitly configured.

## Quick reference

```bash
bleat ready --json          # available work (open, unblocked)
bleat show <id> --json      # full issue incl. comments
bleat list --json           # all non-closed; --status/--label/--title filters
bleat create "Title" -d "description" --json
bleat update <id> --claim --json   # atomic claim: assignee + in_progress
bleat close <id> --reason "..." --json
bleat comment <id> "text" --json
bleat dep add <id> <target> --type blocks --json
bleat search "query" --json
bleat stats --json
bleat doctor --json         # store integrity check
bleat sync --push --json    # git push/pull the store (also --pull / --all, --remote, --dry-run)
bleat prime                 # workflow context block for agents
```

The working loop: `ready` → `update --claim` → do the work, `comment` for a
durable trail → `close --reason`. File new issues for follow-ups instead of
leaving silent TODOs. bleat commits `.issues/` once per mutation (topic
`bleat: <verb> <id>`); propagate with `bleat sync --push|--pull|--all`
(non-fast-forward → fetch/rebase/retry). A store outside a git worktree
stays file-only. Conservative git policy still applies: do not push unless
asked.

Exit codes: `0` success · `1` general error · `2` usage/flag error ·
`3` not initialized. `--json` affects success output only; errors go to
stderr. The full JSON contract (alphabetical keys, RFC3339 UTC timestamps,
always-present derived fields, `blocks`-only readiness gating) is
[`docs/API.md`](https://github.com/goatherdai/bleat/blob/main/docs/API.md)
in the bleat repo.

## How yaah uses it

- **Skill**: `.agents/skills/bleat/SKILL.md` carries the full agent contract
  (verbs, JSON schema, exit codes, rules). Load it when tracking work.
- **Instructions**: `AGENTS.md` has the issue-tracking section; the
  `project-manager` role's permissions allow `bleat` commands only.
- **Workflows**: [workflows.md](workflows.md) — `dev-issue` and
  `pr-from-issue` resolve issue text with `bleat show <id> --json` (or read
  `.issues/<id>.json` directly) and close with `bleat close`.
- **GitHub mirror**: `bleat github push` is an optional one-way sync to
  GitHub issues, previewable with `--dry-run`. yaah does not mirror its
  store by default; the git-tracked `.issues/` files are the source of truth.

## Migrating from beads

Migration is ONE-TIME and input-only: `bleat import <bd-export.jsonl>`, fed
from a full `bd export --all` — never the lossy passive export. IDs are
preserved verbatim; comments, dependencies, and timestamps survive; unknown
fields are preserved in storage. The protocol and its verification gates are
[`docs/MIGRATION.md`](https://github.com/goatherdai/bleat/blob/main/docs/MIGRATION.md).

yaah's own migration was verified before cutover: exact stats parity
(676 issues / 301 closed / 369 open / 6 in progress / 13 blocked / 356 ready),
zero ready-set differences, zero field-parity diffs under normalization, a
byte-identical re-import → export round trip, and comment trails intact on
spot checks. The embedded Dolt store was backed up locally before removal.

bleat is a distinct product, not a beads clone: it has its own command
surface and JSON contract and does not aim for beads interoperability. The
two can coexist in different repos — check which tracker a repo uses
(`ls .issues .beads`) before tracking work.