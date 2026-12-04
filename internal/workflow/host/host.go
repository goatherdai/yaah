// Package host runs a resolved workflow graph on this machine. It is the door
// the scheduler core (internal/workflow/exec) documents but must not implement:
// it translates one exec.Dispatch into one internal/dispatch.Run call on the
// report lane, translates the completion envelope back into the scheduler's
// Completion mirror, and performs the side effects a run declares that a
// deterministic core may never perform — writing an emit node's declared
// artifact file.
//
// # Why this package exists instead of exec/dispatchruntime.go
//
// internal/workflow/exec must have no internal/tools dependency, and
// internal/dispatch links internal/tools/substrate. Importing dispatch from
// exec would break the criterion for the whole package, which is why the
// scheduler reads the completion as the mirrored Completion type in
// exec/envelope.go and why the producer that bridges the two lives here,
// outside both. envelope_parity_test.go (this package) is the pin that
// exec/doc.go names: it decodes envelopes rendered by dispatch's own result
// type into exec.Completion and fails if a scheduler-visible fact moves or
// disappears.
//
// # What .12 binds, and what it declines
//
// delegate on the report lane: the node's role, prompt (rendered from the
// compiled template segments against the dispatch's scope snapshot — no
// template parsing happens here), per-node provider/model/max_turns/
// timeout_seconds overrides, and the typed output declaration.
//
// emit: no dispatch at all. Its value is rendered by the reducer
// (exec/emit.go); what this package adds is the artifact write, restricted to
// the paths the document declared.
//
// A node the lane cannot honor is declined at the door with an error rather
// than run with a silently weaker meaning: a proposal-lane delegate needs the
// settlement verbs (yaah-0u0v.13), as does a continue_from/fork_from binding.
// seed_from is honored for a proposal-lane dispatch — the binding resolves to
// the open proposal the dispatch starts from (seed.go, yaah-lsis) — and stays
// declined everywhere else. A node that declares a world, grants, or a network posture is
// dispatched on the shared report lane and reported in Result.Warnings — the
// dispatch happened, the isolation did not, and an author must be able to tell
// those apart from the run's own output.
package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/goatherdai/yaah/internal/workflow/ir"
	"github.com/goatherdai/yaah/internal/workflow/registry"
)

// Runtime is the exec.Runtime door over the dispatch lane.
//
// The scheduler's contract is start/poll: Start must not block on the attempt,
// Completed must give a stable answer, and Block lets the run idle without
// spinning. So one attempt runs in its own goroutine, its envelope is stored
// under the dispatch id the scheduler minted, and every read of that store is
// mutex-guarded — the store outlives the goroutine that wrote it, and the
// scheduler polls it from its own.
type Runtime struct {
	// Runner is the sub-agent runner the door dispatches through. Required.
	// Injecting it is also the deterministic seam every test in this package
	// uses: dispatch.Run takes a jobs.TaskRunner, so a scripted closure runs
	// a whole workflow with no provider and no model call.
	Runner jobs.TaskRunner

	// Retained is the session's retained-proposal runtime (yaah-0u0v.13):
	// proposal-lane delegates seal through it and settle nodes dispose
	// through its registry. Nil means the door serves report-lane runs only.
	Retained *dispatch.RetainedRuntime

	// Clock reads the door time. Nil means time.Now. The scheduler samples it
	// at event boundaries; a test supplies a virtual clock so wall-clock
	// budget behavior is deterministic without sleeping.
	Clock func() time.Time

	// Wait honors a node's retry backoff. Nil waits on a real timer bounded
	// by ctx; a test supplies a recorder that returns at once, so no test in
	// this package sleeps.
	Wait func(ctx context.Context, d time.Duration) error

	// calls is the subworkflow registry call nodes resolve against
	// (yaah-0u0v.23); nil refuses calls at the door. See call.go.
	calls *registry.Registry
	// runStore, artifactRoot, and workspaceRoot are the composition facts
	// Runtime.Call needs to run a child the way the command ran the root: a
	// durable resume, the artifact root the child's emit paths resolve under,
	// and the tree that root's default is relative to. runStore, not store:
	// the completion store is a method and wins the name.
	runStore      exec.Store
	artifactRoot  string
	workspaceRoot string
	// callFrames is the workflow-name path this run was composed under;
	// empty for a root run. See call.go.
	callFrames []string
	// runID is the scheduler-assigned identity of the run this door serves. It
	// is set by Execute/Resume and used only to attribute dispatched work.
	runID string

	mu          sync.Mutex
	completions map[string]exec.Completion
	cancels     map[string]context.CancelFunc
	requests    []dispatch.DispatchRequest
	// wake is closed on every stored completion the scheduler still polls and
	// replaced, so a Block already waiting cannot miss one. Close alone is not
	// enough: a completion can land between the scheduler's Completed check and
	// Block arming, in which case Block would wait on the replacement channel
	// forever. storeSeq counts wakable stores and seenSeq the ones the
	// scheduler has already observed — through a Block wait or through a
	// Completed read (a head commit at the top of the driver loop, an orphan
	// drain, a deadline poll): the scheduler consumes envelopes outside Block
	// too, and a wake for news it has already observed would be reported to a
	// later Block as fresh with nothing left to act on — the stale wake whose
	// "no completable attempt" nil aborted healthy runs (uwgz). Block consumes
	// the difference under mu before arming and on every nil return; Completed
	// consumes the generation of every envelope it reports. Cancelled handles
	// are excluded from both, so a stale wake can never make a later head look
	// completable when it is not.
	wake     chan struct{}
	storeSeq uint64
	seenSeq  uint64
	// cancelled are handles the scheduler has stopped polling. Their late
	// envelopes are still recorded (Completed stays observable) but must not
	// wake a Block or leave a stale sequence for a later head.
	cancelled map[string]bool
}

