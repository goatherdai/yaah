package pipeline

// intentloop.go: the intent-repetition detector (yaah-v378.3, epic
// yaah-v378). The recorded 2026-10-26/27 loops were not tool-result loops —
// the agent re-announced the same plan ("All four findings are real.
// Implementing now…") for a dozen consecutive turns while issuing 2-4
// VARIED read calls per turn, so loop_detection (identical tool+args+
// result) never fired and the convergence nudge (same tool five times IN
// ONE turn) never saw it either.
//
// This detector looks across turns: it normalizes the assistant's text
// preamble, compares consecutive turns by token-set similarity, and counts
// a streak of near-identical preambles. A turn that makes progress — a file
// mutation, or a coordination call whose RESULT evidences that something
// advanced: dispatching a sub-agent, reading a page of its report, supervising
// it, settling a proposal (see coordinationClassifiers, which decides per ACTION:
// an inspection verb such as proposal list is not progress, and neither is a
// nil-error no-op like a page past the end of a report) — resets the streak. At
// the steer threshold the model is told, in the conversation, to act or conclude;
// at the halt threshold the run ends honestly instead of burning another hour.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/goatherdai/yaah/internal/types"
)

// IntentLoopError halts a run that keeps re-announcing the same plan with
// no workspace change. Use errors.Is with a zero value to match:
//
//	errors.Is(err, IntentLoopError{})
type IntentLoopError struct {
	Streak int
	Steer  int
	Halt   int
}

func (e IntentLoopError) Error() string {
	return fmt.Sprintf("intent loop: the assistant re-announced the same plan %d turns in a row without changing the workspace or advancing delegated work — halting (steer %d, halt %d); progress is a workspace change (an edit, a commit, a dependency change, a plan update, a background process started, a shell command that may change files) or a coordination step that moves already-delegated work — reading a report page with content, a cancel that cancelled a job, a settle, a wait that fired — while a fresh dispatch that only starts a job, a timed-out or interrupted wait, a report page past the end of a report, a list, and a cancel of a finished job are not",
		e.Streak, e.Steer, e.Halt)
}

func (e IntentLoopError) Is(target error) bool {
	_, ok := target.(IntentLoopError)
	return ok
}

const (
	// intentPreambleWords bounds the normalized signature to the opening
	// plan statement; long tails (new tool output quoted back) dilute
	// similarity.
	intentPreambleWords = 24

	// intentMinTokens ignores preambles too short to carry a plan ("Let me
	// read the tests"), where similarity is noise.
	intentMinTokens = 8

	// intentSimilarityThreshold is the token-set OVERLAP COEFFICIENT
	// (|A∩B| / min(|A|,|B|)) at or above which a preamble counts as the
	// same intent. It is measured against the streak anchor, and — bounded
	// by maxPrevOnlyExtensions — against the immediately preceding preamble
	// to bridge one-turn paraphrase drift. Tuned on the recorded
	// 2026-10-26/27 loops: consecutive paraphrased announcements scored
	// 0.21–0.38 Jaccard but 0.33–0.53 overlap against the anchor, while
	// unrelated consecutive turns sat around 0.20. Jaccard was rejected:
	// the model paraphrases ("verified as real" / "are legitimate"), and
	// set Jaccard punishes exactly that variation.
	intentSimilarityThreshold = 0.30

	// maxPrevOnlyExtensions bounds consecutive turns that match only the
	// previous preamble, never the streak anchor. Without a bound,
	// A→B→C→D can each resemble its predecessor while the plan drifts
	// away from the anchor, eventually reaching the halt on a legitimate
	// read-only investigation. The recorded 2026-10-26 loop needs five
	// consecutive prev-only turns to reach its halt, so cap there: the
	// incident still halts, while a sixth consecutive drift resets the
	// streak and re-anchors on the current preamble. The 2026-11-02
	// "design settled" loop needs one (anchor 0.27, previous 0.33).
	maxPrevOnlyExtensions = 5
)

