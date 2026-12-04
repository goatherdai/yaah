package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/jobs"
)

// Lane selects the substrate/output pairing for one dispatch: where the work
// runs, and what comes back. The delegate tool and the workflow executor share
// this vocabulary; a nil role resolver keeps the historical proposal lane.
type Lane string

// laneContextKey carries the concrete dispatch lane to the runner. Params.Lane
// only names the substrate ("shared" or "retained"); the runner needs to tell
// a sealed proposal from a plain report when both use a retained world.
type laneContextKey struct{}

// WithLane records the concrete lane on ctx for the runner.
func WithLane(ctx context.Context, lane Lane) context.Context {
	return context.WithValue(ctx, laneContextKey{}, lane)
}

// LaneFromContext returns the concrete lane recorded by WithLane, or "" when
// none was set (older callers).
func LaneFromContext(ctx context.Context) Lane {
	if lane, ok := ctx.Value(laneContextKey{}).(Lane); ok {
		return lane
	}
	return ""
}

const (
	// LaneProposal: isolated world, sealed delta, orchestrator settles it.
	LaneProposal Lane = "proposal"
	// LaneReport: isolated world, plain report result, world torn down
	// automatically — no proposal, nothing to settle.
	LaneReport Lane = "report"
	// LaneShared: runs directly on the shared workspace, plain report result.
	LaneShared Lane = "shared"
)

// DispatchStatus is the typed outcome of one dispatch. It is deliberately
// coarser than the model-facing envelope: the tool adapter renders the status
// into the existing JSON frames, while the workflow executor switches on it.
type DispatchStatus string

const (
	DispatchRunning   DispatchStatus = "running"
	DispatchCompleted DispatchStatus = "completed"
	DispatchProposal  DispatchStatus = "proposal"
	DispatchTimedOut  DispatchStatus = "timed_out"
	DispatchStuck     DispatchStatus = "stuck"
	DispatchCancelled DispatchStatus = "cancelled"
	DispatchFailed    DispatchStatus = "failed"
)

// DispatchRequest is the typed input to Run. The tool adapter parses and
// validates model-facing arguments, resolves the lane and timeout, then hands
// the resulting values here. Runtime dependencies travel with the request so
// the executor can call Run without importing internal/tools.
type DispatchRequest struct {
	// Description is a short human label for background jobs and results.
	Description string

	// Prompt is the single user message for the sub-agent.
	Prompt string

	// Lane selects the substrate/output pairing. Empty means proposal.
	Lane Lane

	// WorkUnitID duplicates Params.WorkUnitID on the request envelope. It
	// is reserved for Phase 2 routing; Phase 1 binding is carried by the
	// RetainedRuntime built for the work unit.
	WorkUnitID string

	// Params carries the role, budgets, provider/model, and seed settings.
	// Params.WorkUnitID names the root worktree this dispatch is bound to;
	// empty means the session's default root.
	Params jobs.SubAgentParams

	// Timeout is the effective deadline. Zero means no timeout.
	Timeout time.Duration

	// Background dispatches asynchronously through BackgroundJobs.
	Background bool

	// Runner is the raw sub-agent runner for shared dispatches and background
	// jobs that do not use the retained runtime.
	Runner jobs.TaskRunner

	// Retained, when non-nil, routes proposal and report lanes through the
	// retained runtime. Nil keeps every dispatch on the shared runner.
	Retained *RetainedRuntime

	// BackgroundJobs manages asynchronous dispatches. Required when
	// Background is set.
	BackgroundJobs *jobs.BackgroundJobs

	// BackgroundContextSeeder, when non-nil, re-attaches caller-scoped context
	// (conflict attribution, inherited permissions) to the background job's
	// session-rooted context. The dispatch core does not inspect it.
	BackgroundContextSeeder func(context.Context) context.Context
}

