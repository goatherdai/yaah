package dispatch

import (
	"context"
	"fmt"

	"github.com/goatherdai/yaah/internal/tools/substrate"

	goatherd "github.com/goatherdai/goatherd-runtime"
)

// recordRetainedReview writes the proposal half of the review provenance pair.
// It runs while the child is active and the fork baseline is available; the
// decision is written at settlement, after the output is consumed.
func recordRetainedReview(ctx context.Context, mgr *goatherd.ScopeManager, scopeID string) (*goatherd.MergeProposal, string, error) {
	proposal, err := mgr.ProposeMerge(ctx, scopeID, retainedReviewMaxDiffLines)
	if err != nil {
		return nil, "", fmt.Errorf("propose merge: %w", err)
	}
	factID, err := mgr.RecordMergeProposal(ctx, proposal)
	if err != nil {
		return nil, "", fmt.Errorf("record merge proposal: %w", err)
	}
	return proposal, factID, nil
}

// recordFailedReviewDecision closes a review pair whose seal failed. The run
// context may be exactly what failed, so the terminal decision must not inherit
// its cancellation; the reason is bounded like every other envelope caveat.
func recordFailedReviewDecision(ctx context.Context, mgr *goatherd.ScopeManager, proposal *goatherd.MergeProposal, factID string, sealErr error) error {
	if proposal == nil || factID == "" {
		return nil
	}
	reason := "seal failed"
	if sealErr != nil {
		reason += ": " + substrate.TruncateAtDropped(sealErr.Error(), noteBudget)
	}
	if _, err := mgr.RecordMergeDecision(context.WithoutCancel(ctx), proposal, false, reason, "seal_failed", factID); err != nil {
		return fmt.Errorf("record merge decision: %w", err)
	}
	return nil
}

// recordReviewDecision writes the verdict half of the provenance pair. select
// and apply are approvals; release and discard are not integrations. A settle
// error that nevertheless landed the effect still records the approval with
// the error as its note, so the trace does not hide a partial settlement.
func (p *retainedProposal) recordReviewDecision(ctx context.Context, action goatherd.SettlementAction, settleErr error) error {
	if p.reviewProposal == nil || p.reviewFactID == "" {
		return nil
	}
	approved := action == goatherd.SettleSelect || action == goatherd.SettleApply
	reason := ""
	if !approved {
		switch action {
		case goatherd.SettleRelease:
			reason = "released without integration"
		case goatherd.SettleDiscard:
			reason = "proposal discarded"
		}
	}
	if settleErr != nil {
		if reason != "" {
			reason += "; "
		}
		reason += settleErr.Error()
	}
	_, err := p.mgr.RecordMergeDecision(ctx, p.reviewProposal, approved, reason, string(action), p.reviewFactID)
	if err != nil {
		return fmt.Errorf("record merge decision: %w", err)
	}
	return nil
}