// delegateStatusWindow bounds the head delegateProgress inspects for CONTENT.
// The two envelope checks are matched against the WHOLE result, not the window:
// both are `^\s*`-anchored, so they read from the envelope's own opening brace,
// and every producer here opens it at byte 0 (json.Marshal) or with "{\n  "
// (MarshalIndent) — the status is the first field and the tool-result cap
// truncates the diff that follows it, so matching the head is enough and a cut
// cannot hide a match.
//
// The window protects exactly one clause, the last one: a result whose first
// 512 bytes hold no content (`strings.TrimSpace(head) == ""`) is not evidence
// that anything advanced. That is the conservative verdict on a head nothing
// could read — an envelope preceded by 512 bytes of whitespace. Windows on the
// envelope checks themselves were tried and are worse than useless: a cut that
// lands inside the envelope turns a timeout into progress (measured: 510 spaces
// plus {"error":"timed out"} reads as progress windowed, failure unwindowed),
// while changing nothing for any result a tool here actually emits.
const delegateStatusWindow = 512

// delegateFailure matches structuredTaskResult's shape: failures come back
// as {"error":"timed out",...} with a nil Go error.
var delegateFailure = regexp.MustCompile(`^\s*\{\s*"error"\s*:`)

// coordinationClassifiers is the closed classification of COORDINATION tools —
// the dispatch pattern's verbs: start delegated work (delegate), retrieve what
// it produced (subagent_jobs), block until it settles (supervise, wait_for,
// watch), and settle it (proposal). Each key is the tool's own Name(); each
// value decides whether ONE call of that tool advanced the plan.
//
// The ACTION is the discriminator, not the name. The same tool is progress for
// one verb and a free streak reset for another: `watch list`,
// `subagent_jobs list` and `proposal list` all answer a nil error from a session
// holding no watches, no jobs and no proposals, and `wait_for` hands back an
// in-band timeout with a nil error the same way. Classifying by name therefore
// let a coordinator reset the streak forever by rotating three cheap inspection
// calls — a paraphrased, varied, read-only loop, which is the exact shape this
// detector exists for (loop_detection cannot see it either: its hash is
// name+args+result, so a 3-call rotation never repeats inside its window).
//
// One table, deliberately: the map is the only list of coordination tools and
// the only place a verb is decided, so a tool cannot be half-classified by
// being added to the name list while its verbs fall through to "progress".
var coordinationClassifiers = map[string]func(ToolResult) bool{
	"delegate":      delegateProgress,
	"subagent_jobs": subagentJobsProgress,
	"supervise":     superviseProgress,
	"proposal":      proposalProgress,
	"wait_for":      waitForProgress,
	"watch":         watchProgress,
}

// coordinationProgress reports whether a coordination call advanced the plan.
// Dispatching a sub-agent, reading its report, supervising it, and settling a
// proposal IS a coordinator's work even though none of it touches a file in
// this loop's workspace, so those calls reset the streak. Inspection and
// refusal are not progress: they left the plan where it was.
//
// THE RULE every classifier below applies: a coordination call is progress only
// when its RESULT evidences that something advanced. The absence of a Go error is
// not evidence — each verb here answers a nil error from a session that held
// nothing to act on: `list` answers {"jobs":[],"pending":0} to a coordinator with
// no jobs, reportpage clamps an out-of-range offset to the EMPTY PAGE at the end
// of the report instead of refusing it, and a cancel of a job that had already
// finished answers {"cancel":"already_finished"}. Each of those spends a turn and
// leaves the plan where it was, and none is visible to loop_detection: its hash
// is name+args+result, so a rotation of different job ids or byte offsets never
// repeats inside its window.
func coordinationProgress(r ToolResult) bool {
	classify, ok := coordinationClassifiers[r.Name]
	if !ok {
		return false
	}
	return classify(r)
}

// toolAction reads the action a tool call's arguments name.
//
// An unreadable action is NOT progress, which is deliberately the opposite of the
// fallback for an unreadable RESULT (see waitProgress). Arguments are the model's
// own statement of what it did, and for every verb in this table a garbled or
// missing action is a call the tool REJECTS with a Go error — which madeProgress
// has already refused before any classifier runs — so a nil-error result with
// unreadable arguments is a call nothing can attribute, and "no evidence at all"
// is not evidence of progress. A RESULT, by contrast, is yaah's own output for a
// call that demonstrably ran: an unreadable one means this detector has fallen
// behind the shape, and steering — or halting — a working run over our own
// mismatch costs the run, while a missed steer costs one turn.
func toolAction(args string) (string, bool) {
	var p struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal([]byte(args), &p); err != nil {
		return "", false
	}
	return p.Action, true
}