// DispatchResult is the typed outcome of Run. Result is set for a completed
// report; Partial is set for a run that stopped early; Proposal is set for a
// retained proposal lane (including a sealed error envelope).
type DispatchResult struct {
	Status   DispatchStatus
	Role     string
	Timeout  time.Duration
	Result   string
	Partial  string
	JobID    string
	Label    string
	Proposal *ProposalEnvelope
	Err      error

	// Meta is the dispatch identity and the runner facts the lane could
	// observe (lane, world, model, duration). Envelope() stamps it onto the
	// one result shape every lane returns (yaah-was9.1).
	Meta EnvelopeMeta

	// FailureClass is the dispatch-level classification of how the attempt
	// failed, for a lane that knows more than the envelope's stop_reason says
	// (yaah-i5k8). Envelope() derives one when this is empty.
	FailureClass string

	// Attempt is the 1-based attempt number this result is, and AttemptIDs is
	// every attempt id the dispatch has produced so far, in order (yaah-dgkh).
	// Both are stamped by the retry loop; a dispatch that never entered it
	// leaves them zero, and Envelope() then derives the single attempt as
	// before.
	Attempt    int
	AttemptIDs []string

	// RetryAllowed is the retry loop's verdict for this attempt: whether the
	// policy permitted a next attempt at the point this one ended — lane,
	// allowlist, attempt cap, cancellation, remaining budget and the world the
	// attempt ran in all included (yaah-dgkh). It is what the attempt fact
	// records, so the evidence and the loop can never disagree; a dispatch the
	// loop never ran leaves it false, which is also true, because nothing will
	// follow it.
	RetryAllowed bool

	// MutableWorld reports that the attempt ran in a world a retry cannot
	// reset — the session container a degraded report dispatch falls back to,
	// which outlives the attempt and keeps whatever it wrote. Such an attempt
	// is never re-run (yaah-dgkh).
	MutableWorld bool

	// Warnings carries the attempt's own caveats (a teardown that stranded a
	// worktree). The loop carries them forward across attempts, so a successful
	// retry cannot hide what a failed attempt left behind (yaah-dgkh).
	Warnings []string

	// TranscriptID names the durable conversation this attempt left behind, and
	// TranscriptOmitted reports that one existed but was too large to keep
	// (yaah-szyp). Both ride the envelope; only the report lane ever sets them.
	TranscriptID      string
	TranscriptOmitted bool

	// StopReason is why a COMPLETED run ended, in the envelope's stop_reason
	// vocabulary (yaah-tv32). Empty means the lane learned nothing and the
	// envelope reports "completed"; a run the generator stopped short —
	// max_tokens, turn_budget — sets it, and the envelope then says
	// partial:true instead of stamping a fragment as a finished deliverable.
	StopReason string

	// RetainedResultID names the jobs-registry record holding this dispatch's
	// FULL report text, when the lane retained one because the envelope is
	// going to bound it (yaah-tv32). The envelope turns it into the retrieval
	// route its marker names; there is no separate model-facing field.
	RetainedResultID string
}

