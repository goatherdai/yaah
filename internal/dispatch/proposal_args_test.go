package dispatch

// proposal_args_test.go pins the argument guards that run before any registry
// lookup: prompt/extra_turns are re-run only, and an out-of-range extra_turns is
// refused (not clamped) at the tool gate.

import (
	"context"
	"strings"
	"testing"
)

func TestProposalArgs_PromptExtraTurnsOnlyForRerun(t *testing.T) {
	tool := &ProposalTool{}
	for _, args := range []string{
		`{"action":"list","prompt":"x"}`,
		`{"action":"show","proposal_id":"x","extra_turns":2}`,
		`{"action":"select","proposal_id":"x","extra_turns":3}`,
		`{"action":"discard","proposal_id":"x","prompt":"x"}`,
	} {
		_, err := tool.Execute(context.Background(), args)
		if err == nil || !strings.Contains(err.Error(), "only valid with continue, fork, or recover") {
			t.Errorf("%s: want the prompt/extra_turns symmetry refusal, got %v", args, err)
		}
	}
}

func TestProposalArgs_ExtraTurnsOutOfRangeRefused(t *testing.T) {
	tool := &ProposalTool{}
	for _, args := range []string{
		`{"action":"continue","proposal_id":"x","extra_turns":-1}`,
		`{"action":"continue","proposal_id":"x","extra_turns":51}`,
		`{"action":"fork","proposal_id":"x","extra_turns":-5}`,
	} {
		_, err := tool.Execute(context.Background(), args)
		if err == nil || !strings.Contains(err.Error(), "extra_turns must be between") {
			t.Errorf("%s: want the out-of-range extra_turns refusal, got %v", args, err)
		}
	}
}

// TestProposalArgs_RecoverAcceptsPrompt pins the positive half of the symmetry:
// recover forwards the prompt to the re-run exactly like continue, so the guard
// must ACCEPT prompt and extra_turns for it. Reaching the runtime check proves
// both argument gates passed rather than refusing a legal call.
func TestProposalArgs_RecoverAcceptsPrompt(t *testing.T) {
	tool := &ProposalTool{Proposals: NewProposalRegistry()}
	for _, args := range []string{
		`{"action":"recover","proposal_id":"x","prompt":"wrap up the seal"}`,
		`{"action":"recover","proposal_id":"x","extra_turns":3}`,
		`{"action":"recover","proposal_id":"x","prompt":"wrap up the seal","extra_turns":3}`,
	} {
		_, err := tool.Execute(context.Background(), args)
		if err == nil {
			t.Errorf("%s: want the runtime refusal (the args gate must pass), got no error", args)
			continue
		}
		if strings.Contains(err.Error(), "only valid with continue, fork, or recover") ||
			strings.Contains(err.Error(), "extra_turns must be between") {
			t.Errorf("%s: recover accepts prompt/extra_turns; got the argument refusal %v", args, err)
		}
		if !strings.Contains(err.Error(), "retained runtime") {
			t.Errorf("%s: want the runtime refusal after the args gate, got %v", args, err)
		}
	}
}
