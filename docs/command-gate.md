# Shell command gate

The command gate shared by `bash`, command-running `background_process`, and
`watch`/`wait_for` command predicates
actions classifies the command that would actually execute. It combines the
existing structural shell classifier with a Bash AST walk from
`mvdan.cc/sh/v3` (BSD-3-Clause). It is a best-effort guard, not a sandbox or a
replacement for workspace containment.

## Three verdicts

| Assessment | Meaning | Enforcement |
|---|---|---|
| `Allow` | The literal syntax is confident and no deny rule matched. | The ordinary tool danger classification and `approval` posture still apply. For `bash`, those remain dangerous-call rules; `Allow` here does not mean “pre-approved”. |
| `Deny` | A deny-list match or a certain structural rule fired. | The tool refuses the call even under `approval: allow`, and even if a human approved an ask. Existing authorization denies remain terminal earlier in dispatch. |
| `Ask` | Parsing or runtime meaning is uncertain, an interpreter is opaque, a power-shaped argument may execute, or a recursion/step cap was reached. | Under `approval: ask`/`deny` (or a rules `ask`) authorization asks a human. Explicit `approval: allow` is the operator's consent for `bash`, so ordinary uncertain bash commands pass without a prompt while still requiring an exact-call grant at execution; direct or sub-agent execution outside that policy fails closed. `background_process`, `watch`/`wait_for`, and `allow_prefix` policy rules retain the human-only ask. |

The AST walk covers nested simple commands and literal wrapper forms including
`eval`, shell `-c`, `env -S`, `flock -c`, `sudo`, `timeout`, `xargs`, and
`find -exec`. Non-literal expansions, opaque interpreters, script sources, and
parse failures degrade to `Ask`; they never silently become `Allow`. Certain
legacy structural refusals keep their existing behavior.

A legacy raw-fallback refusal is dropped only when the AST is confident and
match-free **and** every literal call positively reclassifies as data-only under
the existing read-only or redacted-message rules. Raw fallback handles non-power
patterns: certain argument-carried patterns remain `Deny`, while an
unclassifiable scan becomes `Ask` rather than a parser-limitation hard block.
Every certain deny is evaluated before any ask, so ambiguity in an early command
cannot hide a destructive command later in the line.

Power-shaped arguments (`shutdown`, `reboot`, and `halt`) use one assessment
across direct, grouped, and wrapper-recursed commands. Known data-only
invocations keep their prose exemption: existing read-only classifiers,
redacted message arguments, known Git subcommands, safe literal sed scripts,
and the explicit data verbs `bleat`, `bd`, `go`, `less`, `more`, `curl`, `sort`,
`tree`, and `date`. Git forms that can select a remote helper, transport
program, strategy, or explicit command—such as `fetch ext::…`, `bisect run`,
`submodule foreach`, `rebase --exec`, `merge -s`, and `grep -O<pager>`—do not inherit that
exemption; their power-shaped arguments ask. Safe literal sed scripts are
parsed with option values consumed in the same pass, so `-l 0` cannot hide the
real script.
Unknown argument-executing forms such as `ssh buildhost shutdown`,
`docker exec c1 reboot`, and wrapped variants produce a human-only `Ask`, not a
silent allow. Grouping therefore cannot turn `(ssh buildhost 'rm -rf /')`,
`{ docker exec c1 rm -rf /; }`, or a remote `shutdown` into an allow.

`background_process restart` resolves the stored command through
`process.Manager.Get` and classifies that command before stopping the original
process. Classifying only the restart argument would inspect the process id,
not the program that would run. Every restart ask is human-only, including one
whose stored command is clean, because the raw id does not identify what will
run. Its approval display adds the immutable stored command as
`stored_command`; any exact-call grant still covers the original raw restart
arguments.

PowerShell retains its existing structural scan. The Bash AST and its
uncertainty-to-ask floor are not used to guess PowerShell semantics.

## Wake command predicates

`watch` and `wait_for` classify the parsed `command:` target, not the raw
`on` string. A `wait_for` handle is decoded before classification, so a
handle-only resume cannot hide the command it names. The command target is
also the permission-rule resource; non-command predicates retain name-only
matching.

Every evaluation re-runs `assessShellCommand` immediately before workspace
execution. A certain `Deny` is terminal even under `approval: allow` or with
a grant. An uncertain command requires the exact raw `wait_for` call's grant
on every poll. A persistent `watch` cannot use the arming call's context after
the turn ends, so an approved uncertain command instead stores a SHA-256
digest bound to that exact command in `session_watches.command_approval`.
The poller and rehydrated poller carry that digest; a different command or a
legacy row without it is refused. Safe `Allow` predicates need no proof and
continue to work unchanged. Cancelling or replacing a watch requires a fresh
approval; expiry bounds the durable grant. This approval does not reevaluate
interactive permission-rule edits at poll time, so operators should cancel
long-lived watches when tightening policy.

