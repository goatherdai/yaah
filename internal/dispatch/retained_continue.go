package dispatch

import (
	"fmt"

	"github.com/goatherdai/yaah/internal/subagent"
)

// reportContinuationPrompt is the wrap-up ask for a continue_from dispatch
// (yaah-szyp). The conversation already holds the findings, so the resumed
// report lane is told to write the report rather than start exploring again —
// the budget that ran out is not spent a second time on work already done.
const reportContinuationPrompt = "SUPERVISOR: the previous attempt hit its wall-clock budget. Write your complete final report now from the findings already in this conversation; do not start new exploration unless a critical fact is missing."

// continueFromRoleRefusal reports why role cannot be a continue_from target, or
// "" when it can. The source of the answer is the live role profile's `output`
// contract, read from the session's own role registry (roles) — never the
// process-wide default, which no longer reflects any one session (yaah-1000)
// — not the lane a caller happened to route: a proposal role's work is
// reviewed and settled by proposal id, whereas the conversation being reseeded
// belongs to a role whose deliverable was its report.
func continueFromRoleRefusal(roles *subagent.RoleRegistry, role string) string {
	profile := roles.ProfileFor(subagent.SubAgentRole(role))
	if profile.Output == "report" {
		return ""
	}
	declared := profile.Output
	if declared == "" {
		declared = "unset (proposal)"
	}
	return fmt.Sprintf("continue_from needs a report-output role; %q declares output: %s, so its dispatches return a proposal rather than a report — continue the proposal by id instead", role, declared)
}
