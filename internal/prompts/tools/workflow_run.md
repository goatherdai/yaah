Run a workflow document and return its report.

`spec` is the path to the document (`.yaml` or `.json`), or a bare name resolved against the session's search directories: the workspace's `./workflows` and each existing `<ancestor>/workflows` up to and including the nearest git repository root, then `~/.yaah/workflows`. `--workflow-dir` is a CLI flag; this tool has no equivalent input, so it cannot prepend directories. `params` are optional `key=value` bindings for the document's declared parameters. The document is validated exactly as `yaah workflow validate` validates it, and a document with error-severity findings is refused with its diagnostics before anything dispatches. `strict` promotes warnings to refusal. Only a passing document reaches the scheduler, so a refusal result is a validation answer, not a run.

The report carries the run id, the final status and reason, every recorded output binding, the artifacts written and any door-side warnings — the same report the command prints. A run that stopped at the door reports the scheduler's own verdict rather than a bare error.

`background: true` starts the document as a job in the session's background
job registry and returns immediately with that job's `job_id` and a `label`,
instead of holding this call until the run finishes. Use it for a run long
enough that you would otherwise have to drive it through
`background_process` plus a watch: the run proceeds on its own, and the tool
call you are waiting on is not the run.

What can still be refused, and when: a `spec` that cannot be resolved is
refused by the `background` call itself, so no handle is minted for it. A
document that resolves but fails validation does get a job — and that job's
terminal record is the validation report, with nothing dispatched, so the
diagnostics reach you through the ordinary completion rather than being lost
behind a handle.

The run's report arrives as a background-job completion carrying the run's
output; read it in full — or poll it, or stop it — with `subagent_jobs`, whose
`role` for these jobs is `workflow`. `wait` on that `job_id` is the way to
block for the result deliberately.

One workflow run executes per process at a time, and a background run holds
that slot until it ends, so a second `workflow_run` (background or not) is
refused while one is in flight. Finish, wait on, or cancel the running job
before starting another.

This runs the document; it does not author one. Workflow specs are files in the workspace, so a document that does not exist yet is a write, not a run.