## Exact, human-only approval

An uncertain command under `approval: ask`/`deny` (or a rules `ask`), every
`background_process restart` ask, and uncertain `watch`/`wait_for` command
asks are marked **human-only**. Explicit
`approval: allow` bypasses this ask for `bash`, matching its long-standing
meaning as consent for shell commands; a certain `Deny` still blocks at the
tool boundary. For an uncertain command that does ask, exact approval has four
consequences:

1. A persisted saved allow is not consulted.
2. ACP does not auto-approve from session `allow_always` memory. It offers
   allow-once/reject-once only; an unoffered always answer is downgraded to a
   one-call answer and is neither remembered nor persisted. A remembered
   denial remains effective.
3. The approval surface receives the full raw argument payload, not the
   ordinary 120-character abbreviation, so the consent text cannot hide a
   suffix that the grant would cover. Every restart ask, including one with a
   clean stored command, instead receives a display-only payload containing
   the original action/id plus the stored command; it is not a substitute for
   the raw grant identity.
4. Dispatch requires evidence for the exact provider call id, tool name, and
   original raw argument payload. The grant is consumed with that batch.
   Changing the arguments after approval, reusing the grant in another turn,
   or executing directly without it refuses the call. An empty provider id is
   normalized to the same dispatch fallback id used by tool execution.

A clean restart remains `Allow` at the command-assessment layer and does not
gain a new ask or exact-grant floor under `approval: allow`. If the ordinary
danger posture asks, however, the restart is still human-only and shows the
stored command. A certain `Deny` is also marked human-only for saved/auto-allow
purposes, but it does not become a new authorization-layer deny: the existing
posture and the tool's own terminal refusal remain the two enforcement layers.

Sub-agent loops have no attached approval prompt. Their asks remain refused at
dispatch; an inherited context value is not a substitute for a prompt.

## Strict `allow_prefix` configuration

The existing ordered `permissions` ruleset accepts a bash-only resource effect
named `allow_prefix`:

```yaml
agents:
  default:
    permissions:
      bash:
        "*": deny
        "git status": allow_prefix
        "git diff*": allow_prefix
        "'git' 'log'": allow_prefix
```

The catch-all comes first because rules remain **last-match-wins**. A strict
prefix match returns an ordinary `allow`; it does not pre-approve a dangerous
call, override the mode floor, or clear a command-gate `Ask`.

Prefix matching has deliberately asymmetric semantics:

- The complete call must be exactly one literal simple command. An unqualified
  command prefix matches the call verb's basename, so `git` also matches
  `/usr/bin/git`. A prefix containing a slash pins the complete command path:
  `/usr/bin/git` does not match a PATH-resolved `git`. Remaining literal flags
  and arguments are not prefix-matched.
- Chains, pipelines, redirections, background or negated statements, prefix
  assignments, substitutions, compound commands, interpreters, and known
  wrappers are rejected rather than inheriting an allow. A preceding catch-all
  deny therefore still applies to `git status; rm -rf /`.
- Prefix resources are parsed as shell words, not `strings.Fields`: quoted
  words and escaped spaces keep their meaning. The primitive chooses the
  longest match when given several prefixes; configuration rules themselves
  retain source-order, last-match-wins behavior.
- One unescaped trailing `*` is accepted as a compatibility marker and removed.
  It is **not** a partial-word glob: `git stat*` means the exact prefix
  `git stat`, not `git status`. Other glob syntax has no special meaning.
- Existing `allow` resources remain raw-string globs and are unchanged.
  `allow_prefix` requires a non-empty resource and is valid only for `bash`;
  bare `bash: allow_prefix` and use on another tool fail config/role parsing.

`background_process` start/restart does not use this permission effect: the
leaf ruleset cannot resolve the process manager's stored restart command.
Their independent command assessment still applies, with exact-grant
enforcement for uncertain commands.

## Limits

- Runtime-built words and opaque non-shell interpreters require a human
  decision; the gate does not claim to prove what they will execute.
- Wrapper recursion and AST walk steps are capped. Hitting a cap produces
  `Ask`.
- Script files and non-shell interpreter bodies are outside the Bash AST.
- The legacy here-document scanner residual remains: prose in a here-document
  can still be scanned by the structural compatibility path.
- PowerShell has no equivalent AST uncertainty assessment in this change.
- A pattern gate cannot replace containment, least-privilege workspaces, or
  careful review of approved commands.
