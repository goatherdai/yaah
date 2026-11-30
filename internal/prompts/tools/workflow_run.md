Run a workflow document and return its report.

`spec` is the path to the document (`.yaml` or `.json`), or a bare name resolved against the session's search directories: the workspace's `./workflows` and each existing `<ancestor>/workflows` up to and including the nearest git repository root, then `~/.yaah/workflows`. `--workflow-dir` is a CLI flag; this tool has no equivalent input, so it cannot prepend directories. `params` are optional `key=value` bindings for the document's declared parameters. The document is validated exactly as `yaah workflow validate` validates it, and a document with error-severity findings is refused with its diagnostics before anything dispatches. `strict` promotes warnings to refusal. Only a passing document reaches the scheduler, so a refusal result is a validation answer, not a run.

The report carries the run id, the final status and reason, every recorded output binding, the artifacts written and any door-side warnings — the same report the command prints. A run that stopped at the door reports the scheduler's own verdict rather than a bare error.

This runs the document; it does not author one. Workflow specs are files in the workspace, so a document that does not exist yet is a write, not a run.
