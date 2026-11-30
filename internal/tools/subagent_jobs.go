package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/prompts"
)

// SubAgentJobsTool provides list/status/cancel/wait for background
// sub-agent jobs dispatched via delegate with background:true.
// It is the lifecycle companion to the dispatch, analogous to the
// background_process tool for shell processes.
type SubAgentJobsTool struct {
	Jobs *jobs.BackgroundJobs
}

func (*SubAgentJobsTool) Name() string        { return "subagent_jobs" }
func (*SubAgentJobsTool) Description() string { return prompts.ToolDescription("subagent_jobs") }

func (*SubAgentJobsTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {
				"type": "string",
				"enum": ["list", "status", "cancel", "wait"],
				"description": "list all jobs; status — get one job's details by job_id; cancel — abort a running job; wait — block until a job finishes or timeout_seconds elapses"
			},
			"job_id": {
				"type": "string",
				"description": "Job identifier: from a delegate background dispatch result, or from a workflow_run call with background set to true. Required for status, cancel, and wait."
			},
			"timeout_seconds": {
				"type": "integer",
				"minimum": 1,
				"maximum": 300,
				"description": "Max seconds to wait (wait action only; default 60)"
			},
			"result_offset": {
				"type": "integer",
				"minimum": 0,
				"description": "status only: byte offset into the job's full result at which the returned page starts (absent means the head). Pages carry no marker, so consecutive pages concatenate to the original output; pass the previous response's result_next_offset to continue."
			},
			"result_limit": {
				"type": "integer",
				"minimum": 1,
				"maximum": 1048576,
				"description": "status only: page size in bytes (default 4000, maximum 1 MiB)"
			}
		},
		"additionalProperties": false,
		"required": ["action"]
	}`)
}

func (t *SubAgentJobsTool) Execute(ctx context.Context, args string) (string, error) {
	strict, err := DecodeStrictObject("subagent_jobs", args, "action", "job_id", "timeout_seconds", "result_offset", "result_limit")
	if err != nil {
		return "", err
	}
	if t.Jobs == nil {
		return "", fmt.Errorf("subagent_jobs: no background job manager configured")
	}

	var raw struct {
		Action         string `json:"action"`
		JobID          string `json:"job_id"`
		TimeoutSeconds int    `json:"timeout_seconds"`
		ResultOffset   int    `json:"result_offset"`
		ResultLimit    int    `json:"result_limit"`
	}
	fixed, err := json.Marshal(strict)
	if err != nil {
		return "", fmt.Errorf("subagent_jobs: invalid arguments: %w", err)
	}
	if err := json.Unmarshal(fixed, &raw); err != nil {
		return "", fmt.Errorf("subagent_jobs: invalid arguments: %w", err)
	}

	switch raw.Action {
	case "list":
		return t.executeList()
	case "status":
		if raw.JobID == "" {
			return "", fmt.Errorf("subagent_jobs: job_id is required for status")
		}
		return t.executeStatus(raw.JobID, raw.ResultOffset, raw.ResultLimit)
	case "cancel":
		if raw.JobID == "" {
			return "", fmt.Errorf("subagent_jobs: job_id is required for cancel")
		}
		return t.executeCancel(raw.JobID)
	case "wait":
		if raw.JobID == "" {
			return "", fmt.Errorf("subagent_jobs: job_id is required for wait")
		}
		return t.executeWait(ctx, raw.JobID, raw.TimeoutSeconds)
	default:
		return "", fmt.Errorf("subagent_jobs: unknown action %q (valid: list, status, cancel, wait)", raw.Action)
	}
}

func (t *SubAgentJobsTool) executeList() (string, error) {
	list := t.Jobs.List()
	if len(list) == 0 {
		return `{"jobs":[],"pending":0}`, nil
	}
	pending := 0
	for _, s := range list {
		if s.Status == jobs.BGStatusRunning {
			pending++
		}
	}
	out := jobListEnvelope{Jobs: compactJobRows(list), Pending: pending}
	data, _ := json.Marshal(out)
	return string(data), nil
}

// executeStatus answers a status read. With no paging parameters it reports the
// snapshot's bounded head; with result_offset/result_limit it reports that exact
// page of the job's FULL retained result plus the paging fields, so a truncated
// read is always recoverable a page at a time (yaah-okcl). A page carries no
// marker: pages concatenate to the original output.
func (t *SubAgentJobsTool) executeStatus(jobID string, offset, limit int) (string, error) {
	st, ok := t.Jobs.Status(jobID)
	if !ok {
		return "", fmt.Errorf("subagent_jobs: unknown job_id %q", jobID)
	}
	if offset != 0 || limit != 0 {
		page, pok := t.Jobs.ResultPage(jobID, offset, limit)
		if !pok {
			return "", fmt.Errorf("subagent_jobs: unknown job_id %q", jobID)
		}
		st.Result = page.Text
		st.ResultTotalBytes = page.Total
		st.ResultOffset = page.Offset
		st.ResultLimit = page.Limit
		st.ResultNextOffset = 0
		if page.Truncated() {
			st.ResultNextOffset = page.Next()
		}
	}
	data, _ := json.Marshal(st)
	return string(data), nil
}

// Cancel outcomes reported in the "cancel" field of a cancel response. They
// name what the verb did, which the job's own status cannot: "cancelled" for a
// live job the request reached, "already_finished" for a job that had already
// reached a terminal state (nothing was interrupted), and "unknown" for an id
// the manager no longer knows. Nothing is force-labelled (yaah-atw).
const (
	// cancelCancelled: the id named a running job and the cancellation
	// request reached it. It may still be winding down — the snapshot's
	// still_running says whether it has actually stopped.
	cancelCancelled = "cancelled"
	// cancelAlreadyFinished: the job was already terminal, so the request
	// changed nothing. The snapshot carries the real final state.
	cancelAlreadyFinished = "already_finished"
	// cancelUnknown: no such job — never dispatched in this session, or its
	// finished record was reaped.
	cancelUnknown = "unknown"
)

// jobListRow is the list projection of a job: metadata only, never the
// result body. A list call is a lookup of job ids and pending count; reading
// a result is status's job, which keeps the paged head on demand (yaah-89m6).
type jobListRow struct {
	ID          string `json:"id"`
	Role        string `json:"role"`
	Description string `json:"description"`
	Model       string `json:"model,omitempty"`
	Status      string `json:"status"`
	// StillRunning distinguishes "wait timed out" from a job that finished.
	StillRunning bool   `json:"still_running,omitempty"`
	DurationMs   int64  `json:"duration_ms,omitempty"`
	World        string `json:"world,omitempty"`
	// ResultAvailable and ResultTotalBytes tell a caller that a result exists
	// and how large it is without paying for its body in every list.
	ResultAvailable  bool `json:"result_available,omitempty"`
	ResultTotalBytes int  `json:"result_total_bytes,omitempty"`
}

func compactJobRows(statuses []jobs.BackgroundJobStatus) []jobListRow {
	rows := make([]jobListRow, 0, len(statuses))
	for _, st := range statuses {
		rows = append(rows, jobListRow{
			ID:               st.ID,
			Role:             st.Role,
			Description:      st.Description,
			Model:            st.Model,
			Status:           st.Status,
			StillRunning:     st.StillRunning,
			DurationMs:       st.DurationMs,
			World:            st.World,
			ResultAvailable:  st.ResultAvailable,
			ResultTotalBytes: st.ResultTotalBytes,
		})
	}
	return rows
}

// jobListEnvelope is the list result: compact rows for every tracked job plus
// the count that is still running.
type jobListEnvelope struct {
	Jobs    []jobListRow `json:"jobs"`
	Pending int          `json:"pending"`
}

// cancelEnvelope is a cancel result: the verb's own outcome in Cancel, plus
// the job snapshot when the job is known. The snapshot is a pointer so an id
// whose record vanished mid-call is described by Cancel and Notes alone,
// never by a zero-value job that appears to exist.
type cancelEnvelope struct {
	*jobs.BackgroundJobStatus
	Cancel string `json:"cancel"`
	Notes  string `json:"notes,omitempty"`
}

// waitEnvelope is a wait result: the job's real snapshot plus which way the
// wait ended early, if either. The snapshot is embedded so status and
// still_running stay truthful whatever ended the wait.
type waitEnvelope struct {
	jobs.BackgroundJobStatus
	// TimedOut: this call's timeout_seconds elapsed with the job unfinished.
	TimedOut bool `json:"timed_out,omitempty"`
	// Interrupted: the caller's context ended (turn cancel, parent deadline,
	// jail teardown) before the job finished. Kept distinct from TimedOut so
	// a caller abort is never reported as a normal timeout (yaah-qwo).
	Interrupted bool `json:"interrupted,omitempty"`
	// Notes carries the caveat behind an early return.
	Notes string `json:"notes,omitempty"`
}

func (t *SubAgentJobsTool) executeCancel(jobID string) (string, error) {
	// Resolve the job before cancelling: Cancel(id) only proves the id was
	// known, so its return value cannot distinguish "stopped a live job"
	// from "the job was already done" (yaah-atw).
	st, ok := t.Jobs.Status(jobID)
	if !ok {
		// Never existed, or its finished record was reaped. Say exactly
		// that instead of marshalling a zero-value snapshot.
		return marshalCancel(cancelEnvelope{
			Cancel: cancelUnknown,
			Notes:  "no such job: this id was never dispatched in this session, or its finished record was reaped",
		})
	}
	if !st.StillRunning {
		// Already terminal: the request cannot change anything, so report
		// the real final state rather than labelling it "cancelled".
		return marshalCancel(cancelEnvelope{BackgroundJobStatus: &st, Cancel: cancelAlreadyFinished})
	}
	if !t.Jobs.Cancel(jobID) {
		// Raced with the record disappearing; the id is no longer known.
		return marshalCancel(cancelEnvelope{
			Cancel: cancelUnknown,
			Notes:  "no such job: the record disappeared before the cancellation request was delivered",
		})
	}
	// A cancellation request only signals the job; it may still be running
	// until the runner observes it. Re-read and report the true status —
	// StillRunning carries the "not done yet" fact.
	after, ok := t.Jobs.Status(jobID)
	if !ok {
		return marshalCancel(cancelEnvelope{
			Cancel: cancelCancelled,
			Notes:  "cancellation was delivered but the job's record was reaped before its state could be read",
		})
	}
	env := cancelEnvelope{BackgroundJobStatus: &after, Cancel: cancelCancelled}
	if after.StillRunning {
		env.Notes = "cancellation requested; the job had not stopped yet — check status and still_running"
	}
	return marshalCancel(env)
}

// clampWaitTimeout enforces the schema's 1–300 second window for the wait
// action. The 0/default mapping happens in executeWait; this caps the top so
// a runaway value can neither block past the advertised bound nor overflow
// time.Duration's int64 seconds into an instantly-expired context.
func clampWaitTimeout(secs int) int {
	if secs > 300 {
		return 300
	}
	return secs
}

func (t *SubAgentJobsTool) executeWait(ctx context.Context, jobID string, timeoutSecs int) (string, error) {
	if timeoutSecs <= 0 {
		timeoutSecs = 60
	}
	// Enforce the schema's advertised maximum here: bounds are advisory to
	// a caller, and an unclamped value can overflow the Duration multiply
	// into an already-expired context — an instant, lying timed_out.
	timeoutSecs = clampWaitTimeout(timeoutSecs)
	if ctx == nil {
		ctx = context.Background()
	}
	// Bound the wait with this call's timeout_seconds but derive it from the
	// caller's context, so a cancelled turn, a parent deadline or a teardown
	// interrupts the wait immediately instead of blocking for the full
	// timeout (yaah-qwo).
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSecs)*time.Second)
	defer cancel()

	st, ok := t.Jobs.Wait(waitCtx, jobID)
	if !ok {
		return "", fmt.Errorf("subagent_jobs: unknown job_id %q", jobID)
	}
	if !st.StillRunning {
		// The job finished: report its real terminal snapshot. A deadline or
		// cancellation that landed at the same instant must not relabel a
		// finished job as a timeout or an interruption.
		data, _ := json.Marshal(st)
		return string(data), nil
	}
	// The job is unfinished, so the wait returned early: either our own
	// timeout_seconds elapsed or the caller's context ended. Report which,
	// leaving status truthful (still running, not a fabricated terminal one).
	env := waitEnvelope{BackgroundJobStatus: st}
	if err := ctx.Err(); err != nil {
		env.Interrupted = true
		env.Notes = fmt.Sprintf("wait interrupted by the caller's context (%v) before the job finished; the job was not asked to stop and is still running", err)
	} else {
		env.TimedOut = true
	}
	data, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("subagent_jobs: encode wait result: %w", err)
	}
	return string(data), nil
}

func marshalCancel(env cancelEnvelope) (string, error) {
	data, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("subagent_jobs: encode cancel result: %w", err)
	}
	return string(data), nil
}
