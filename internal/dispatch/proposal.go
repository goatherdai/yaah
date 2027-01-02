package dispatch

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/reportpage"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/toolargs"
)

// ProposalTool settles retained sub-agent proposals (Plan 7 Phase 2). A retained
// dispatch runs a sub-agent in its bound world — an isolated git worktree, or a
// per-dispatch container — and seals the work into a proposal; the orchestrator
// reads it and settles it once. A worktree proposal settles through the kernel's
// state-based verbs: select (fast-forward), apply (three-way, path-disjoint),
// release (export the delta, then tear the worktree down), or discard (throw it
// away and remove its worktree). A container proposal settles as a GitDelta
// manifest: select (fast-forward onto the dispatch basis), apply (whole-path,
// path-disjoint), release (export the manifest), or discard. The verbs mirror
// Goatherd's run select | apply | release | discard.
type ProposalTool struct {
	// Proposals is the session's registry of open proposals, created by
	// runner.NewDelegateTool alongside the retained runtime and passed to this
	// tool at wiring. A session can only ever list, show, or settle its own
	// proposals (yaah-yox). Required: without it the tool refuses to execute
	// rather than falling back to a shared registry.
	Proposals *ProposalRegistry
	// Runtime is the session's retained runtime (runner + scopes), needed to
	// re-run a proposal for continue/fork. Nil leaves settlement available and
	// refuses continue/fork rather than guessing a runner.
	Runtime *RetainedRuntime
	// WorkUnits, when non-nil, routes a proposal id to the work unit that
	// owns it. Proposals and Runtime above are the single-unit fallback.
	WorkUnits *WorkUnitManager
	// ResidueScan, when set, powers the READ-ONLY `residue` action: it returns
	// one bounded page of the session repository's classified dispatch
	// residue, with each entry's reclaimability already reconciled against the
	// set `yaah janitor run` would act on. It is injected at wiring rather than
	// imported, because the janitor imports THIS package for the settlement
	// markers it classifies proposal artifacts by — a direct import would be a
	// cycle. Nil refuses the action instead of reporting a false empty
	// repository.
	ResidueScan func(ctx context.Context, repoPath string, offset, limit int) (json.RawMessage, error)
}

// Continuation budgets. maxContinueTurns matches the delegate tool's max_turns
// maximum so a continuation is bounded by the same budget model as a fresh
// dispatch; defaultContinueTurns applies when a caller omits extra_turns.
const (
	defaultContinueTurns = 5
	maxContinueTurns     = 50
)

func (*ProposalTool) Name() string { return "proposal" }

func (*ProposalTool) Description() string {
	return prompts.ToolDescription("proposal")
}