// A TRUNCATED result is not a shape this detector has fallen behind — it is a
// result the loop's outer cap CUT, and the dispatch says so on the result itself
// (ToolResult.Truncated). The distinction matters because the cap keeps the head
// and drops the tail: a verdict field the cut left intact still counts, and only
// a verdict the cut destroyed is no evidence. The classifiers below stay
// fail-open for an unreadable result of UNKNOWN shape (see toolAction) and stop
// being generous once the result is known to be truncated.
//
// The head readers below cover the verdicts that can survive a cut: they are
// anchored on the field name instead of unmarshaling, because the tail is gone —
// the same reason pageAdvanced and statusRefused read the head (yaah-icem).
//
// Each verb carries its verdict in a different field, which is why there are
// several: a wait_for reply writes "fired" first, a subagent_jobs wait embeds the
// job snapshot whose "status"/"still_running" answer the same question, and the
// cancel verbs write "cancel"/"cancelled" after the snapshot but BEFORE the notes.
//
// None of these can be forged by embedded content: a nested occurrence lives
// inside a JSON string, so it is escaped and the backslash breaks the match — the
// same property pageContent relies on.
var (
	headFiredField     = regexp.MustCompile(`"fired"\s*:\s*(true|false)`)
	headBusyField      = regexp.MustCompile(`"busy"\s*:\s*(true|false)`)
	headJobStatusField = regexp.MustCompile(`"status"\s*:\s*"(running|completed|failed|cancelled)"`)
	headCancelField    = regexp.MustCompile(`"cancel"\s*:\s*"(cancelled|already_finished|unknown)"`)
	headCancelledField = regexp.MustCompile(`"cancelled"\s*:\s*(true|false)`)
)

// pageContent matches the report field of a paged read — `proposal show`'s
// `result` and `subagent_jobs status`'s `result`, which share the envelope field
// name — followed by at least one byte. An empty page OMITS the field
// (omitempty), so the absence of a match IS the empty page. The match is
// deliberately a quoted field followed by a quote-and-something: inside a diff a
// literal `"result":"x"` is JSON-escaped (`\"result\":\"x\"`) and its
// backslashes break the match, so page text cannot forge one.
var pageContent = regexp.MustCompile(`"result"\s*:\s*"[^"]`)

// pageAdvanced reports whether a paged read returned report bytes.
//
// reportpage's bounds are CLAMPED, never refused: an offset past the end is the
// empty page at the end of the report, served with a nil error and the true
// total, so rotating report_offset (proposal show) or result_offset
// (subagent_jobs status) costs one turn per offset and ends nowhere. An empty
// page is therefore not progress — whether the report is empty or the offset ran
// past it, nothing came back that was not already known, and the total cannot
// turn an empty page into evidence that anything advanced.
//
// Matched at the head rather than by unmarshaling the envelope: `proposal show`
// carries the diff after the report, and the loop's byte cap can cut it, which
// would make a page that DID advance unparseable.
func pageAdvanced(result string) bool {
	return pageContent.MatchString(result)
}

// subagentJobsProgress: reading one job's report (status), blocking on it
// (wait), and aborting it (cancel) all act on delegated work. list is
// inspection — an empty list answers {"jobs":[],"pending":0} and costs a turn.
//
// status is a PAGED read: the job's snapshot plus a page of its retained result,
// with result_offset/result_limit selecting the page. An empty page is not
// progress (pageAdvanced), so neither a poll of a job that has produced no
// output nor an offset rotated past the end of its report resets the streak;
// `wait` is the verb for a job that has not finished yet.
//
// cancel counts only when it cancelled something (cancelProgress).
//
// wait is demoted when it RETURNED EARLY: the job tool hands back the same
// in-band envelope wait_for does ("timed_out" or "interrupted" with a nil Go
// error, see waitEnvelope), so a job that never finishes would otherwise be a
// free streak reset for a `subagent_jobs wait` on it every turn.
func subagentJobsProgress(r ToolResult) bool {
	action, ok := toolAction(r.Args)
	if !ok {
		return false
	}
	switch action {
	case "status":
		return pageAdvanced(r.Result)
	case "cancel":
		return cancelProgress(r.Result, r.Truncated)
	case "wait":
		return waitProgress(r.Result, r.Truncated)
	}
	return false
}

