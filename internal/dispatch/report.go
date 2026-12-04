package dispatch

// report.go is the dispatch lane's half of lazy report retrieval (yaah-okcl).
//
// A sealed report is retained VERBATIM wherever the lane already persists its
// artifacts: a worktree proposal's sealed metadata, a container proposal's
// meta.json, a background job's record. What an envelope carries is a bounded
// HEAD of it plus the total byte count and the retrieval route, so the tail is
// reachable instead of lost. `output_limit` keeps its meaning — it bounds what
// the runner produced — and never decides what is retained: the two are
// different questions, and one used to answer both.

import (
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/reportpage"
	"github.com/goatherdai/yaah/internal/textclip"
)

// reportHeadBytes is the envelope's head window for a dispatch report. It is
// the window trimResult has always applied, so paging changed the retrieval
// route rather than the size of a read.
const reportHeadBytes = reportpage.DefaultBytes

// diffHeadBytes is the envelope's head window for a proposal diff. It is the
// same byte window a report head uses, so a diff and a report are bounded by
// one rule and paged the same way (yaah-9w01). This bounds the DISPLAY, never
// the retention: retrieval is a byte window over p.reviewDiff(), the same text
// the show arms read. How far that reaches is lane-specific — a worktree
// proposal retains its full sealed diff, while a container proposal retains the
// review it sealed, which clipDeltaReview bounds (gitDeltaMaxReviewBytes) with
// its own in-band truncation marker. Paging past that marker on a container
// proposal reaches nothing more: beyond the clipped review only the manifest is
// recoverable, so "every byte stays retrievable" is a worktree-lane claim.
const diffHeadBytes = reportpage.DefaultBytes

// maxDurableReportBytes caps the report copy sealed into a DURABLE artifact:
// the worktree lane's SealOptions.Metadata (a trace-store row) and the
// container lane's meta.json. Reports are model-authored text and the page
// limit is 1 MiB, so 8 MiB is generous; the cap exists because a pathological
// report — megabytes of accidental stdout — would otherwise be written
// verbatim into durable storage with no bound at all, the same guard rationale
// as the transcript's maxDurableTranscriptBytes. A capped report is sealed with
// its excess cut and the cut STATED, so the durable copy never silently
// pretends completeness, and the envelope pages the sealed (capped) text so
// result_total_bytes always matches what retrieval can serve.
const maxDurableReportBytes = 8 << 20

// capDurableReport bounds a report for durable sealing (see
// maxDurableReportBytes). Under the cap it returns the text unchanged.
func capDurableReport(s string) string {
	return textclip.Head(s, maxDurableReportBytes, fmt.Sprintf(
		"\n...[report exceeded the %d-byte durable cap; the remainder was not retained]...",
		maxDurableReportBytes))
}

// retrieveProposalReport renders the route a bounded proposal report names:
// `proposal show` paged at the byte offset the head stopped at. An empty id
// yields the no-route explanation, because a dispatch that produced no
// proposal has nothing to page.
func retrieveProposalReport(proposalID string) func(next int) string {
	return func(next int) string {
		if proposalID == "" {
			return ""
		}
		return fmt.Sprintf(`retrieve more with proposal show {"proposal_id":%q,"report_offset":%d,"report_limit":%d}`,
			proposalID, next, reportHeadBytes)
	}
}

// retrieveJobReport renders the same route for a background job's report,
// which `subagent_jobs status` pages by job id.
func retrieveJobReport(jobID string) func(next int) string {
	return func(next int) string {
		if jobID == "" {
			return ""
		}
		return fmt.Sprintf(`retrieve more with subagent_jobs status {"job_id":%q,"result_offset":%d,"result_limit":%d}`,
			jobID, next, reportHeadBytes)
	}
}

// retrieveProposalDiff renders the route a bounded proposal diff names:
// `proposal show` paged at the byte offset the head stopped at, over the same
// diff the show arm serves. An empty id yields the no-route explanation,
// because nothing was registered to page.
func retrieveProposalDiff(proposalID string) func(next int) string {
	return func(next int) string {
		if proposalID == "" {
			return ""
		}
		return fmt.Sprintf(`retrieve more with proposal show {"proposal_id":%q,"diff_offset":%d,"diff_limit":%d}`,
			proposalID, next, diffHeadBytes)
	}
}

