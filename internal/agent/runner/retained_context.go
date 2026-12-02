package runner

// retained_context.go binds a sub-agent's trace identity to its dispatch
// substrate: the trace CWD the facts are recorded under and the retained
// context the kernel stamps into every fact envelope.

import (
	"context"
	"sort"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// subAgentTraceCWD mirrors buildSubAgentSysPrompt: the sandbox workdir wins
// when a workspace is installed, because the isolated lane ignores a
// model-supplied workdir and file tools resolve against the sandbox.
func subAgentTraceCWD(opts taskRunnerOpts, workdir string) string {
	if opts.workspace != nil {
		return opts.workspace.WorkDir()
	}
	return workdir
}

// subAgentRetainedContext binds a sub-agent's transcript to the dispatch's
// substrate, containment, and role tool belt. The kernel stamps it into every
// fact envelope, so authority provenance is digest-bound rather than living
// only in the mutable sessions.workspace_backend/session_prompt columns.
func subAgentRetainedContext(ctx context.Context, opts taskRunnerOpts, role subagent.SubAgentRole, workdir string, conf *subAgentConfinement, reg *tools.Registry) *kerneltrace.RetainedContext {
	substrate := "yaah.substrate.host.v1"
	containment := kerneltrace.ContainUncontained
	switch {
	case tools.DispatchWorkspace(ctx) != nil, opts.workspace != nil:
		substrate = "yaah.substrate.container.v1"
		// Match the runtime's container backend, which reports contained
		// (see sandboxfake's documented parity with containerd).
		containment = kerneltrace.ContainContained
	case workdir != "":
		substrate = "yaah.substrate.worktree.v1"
		if conf != nil && conf.Enforced {
			containment = kerneltrace.ContainContained
		}
	}
	if conf != nil && conf.Enforced && containment == kerneltrace.ContainUncontained {
		containment = kerneltrace.ContainContained
	}

	var caps []string
	if reg != nil {
		for _, name := range reg.List() {
			if name != "" {
				caps = append(caps, types.ToolSchemaRef(name))
			}
		}
	}
	sort.Strings(caps)
	return &kerneltrace.RetainedContext{
		SubstrateRef:          substrate,
		Containment:           containment,
		CapabilityWitnessRefs: caps,
		ActiveBindingRefs:     []string{"role:" + string(role)},
	}
}