// cancelProgress reports whether a cancel INTERRUPTED something. The reply names
// what the verb did in its own "cancel" field: "cancelled" for a live job the
// request reached, "already_finished" for a job that had already reached a
// terminal state (nothing was interrupted), and "unknown" for an id the manager
// does not know (both constants live in internal/tools/subagent_jobs.go). Only
// the first changed the session; the other two leave its jobs exactly as they
// were, so a `subagent_jobs cancel <any id>` every turn would otherwise be a
// permanent reset that loop_detection cannot see either (only the id varies).
//
// Decoded rather than matched at the head because the envelope embeds the whole
// job snapshot, which is bounded (reportpage.DefaultBytes plus a marker) — under
// the default cap that keeps it whole, unlike a proposal's, no diff follows it.
// A session that lowers the cap can still cut it, and then the "cancel" field
// sits behind the snapshot: the cut removed the verdict, so no evidence is taken
// from it.
func cancelProgress(result string, truncated bool) bool {
	var res struct {
		Cancel string `json:"cancel"`
	}
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		if !truncated {
			return true // unknown shape: the toolAction fallback
		}
		// The "cancel" field follows the embedded snapshot but precedes the
		// notes, so a cut landing in the notes leaves the verdict readable —
		// and a readable verdict beats no evidence either way.
		if m := headCancelField.FindStringSubmatch(result); m != nil {
			return m[1] == "cancelled"
		}
		return false
	}
	return res.Cancel == "cancelled"
}

// superviseProgress: a supervise call that RAN advances supervision — it applies
// the batch's interventions (wait:"tick") or applies them and then blocks until
// every supervised scope settles (wait:"settled"). The busy reply is not a tick —
// it says another call already held the batch, so nothing of THIS call ran — and
// its "busy":true field is the explicit evidence, written by the one producer of
// that reply (superviseBusyResult), so no text matching is involved.
//
// ACCEPTED RESIDUAL: a tick with nothing to decide (the batch observed its scopes
// and returned no decisions, so applied and results are both empty) drove
// nothing, and it still counts as progress here. It is left on purpose: the reply
// cannot carry the difference. A `wait:"settled"` call that blocked and then
// found every scope already finished with nothing left to apply reports the same
// empty applied/results, and demoting empties would count a coordinator's real
// block as no work — the pressure this detector exists to stop. What would close
// it is cross-turn state the per-call table deliberately does not carry: the
// previous tick's snapshot to compare against, or a duration field saying how
// long the call actually waited.
func superviseProgress(r ToolResult) bool {
	var res struct {
		Busy bool `json:"busy"`
	}
	if err := json.Unmarshal([]byte(r.Result), &res); err != nil {
		if !r.Truncated {
			return true // unknown shape: the toolAction fallback
		}
		// Truncated, but "busy" is the second field written, so the kept head
		// usually still carries it — and busy:false means this call ran a tick.
		if m := headBusyField.FindStringSubmatch(r.Result); m != nil {
			return m[1] == "false"
		}
		return false
	}
	return !res.Busy
}

// watchProgress: arming and cancelling change the session's watch set, and a
// watch that fires is what arm was for. A list is inspection, and a cancel that
// cancelled nothing left the set exactly as it was. An unreadable reply keeps the
// shape-change verdict the other results have (progress), argued on toolAction —
// unless the loop's cap truncated it, which is damage rather than a new shape
// (ToolResult.Truncated).
func watchProgress(r ToolResult) bool {
	action, ok := toolAction(r.Args)
	if !ok {
		return false
	}
	switch action {
	case "arm":
		return true
	case "cancel":
		var res struct {
			Cancelled bool `json:"cancelled"`
		}
		if err := json.Unmarshal([]byte(r.Result), &res); err != nil {
			if !r.Truncated {
				return true // unknown shape: the toolAction fallback
			}
			// A readable "cancelled" in the kept head still answers the question.
			if m := headCancelledField.FindStringSubmatch(r.Result); m != nil {
				return m[1] == "true"
			}
			return false
		}
		return res.Cancelled
	}
	return false
}