// Run executes one sub-agent dispatch through the runtime's only scheduler and
// settlement path. It is the typed core behind the delegate tool and the
// workflow executor.
func Run(ctx context.Context, req DispatchRequest) (DispatchResult, error) {
	runner := req.Runner
	if runner == nil && req.Retained != nil {
		runner = req.Retained.Runner
	}
	if runner == nil {
		return DispatchResult{}, fmt.Errorf("delegate: sub-agent runner not configured")
	}
	params := req.Params
	role := params.Role
	lane := req.Lane
	if lane == "" {
		lane = LaneProposal
	}
	ctx = WithLane(ctx, lane)
	params.DispatchLane = string(lane)
	if params.Lane == "" {
		if req.Retained == nil || lane == LaneShared {
			params.Lane = "shared"
		} else {
			params.Lane = "retained"
		}
	}
	label := role
	if req.Description != "" {
		label = label + " — " + req.Description
	}

	// A blank base_ref is ABSENT, never a value: normalise it once, here, so
	// every layer below tests the same field with the same rule. A whitespace
	// value left in the struct would otherwise be judged by two different
	// rules in two layers — this block trims and skips it, while the
	// worktree-lane gate downstream tests the raw string and reports
	// `base_ref "   "` for a value that means nothing at all.
	params.BaseRef = strings.TrimSpace(params.BaseRef)

	// base_ref names the commit this dispatch starts from and is measured
	// against (yaah-witj increment B). Its cross-field rules run here, before
	// any world is resolved or provisioned, for the same reason the seed rules
	// below do: a refusal must cost nothing, and this is where the resolved
	// lane is available by name. The three basis sources are mutually
	// exclusive — seed_from (a proposal's sealed work), base_ref (a ref) and
	// neither (the parent's workspace) — so combining two is refused rather
	// than resolved by a silent priority.
	//
	// It sits before the seed_mode block deliberately: seed_mode modifies
	// seed_from, so a caller that passed both base_ref and seed_mode must be
	// told THAT, not handed the bare "seed_mode requires seed_from" rule, which
	// would leave the base_ref still in the request looking accepted.
	if ref := params.BaseRef; ref != "" {
		if params.SeedFrom != "" {
			return DispatchResult{}, fmt.Errorf("delegate: base_ref %q and seed_from %q both name a basis for this dispatch; pass one — seed_from continues a proposal's sealed work, base_ref starts from a ref", ref, params.SeedFrom)
		}
		if params.SeedMode != "" {
			return DispatchResult{}, fmt.Errorf("delegate: base_ref %q and seed_mode %q cannot be combined; seed_mode selects what seed_from carries, and a ref carries no conversation", ref, params.SeedMode)
		}
		if req.Retained == nil {
			// Two different failures, told apart, because they have two different
			// fixes and one message for both sent the caller after the wrong
			// one: this session has no retained lane at all (no per-dispatch
			// world exists to seed), while the shared-lane case below has a
			// retained lane and a role that routes off it.
			return DispatchResult{}, fmt.Errorf("delegate: base_ref %q needs a retained runtime; this session has none, so a dispatch runs on the session's own tree and there is no separate world to seed at another ref", ref)
		}
		if lane == LaneShared {
			// A shared dispatch runs directly on the session's tree, so there
			// is no separate world to seed at another ref: honouring base_ref
			// would mean rewriting the caller's own workspace. A report-lane
			// role is NOT refused — seeding a report world at a ref (a reviewer
			// dispatched against a branch) is genuinely useful and the
			// worktree mechanism is identical.
			return DispatchResult{}, fmt.Errorf("delegate: base_ref %q needs a lane that owns a world to seed; this role resolves to the shared lane, which runs directly on the session's tree, so there is nothing to seed at another ref", ref)
		}
	}

	// continue_from re-runs a timed-out REPORT dispatch's conversation on a fresh
	// world (yaah-szyp). Its cross-field rules run here with the other basis
	// rules, before any world is resolved: a continuation carries no workspace
	// basis (so it never combines with seed_from/base_ref/seed_mode), it needs a
	// retained runtime to build a world, and it is a report-lane verb — a
	// proposal's work is continued through the proposal tool, by id.
	params.ContinueFrom = strings.TrimSpace(params.ContinueFrom)
	if id := params.ContinueFrom; id != "" {
		switch {
		case params.SeedFrom != "":
			return DispatchResult{}, fmt.Errorf("delegate: continue_from %q and seed_from %q both seed this dispatch; a continuation carries a conversation and no workspace basis — pass one", id, params.SeedFrom)
		case params.BaseRef != "":
			return DispatchResult{}, fmt.Errorf("delegate: continue_from %q and base_ref %q both seed this dispatch; a continuation starts from the parent's current tree — pass one", id, params.BaseRef)
		case params.SeedMode != "":
			return DispatchResult{}, fmt.Errorf("delegate: continue_from %q and seed_mode %q cannot be combined; seed_mode selects what seed_from carries, and a continuation carries the whole conversation", id, params.SeedMode)
		case req.Retained == nil:
			return DispatchResult{}, fmt.Errorf("delegate: continue_from %q needs the retained lane — a continuation reseeds a report dispatch in an isolated world, and this session has none", id)
		case lane != LaneReport:
			return DispatchResult{}, fmt.Errorf("delegate: continue_from %q needs a report-lane role; %q resolves to the %s lane (a proposal is continued through the proposal tool, by proposal id)", id, role, lane)
		}
	}

	// Validate seed_mode independently: a typo that empties seed_from must not
	// leave a stray seed_mode silently ignored.
	if params.SeedMode != "" {
		switch params.SeedMode {
		case jobs.SeedModeWorkspace, jobs.SeedModeConversation:
		default:
			return DispatchResult{}, fmt.Errorf("delegate: seed_mode %q must be %q or %q", params.SeedMode, jobs.SeedModeWorkspace, jobs.SeedModeConversation)
		}
		if params.SeedFrom == "" {
			return DispatchResult{}, fmt.Errorf("delegate: seed_mode requires seed_from")
		}
	}
	if params.SeedFrom != "" {
		if req.Retained == nil {
			return DispatchResult{}, fmt.Errorf("delegate: seed_from requires the retained lane")
		}
		if lane != LaneProposal {
			return DispatchResult{}, fmt.Errorf("delegate: seed_from needs a proposal-lane role; %q resolves to the %s lane", role, lane)
		}
	}

	// A dispatch that never reaches the retained resolver has no world of its
	// own: it runs on the session's tree. Publish that resolution so the start
	// event names "shared" instead of falling back to the session-level
	// summary. A background call has no dispatch writer yet — setupSubAgent
	// installs one for foreground dispatches only — so carry the value on the
	// launch context, which the manager seeds its job from.
	// Envelope identity (yaah-was9.1): every lane returns the same result
	// envelope, so the identity is resolved once here instead of per branch.
	// The dispatch id is the conflict tracker's per-dispatch id when the caller
	// attached one, and the world is filled in by whichever lane resolves it.
	meta := EnvelopeMeta{
		DispatchID: jobs.DispatchIDFrom(ctx),
		Role:       role,
		Lane:       string(lane),
	}
	if req.Retained == nil || lane == LaneShared {
		world := SubAgentWorld{Resolved: "shared"}
		meta.World = world.Resolved
		if req.Background {
			ctx = WithSubAgentWorldPtr(ctx, &world)
		} else {
			WriteSubAgentWorld(ctx, world)
		}
	}

	if req.Background {
		if req.BackgroundJobs == nil {
			return DispatchResult{}, fmt.Errorf("delegate: background mode requested but not available")
		}
		if req.Retained != nil && lane != LaneShared {
			rt := *req.Retained
			report := lane == LaneReport
			runner = func(ctx context.Context, prompt string, sp jobs.SubAgentParams) (string, error) {
				res, err := startRetainedRun(ctx, ctx, rt, prompt, sp, req.Timeout, req.Timeout, report)
				if !report && res.FullReport != "" {
					// A proposal lane returns an envelope whose own result is a
					// bounded head, and carries no plain report. Retain the
					// sealed report separately so subagent_jobs status paging
					// reaches the tail (yaah-qqx9).
					jobs.WriteFullResult(ctx, res.FullReport)
				}
				return res.String(), err
			}
		}
		if req.BackgroundContextSeeder != nil {
			ctx = jobs.WithBackgroundContextSeeder(ctx, req.BackgroundContextSeeder)
		}
		jobID, err := req.BackgroundJobs.Launch(ctx, runner, role, req.Description, req.Prompt, params, req.Timeout)
		if err != nil {
			return DispatchResult{}, err
		}
		return DispatchResult{
			Status:  DispatchRunning,
			Role:    role,
			Timeout: req.Timeout,
			JobID:   jobID,
			Label:   label,
		}, nil
	}

	// Observe the model and world the runner reports without displacing the
	// writeback the caller installed: the agent loop's start event reads the
	// same writeback, so a tap wraps it rather than replacing it. Foreground
	// only — a background job outlives this call and reports its own facts.
	ctx = jobs.WithSubAgentModelTap(ctx, func(model string) { meta.Model = model })
	ctx = jobs.WithSubAgentWorldTap(ctx, func(w SubAgentWorld) { meta.World = w.Resolved })
	started := time.Now()

	// One attempt's lane work, extracted so the retry loop can run it again
	// without a second copy of any lane's body (yaah-dgkh). timeout is this
	// attempt's slice of the dispatch budget: the whole of it when the policy
	// permits only one attempt, its share of the remainder otherwise.
	attempt := func(parent context.Context, timeout, remaining time.Duration, _ int) DispatchResult {
		attemptStarted := time.Now()
		// The budget is an absolute deadline across provisioning and the body,
		// not a per-phase allowance: the retained lane provisions a world before
		// the child's own timeout starts, so a dispatch that spent its budget
		// getting one would otherwise overshoot the deadline the caller set
		// (yaah-dgkh review).
		ctx := parent
		if timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(parent, attemptStarted.Add(timeout))
			defer cancel()
		}
		if req.Retained != nil {
			switch lane {
			case LaneReport:
				res, err := startRetainedRun(ctx, parent, *req.Retained, req.Prompt, params, timeout, remaining, true)
				out := ClassifyRunnerResultWithStop(res.Report, err, res.StopReason, role, timeout, ctx).
					withMeta(meta.after(time.Since(attemptStarted)))
				out.FailureClass = failedAttemptClass(parent, res.Stage, out, err)
				out.MutableWorld = res.SessionFallback
				out.Warnings = res.Warnings
				out.TranscriptID = res.TranscriptID
				out.TranscriptOmitted = res.TranscriptOmitted
				if id, retained := retainReport(req.BackgroundJobs, out, req.Description); id != "" {
					out.RetainedResultID, out.Result = id, retained
				}
				return out
			case LaneShared:
				// A shared-lane role cannot mutate the tree; isolation buys
				// nothing, so fall through to the direct runner.
			default:
				res, err := startRetainedRun(ctx, parent, *req.Retained, req.Prompt, params, timeout, remaining, false)
				if err != nil {
					// A retained start that fails (no root scope, refused input,
					// provisioning) must still return the one envelope: route it
					// through the classifier so the caller renders status=error
					// with dispatch_id/role/lane/recovery instead of a bare Go
					// error (yaah-was9.1).
					out := ClassifyRunnerResult("", err, role, timeout, ctx).
						withMeta(meta.after(time.Since(attemptStarted)))
					out.FailureClass = failedAttemptClass(parent, res.Stage, out, err)
					out.Warnings = res.Warnings
					return out
				}
				out := DispatchResult{
					Status:   DispatchProposal,
					Role:     role,
					Timeout:  timeout,
					Proposal: res.Proposal,
				}.withMeta(meta.after(time.Since(attemptStarted)))
				// A sealed error envelope is the one failure the proposal lane
				// reports without an error value (a provisioning failure that
				// left nothing to settle), so the stage is read from the result.
				out.FailureClass = failedAttemptClass(parent, res.Stage, out, nil)
				out.Warnings = res.Warnings
				return out
			}
		}

		runCtx := ctx
		NotifySubAgentReady(runCtx)
		// The supervisor-guard refusals this attempt's body records (yaah-938):
		// a shared-lane child runs the same guard as a retained one, and the
		// orchestrator reads this envelope rather than the trace.
		var denials []jobs.SubAgentDenial
		runCtx = jobs.WithSubAgentDenials(runCtx, &denials)
		// The interventions this run's supervisor made (yaah-vaxv, design
		// §4.10): the runner drains them from the session's intervention log
		// at settle, and they ride the envelope beside the guard refusals.
		var interventions []jobs.SubAgentIntervention
		runCtx = jobs.WithSubAgentInterventions(runCtx, &interventions)
		// The direct runner reports its typed stop through the same sink a
		// retained body uses, so a shared-lane generator cut at its output token
		// limit is not stamped completed either (yaah-tv32).
		var stop jobs.SubAgentStop
		runCtx = jobs.WithSubAgentStop(runCtx, &stop)
		result, err := runner(runCtx, req.Prompt, params)
		out := ClassifyRunnerResultWithStop(result, err, stopReasonFromStop(&stop), role, timeout, runCtx).
			withMeta(meta.after(time.Since(attemptStarted)))
		out.FailureClass = failedAttemptClass(parent, RetainedStageNone, out, err)
		out.Warnings = append(out.Warnings, denialWarnings(denials)...)
		out.Warnings = append(out.Warnings, interventionWarnings(interventions)...)
		if id, retained := retainReport(req.BackgroundJobs, out, req.Description); id != "" {
			out.RetainedResultID, out.Result = id, retained
		}
		return out
	}

	// The total timeout is the budget for the whole retry sequence, not per
	// attempt: attempt 1 gets it whole and every retry gets the remainder
	// (yaah-dgkh). With no retry configured this is one attempt under exactly
	// the deadline it had before the loop existed.
	var deadline time.Time
	if req.Timeout > 0 {
		deadline = started.Add(req.Timeout)
	}
	return runAttempts(ctx, req, lane, deadline, retryPolicyFor(req.Retained, role), attempt), nil
}