// setDiff bounds a proposal diff for this envelope, recording what was
// withheld and how to page it — the diff analogue of setReport (yaah-9w01). A
// diff that fits is carried verbatim and adds no paging fields. A longer one
// arrives as its head page plus a marker that says exactly that (label "diff",
// not "report") and names the `proposal show` route. What paging reaches is
// what the proposal retained (see diffHeadBytes): the full sealed diff on the
// worktree lane, the clipped review on the container lane.
func (e *proposalEnvelope) setDiff(diff string, retrieve func(next int) string) {
	page := reportpage.Head(diff, diffHeadBytes)
	if !page.Truncated() {
		e.Diff = diff
		return
	}
	var route string
	if retrieve != nil {
		route = retrieve(page.Next())
	}
	e.Diff = page.Text + reportpage.MarkerNamed(page, "diff", route)
	e.DiffTotalBytes = page.Total
	e.DiffLimit = page.Limit
	e.DiffNextOffset = page.Next()
}

// setReport bounds a report for this envelope, recording what was withheld and
// how to page it. A report that fits is carried verbatim and adds no paging
// fields at all, so a short report's envelope needs no paging context (the
// pre-okcl trimResult also stripped trailing whitespace, which setReport no
// longer does — carried means carried).
func (e *proposalEnvelope) setReport(report string, retrieve func(next int) string) {
	page := reportpage.Head(report, reportHeadBytes)
	if !page.Truncated() {
		e.Result = report
		return
	}
	var route string
	if retrieve != nil {
		route = retrieve(page.Next())
	}
	e.Result = page.Text + reportpage.Marker(page, route)
	e.ResultTotalBytes = page.Total
	e.ResultLimit = page.Limit
	e.ResultNextOffset = page.Next()
}

// reportPage reads one page of a sealed report for a `proposal show`. Unlike an
// envelope head, a paged read carries no marker: the caller asked for exact
// bytes, and a marker spliced into the text would make pages fail to
// concatenate back to the report.
func reportPage(report string, offset, limit int) reportpage.Page {
	return reportpage.At(report, offset, limit)
}

// retainReport records a foreground REPORT or SHARED dispatch's full report on
// the session's jobs registry, so the envelope can carry a head plus a route
// instead of a truncation with nowhere to go (yaah-tv32).
//
// Those two lanes own no durable artifact: the report world is torn down when
// the dispatch returns and a shared dispatch never had one, so the jobs record
// is the only copy that outlives the call — and it puts the tail on the same
// `subagent_jobs status` paging surface a background job already uses.
//
// It returns the id the route names and the text that was retained. Nothing is
// retained when there is no tail to retrieve (a report inside the head window
// is carried verbatim, and a record for it would only add noise to the job
// list), when the dispatch did not complete (its partial rides the failure
// fields), or when the session has no jobs registry at all — a hand-built tool
// or a test harness can dispatch without one.
//
// An empty id means the envelope is NOT bounded: retention is what buys the
// head-plus-route shape, so with no copy to page there is nothing to withhold,
// no marker to write, and no route to name, and the report is carried whole.
// The lane bounds its envelope only where it also kept a copy (yaah-tv32 review
// r2); truncating here would throw away bytes the envelope can still hold.
func retainReport(bg *jobs.BackgroundJobs, res DispatchResult, description string) (id, retained string) {
	if bg == nil || res.Status != DispatchCompleted || strings.TrimSpace(res.Result) == "" {
		return "", ""
	}
	if !reportpage.Head(res.Result, reportHeadBytes).Truncated() {
		return "", ""
	}
	// The retained copy is bounded by the same durable cap the proposal lane's
	// sealed metadata uses, and the envelope pages the TEXT THAT WAS RETAINED:
	// result_total_bytes must describe what paging can actually serve.
	text := capDurableReport(res.Result)
	id, err := bg.RetainResult(jobs.ResultRecord{
		Role:        res.Meta.Role,
		Description: description,
		Model:       res.Meta.Model,
		World:       res.Meta.World,
		Status:      jobs.BGStatusCompleted,
		Result:      text,
		Duration:    res.Meta.Duration,
	})
	if err != nil {
		return "", ""
	}
	return id, text
}