// waitProgress reports whether a wait call learned anything: a wait that
// FULFILLED did, and one that returned early did not — it hands back a resumable
// handle (wait_for) or the job's still-running snapshot (subagent_jobs wait)
// with a nil Go error, so the predicate is unchanged and the plan is where it
// was. Both wait verbs emit the same "timed_out"/"interrupted" fields, which is
// why this is one rule rather than two.
//
// An UNREADABLE result keeps the verdict a nil-error wait has always had —
// progress — rather than manufacturing a steer out of this detector's own
// mismatch with the shape; the asymmetry with unreadable ARGS is argued on
// toolAction. Both envelopes are machine-marshaled, so an unreadable one means
// the shape changed, and a false steer can walk a working run to its end
// threshold while a missed steer costs one turn. Truncation is the exception
// (ToolResult.Truncated): the cut is what removes those flags, and reading a cut
// reply as progress is how a timed-out wait resets the streak again — the hole
// yaah-er3w closed. The kept head still carries "fired", which both wait
// envelopes write first, so a wait that fired counts even when its evidence was
// the part the cut removed.
//
// ACCEPTED RESIDUAL: `wait_for` on a predicate that is ALREADY satisfied fires
// immediately and counts as progress, although nothing changed while it waited.
// Left on purpose: wait_for does report elapsed_ms, but duration cannot tell an
// already-satisfied predicate from one that fired on the wait's first poll, so a
// threshold would demote real fires and count a coordinator's wait as no work.
// What would close it is the predicate's state when the wait was submitted —
// cross-turn state this per-call table does not carry.
func waitProgress(result string, truncated bool) bool {
	var res struct {
		TimedOut    bool `json:"timed_out"`
		Interrupted bool `json:"interrupted"`
	}
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		if !truncated {
			return true // unknown shape: the toolAction fallback
		}
		// Read the verdict out of the kept head. The two wait verbs carry
		// different evidence: wait_for writes "fired" first, while a
		// subagent_jobs wait embeds the job snapshot and answers with "status"
		// (a terminal status means the wait learned the outcome). Either
		// readable field is enough.
		if m := headFiredField.FindStringSubmatch(result); m != nil {
			return m[1] == "true"
		}
		if m := headJobStatusField.FindStringSubmatch(result); m != nil {
			return m[1] != "running"
		}
		return false
	}
	return !res.TimedOut && !res.Interrupted
}

// waitForProgress: the wait_for verb of the rule above.
func waitForProgress(r ToolResult) bool {
	return waitProgress(r.Result, r.Truncated)
}

// proposalProgress: reading a proposal's report (show), extending or recovering
// a run (continue, fork, recover) and settling it (select, apply, release,
// discard) act on delegated work; list is inspection — an empty list answers
// {"proposals":[]} to a coordinator holding none.
//
// show is a PAGED read of the sealed report: an out-of-range report_offset
// answers an empty page with the true total rather than an error (reportpage
// clamps), so show follows pageAdvanced.
//
// SETTLEMENT refusal arrives in TWO different shapes, and only one is an
// envelope. dispatch.Settle turns a path-overlap refusal into
// {"status":"conflict"} for APPLY ONLY — internal/dispatch/api.go gates that
// arm on the verb — while select, release and discard refuse by returning a Go
// error, which madeProgress already refused before any classifier runs. A
// nil-error select/release/discard result therefore IS a settlement; only apply
// has a refusal status to read.
//
// continue, fork and recover can fail IN BAND: a durable-transcript write
// failure answers {"status":"error"} and a recoverable seal failure answers
// {"status":"seal_failed"}, both with a nil Go error (ContinueRetainedRun), so
// they get the same dispatch-failure check a delegate result does.
func proposalProgress(r ToolResult) bool {
	action, ok := toolAction(r.Args)
	if !ok {
		return false
	}
	switch action {
	case "show":
		return pageAdvanced(r.Result)
	case "select", "release", "discard":
		return true
	case "apply":
		// The one verb whose refusal is an envelope (see above): a path
		// overlap answers {"status":"conflict"} with a nil Go error.
		return !statusRefused(r.Result)
	case "continue", "fork", "recover":
		return !dispatchFailed(r.Result)
	}
	return false
}