// ClassifyRunnerResult maps a runner outcome to the typed dispatch result. A
// non-empty result alongside an error is treated as the partial output the
// sub-agent produced before stopping.
//
// It knows nothing about why a SUCCESSFUL run ended, so it reports a completed
// run as completed. A caller that captured the runner's typed stop uses
// ClassifyRunnerResultWithStop instead (yaah-tv32): a generator cut at its
// output token limit returns text and no error, and stamping that fragment
// "completed" is exactly the dishonest completion that bead exists to remove.
func ClassifyRunnerResult(result string, err error, role string, timeout time.Duration, runCtx context.Context) DispatchResult {
	return ClassifyRunnerResultWithStop(result, err, "", role, timeout, runCtx)
}

// ClassifyRunnerResultWithStop is ClassifyRunnerResult plus the run's stop
// reason, in the envelope's stop_reason vocabulary. The reason is used only for
// a run that returned NO error: an error already classifies itself from its
// shape (timeout, stuck, cancelled, failed), and letting a stop flag override
// that would relabel a timeout as a budget stop and change the recovery advice.
func ClassifyRunnerResultWithStop(result string, err error, stopReason string, role string, timeout time.Duration, runCtx context.Context) DispatchResult {
	if err == nil {
		return DispatchResult{Status: DispatchCompleted, Role: role, Timeout: timeout, Result: result, StopReason: stopReason}
	}
	// A report-lane failure carries its caveat out of band, so it never has to
	// be parsed back out of model output.
	cause := err
	note := ""
	var runErr *RetainedRunError
	if errors.As(err, &runErr) {
		cause = runErr.Cause()
		note = runErr.Note()
	}
	partial := retainedNote(result, note)
	switch {
	case errors.Is(err, context.DeadlineExceeded), runCtx.Err() == context.DeadlineExceeded:
		return DispatchResult{Status: DispatchTimedOut, Role: role, Timeout: timeout, Partial: partial}
	case errors.Is(err, jobs.ErrStuckChild):
		return DispatchResult{Status: DispatchStuck, Role: role, Timeout: timeout, Partial: partial}
	case errors.Is(err, context.Canceled), runCtx.Err() == context.Canceled:
		return DispatchResult{Status: DispatchCancelled, Role: role, Timeout: timeout, Partial: partial}
	default:
		// A non-nil error makes the agent loop replace the result with the
		// error text delivered verbatim, so a partial the orchestrator should
		// see must ride inside the error. The partial is success-detail
		// content: keep the body's head — the part that orients — bounded at
		// the tool-result cap, and re-attach the caveat, itself tail-bounded
		// because teardown notes end with the worktree path.
		if strings.TrimSpace(partial) == "" {
			return DispatchResult{Status: DispatchFailed, Role: role, Timeout: timeout, Err: cause}
		}
		return DispatchResult{
			Status:  DispatchFailed,
			Role:    role,
			Timeout: timeout,
			Err:     fmt.Errorf("%w\n%s", cause, foldRetainedPartial(result, note)),
		}
	}
}