// NewRuntime prepares a door. Runner must be non-nil.
func NewRuntime(runner jobs.TaskRunner) *Runtime {
	return &Runtime{
		Runner:      runner,
		completions: map[string]exec.Completion{},
		cancels:     map[string]context.CancelFunc{},
		cancelled:   map[string]bool{},
		wake:        make(chan struct{}),
	}
}

var _ exec.Runtime = (*Runtime)(nil)

// Start renders the node's prompt against the dispatch's scope snapshot and
// launches the attempt. A prompt that will not render, or a node this lane
// cannot honor, is reported synchronously: nothing was dispatched, and the
// scheduler records that as a door malfunction with no envelope rather than
// inventing one.
func (rt *Runtime) Start(ctx context.Context, d exec.Dispatch) (exec.Handle, error) {
	if d.Node == nil {
		return exec.Handle{}, errors.New("workflow/host: dispatch with no node")
	}
	if d.DispatchID == "" {
		return exec.Handle{}, errors.New("workflow/host: dispatch with no dispatch id")
	}
	if rt.Runner == nil {
		return exec.Handle{}, errors.New("workflow/host: no sub-agent runner configured")
	}
	lane, err := laneFor(d.Node)
	if err != nil {
		return exec.Handle{}, err
	}
	prompt, err := renderPrompt(d)
	if err != nil {
		return exec.Handle{}, err
	}
	// A declared include_diff is appended after the prompt renders, and the door
	// bounds the appendix itself (sealedDiffAppendixMaxBytes) so an oversized
	// diff cannot push the caller's own instruction over the prompt budget: the
	// registry no longer clips the diff it returns — ReviewDiff is the full
	// sealed text, because `proposal show` pages it — so nothing below this door
	// would hold it. A bounded appendix names what it withheld and the
	// `proposal show` route that pages it. See diff.go.
	appendix, err := rt.sealedDiffAppendix(d)
	if err != nil {
		return exec.Handle{}, err
	}
	prompt += appendix
	// A declared seed_from is resolved here, before anything runs: the id it
	// names must be an open proposal or the dispatch would start on the wrong
	// basis. See seed.go.
	seedID, err := rt.sealedSeed(d, lane)
	if err != nil {
		return exec.Handle{}, err
	}
	params := paramsFor(d.Node)
	params.SeedFrom = seedID
	req := dispatch.DispatchRequest{
		Description: descriptionFor(d.Node),
		Prompt:      prompt,
		Lane:        lane,
		Params:      params,
		Timeout:     d.Timeout,
		Runner:      rt.Runner,
	}
	if lane == dispatch.LaneProposal {
		// A proposal sealed by a run that cannot settle it is a leak the
		// scheduler's linearity guard would only catch at the end; refuse at
		// the door instead, before any work starts.
		if rt.Retained == nil || rt.Retained.Proposals == nil {
			return exec.Handle{}, fmt.Errorf(
				"workflow/host: node %s dispatches on the proposal lane but no retained proposal runtime is configured; sealing needs the session's retained runtime and settle needs its registry",
				d.Node.Path)
		}
		req.Retained = rt.Retained
	}
	if lane == dispatch.LaneReport && rt.Retained != nil {
		// Reports honor the configured dispatch-boundary retry policy, which
		// lives on the retained runtime (yaah-apjo). Attaching it lets a
		// workflow report fall back to the retained world ladder instead of
		// entering Run with no runtime and silently taking the one-attempt
		// policy.
		req.Retained = rt.Retained
	}

	runCtx, runCancel := context.WithCancel(ctx)
	cancel := runCancel
	// The run's wall-clock budget is the lane's problem, not the reducer's:
	// the scheduler has no timers, so it hands the deadline here, where it
	// can actually stop work in flight. The composite cancel closes over
	// runCancel by its own binding — rebinding `cancel` to a closure that
	// calls `cancel` would recurse into itself forever.
	if !d.Deadline.IsZero() {
		dlCtx, dlCancel := context.WithDeadline(runCtx, d.Deadline)
		cancel = func() { dlCancel(); runCancel() }
		runCtx = dlCtx
	}
	// The envelope names the dispatch it describes, so a trace joins request
	// and completion on the same id the scheduler minted.
	runCtx = jobs.WithDispatchID(runCtx, d.DispatchID)
	runCtx = observability.WithWorkflowAttrs(runCtx, observability.WorkflowNodeAttrs{
		RunID:      rt.runID,
		NodeID:     d.Node.ID,
		NodePath:   d.Node.Path,
		NodeKind:   string(d.Node.Kind),
		Lane:       string(lane),
		Attempt:    d.Attempt,
		DispatchID: d.DispatchID,
	})

	rt.mu.Lock()
	rt.cancels[d.DispatchID] = cancel
	rt.requests = append(rt.requests, req)
	rt.mu.Unlock()

	go func() {
		defer cancel()
		res, err := dispatch.Run(runCtx, req)
		rt.store(d.DispatchID, envelopeToCompletion(res, d, err))
	}()
	return exec.Handle{DispatchID: d.DispatchID}, nil
}

// Completed reports the stored envelope for a started attempt. The answer is
// stable once given, which is what lets the scheduler poll the head of its
// dispatch order until that attempt's turn to commit arrives.
//
// Reading a stored envelope also consumes its wake generation: the scheduler
// observes completions through this call — a head commit, clearOrphanItem's
// drain of a decided join's item, a deadline poll — not only through Block,
// and a wake for an envelope the scheduler has already observed would hand a
// later Block news nobody can act on. That is the stale wake whose nil with
// nothing completable made the driver abort healthy heads with
// "Runtime.Block returned with no completable attempt" (uwgz). The consume is
// coarse — it syncs to the current storeSeq, and it fires on any stored read,
// including a cancelled handle's late envelope, which carries no generation of
// its own — because any generation it absorbs belongs to an attempt the
// scheduler polls every cycle through this same call, so its news cannot be
// lost, only its redundant wake. The one discipline this imposes on a caller
// that arms Block after polling: re-sample the attempt it waits on after the
// last poll, or a wake its own poll consumed could strand a completed head on
// a channel nothing will close — commitHead's post-poll re-sample is that
// discipline (Robin r1 on PR #633).
func (rt *Runtime) Completed(h exec.Handle) (exec.Completion, bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	c, ok := rt.completions[h.DispatchID]
	if ok {
		rt.seenSeq = rt.storeSeq
	}
	return c, ok
}