// delegateProgress classifies one delegate result. A dispatch that started or
// delivered delegated work is progress, a background dispatch included: its job
// id is work under way that this loop will supervise and read, and treating
// that as "a turn spent talking" is the coordinator blind spot. The failure
// shapes are still not progress. The report and shared lanes return the report
// text itself, with no envelope, so a result that is not a failure envelope and
// has content is progress.
//
// ACCEPTED RESIDUAL: because a background dispatch is progress EVERY time it is
// issued, an agent can start a fresh one each turn, never read any of them, and
// never be steered. It is left in place on purpose. The verdict is right per
// call — a dispatch starts real work — and what is missing is cross-turn state,
// which this table deliberately does not carry: a job-id ledger would have to
// live in the middleware and reach the classifier, trading a pure per-call rule
// (and its per-rule mutation tests) for one shape. Neither detector sees it:
// loop_detection hashes name+args+result and every job id differs, and this
// detector sees a new id as new work. The only bound is not a cap on the
// sequence: a session may hold jobs.DefaultMaxDispatchScopes (64) concurrently
// active dispatch scopes, and a dispatch past that fails with an error and so
// is non-progress — but an agent whose jobs all finish before the next turn
// never reaches it.
//
// The bound on what a truncated head can still hide: a cut landing INSIDE a
// status value ({"status":"err) leaves the status unreadable and the head
// non-empty, so the result would read as progress. Reaching it needs the status
// token to start within a few bytes of byte 512, i.e. an envelope preceded by
// ~490 bytes of whitespace; every producer here opens the envelope at byte 0 or
// with "{\n  ", so the cut cannot land there. Hardening it would mean a third
// regex for an unterminated envelope, trading a false progress on an
// unreachable shape for a false non-progress (a real success that halts a
// working run) on the same unreachable shape.
func delegateProgress(r ToolResult) bool {
	if dispatchFailed(r.Result) {
		return false
	}
	head := r.Result
	if len(head) > delegateStatusWindow {
		head = head[:delegateStatusWindow]
	}
	return strings.TrimSpace(head) != ""
}

// backgroundDispatchOnly reports a delegate that merely STARTED a job: it has
// background:true in the request and only a fresh job_id in the reply. Starting
// work is not evidence that already-delegated work advanced, so it must not
// reset the intent-loop streak; the later status/wait/supervise call does
// (yaah-hffa). Keeping this out of the pure madeProgress rule preserves the
// per-call classification tests and the er3w inspection guardrails.
func backgroundDispatchOnly(r ToolResult) bool {
	if r.Name != "delegate" {
		return false
	}
	var args struct {
		Background bool `json:"background"`
	}
	if json.Unmarshal([]byte(r.Args), &args) != nil || !args.Background {
		return false
	}
	var result struct {
		JobID string `json:"job_id"`
	}
	return json.Unmarshal([]byte(r.Result), &result) == nil && result.JobID != ""
}

// dispatchFailed reports whether a dispatch-family result says IN BAND that the
// run produced nothing usable: {"error": ...} (a timeout, stuck, or cancelled
// dispatch) or a status head of "error" (the run, or its finalization, did not
// complete) or "seal_failed" (the body ran but finalization failed, so the
// artifact must be recovered or discarded rather than used). Every one of these
// arrives with a nil Go error; the payload, not the error, is the evidence.
func dispatchFailed(result string) bool {
	if delegateFailure.MatchString(result) {
		return true
	}
	m := toolStatusEnvelope.FindStringSubmatch(result)
	return len(m) == 2 && (m[1] == "error" || m[1] == "seal_failed")
}