// stopReasonFromStop reports why a run that returned NO error ended, in the
// envelope's stop_reason vocabulary: the runner's typed stop wins over the
// language model's prose (yaah-tv32). A nil stop, or one that says nothing about
// a short ending, is a completed run.
func stopReasonFromStop(stop *jobs.SubAgentStop) string {
	if stop == nil {
		return "completed"
	}
	switch {
	case stop.HaltedBySupervisor:
		return "halted"
	case stop.IterationBudgetExhausted:
		return "iteration_budget"
	case stop.TurnBudgetExhausted:
		return "turn_budget"
	case stop.FinishReason == "length":
		// The provider stopped the final answer at its output token limit. The
		// run returned text and no error, so nothing else in the result says the
		// deliverable is a fragment.
		return "max_tokens"
	}
	return "completed"
}

// SettleVerb is the fixed settlement vocabulary. There is no extension point:
// every world settles with exactly these four verbs.
type SettleVerb string

const (
	SettleSelect  SettleVerb = "select"
	SettleApply   SettleVerb = "apply"
	SettleRelease SettleVerb = "release"
	SettleDiscard SettleVerb = "discard"
)

// SettleOpts carries the only settlement choice a caller may make: the apply
// strategy. Other settlement behavior is fixed by the world.
type SettleOpts struct {
	// Strategy is "path_disjoint" (default) or "three_way" (worktree apply
	// only).
	Strategy string
}