func (*ProposalTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {
				"type": "string",
				"enum": ["list", "show", "residue", "select", "apply", "release", "discard", "continue", "fork", "recover"],
				"description": "list: show open proposals, their parent drift, and typed content-aware conflicts; show: one proposal's diff, files, changes, and conflicts; select: fast-forward onto the dispatch basis — fails closed if the basis moved since the dispatch; apply: apply path-disjoint onto a moved tree (a worktree proposal merges three-way, a container proposal writes whole-path post-images), refused on a parent edit to a proposal-owned path since the dispatch, with a machine-readable conflict (details in the tool docs); release: export the delta to a retention path in every lane (a worktree lane also tears its worktree down afterward; a container lane has no live world — its manifest is exported to .yaah/proposal-releases/<id> so the work survives consumption); discard: throw the proposal away; continue: re-run a turn-exhausted worktree proposal with extra_turns more turns, seeded from its captured conversation and sealed workspace, and seal the result as a new superseding proposal; fork: the same re-run but leaves the original open for comparison; recover: reseed and consume a seal_failed artifact (identical to continue restricted to failed-seal proposals); rejected on an ordinary proposal; residue: READ-ONLY listing of the repository's dispatch residue (worktrees, proposal artifacts, worktrees whose owning session was deleted) with what 'yaah janitor run' would reclaim today — it reclaims nothing and offers no reclaim verb"
			},
			"proposal_id": {
				"type": "string",
				"description": "The proposal id from a delegate result (required for show, select, apply, release, discard, continue, fork, recover)"
			},
			"strategy": {
				"type": "string",
				"enum": ["path_disjoint", "three_way"],
				"description": "apply only: path_disjoint (default; refuses any parent overlap) or three_way (worktree lane only; explicit Git merge, fails closed on a textual conflict)"
			},
			"extra_turns": {
				"type": "integer",
				"minimum": 0,
				"maximum": 50,
				"default": 5,
				"description": "continue/fork/recover only: how many additional tool turns to grant the continuation (default 5, max 50; values above 50 or negative are refused, not clamped; 0 means omitted and uses the default)"
			},
			"prompt": {
				"type": "string",
				"description": "continue/fork/recover only: optional instruction for the re-run; defaults to a supervisor wrap-up prompt"
			},
			"report_offset": {
				"type": "integer",
				"minimum": 0,
				"description": "show only: byte offset into the sealed report at which the returned page starts (absent means 0, the head). Pages are byte windows snapped to UTF-8 boundaries and carry no marker, so consecutive pages concatenate to the report exactly; pass the previous response's result_next_offset to continue."
			},
			"report_limit": {
				"type": "integer",
				"minimum": 1,
				"maximum": 1048576,
				"description": "show only: page size in bytes (default 4000, maximum 1 MiB)"
			},
			"diff_offset": {
				"type": "integer",
				"minimum": 0,
				"description": "show only: byte offset into the sealed diff at which the returned page starts (absent means 0, the head). Pages are byte windows snapped to UTF-8 boundaries and carry no marker, so consecutive pages concatenate to the diff exactly; pass the previous response's diff_next_offset to continue."
			},
			"diff_limit": {
				"type": "integer",
				"minimum": 1,
				"maximum": 1048576,
				"description": "show only: diff page size in bytes (default 4000, maximum 1 MiB)"
			},
			"verbose": {
				"type": "boolean",
				"default": false,
				"description": "list only: include each proposal's full changes and each conflict's base/current/proposed details. The compact default drops them to keep the list bounded and names the proposal show route that retrieves them for one proposal."
			},
			"residue_offset": {
				"type": "integer",
				"minimum": 0,
				"description": "residue only: byte offset into the findings array at which the returned page starts (absent means 0, the head). Pages are byte windows snapped to UTF-8 boundaries and carry no marker, so consecutive pages concatenate to the exact array; pass the previous response's findings_next_offset to continue."
			},
			"residue_limit": {
				"type": "integer",
				"minimum": 1,
				"maximum": 1048576,
				"description": "residue only: page size in bytes (default 4000, maximum 1 MiB)"
			}
		},
		"required": ["action"]
	}`)
}

// IsDangerous reports whether the action settles or extends a proposal.
// list and show only read.
func (t *ProposalTool) IsDangerous(argsJSON string) bool {
	var params struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &params); err != nil {
		return true
	}
	switch params.Action {
	case "list", "show", "residue":
		return false
	default:
		return true
	}
}

// selectProposalUnit resolves a proposal ID to the work unit that owns it,
// returning nil when this tool uses the single-unit fallback.
func (t *ProposalTool) selectProposalUnit(proposalID string) (*ManagedWorkUnit, error) {
	if t.WorkUnits == nil {
		return nil, nil
	}
	return t.WorkUnits.FindProposal(proposalID)
}

func (t *ProposalTool) Execute(ctx context.Context, args string) (string, error) {
	return t.execute(ctx, jobs.SubAgentRun{}, args)
}

// ExecuteRun implements the tools.RunScopedTool seam: a proposal continue or
// fork is a sub-agent dispatch of its own, so it carries the caller's run
// contract (approval bridge, model/world/usage reporting).
func (t *ProposalTool) ExecuteRun(ctx context.Context, run jobs.SubAgentRun, args string) (string, error) {
	return t.execute(ctx, run, args)
}

func (t *ProposalTool) execute(ctx context.Context, run jobs.SubAgentRun, args string) (string, error) {
	var raw struct {
		Action        string `json:"action"`
		ProposalID    string `json:"proposal_id"`
		Strategy      string `json:"strategy"`
		ExtraTurns    int    `json:"extra_turns"`
		Prompt        string `json:"prompt"`
		ReportOffset  int    `json:"report_offset"`
		ReportLimit   int    `json:"report_limit"`
		DiffOffset    int    `json:"diff_offset"`
		DiffLimit     int    `json:"diff_limit"`
		Verbose       bool   `json:"verbose"`
		ResidueOffset int    `json:"residue_offset"`
		ResidueLimit  int    `json:"residue_limit"`
	}
	if err := toolargs.StrictToolArgs("proposal", t.Schema(), args, &raw); err != nil {
		return "", err
	}
	if raw.Strategy != "" && raw.Action != "apply" {
		return "", fmt.Errorf("proposal: strategy is only valid with apply")
	}
	if (raw.ReportOffset != 0 || raw.ReportLimit != 0) && raw.Action != "show" {
		return "", fmt.Errorf("proposal: report_offset and report_limit are only valid with show")
	}
	if (raw.DiffOffset != 0 || raw.DiffLimit != 0) && raw.Action != "show" {
		return "", fmt.Errorf("proposal: diff_offset and diff_limit are only valid with show")
	}
	if raw.Verbose && raw.Action != "list" {
		return "", fmt.Errorf("proposal: verbose is only valid with list")
	}
	if (raw.ResidueOffset != 0 || raw.ResidueLimit != 0) && raw.Action != "residue" {
		return "", fmt.Errorf("proposal: residue_offset and residue_limit are only valid with residue")
	}
	// StrictToolArgs enforces the schema's key names, not its numeric bounds,
	// so validate the residue paging here — mirroring the extra_turns guard —
	// rather than letting a negative offset or an over-max page reach the
	// scanner. 0 means the caller omitted the field and the schema default
	// applies.
	if raw.Action == "residue" {
		if raw.ResidueOffset < 0 {
			return "", fmt.Errorf("proposal: residue_offset must be zero or greater; got %d (out-of-range values are refused, not clamped)", raw.ResidueOffset)
		}
		if raw.ResidueLimit != 0 && (raw.ResidueLimit < 1 || raw.ResidueLimit > reportpage.MaxBytes) {
			return "", fmt.Errorf("proposal: residue_limit must be between 1 and %d; got %d (out-of-range values are refused, not clamped)", reportpage.MaxBytes, raw.ResidueLimit)
		}
	}
	isReRun := raw.Action == "continue" || raw.Action == "fork" || raw.Action == "recover"
	if (raw.Prompt != "" || raw.ExtraTurns != 0) && !isReRun {
		return "", fmt.Errorf("proposal: prompt and extra_turns are only valid with continue, fork, or recover")
	}
	if isReRun && raw.ExtraTurns != 0 && (raw.ExtraTurns < 0 || raw.ExtraTurns > maxContinueTurns) {
		return "", fmt.Errorf("proposal: extra_turns must be between 1 and %d; got %d (out-of-range values are refused, not clamped)", maxContinueTurns, raw.ExtraTurns)
	}
	if t.WorkUnits == nil && t.Proposals == nil {
		return "", fmt.Errorf("proposal: no session registry configured — this tool is registered with the registry runner.NewDelegateTool creates")
	}

	proposals := t.Proposals
	runtime := t.Runtime
	if t.WorkUnits != nil && raw.Action != "list" && raw.Action != "residue" {
		if raw.ProposalID == "" {
			return "", fmt.Errorf("proposal: proposal_id required for %s", raw.Action)
		}
		unit, err := t.selectProposalUnit(raw.ProposalID)
		if err != nil {
			return "", fmt.Errorf("proposal: %w", err)
		}
		proposals = unit.Proposals
		if unit.Retained != nil {
			runtime = unit.Retained
		}
	}

	switch raw.Action {
	case "list":
		if t.WorkUnits != nil {
			// One valid JSON document for the whole session, with each
			// per-unit envelope labeled by its work unit.
			type unitList struct {
				WorkUnit string          `json:"work_unit"`
				Envelope json.RawMessage `json:"envelope"`
			}
			units := t.WorkUnits.List()
			payload := struct {
				Status string     `json:"status"`
				Units  []unitList `json:"units"`
			}{Status: "open", Units: make([]unitList, 0, len(units))}
			for _, unit := range units {
				payload.Units = append(payload.Units, unitList{
					WorkUnit: unit.UnitID,
					Envelope: json.RawMessage(unit.Proposals.listEnvelope(ctx, raw.Verbose)),
				})
			}
			data, err := json.Marshal(payload)
			if err != nil {
				return "", fmt.Errorf("proposal: marshal multi-unit list: %w", err)
			}
			return string(data), nil
		}
		return proposals.listEnvelope(ctx, raw.Verbose), nil
	case "show":
		if raw.ProposalID == "" {
			return "", fmt.Errorf("proposal: proposal_id required for show")
		}
		p, err := proposals.get(raw.ProposalID)
		if err != nil {
			return "", err
		}
		// One analysis pass serves both the conflict view and this proposal's
		// selectability, and it runs BEFORE the envelope so the eligibility
		// predicate can reuse the parent drift it already measured: otherwise
		// show pays a second full git diff of the same tree for the same answer
		// (yaah-lwkz). It also records any newly observed conflict fact, so a
		// caller that inspects one proposal still leaves the evidence behind.
		analyses := proposals.analyzeProposals(ctx)
		conflicts, duplicates := proposalConflicts(analyses)
		conflicts = attachProposalConflictDetails(ctx, conflicts, analyses)
		proposals.recordConflictFacts(ctx, analyses, conflicts)
		var shown *proposalAnalysis
		for i := range analyses {
			if analyses[i].proposal.id == p.id {
				shown = &analyses[i]
				break
			}
		}
		status := "proposal"
		if p.failedSeal != nil {
			status = p.status
		}
		// A failed-seal artifact is excluded from pairwise analysis, so it has no
		// entry above; selectEligibility answers it directly (and refuses either
		// way). A live proposal reuses THIS pass's drift, so show and list report
		// the same selectable for the same proposal and show pays no second diff.
		var selectable bool
		var selectableReason string
		if shown != nil {
			selectable, selectableReason = selectEligibleFromDrift(p, shown.drift, shown.driftErr)
		} else {
			selectable, selectableReason = p.selectEligibility(ctx)
		}
		env := proposalEnvelope{
			Status:     status,
			ProposalID: p.id,
			Error:      p.runErr,
			StopReason: p.stopReason,
			Next:       nextVerbsFor(p, selectable),
		}
		env.setSelectable(selectable, selectableReason)
		// The sealed report is paged, never dumped (yaah-okcl): a page is the
		// exact requested byte window with no marker spliced in, so pages
		// concatenate back to the report. A show without paging parameters
		// reads the head page, which is where the dispatch envelope's head and
		// its result_next_offset continue from. An out-of-range offset answers
		// an empty page with the true total rather than an error.
		page := reportPage(p.result, raw.ReportOffset, raw.ReportLimit)
		env.Result = page.Text
		if p.result != "" {
			env.ResultTotalBytes = page.Total
			env.ResultOffset = page.Offset
			env.ResultLimit = page.Limit
			if page.Truncated() {
				env.ResultNextOffset = page.Next()
			}
		}
		if p.failedSeal != nil {
			env.World = p.world
		}
		if p.delta != nil {
			// A container proposal's world is gone; the manifest is the
			// proposal, and its review was captured with it.
			env.World = string(subagent.WorldContainer)
			env.Target = p.target
			if env.Target == "" {
				env.Target = "host"
			}
		}
		// The diff is paged exactly like the report above: a page is the exact
		// requested byte window with no marker, so consecutive pages concatenate
		// to the diff the kernel sealed. A show without diff parameters reads the
		// head page, which is where the dispatch envelope's head and its
		// diff_next_offset continue from (yaah-9w01).
		diff := p.reviewDiff()
		diffPage := reportpage.At(diff, raw.DiffOffset, raw.DiffLimit)
		env.Diff = diffPage.Text
		if diff != "" {
			env.DiffTotalBytes = diffPage.Total
			env.DiffOffset = diffPage.Offset
			env.DiffLimit = diffPage.Limit
			if diffPage.Truncated() {
				env.DiffNextOffset = diffPage.Next()
			}
		}
		env.Files = p.changedFiles()
		// Which commit the work started from, so a caller can tell a proposal
		// that was built on a moved parent from one that was not (yaah-witj).
		env.setBasis(p.dispatchBasisRecord())
		if p.failedSeal != nil {
			// Failed-seal entries are excluded from pairwise conflict
			// analysis, so inspect their changes directly for show.
			changes, cerr := p.proposalChanges(ctx)
			env.Changes = changes
			if cerr != nil {
				env.ChangesError = cerr.Error()
			}
		}

		if shown != nil {
			env.Changes = shown.changes
			if shown.changesErr != nil {
				env.ChangesError = shown.changesErr.Error()
			}
		}
		env.Conflicts = conflictsWith(conflicts, p.id)
		env.Duplicates = conflictsWith(duplicates, p.id)
		return marshalProposalEnvelope(env), nil
	case "residue":
		// READ-ONLY: the listing never settles, extends or reclaims anything,
		// and it advertises no reclaim verb — reclamation stays `yaah janitor
		// run`, behind its own age, provenance and liveness gates (yaah-8esy
		// PR-B).
		// The scan is the real requirement: it resolves and scans the
		// configured retained repository itself, so the runtime (and its
		// RepoPath, which the scan deliberately ignores) is not needed here.
		// Guarding on runtime.RepoPath was misleading — it made a working scan
		// look unconfigured whenever the runtime differed from the scanned
		// repo (yaah-8esy PR-B review LOW).
		if t.ResidueScan == nil {
			return "", fmt.Errorf("proposal: residue needs the session's janitor scan wiring — runner.NewDelegateTool wires it")
		}
		repoArg := ""
		if runtime != nil {
			repoArg = runtime.RepoPath
		}
		payload, err := t.ResidueScan(ctx, repoArg, raw.ResidueOffset, raw.ResidueLimit)
		if err != nil {
			return "", fmt.Errorf("proposal: residue: %w", err)
		}
		return string(payload), nil
	case "select", "apply", "release", "discard":
		if raw.ProposalID == "" {
			return "", fmt.Errorf("proposal: proposal_id required for %s", raw.Action)
		}
		settlement, err := Settle(ctx, proposals, raw.ProposalID, SettleVerb(raw.Action), SettleOpts{Strategy: raw.Strategy})
		if err != nil {
			return "", err
		}
		return marshalProposalEnvelope(settlement.Envelope()), nil
	case "continue", "fork", "recover":
		if raw.ProposalID == "" {
			return "", fmt.Errorf("proposal: proposal_id required for %s", raw.Action)
		}
		if runtime == nil {
			return "", fmt.Errorf("proposal: %s needs the session retained runtime — runner.NewDelegateTool wires it", raw.Action)
		}
		// Out-of-range values were refused at the top; 0 means the caller
		// omitted extra_turns, so the schema default applies.
		extraTurns := raw.ExtraTurns
		if extraTurns == 0 {
			extraTurns = defaultContinueTurns
		}
		var p *retainedProposal
		if runtime.Proposals != nil {
			p, _ = runtime.Proposals.get(raw.ProposalID)
		}
		if raw.Action == "recover" && (p == nil || p.failedSeal == nil) {
			return "", fmt.Errorf("proposal %s is not a failed-seal proposal; use continue or fork", raw.ProposalID)
		}
		if p != nil && p.failedSeal != nil && raw.Action == "fork" {
			return "", fmt.Errorf("proposal %s is a failed-seal artifact; use recover, continue, or discard", raw.ProposalID)
		}
		consumeOriginal := raw.Action == "continue"
		// A failed-seal artifact has no sealed fact to supersede and the
		// runtime resolves it when a derived child seals, so both re-run verbs
		// consume it. A non-consuming continue would vanish on restart.
		if p != nil && p.failedSeal != nil {
			consumeOriginal = true
		}
		return ContinueRetainedRun(ctx, *runtime, raw.ProposalID, extraTurns, raw.Prompt, consumeOriginal, run)
	default:
		return "", fmt.Errorf("proposal: unknown action %q (list, show, residue, select, apply, release, discard, continue, fork, recover)", raw.Action)
	}
}