// madeProgress reports whether a successful tool call advanced the plan
// rather than gathering more information. There are two kinds of progress.
// Coordination — dispatching a sub-agent, reading a page of its report,
// supervising it, settling a proposal, blocking on external work (see
// coordinationClassifiers, which classifies by ACTION and by the result's own
// evidence) — is a coordinator's work, and a coordinator may legitimately never
// edit a file itself. Workspace change is the other kind: file mutations reuse
// mutationSucceeded (which understands dry_run and per-tool read actions), and
// state-changing module, git, and plan actions count too. Unknown tools (MCP)
// count as non-progress: the steer is advisory and the halt is the backstop,
// and a blanket "unknown is progress" would disable the detector for the
// read-only loops it exists to catch.
func madeProgress(r ToolResult) bool {
	if r.Error != nil {
		return false
	}
	if coordinationProgress(r) {
		return true
	}
	if mutationSucceeded(r) {
		return true
	}
	switch r.Name {
	case "bash", "powershell":
		// A shell tool that observed a possible workspace mutation reports it
		// on the supervision sink (yaah-0sev). Read-only commands never set the
		// fact, so this is not a blanket "bash is progress" rule.
		mayMutate, ok := r.Meta[types.SupervisionKeyShellMayMutate].(bool)
		return ok && mayMutate
	case "git":
		var p struct {
			Action string `json:"action"`
		}
		if json.Unmarshal([]byte(r.Args), &p) != nil {
			return false
		}
		switch p.Action {
		case "add", "commit", "push", "pull":
			return true
		}
	case "plan":
		var p struct {
			Action string `json:"action"`
		}
		if json.Unmarshal([]byte(r.Args), &p) != nil {
			return false
		}
		switch p.Action {
		case "create", "edit", "delete", "approve":
			return true
		}
	case "background_process":
		// Process state, not the workspace: stop is progress for the
		// plan even though it is not dangerous (the conformance test
		// pins the split).
		var p struct {
			Action string `json:"action"`
		}
		if json.Unmarshal([]byte(r.Args), &p) != nil {
			return false
		}
		switch p.Action {
		case "start", "stop", "restart":
			return true
		}
	case "skill":
		var p struct {
			Action string `json:"action"`
		}
		if json.Unmarshal([]byte(r.Args), &p) != nil {
			return false
		}
		switch p.Action {
		case "create", "edit", "delete":
			return true
		}
	}
	return false
}

// IntentLoopMiddleware detects cross-turn plan repetition.
type IntentLoopMiddleware struct {
	steerAfter int
	haltAfter  int

	anchor   map[string]struct{}
	prev     map[string]struct{}
	prevOnly int
	streak   int
	steered  bool
}

// NewIntentLoopMiddleware builds the detector. A non-positive steerAfter
// disables steering; a non-positive haltAfter disables halting. A halt at or
// below the steer threshold would end the run before the model ever saw the
// steer, so it is clamped one past the steer.
func NewIntentLoopMiddleware(steerAfter, haltAfter int) *IntentLoopMiddleware {
	if steerAfter > 0 && haltAfter > 0 && haltAfter <= steerAfter {
		haltAfter = steerAfter + 1
	}
	return &IntentLoopMiddleware{steerAfter: steerAfter, haltAfter: haltAfter}
}

func (m *IntentLoopMiddleware) Name() string { return "intent_loop" }

func (m *IntentLoopMiddleware) PrepareStep(ctx context.Context, step *Step) (*Step, error) {
	if m.haltAfter > 0 && m.streak >= m.haltAfter {
		return step, IntentLoopError{Streak: m.streak, Steer: m.steerAfter, Halt: m.haltAfter}
	}
	if m.steerAfter > 0 && m.streak >= m.steerAfter && !m.steered {
		m.steered = true
		step.Messages = append(step.Messages, types.UserMsg(intentSteerMessage(m.streak)))
	}
	return step, nil
}

func (m *IntentLoopMiddleware) PostModel(ctx context.Context, msg *types.Message, step *Step) (*Step, error) {
	if msg == nil {
		return step, nil
	}
	tokens := intentTokens(msg.Content)
	if len(tokens) == 0 {
		// A turn with no text preamble (pure tool dispatch) neither
		// extends nor breaks the streak.
		return step, nil
	}
	switch {
	case m.anchor == nil:
		m.anchor = tokens
		m.prevOnly = 0
		m.streak = 1
		m.steered = false
	case m.sameIntent(tokens):
		// Compared against the streak ANCHOR and, for bounded
		// paraphrase drift, the previous turn: "all four findings are
		// real" → "...are legitimate" converges back on the anchor, while
		// a re-worked "next step" tail ("let me look at ModelEntry" →
		// "let me check SetModel") can dip below threshold against
		// far-away anchors yet still match the immediately preceding
		// turn. sameIntent caps how often the prev-only path can extend.
		m.streak++
	default:
		m.anchor = tokens
		m.prevOnly = 0
		m.streak = 1
		m.steered = false
	}
	m.prev = tokens
	return step, nil
}

