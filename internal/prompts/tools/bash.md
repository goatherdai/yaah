`bash(command, timeout)` — Run a shell command and capture its output.

Executes the given command in a Unix shell (sh/bash). The command already starts in the working directory, so do not prefix it with `cd <working directory> &&`; use `cd <subdir>` when you need a subdirectory. `timeout` is an optional duration in seconds to bound execution (default 120); long-running or interactive commands may be killed when it elapses. Pass `timeout` explicitly (max 600) for build or test gates that legitimately take longer. Useful for building, testing, git operations, and any command-line work the host OS supports.

See also: `powershell` for the Windows PowerShell equivalent.

A `timeout` above 600 seconds is clamped to 600; the cap exists so a runaway value cannot pin a turn open.
