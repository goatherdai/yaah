package runner

// dispatch_acp.go is the external-backend dispatch path: an ACP-backed role
// hands the entire turn to an external agent, so none of the in-process
// loop, scope, or settlement machinery applies.

import (
	"context"
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/tools"
)

// runACPDispatch resolves the external runner for an ACP-backed role and
// hands it the turn. The runner owns model/start/usage/transcript
// reporting; the checks here are only the ones an external agent cannot
// satisfy — a wired backend, a host-visible workspace, and a lane that is
// not a sealed proposal.
func runACPDispatch(ctx context.Context, run jobs.SubAgentRun, prompt string, opts taskRunnerOpts, role subagent.SubAgentRole, params tools.SubAgentParams, route dispatchRoute, outLimit int) (jobs.SubAgentResult, error) {
	if opts.resolveTaskRunner == nil {
		return jobs.SubAgentResult{}, fmt.Errorf("sub-agent %s: backend acp is not wired", role)
	}
	runner := opts.resolveTaskRunner("acp", route.agent)
	if runner == nil {
		return jobs.SubAgentResult{}, fmt.Errorf("sub-agent %s: no ACP agent %q configured", role, route.agent)
	}
	// An external agent is not sandboxed by yaah's tool layer, and a
	// container workspace path is not host-visible to a child process.
	if opts.workspace != nil && !opts.workspace.Local() {
		return jobs.SubAgentResult{}, fmt.Errorf("sub-agent %s: backend acp needs a host-visible workspace", role)
	}
	// At minimum start it in the session workspace rather than the
	// host cwd. The agent's own OS access remains its trust boundary.
	if params.Workdir == "" {
		if opts.workspace != nil {
			params.Workdir = opts.workspace.WorkDir()
		} else if opts.pathValidator != nil {
			if wd := strings.TrimSpace(opts.pathValidator.WorkDir); wd != "" {
				params.Workdir = wd
			} else if root := strings.TrimSpace(opts.pathValidator.WorkspaceRoot); root != "" {
				params.Workdir = root
			}
		}
	}
	// Params.Lane only names the substrate: a report on a retained
	// world and a sealed proposal both arrive as "retained". The
	// concrete lane rides on the dispatch params/context, so refuse
	// only a true proposal.
	if dispatch.Lane(params.DispatchLane) == dispatch.LaneProposal || dispatch.LaneFromContext(ctx) == dispatch.LaneProposal {
		return jobs.SubAgentResult{}, fmt.Errorf("sub-agent %s: backend acp cannot run a proposal lane (no sealed worktree)", role)
	}
	params.OutputLimit = outLimit
	return runner(ctx, run, prompt, params)
}