// sameIntent reports whether tokens re-announces the streak's plan. It is
// compared against both the streak anchor and the previous preamble because
// models paraphrase the plan's leading statement while varying the "next
// step" tail. The 2026-11-02 "design settled" loop scored 0.27 against the
// anchor (just under the threshold, resetting the streak) but 0.33 against
// the immediately preceding turn. Prev-only matches are capped so a plan
// that keeps drifting cannot extend the streak indefinitely.
func (m *IntentLoopMiddleware) sameIntent(tokens map[string]struct{}) bool {
	if overlap(m.anchor, tokens) >= intentSimilarityThreshold {
		// Back on the streak's original plan: the drift is over, so a
		// later paraphrase gets its full prev-only allowance again.
		m.prevOnly = 0
		return true
	}
	if overlap(m.prev, tokens) >= intentSimilarityThreshold && m.prevOnly < maxPrevOnlyExtensions {
		m.prevOnly++
		return true
	}
	return false
}

func (m *IntentLoopMiddleware) PostTool(ctx context.Context, results []ToolResult, step *Step) (*Step, error) {
	for _, r := range results {
		if backgroundDispatchOnly(r) {
			continue
		}
		if madeProgress(r) {
			// The plan changed the workspace: any following preamble is
			// a new attempt, not a repetition.
			m.streak = 0
			m.steered = false
			m.anchor = nil
			m.prev = nil
			m.prevOnly = 0
			break
		}
	}
	return step, nil
}

// intentSteerMessage is injected once per streak at the steer threshold.
//
// It names the verbs that count AND the ones that do not, because the classifier
// refuses some of the same verb's replies: a coordinator that follows this steer
// with a wait that times out, or with a report page past the end of the report,
// gets no reset and is steered again. A string that promised otherwise would send
// it round the same loop.
func intentSteerMessage(streak int) string {
	return fmt.Sprintf("[STEER] You have re-announced the same plan %d turns in a row without changing the workspace or advancing delegated work. "+
		"Progress is a workspace change — an edit, a commit, a shell command that may change files, a dependency change, a plan update, a background process started — or a coordination step that MOVES already-delegated work: read the report a sub-agent produced (subagent_jobs status, proposal show), supervise it (supervise), settle it (proposal select/apply/release/discard), or block on it (wait_for, subagent_jobs wait). "+
		"A step that hands back the state you already had does not count: starting a fresh dispatch that only returns a job_id, a wait that timed out or was interrupted, a report page past the end of the report, a list, or a cancel of a job that had already finished. "+
		"Do one of those now, or conclude with what you already know. Another pass of reading the same material will not add information.", streak)
}

// intentTokens normalizes an assistant preamble into a token set: lowercase
// words from the opening intent statement, with backticked command text and
// code fences removed because they vary between repetitions while the plan
// sentence does not.
func intentTokens(content string) map[string]struct{} {
	var b strings.Builder
	inFence := false
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		// Drop inline code spans: `sed -n '1,40p' file` differs each turn.
		for {
			start := strings.IndexByte(line, '`')
			if start < 0 {
				break
			}
			end := strings.IndexByte(line[start+1:], '`')
			if end < 0 {
				line = line[:start]
				break
			}
			line = line[:start] + " " + line[start+1+end+1:]
		}
		b.WriteString(line)
		b.WriteString(" ")
	}
	lower := strings.ToLower(b.String())
	words := strings.FieldsFunc(lower, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	})
	if len(words) > intentPreambleWords {
		words = words[:intentPreambleWords]
	}
	out := make(map[string]struct{}, len(words))
	for _, w := range words {
		out[w] = struct{}{}
	}
	if len(out) < intentMinTokens {
		return nil
	}
	return out
}

// overlap is the token-set overlap coefficient |A∩B| / min(|A|,|B|): the
// forgiving sibling of Jaccard, chosen because the model paraphrases the
// same plan rather than repeating it verbatim.
func overlap(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for t := range a {
		if _, ok := b[t]; ok {
			inter++
		}
	}
	smallest := len(a)
	if len(b) < smallest {
		smallest = len(b)
	}
	return float64(inter) / float64(smallest)
}