// Settlement is the typed outcome of one settlement. The envelope fields are
// the model-facing record; Outcome is the typed work/scope/record/notes block,
// not a prose status the caller has to re-parse. A conflict is an outcome, not
// an error: the envelope names the overlap and the proposal stays open.
type Settlement struct {
	ProposalEnvelope
	Action  SettleVerb
	Outcome Outcome
}

// newSettlement pairs a settlement envelope with its typed outcome.
func newSettlement(env proposalEnvelope, outcome Outcome) Settlement {
	return Settlement{ProposalEnvelope: env, Action: SettleVerb(env.Action), Outcome: outcome}
}

// Envelope renders the model-facing JSON shape, with the typed outcome folded
// into the single rendered block the proposal schema advertises.
func (s Settlement) Envelope() ProposalEnvelope {
	env := s.ProposalEnvelope
	env.Action = string(s.Action)
	env.Outcome = s.Outcome.String()
	return env
}

// Settle settles one proposal through the registry's only settlement path. The
// proposal id, verb, and strategy are the complete input; the registry owns all
// world-specific behavior.
func Settle(ctx context.Context, registry *ProposalRegistry, id string, verb SettleVerb, opts SettleOpts) (Settlement, error) {
	if registry == nil {
		return Settlement{}, fmt.Errorf("proposal: no session registry configured — this tool is registered with the registry runner.NewDelegateTool creates")
	}
	env, err := registry.settleRetainedProposalWithStrategy(ctx, id, string(verb), opts.Strategy)
	if err != nil {
		var conflict *proposalApplyConflict
		if verb == SettleApply && errors.As(err, &conflict) {
			// A refusal is an outcome the orchestrator must act on, not a
			// failed tool call: return the same typed frame as a settlement,
			// with the overlap paths named. The proposal stays open.
			paths := conflict.Paths
			if paths == nil {
				paths = []string{}
			}
			strategy := conflict.Strategy
			if strategy == "" {
				strategy = proposalApplyPathDisjoint
			}
			conflictView := proposalConflict{
				Kind:      proposalConflictApply,
				Paths:     paths,
				Proposals: []string{conflict.ProposalID},
				Changes:   conflict.Changes,
			}
			// ONE lookup for both the conflict details and the basis: they
			// describe the same proposal, and two lookups could only agree
			// today — a later registry change would let them attach evidence
			// and a basis from different proposals. A failed lookup degrades
			// gracefully either way: the generic verbs and no basis.
			p, perr := registry.get(conflict.ProposalID)
			next := proposalVerbs()
			if perr == nil {
				conflictView = attachProposalConflictDetails(ctx, []proposalConflict{conflictView}, []proposalAnalysis{{proposal: p}})[0]
				// A conflict is a settlement response, so it carries no
				// selectable field; but a next list that offers a select the
				// moved basis would refuse is exactly the dishonesty this
				// narrows, so compute eligibility for `next` only.
				//
				// This runs a second drift diff on a path where the apply
				// guard already measured drift. Accepted deliberately: a
				// refusal is rare and leaves the proposal open, and the guard's
				// reading is not one uniform set across the conflict sites —
				// the worktree lane widens it with a content-drift union that
				// select would not refuse, and the kernel-conflict site keeps
				// its reading local — so reusing it would either need a new
				// field on every conflict site or report a "known refusal"
				// that is not one. A second diff on a rare refusal is cheaper
				// than a wrong selectable verdict.
				selectable, _ := p.selectEligibility(ctx)
				next = nextVerbsFor(p, selectable)
			}
			conflictEnv := proposalEnvelope{
				Status:     "conflict",
				ProposalID: conflict.ProposalID,
				Action:     string(verb),
				Strategy:   strategy,
				Error:      conflict.Error(),
				Conflicts:  []proposalConflict{conflictView},
				Next:       next,
			}
			// A refused apply is still a settlement response, so it names the
			// same basis the settled envelope would (yaah-witj) — from the one
			// lookup above, so the basis and the conflict details cannot come
			// from different proposals.
			if perr == nil {
				conflictEnv.setBasis(p.dispatchBasisRecord())
			}
			return newSettlement(conflictEnv, Outcome{}), nil
		}
		return Settlement{}, err
	}
	return env, nil
}

// MarshalProposalEnvelope renders a typed envelope in the model-facing JSON
// shape. The fallback mirrors the historical behavior: a marshal failure still
// yields a syntactically valid status frame.
func MarshalProposalEnvelope(env ProposalEnvelope) string {
	return marshalProposalEnvelope(env)
}