// Block waits until at least one started attempt has become completable, until
// the deadline (zero means none), or ctx is done. A completion and an elapsed
// deadline both return nil; returning nil with neither is a door malfunction
// the scheduler treats as an error, and a run that spins on it is the failure
// this door must not produce. The guarantee is the stored-completion sequence:
// Block consumes any store it has not reported yet before arming, so a
// completion that landed between the scheduler's Completed check and this call
// returns immediately; a store that lands after arming closes the channel this
// wait holds. A nil therefore means either a real completion is available to
// re-sample or a deadline elapsed; every nil path consumes the generation it
// consumed the wait for, and Completed consumes the generation of every
// envelope it reports, so a later head never sees a stale wake.
func (rt *Runtime) Block(ctx context.Context, until time.Time) error {
	rt.mu.Lock()
	if rt.storeSeq > rt.seenSeq {
		rt.seenSeq = rt.storeSeq
		rt.mu.Unlock()
		return nil
	}
	ch := rt.wake
	rt.mu.Unlock()

	consume := func() {
		rt.mu.Lock()
		rt.seenSeq = rt.storeSeq
		rt.mu.Unlock()
	}
	if until.IsZero() {
		select {
		case <-ch:
			consume()
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	d := time.Until(until)
	if d <= 0 {
		consume()
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ch:
		consume()
		return nil
	case <-t.C:
		// A store may land as the deadline fires and select may pick the
		// timer; consume it here so the next head cannot see a stale wake.
		consume()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Cancel stops a running attempt. The scheduler's state does not wait for the
// world to agree: the node is cancelled when the request is made, so the door
// only has to report whether it could actually ask.
func (rt *Runtime) Cancel(h exec.Handle) error {
	rt.mu.Lock()
	cancel, ok := rt.cancels[h.DispatchID]
	if ok {
		rt.cancelled[h.DispatchID] = true
		// If the envelope landed just before the cancel, consume its wake:
		// the scheduler has stopped polling this handle, so a later Block
		// must not report a store nobody will commit.
		if _, stored := rt.completions[h.DispatchID]; stored {
			rt.seenSeq = rt.storeSeq
		}
	}
	rt.mu.Unlock()
	if !ok {
		return fmt.Errorf("workflow/host: cancel for unknown dispatch %q", h.DispatchID)
	}
	cancel()
	return nil
}

// DefaultSettleStrategy is the runtime default for an apply whose node
// declared no policy (yaah-0u0v.13). Validate deliberately does not
// materialize an empty SettlePolicy — the default is a runtime fact, and
// this is the one place it is named.
const DefaultSettleStrategy = "path_disjoint"

// Settle disposes of one proposal through the lane's existing settlement
// runtime (yaah-0u0v.13). This is an adapter, not a second implementation:
// the scheduler resolved the refs, enforced linearity, and picked the verb;
// the door only translates the request into dispatch.Settle and translates
// the Settlement back into the facts the reducer reads. Every conflict
// detail dispatch.Settle reports — overlap paths, strategy — is preserved,
// because on_conflict: stop must halt with a machine-readable conflict.
func (rt *Runtime) Settle(ctx context.Context, req exec.SettleRequest) (exec.Settled, error) {
	out := exec.Settled{ProposalID: req.ProposalID, Producer: req.Producer, Action: req.Verb}
	if rt.Retained == nil || rt.Retained.Proposals == nil {
		out.Status = "error"
		out.Error = "workflow/host: settle without a retained proposal registry"
		out.LeftOpen = true
		return out, errors.New(out.Error)
	}
	var verb dispatch.SettleVerb
	switch req.Verb {
	case "select":
		verb = dispatch.SettleSelect
	case "apply":
		verb = dispatch.SettleApply
	case "release":
		verb = dispatch.SettleRelease
	case "discard":
		verb = dispatch.SettleDiscard
	default:
		out.Status = "error"
		out.Error = fmt.Sprintf("workflow/host: %q is not a settlement verb; the vocabulary is select|apply|release|discard", req.Verb)
		out.LeftOpen = true
		return out, errors.New(out.Error)
	}
	strategy := string(req.Policy)
	if strategy == "" {
		strategy = DefaultSettleStrategy
	}
	s, err := dispatch.Settle(ctx, rt.Retained.Proposals, req.ProposalID, verb, dispatch.SettleOpts{Strategy: strategy})
	env := s.Envelope()
	out.Status = env.Status
	out.Outcome = s.Outcome.String()
	out.Files = env.Files
	for _, c := range env.Conflicts {
		out.Conflicts = append(out.Conflicts, c.Paths...)
	}
	if env.Status != "settled" || err != nil {
		// A conflict or error leaves the proposal undisposed; the reducer
		// decides what that means for the run under its on_conflict policy.
		out.LeftOpen = true
	}
	if err != nil {
		if out.Error == "" {
			out.Error = err.Error()
		}
		return out, err
	}
	return out, nil
}

// Backoff waits out a node's declared retry delay.
func (rt *Runtime) Backoff(ctx context.Context, d time.Duration) error {
	if rt.Wait != nil {
		return rt.Wait(ctx, d)
	}
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Now reads the door clock.
func (rt *Runtime) Now() time.Time {
	if rt.Clock != nil {
		return rt.Clock()
	}
	return time.Now()
}

// Requests returns the dispatch requests the door has submitted, in start
// order. Tests read the rendered prompt and the resolved overrides back out of
// it, which is the only way to check what the lane was actually asked for.
func (rt *Runtime) Requests() []dispatch.DispatchRequest {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return append([]dispatch.DispatchRequest(nil), rt.requests...)
}

// store records one completion and wakes any waiting Block. The scheduler never
// polls a dispatch it did not start, so a completion arriving after a cancel is
// dropped by the reducer's own state; keeping the record is harmless and lets a
// late envelope be observed in a test.
func (rt *Runtime) store(id string, c exec.Completion) {
	rt.mu.Lock()
	rt.completions[id] = c
	if rt.cancelled[id] {
		// A late envelope from an attempt the scheduler already stopped
		// polling: record it, but never wake a Block with it.
		rt.mu.Unlock()
		return
	}
	rt.storeSeq++
	close(rt.wake)
	rt.wake = make(chan struct{})
	rt.mu.Unlock()
}

// judgeFor returns the judge payload of a node that dispatches its judge as
// the attempt: a select or gate whose policy/declaration sends a verdict
// delegate. The scheduler hands such a node to the door with Node still
// pointing at the container, so the door must read the prompt and role from
// the judge payload, not from the container's own (empty) delegate fields.
func judgeFor(n *ir.Node) *ir.Judge {
	if n == nil || n.Judge == nil {
		return nil
	}
	switch n.Kind {
	case ir.KindSelect, ir.KindGate:
		return n.Judge
	}
	return nil
}

// laneFor resolves the node's lane onto the one lane this door dispatches.
func laneFor(n *ir.Node) (dispatch.Lane, error) {
	switch n.Lane {
	case ir.LaneReport:
		return dispatch.LaneReport, nil
	case "":
		// An undeclared lane runs as a report: the workflow document states
		// no proposal, and a run that sealed one would owe a settlement verb
		// this bead does not have.
		return dispatch.LaneReport, nil
	case ir.LaneProposal:
		return dispatch.LaneProposal, nil
	}
	return "", fmt.Errorf("workflow/host: node %s declares unknown lane %q", n.Path, string(n.Lane))
}

// renderPrompt renders the node's compiled prompt template against the scope
// snapshot the scheduler took at start time. Segments are walked, never
// re-parsed: a malformed reference was a resolve failure (WF001) long before
// it could reach here.
func renderPrompt(d exec.Dispatch) (string, error) {
	prompt := d.Node.Prompt
	if j := judgeFor(d.Node); j != nil {
		prompt = j.Prompt
	}
	if prompt == nil {
		return "", fmt.Errorf("workflow/host: node %s has no prompt to dispatch", d.Node.Path)
	}
	res, err := prompt.Render(d.Scope, ir.RenderOptions{
		// The node's prompt is the sub-agent's entire instruction here: the
		// door has no dereference tool, so an oversized interpolation could
		// not be fetched later and must not ride as a preview. The threshold
		// is headroom for report-sized collects, not a parking place — a
		// value that still crosses it is a refusal below.
		HandleThreshold: 1 << 20,
		PreviewBytes:    32 << 10,
	})
	if err != nil {
		return "", fmt.Errorf("workflow/host: node %s prompt: %w", d.Node.Path, err)
	}
	if len(res.Handles) > 0 {
		// A handle means the rendered prompt is a preview of the value, and
		// the door cannot dereference it: dispatching would run the sub-agent
		// on a silently cut instruction — the failure this door refuses
		// rather than produces. The names and sizes are in the error so the
		// author can restructure (aggregate, split the fan-out, raise the
		// run's own budget) instead of debugging a model that only saw part
		// of its instruction.
		detail := make([]string, 0, len(res.Handles))
		for _, h := range res.Handles {
			detail = append(detail, fmt.Sprintf("%s (%d bytes)", h.Ref, h.Size))
		}
		return "", fmt.Errorf("workflow/host: node %s prompt interpolates value(s) over the %d-byte prompt budget: %s; the door has no dereference, so the instruction would dispatch truncated",
			d.Node.Path, 1<<20, strings.Join(detail, ", "))
	}
	if res.Text == "" {
		return "", fmt.Errorf("workflow/host: node %s prompt renders empty", d.Node.Path)
	}
	return res.Text, nil
}

// seedDeclined reports the delegate bindings this lane cannot honor yet.
// seed_from is honored for a proposal-lane dispatch (seed.go); every other
// reading of it — a report dispatch has no world of its own to seed, and
// dispatch.Run refuses the request outright — stays declined.
func seedDeclined(n *ir.Node) string {
	switch {
	case n.SeedFrom != nil && n.Lane != ir.LaneProposal:
		return "seed_from"
	case n.ContinueFrom != nil:
		return "continue_from"
	case n.ForkFrom != nil:
		return "fork_from"
	}
	return ""
}

func descriptionFor(n *ir.Node) string {
	if n.ID != "" {
		return "workflow step " + n.ID
	}
	return "workflow step " + n.Path
}

// paramsFor maps the node's per-dispatch overrides onto the sub-agent params.
// Every field left zero means "the role and configuration decide" — the door
// adds no defaults of its own, which is the same rule exec.Limits follows.
func paramsFor(n *ir.Node) jobs.SubAgentParams {
	role := n.Role
	if j := judgeFor(n); j != nil {
		role = j.Role
	}
	p := jobs.SubAgentParams{
		Role:     role,
		Provider: n.Provider,
		Model:    n.Model,
	}
	if n.TimeoutSeconds != nil && *n.TimeoutSeconds > 0 {
		p.TimeoutSeconds = *n.TimeoutSeconds
	}
	if n.MaxTurns != nil && *n.MaxTurns > 0 {
		p.MaxToolTurns = *n.MaxTurns
	}
	// A declared output schema is the author's statement that the result is
	// structured JSON. It rides the existing response-contract machinery —
	// json_mode sets the provider response_format, the role's contract block
	// shapes the answer, and the envelope's `contract` block carries the
	// verdict (yaah-was9.2). This package runs no second validator: the
	// verdict is mirrored into exec.Completion and recorded as-is.
	if n.Output != nil && n.Output.Schema != "" {
		p.JSONMode = true
	}
	return p
}

// envelopeToCompletion maps the one dispatch result envelope onto the
// scheduler's mirror. The status, stop reason, and recovery block are taken
// verbatim — the scheduler's retry rule reads envelope.recovery.retryable and
// nothing else, so deriving a retryability here would be a second retry brain.
func envelopeToCompletion(res dispatch.DispatchResult, d exec.Dispatch, runErr error) exec.Completion {
	env := res.Envelope()
	c := exec.Completion{
		Status:     env.Status,
		DispatchID: env.DispatchID,
		Role:       env.Role,
		Lane:       env.Lane,
		World:      env.World,
		Model:      env.Model,
		DurationMs: env.DurationMs,
		StopReason: env.StopReason,
		ProposalID: env.ProposalID,
		Result:     env.Result,
		Error:      env.Error,
		Partial:    env.Partial,
	}
	if c.DispatchID == "" {
		c.DispatchID = d.DispatchID
	}
	if c.Role == "" {
		c.Role = d.Node.Role
		if j := judgeFor(d.Node); j != nil {
			c.Role = j.Role
		}
	}
	if c.Lane == "" {
		c.Lane = string(d.Node.Lane)
	}
	if env.Recovery != nil {
		c.Recovery = &exec.Recovery{Retryable: env.Recovery.Retryable, Recommended: env.Recovery.Recommended}
	}
	if env.Contract != nil {
		c.Contract = &exec.Contract{Name: env.Contract.Name, Status: env.Contract.Status}
	}
	if runErr != nil {
		// dispatch.Run returned before any sub-agent ran: a refused input, a
		// missing runner. There is no envelope assertion behind it, so no
		// recovery block is stated — absent is not a licence to retry.
		c.Status = exec.StatusError
		if c.Error == "" {
			c.Error = runErr.Error()
		}
		c.Recovery = nil
	}
	return c
}

// Artifact is one emit node's declared artifact, written by this package after
// the run recorded it.
type Artifact struct {
	// NodePath and Name identify the producing emit node and its output
	// binding.
	NodePath string `json:"node_path"`
	Name     string `json:"name,omitempty"`
	// Declared is the world-relative path as the document wrote it; Path is
	// the host path it was resolved to under the artifact root.
	Declared string `json:"declared_path"`
	Path     string `json:"path"`
	Bytes    int    `json:"bytes"`
}

// Calls is the registry a call node's `workflow` name resolves against. The
// name exists so Options reads as configuration; there is exactly one
// implementation — what --workflow-root loaded, validated, and resolved
// (yaah-0u0v.23).
type Calls = *registry.Registry

// Options configures one run.
type Options struct {
	// Graph is the resolved graph. Required.
	Graph *ir.Graph
	// RunID labels the run; empty asks the scheduler to mint one from the
	// graph name.
	RunID string
	// Params binds the workflow's declared parameters. Execute uses these.
	// Resume ignores them: it executes under the checkpoint's recorded
	// parameters, which are the values the run actually started with.
	Params map[string]any
	// Runner is the sub-agent runner the door dispatches through. Required.
	Runner jobs.TaskRunner
	// Retained wires the session's retained-proposal runtime (yaah-0u0v.13).
	// Required for proposal-lane delegates and settle nodes; nil declines both
	// at the door with an honest error rather than sealing proposals nobody
	// can settle.
	Retained *dispatch.RetainedRuntime
	// ArtifactRoot is the directory an emit node's declared artifact path is
	// resolved under. A configured root always wins. Empty means the run's
	// own default — <WorkspaceRoot>/.yaah/workflow-artifacts/<run-id>/ — so
	// an emit node's file is written rather than declined: a run's failure
	// report must not be lost to a flag the caller forgot (yaah-f1ml). See
	// defaultArtifactRoot.
	ArtifactRoot string
	// WorkspaceRoot is the tree the run works in: the base the default
	// artifact root is relative to. Empty means the process working
	// directory, which is the same rule an empty runner workdir follows.
	//
	// The resolved value is made absolute and persisted in the run's
	// checkpoint (yaah-vzsw), so a resume repairs the run's artifacts in the
	// ORIGINAL tree: on Resume an empty value inherits the recorded root
	// instead of the resume process's directory. A non-empty value always
	// wins, which is how a caller overrides a moved tree.
	WorkspaceRoot string

	// Calls is the subworkflow registry a call node's name resolves against
	// (yaah-0u0v.23): what --workflow-root loaded, validated, and resolved.
	// Nil refuses every call at the door with an honest error — a document
	// with call nodes was validated against a registry, and running it
	// without one would be a run the validators never approved.
	Calls Calls

	// callFrames is the workflow-name path a nested run is composed under
	// (yaah-0u0v.23). Set by Runtime.Call only; the root's stays empty. It
	// travels on Options because the depth guards are composition-scoped: a
	// child's Runtime is a new door, and without carrying the frames each
	// level would see only its own slice of the path.
	callFrames []string

	// Store is the durable projection of the run (yaah-0u0v.16). Nil means the
	// run keeps no state between processes, which is what a one-shot run does;
	// a run that has a store can be killed and resumed.
	Store exec.Store
	// SpecHash and SpecPath identify the document the graph was resolved from.
	// The hash is what a resume compares before continuing a run, and the path
	// is what `yaah workflow resume <run_id>` re-reads when it is not given one.
	SpecHash string
	SpecPath string

	// Door overrides the runtime the run executes against (yaah-0u0v.25).
	// Nil composes the dispatch door from Runner, which is the only supported
	// door for real work; the one caller that sets it is `workflow run
	// --replay`, whose door answers from a recorded run's checkpoint. A
	// replay door needs no Runner, which is the point: a replay that could
	// reach a model would not be a replay.
	Door exec.Runtime

	// Progress, when non-nil, receives each committed lifecycle event's
	// projection as the run executes (see exec.Config.Progress). It is the
	// live-progress seam for a caller with a view (workflow-in-session Scope
	// B): node_ready, dispatch_started, node_succeeded, node_failed,
	// node_skipped, node_cancelled, run_started, run_finished, and the
	// scheduler's mechanical facts, in the order they were committed.
	Progress func(exec.ProgressEvent)

	// Now and Wait override the door's clock and backoff for deterministic
	// tests.
	Now  func() time.Time
	Wait func(ctx context.Context, d time.Duration) error
}

// Result is one finished workflow run: the scheduler's result, the artifacts
// this package wrote, and the door-side facts the reducer cannot know.
type Result struct {
	Run       exec.Result `json:"run"`
	Artifacts []Artifact  `json:"artifacts"`
	// Warnings are door-side facts: a declined artifact write, a binding the
	// shared report lane could not honor. The reducer's own warnings (an
	// unevaluated `when` guard) are on Run.Warnings.
	Warnings []string `json:"warnings"`

	// Runtime is the door that ran the work, kept so a caller can read the
	// requests it submitted.
	Runtime *Runtime `json:"-"`
}

// Requests returns the dispatch requests the door submitted, in start order.
func (r Result) Requests() []dispatch.DispatchRequest {
	if r.Runtime == nil {
		return nil
	}
	return r.Runtime.Requests()
}

// Execute runs the graph to a terminal state and then writes the artifacts the
// run declared. The scheduler's ordering, budgets, retries, and event log are
// entirely exec's; nothing here mutates run state.
func Execute(ctx context.Context, opts Options) (Result, error) {
	if opts.Graph == nil {
		return Result{}, errors.New("workflow/host: nil graph")
	}
	// The tree the run works in is resolved once, here, as an absolute path:
	// it is the base of the default artifact root AND it is persisted with
	// every checkpoint, so a resume in another process repairs this run's
	// artifacts in this directory rather than in the directory that process
	// was started from (yaah-vzsw). A fresh run records nothing to inherit.
	opts.WorkspaceRoot = resolvedWorkspaceRoot(opts.WorkspaceRoot, "")
	rt := opts.Door
	var real *Runtime
	if rt == nil {
		if opts.Runner == nil {
			return Result{}, errors.New("workflow/host: no sub-agent runner configured")
		}
		real = NewRuntime(opts.Runner)
		real.Retained = opts.Retained
		real.Clock = opts.Now
		real.Wait = opts.Wait
		real.calls = opts.Calls
		real.runStore = opts.Store
		real.artifactRoot = opts.ArtifactRoot
		real.workspaceRoot = opts.WorkspaceRoot
		real.callFrames = opts.callFrames
		rt = real
	}
	ctx, progress, finishRun := startRunTelemetry(ctx, opts.Progress, opts.SpecPath)
	cfg := exec.Config{
		RunID:    opts.RunID,
		Params:   opts.Params,
		Limits:   exec.LimitsFromBudgets(opts.Graph.Budgets),
		SpecHash: opts.SpecHash,
		SpecPath: opts.SpecPath,
		// The resolved tree travels with the run so the record states where
		// its artifacts belong (yaah-vzsw).
		WorkspaceRoot: opts.WorkspaceRoot,
		Store:         opts.Store,
		Progress:      progress,
		// Guard stays nil: `when` selectors are evaluated by the value-plumbing
		// bead (yaah-0u0v.13). exec.New records that every guarded node was
		// scheduled as if its guard passed in Result.Warnings, so the gap is
		// visible in the run's own output rather than being papered over with
		// a half-evaluator here.
	}
	run, err := exec.New(opts.Graph, rt, cfg)
	if err != nil {
		finishRun(exec.Result{}, err)
		return Result{}, err
	}
	if real != nil {
		real.runID = run.RunID()
	}
	res, err := run.Execute(ctx)
	finishRun(res, err)
	out := Result{
		Run: res,
		// A replay door is not the dispatch door: Result.Runtime stays nil
		// for it, so Requests() reports an empty answer set rather than a
		// type it cannot hold.
		Runtime: real,
	}
	if err != nil {
		return out, err
	}
	return finish(opts, out)
}

// Resume continues a run from its durable state (yaah-0u0v.16). The nodes that
// had terminated stay terminated, the ones that were waiting stay waiting, and
// only the work the record does not already show is dispatched — which is what
// makes a killed fan-out resumable without duplicating dispatches or
// settlements.
//
// The document must be the one the run was started from: exec.Resume compares
// opts.SpecHash against the recorded hash and refuses a mismatch with
// exec.ErrSpecHashMismatch. Parameters come from the run's own record, not from
// opts: templates already rendered against them, and a run resumed under other
// values would be a different run with the same id. opts.RunID is ignored for the
// same reason — the id is the identity of the run being resumed.
func Resume(ctx context.Context, opts Options, runID string) (Result, error) {
	if opts.Graph == nil {
		return Result{}, errors.New("workflow/host: nil graph")
	}
	if opts.Runner == nil {
		return Result{}, errors.New("workflow/host: no sub-agent runner configured")
	}
	if opts.Store == nil {
		return Result{}, errors.New("workflow/host: resume needs a run store; no run state is readable without one")
	}
	cp, err := opts.Store.LoadCheckpoint(ctx, runID)
	if err != nil {
		return Result{}, err
	}
	// The run's own tree is the authority when the caller named none: one run's
	// artifacts belong in ONE directory, and the directory a resume process
	// happens to run from is not a fact about the run (yaah-vzsw). An explicit
	// caller value still wins, and a record that carries none keeps today's
	// process-cwd fallback.
	opts.WorkspaceRoot = resolvedWorkspaceRoot(opts.WorkspaceRoot, cp.WorkspaceRoot)
	rt := NewRuntime(opts.Runner)
	rt.Retained = opts.Retained
	rt.Clock = opts.Now
	rt.Wait = opts.Wait
	rt.calls = opts.Calls
	rt.runStore = opts.Store
	rt.artifactRoot = opts.ArtifactRoot
	rt.workspaceRoot = opts.WorkspaceRoot
	rt.callFrames = opts.callFrames
	ctx, progress, finishRun := startRunTelemetry(ctx, opts.Progress, opts.SpecPath)
	cfg := exec.Config{
		RunID:    runID,
		Limits:   exec.LimitsFromBudgets(opts.Graph.Budgets),
		SpecHash: opts.SpecHash,
		SpecPath: opts.SpecPath,
		// The resumed run carries the tree it is actually working in, so its
		// own checkpoints keep stating the same directory (yaah-vzsw).
		WorkspaceRoot: opts.WorkspaceRoot,
		Store:         opts.Store,
		Progress:      progress,
	}
	run, xerr := exec.Resume(opts.Graph, rt, cfg, cp)
	if xerr != nil {
		finishRun(exec.Result{}, xerr)
		return Result{}, xerr
	}
	rt.runID = run.RunID()
	res, xerr := run.Execute(ctx)
	finishRun(res, xerr)
	out := Result{
		Run:     res,
		Runtime: rt,
	}
	if xerr != nil {
		return out, xerr
	}
	return finish(opts, out)
}

// finish appends the door-side facts a resumed run shares with a fresh one: the
// declines the lane could not honor and the artifacts the run declared. Writing
// artifacts again on a resume is idempotent by construction — the file is
// rewritten from the value the run recorded — so a partially written artifact set
// is repaired rather than duplicated.
func finish(opts Options, out Result) (Result, error) {
	// A node declined at the door for a seed binding, a proposal lane, or an
	// unrenderable prompt is already reported as a runtime_error on the node;
	// the warnings below cover what ran but did not get everything it asked
	// for.
	out.Warnings = append(out.Warnings, declinedNodes(opts.Graph, out.Run)...)
	arts, warns, werr := writeArtifacts(artifactRootOf(opts, out.Run.RunID), out.Run)
	out.Artifacts = arts
	out.Warnings = append(out.Warnings, warns...)
	if werr != nil {
		return out, werr
	}
	return out, nil
}

// declinedNodes names the nodes the document asked this lane to run that carry
// a binding .12 does not honor yet. A node that failed at the door already has
// its reason on its state; this covers the silent-degradation cases: a world,
// grants, or a network posture a shared report dispatch cannot provide.
func declinedNodes(g *ir.Graph, res exec.Result) []string {
	byPath := map[string]*exec.NodeState{}
	for _, n := range res.Nodes {
		byPath[n.Path] = n
	}
	var out []string
	for _, n := range g.Steps {
		if n == nil || n.Kind != ir.KindDelegate {
			continue
		}
		st := byPath[n.Path]
		if st == nil || st.State != exec.StateSucceeded {
			continue
		}
		if f := seedDeclined(n); f != "" {
			out = append(out, fmt.Sprintf("%s: %s needs the retained lane and the settlement verbs (yaah-0u0v.13); the node ran without it", n.Path, f))
		}
		var unenforced []string
		if n.World != "" {
			unenforced = append(unenforced, "world: "+n.World)
		}
		if n.Network != "" {
			unenforced = append(unenforced, "network: "+string(n.Network))
		}
		if len(n.Grants) > 0 {
			unenforced = append(unenforced, fmt.Sprintf("%d grant(s)", len(n.Grants)))
		}
		if len(unenforced) > 0 {
			out = append(out, fmt.Sprintf("%s: ran on the shared report lane, so %s could not be enforced",
				n.Path, strings.Join(unenforced, ", ")))
		}
	}
	return out
}

// writeArtifacts writes one file per succeeded emit node that declared an
// artifact path, and nothing else. The restriction is the point: the paths come
// from the resolved document, are resolved lexically under root, and must still
// name a path inside it after cleaning, so a declared `../../etc/passwd` is a
// refusal and not a write. An empty root declines every write and reports it —
// silently skipping an artifact the author declared is the failure mode this
// package exists to avoid, and after yaah-f1ml an empty root means only that no
// directory could be named at all (see defaultArtifactRoot), never that the
// caller left a flag out.
func writeArtifacts(root string, res exec.Result) ([]Artifact, []string, error) {
	succeeded := map[string]bool{}
	for _, n := range res.Nodes {
		succeeded[n.Path] = n.State == exec.StateSucceeded
	}
	var (
		arts  []Artifact
		warns []string
		first error
	)
	for _, o := range res.Outputs {
		if o.Artifact == "" || !succeeded[o.NodePath] {
			continue
		}
		if root == "" {
			warns = append(warns, fmt.Sprintf(
				"%s: artifact %s not written — no artifact directory could be determined for run %s",
				o.NodePath, o.Artifact, res.RunID))
			continue
		}
		target, err := resolveArtifact(root, o.Artifact)
		if err != nil {
			if first == nil {
				first = err
			}
			warns = append(warns, fmt.Sprintf("%s: %v", o.NodePath, err))
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		if err := os.WriteFile(target, []byte(o.Value), 0o644); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		arts = append(arts, Artifact{
			NodePath: o.NodePath,
			Name:     o.Name,
			Declared: o.Artifact,
			Path:     target,
			Bytes:    len(o.Value),
		})
	}
	return arts, warns, first
}

// defaultArtifactDir is the .yaah state directory emit artifacts land under when
// the caller configured no --artifact-root: relative to the run's workspace, so
// a run's own report file sits with the rest of the run's state (yaah-f1ml).
var defaultArtifactDir = filepath.Join(".yaah", "workflow-artifacts")

// artifactRootOf resolves the directory the run's declared artifact paths
// resolve under: the configured root when the caller named one, else the run's
// own default.
func artifactRootOf(opts Options, runID string) string {
	if opts.ArtifactRoot != "" {
		return opts.ArtifactRoot
	}
	root := defaultArtifactRoot(opts.WorkspaceRoot, runID)
	// A one-shot run (no store) with the deterministic minted id
	// "workflow:<graph>" would otherwise reuse ONE directory across runs of
	// the same document and silently overwrite the previous run's artifacts —
	// the only persisted output of a one-shot run (Robin round 2 on PR #590).
	// Fold a per-execution nonce into the directory for that form only:
	// durable runs carry a unique id (runIdentify adds a timestamp/random), so
	// their directories stay stable and a resume repairs in place.
	if root != "" && opts.Store == nil && strings.HasPrefix(runID, "workflow:") {
		root += fmt.Sprintf("-%x", time.Now().UnixNano())
	}
	return root
}

// resolvedWorkspaceRoot is the tree a run (or a resume of one) works in, made
// absolute. Three inputs, in priority order: the caller's requested root, the
// root a checkpoint RECORDED (yaah-vzsw), and the process working directory.
// The recording is what makes a resume cwd-independent; the fallback is what an
// old checkpoint, or a caller that keeps no state, still gets. Abs — not
// EvalSymlinks — is the only normalization applied: the recorded path must be
// the one string that names the directory, and resolving links would rewrite it
// into a different (if equivalent) tree than the one the run recorded. If even
// Abs fails, the answer is "" rather than the raw (possibly relative) root: a
// relative root persisted here would resolve against a different cwd on a later
// resume, defeating the portability guarantee, so callers decline the artifact
// write and resume falls back instead (Robin round 2, yaah-vzsw).
func resolvedWorkspaceRoot(requested, recorded string) string {
	root := requested
	if root == "" {
		root = recorded
	}
	if root == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return ""
		}
		return cwd
	}
	if abs, err := filepath.Abs(root); err == nil {
		return abs
	}
	return ""
}

// defaultArtifactRoot is <workspace>/.yaah/workflow-artifacts/<run-id>/. The
// workspace is the caller's when it named one; the production callers
// (Execute/Resume) resolve it up front via resolvedWorkspaceRoot, so the
// process-working-directory fallback below is reached only by a direct caller
// that passes an empty workspace (and the unit test that pins it). The run id
// is reduced to a single path segment: an id the caller wrote (--run-id) must
// not steer a write out of the .yaah state tree. An empty answer means no
// directory could be named — an unusable workspace or a run id with no
// path-safe content — and the caller then reports the artifact it skipped
// rather than writing somewhere it cannot name.
func defaultArtifactRoot(workspace, runID string) string {
	segment, ok := artifactRunSegment(runID)
	if !ok {
		return ""
	}
	if workspace == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return ""
		}
		workspace = cwd
	}
	return filepath.Join(workspace, defaultArtifactDir, segment)
}

// artifactRunSegment reduces a run id to one path segment: ASCII letters,
// digits, '.', '-', '_', and '!' survive — '!' is what exec.ChildRunID joins a
// parent id and a node path with — and everything else, a ':' from a minted id
// or a separator from a caller's --run-id, becomes '-'. filepath.IsLocal then
// rejects the forms that name a directory other than a child ("", ".", "..").
// The cap keeps the segment inside every filesystem's name limit. A one-shot
// run's minted id is just "workflow:<graph-name>" (no timestamp — runIdentify
// adds one only for durable runs), so per-execution uniqueness for that form
// is artifactRootOf's job, not this function's. When sanitizing changes
// the id — a replaced character, a trimmed trailing dot, or a truncation — a
// short digest of the ORIGINAL id rides the segment, so two distinct ids that
// sanitize alike ("a/b" and "a-b", "a." and "a", two long ids with one prefix)
// still name distinct directories instead of overwriting each other's
// artifacts (Robin on PR #590).
func artifactRunSegment(runID string) (string, bool) {
	var b strings.Builder
	for _, r := range runID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '-', r == '_', r == '!':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	name := b.String()
	const maxSegment = 120
	// A name may not end in '.': Windows drops the trailing dot, which would
	// make the directory the segment names differ from the one recorded.
	// Trim BEFORE deciding whether sanitizing changed the id, so ids that
	// differ only by trailing dots ("a." vs "a") still get distinct digests
	// (Robin round 2 on PR #590).
	trimmed := strings.TrimRight(name, ".")
	if trimmed == "" {
		return "", false
	}
	suffix := ""
	if trimmed != runID || len(name) > maxSegment {
		sum := sha256.Sum256([]byte(runID))
		suffix = "-" + hex.EncodeToString(sum[:])[:8]
	}
	if len(trimmed)+len(suffix) > maxSegment {
		trimmed = trimmed[:maxSegment-len(suffix)]
	}
	name = trimmed + suffix
	if !filepath.IsLocal(name) {
		return "", false
	}
	return name, true
}

// resolveArtifact turns a declared world-relative path into a host path under
// root. filepath.IsLocal rejects absolute paths, parent traversals, and (on
// Windows) drive and UNC forms in one portable call; the Rel check is defense
// in depth against a future change to the join. Containment is deliberately
// lexical: an artifact path is an authoring declaration, not a sandbox
// boundary, so symlinks are not resolved here.
func resolveArtifact(root, declared string) (string, error) {
	if declared == "" {
		return "", errors.New("artifact path is empty")
	}
	local := filepath.FromSlash(declared)
	if filepath.IsAbs(local) {
		return "", fmt.Errorf("artifact path %q is absolute; a workflow declares world-relative paths", declared)
	}
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("artifact path %q escapes the artifact root %s", declared, root)
	}
	base := filepath.Clean(root)
	target := filepath.Join(base, local)
	rel, err := filepath.Rel(base, target)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("artifact path %q escapes the artifact root %s", declared, root)
	}
	return target, nil
}
